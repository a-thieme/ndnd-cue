//go:build testbed

package demo

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	enc "github.com/named-data/ndnd/std/encoding"
	"github.com/named-data/ndnd/std/engine"
	"github.com/named-data/ndnd/std/engine/face"
	"github.com/named-data/ndnd/std/ndn"
	mgmt "github.com/named-data/ndnd/std/ndn/mgmt_2022"
	spec "github.com/named-data/ndnd/std/ndn/spec_2022"
	"github.com/named-data/ndnd/std/object/storage"
	"github.com/named-data/ndnd/std/security"
	"github.com/named-data/ndnd/std/security/keychain"
	"github.com/named-data/ndnd/std/security/signer"
	"github.com/named-data/ndnd/std/types/optional"
)

//go:embed testbed.lvs.tlv
var testbedLVS []byte

func TestTestbed(t *testing.T) {
	if os.Getenv("NDN_CUE_LIVE") != "1" {
		t.Skip("live Testbed disabled; see README for NDN_CUE_LIVE=1 and required configuration")
	}
	endpoint := func(env string) *url.URL {
		u, err := url.Parse(os.Getenv(env))
		if err != nil || u.Scheme != "wss" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			t.Fatalf("%s must be a wss://host/path URL", env)
		}
		return u
	}
	p, c := endpoint("NDN_CUE_PRODUCER_WSS"), endpoint("NDN_CUE_CONSUMER_WSS")
	if strings.EqualFold(p.Hostname(), c.Hostname()) {
		t.Fatal("choose two different Testbed routers")
	}
	key := routeSigner(t, os.Getenv("NDN_CUE_KEYCHAIN"), os.Getenv("NDN_CUE_DOMAIN"))
	t.Logf("producer=%s consumer=%s", p, c)
	// ndnd v1.5.3 dials synchronously through Gorilla's default dialer.
	old := websocket.DefaultDialer.HandshakeTimeout
	websocket.DefaultDialer.HandshakeTimeout = 5 * time.Second
	defer func() { websocket.DefaultDialer.HandshakeTimeout = old }()
	producer := engine.NewBasicEngine(&producerFace{WebSocketFace: face.NewWebSocketFace(p.String(), false)})
	consumer := engine.NewBasicEngine(face.NewWebSocketFace(c.String(), false))
	runTestbed(t, key, producer, consumer)
}

// Gorilla permits one writer: a late reply must not race the withdrawal.
type producerFace struct {
	*face.WebSocketFace
	mu sync.Mutex
}

func (f *producerFace) Send(w enc.Wire) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.WebSocketFace.Send(w)
}

type routeCredential struct {
	ndn.Signer
	cert enc.Wire
}

func routeSigner(t *testing.T, dir, domain string) routeCredential {
	if !regexp.MustCompile(`^[a-z0-9-]+(\.[a-z0-9-]+)+$`).MatchString(domain) {
		t.Fatal("NDN_CUE_DOMAIN must be a plain lower-case DNS name")
	}
	// NewKeyChainDir would otherwise create a missing directory.
	if info, err := os.Stat(dir); !filepath.IsAbs(dir) || err != nil || !info.IsDir() {
		t.Fatal("NDN_CUE_KEYCHAIN must be an existing absolute directory")
	}
	kc, err := keychain.NewKeyChainDir(dir, storage.NewMemoryStore())
	check(t, err)
	id := kc.IdentityByName(name(t, "/ndn/"+domain))
	if id == nil {
		t.Fatalf("no key for /ndn/%s", domain)
	}
	for _, key := range id.Keys() {
		if key.Signer().Type() != ndn.SignatureSha256WithEcdsa {
			continue
		}
		wire, err := kc.Store().Get(key.KeyName().Append(enc.NewGenericComponent("NDNCERT")), true)
		check(t, err)
		if wire == nil {
			continue
		}
		cert, _, err := spec.Spec{}.ReadData(enc.NewBufferView(wire))
		check(t, err)
		pub, err := key.Signer().Public()
		check(t, err)
		if cert.Name().Prefix(-2).Equal(key.KeyName()) && !security.CertIsExpired(cert) &&
			len(cert.Signature().KeyName()) > 0 && !key.KeyName().IsPrefix(cert.Signature().KeyName()) &&
			bytes.Equal(pub, cert.Content().Join()) {
			return routeCredential{&signer.ContextSigner{Signer: key.Signer(), KeyLocatorName: cert.Name()}, enc.Wire{wire}}
		}
	}
	t.Fatalf("no matching current ECDSA key and NDNCERT certificate for %s", id.Name())
	return routeCredential{}
}

// Same exposed path as Client.AnnouncePrefix, but with a lease and a synchronous
// 200 response (AnnouncePrefix and WithdrawPrefix only call back on error).
func route(t *testing.T, producer ndn.Engine, verb string, prefix enc.Name) {
	args := &mgmt.ControlArgs{Name: prefix, Origin: optional.Some(uint64(mgmt.RouteOriginClient))}
	if verb == "register" {
		args.ExpirationPeriod = optional.Some(uint64(time.Minute.Milliseconds()))
	}
	resp, err := producer.ExecMgmtCmd("rib", verb, args)
	if err != nil {
		t.Fatalf("rib/%s %s: %v", verb, prefix, err)
	}
	ack := resp.(*mgmt.ControlResponse).Val.Params // ExecMgmtCmd rejects non-200 responses
	if ack == nil || !ack.Name.Equal(prefix) || ack.Origin != args.Origin || ack.ExpirationPeriod != args.ExpirationPeriod {
		t.Fatalf("rib/%s: unexpected acknowledgement for %s: %+v", verb, prefix, ack)
	}
	t.Logf("rib/%s 200 %s origin=client face=%d", verb, prefix, ack.FaceId.GetOr(0))
}

func runTestbed(t *testing.T, key routeCredential, producer, consumer ndn.Engine) {
	deadline := time.Now().Add(35 * time.Second)
	ctx, cancel := context.WithDeadline(t.Context(), deadline)
	defer cancel()
	// Trust the WSS peer for localhop control replies, not for application Data.
	producer.SetCmdSec(key.Signer, func(_ enc.Name, covered enc.Wire, sig ndn.Signature) bool {
		return sig != nil && len(sig.SigValue()) > 0 &&
			(sig.SigType() != ndn.SignatureDigestSha256 || signer.ValidateSha256(covered, sig))
	})
	for _, e := range []ndn.Engine{producer, consumer} {
		check(t, e.Start())
		// Backstop blocked writes, allowing time for normal withdrawal first.
		defer time.AfterFunc(time.Until(deadline)+5*time.Second, func() { e.Face().Close() }).Stop()
		defer stopEngine(t, e)
	}
	// NFD may fetch the signing certificate directly on this face. Never
	// register a KEY route or serve anything else from the directory.
	serveExact(t, producer, key.KeyLocator(), key.cert, 2, func(err error) { t.Error(err) })
	defer producer.DetachHandler(key.KeyLocator())
	prefix := key.KeyName().Prefix(-2).Append(enc.NewGenericComponent("cue"), enc.NewGenericComponent(rand.Text()))
	defer route(t, producer, "unregister", prefix) // even if the register ack is lost
	route(t, producer, "register", prefix)

	// Reuse the demo's patterns and contexts, matching the full routed names.
	source := fmt.Sprintf(`_base: {%s}
rules: [for r in _base.rules {data_name: %q + r.data_name, context: r.context}]`, rules, prefix.String())
	under := func(path string) enc.Name { return name(t, prefix.String()+path) }
	names := demoNames{
		command:        under("/a/command"),
		dispatch:       under("/sim/drones/drone-1/dispatch"),
		wrongOrder:     under("/sim/drones/wrong-order/dispatch"),
		participantJob: under("/sim/drones/participant/dispatch"),
	}
	runCases(t, names, []byte(source), testbedLVS, func(n enc.Name, w enc.Wire) (ndn.Data, enc.Wire) {
		return roundTrip(t, ctx, producer, consumer, n, w, 6)
	})
}
