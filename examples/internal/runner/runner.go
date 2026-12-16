// Package runner holds small runtime helpers shared by the example publisher
// and peer programs.
package runner

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	ndcontext "ndnd-cue/context"

	enc "github.com/named-data/ndnd/std/encoding"
	"github.com/named-data/ndnd/std/engine"
	"github.com/named-data/ndnd/std/engine/face"
	"github.com/named-data/ndnd/std/ndn"
	spec "github.com/named-data/ndnd/std/ndn/spec_2022"
	"github.com/named-data/ndnd/std/object/storage"
	"github.com/named-data/ndnd/std/security"
	"github.com/named-data/ndnd/std/security/keychain"
	"github.com/named-data/ndnd/std/types/optional"
	"github.com/named-data/ndnd/std/utils"
)

const (
	interestLifetime = 2 * time.Second
	fetchAttempts    = 2
	retryDelay       = 200 * time.Millisecond
	routeSettleWait  = 500 * time.Millisecond
	withdrawWait     = 300 * time.Millisecond
)

// Identity is a loaded signer key and its issued certificate.
type Identity struct {
	Signer   ndn.Signer
	CertData ndn.Data
	CertWire []byte
	KeyName  enc.Name
}

// LoadIdentity opens the keychain directory and selects a valid certificate
// and signer for the configured identity.
func LoadIdentity(keychainDir, identityText string) (*Identity, error) {
	info, err := os.Stat(keychainDir)
	if err != nil {
		return nil, fmt.Errorf("keychain directory: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("keychain path is not a directory: %s", keychainDir)
	}
	identityName, err := enc.NameFromStr(strings.TrimSpace(identityText))
	if err != nil || len(identityName) == 0 {
		return nil, fmt.Errorf("invalid signer identity %q", identityText)
	}
	kc, err := keychain.NewKeyChainDir(keychainDir, storage.NewMemoryStore())
	if err != nil {
		return nil, fmt.Errorf("open keychain: %w", err)
	}
	identity := kc.IdentityByName(identityName)
	if identity == nil {
		return nil, fmt.Errorf("keychain has no identity %s", identityName.String())
	}
	for _, key := range identity.Keys() {
		keySigner := key.Signer()
		if keySigner == nil {
			continue
		}
		pub, err := keySigner.Public()
		if err != nil {
			continue
		}
		for _, unique := range key.UniqueCerts() {
			wire, err := kc.Store().Get(unique.Prefix(-1), true)
			if err != nil || len(wire) == 0 {
				continue
			}
			cert, certWire, err := parseCertificate(wire)
			if err != nil {
				continue
			}
			certKey, err := security.GetKeyNameFromCertName(cert.Name())
			if err != nil || !certKey.Equal(key.KeyName()) {
				continue
			}
			certIdentity, err := security.GetIdentityFromKeyName(certKey)
			if err != nil || !certIdentity.Equal(identityName) {
				continue
			}
			if security.CertIsExpired(cert) {
				continue
			}
			if !bytes.Equal(cert.Content().Join(), pub) {
				continue
			}
			return &Identity{
				Signer:   keySigner,
				CertData: cert,
				CertWire: certWire,
				KeyName:  key.KeyName().Clone(),
			}, nil
		}
	}
	return nil, fmt.Errorf("keychain has no valid certificate for identity %s", identityName.String())
}

// LoadCertificate reads one certificate from a Data TLV or PEM file.
func LoadCertificate(path string) (ndn.Data, []byte, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("read certificate %s: %w", path, err)
	}
	if len(content) == 0 {
		return nil, nil, fmt.Errorf("certificate file %s is empty", path)
	}
	wires := [][]byte{content}
	if content[0] != 0x06 {
		wires = security.PemDecode(content)
	}
	var lastErr error
	for _, wire := range wires {
		cert, certWire, err := parseCertificate(wire)
		if err != nil {
			lastErr = err
			continue
		}
		if security.CertIsExpired(cert) {
			return nil, nil, fmt.Errorf("certificate %s is expired or not yet valid", cert.Name().String())
		}
		return cert, certWire, nil
	}
	if lastErr != nil {
		return nil, nil, fmt.Errorf("certificate file %s: %w", path, lastErr)
	}
	return nil, nil, fmt.Errorf("certificate file %s contains no certificate", path)
}

func parseCertificate(wire []byte) (ndn.Data, []byte, error) {
	if len(wire) == 0 {
		return nil, nil, fmt.Errorf("empty certificate")
	}
	raw := append([]byte(nil), wire...)
	data, _, err := spec.Spec{}.ReadData(enc.NewBufferView(raw))
	if err != nil {
		return nil, nil, fmt.Errorf("invalid certificate Data")
	}
	contentType, ok := data.ContentType().Get()
	if !ok || contentType != ndn.ContentTypeKey {
		return nil, nil, fmt.Errorf("Data is not a certificate")
	}
	if _, err := security.GetKeyNameFromCertName(data.Name()); err != nil {
		return nil, nil, fmt.Errorf("certificate name has no key name")
	}
	return data, raw, nil
}

// StartEngine starts a basic engine on a Unix socket path or wss:// URL.
func StartEngine(forwarder string) (ndn.Engine, error) {
	var rawFace ndn.Face
	if strings.HasPrefix(forwarder, "wss://") {
		rawFace = face.NewWebSocketFace(forwarder, false)
	} else {
		path := strings.TrimPrefix(forwarder, "unix://")
		rawFace = engine.NewUnixFace(path)
	}
	e := engine.NewBasicEngine(&serializedFace{Face: rawFace})
	if err := e.Start(); err != nil {
		_ = e.Face().Close()
		return nil, fmt.Errorf("start engine: %w", err)
	}
	return e, nil
}

// StopEngine closes the face and stops the engine with a bounded wait.
func StopEngine(e ndn.Engine) {
	if e == nil {
		return
	}
	defer e.Face().Close()
	if !e.IsRunning() {
		return
	}
	done := make(chan error, 1)
	go func() {
		done <- e.Stop()
	}()
	select {
	case err := <-done:
		if err != nil && !errors.Is(err, ndn.ErrFaceDown) {
			fmt.Fprintln(os.Stderr, "stop engine:", err)
		}
	case <-time.After(2 * time.Second):
		fmt.Fprintln(os.Stderr, "stop engine timed out")
	}
}

type serializedFace struct {
	ndn.Face
	mu sync.Mutex
}

func (f *serializedFace) Send(pkt enc.Wire) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Face.Send(pkt)
}

// ExpressFetch returns a context fetch callback with bounded transient retries.
func ExpressFetch(e ndn.Engine) ndcontext.FetchFunc {
	return func(name enc.Name, canBePrefix bool) (ndn.Data, enc.Wire, error) {
		var lastErr error
		for attempt := 1; attempt <= fetchAttempts; attempt++ {
			data, covered, err := expressOnce(e, name, canBePrefix)
			if err == nil {
				return data, covered, nil
			}
			lastErr = err
			if attempt < fetchAttempts {
				time.Sleep(retryDelay)
			}
		}
		return nil, nil, lastErr
	}
}

func expressOnce(e ndn.Engine, name enc.Name, canBePrefix bool) (ndn.Data, enc.Wire, error) {
	interest, err := e.Spec().MakeInterest(name, &ndn.InterestConfig{
		Nonce:       utils.ConvertNonce(e.Timer().Nonce()),
		MustBeFresh: true,
		CanBePrefix: canBePrefix,
		Lifetime:    optional.Some(interestLifetime),
	}, nil, nil)
	if err != nil {
		return nil, nil, err
	}
	result := make(chan ndn.ExpressCallbackArgs, 1)
	if err := e.Express(interest, func(args ndn.ExpressCallbackArgs) {
		result <- args
	}); err != nil {
		return nil, nil, err
	}
	timer := time.NewTimer(interestLifetime + time.Second)
	defer timer.Stop()
	select {
	case args := <-result:
		if args.Result != ndn.InterestResultData {
			return nil, nil, fmt.Errorf("Interest %s: %v nack=%d error=%v", name.String(), args.Result, args.NackReason, args.Error)
		}
		return args.Data, args.SigCovered, nil
	case <-timer.C:
		return nil, nil, fmt.Errorf("Interest %s timed out", name.String())
	}
}

// AnnounceMonitor records the first asynchronous announcement error.
type AnnounceMonitor struct {
	mu     sync.Mutex
	err    error
	failed chan struct{}
}

// NewAnnounceMonitor creates an announcement error monitor.
func NewAnnounceMonitor() *AnnounceMonitor {
	return &AnnounceMonitor{failed: make(chan struct{})}
}

func (m *AnnounceMonitor) record(err error) {
	if err == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return
	}
	m.err = err
	close(m.failed)
}

// Err returns the first recorded announcement error.
func (m *AnnounceMonitor) Err() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.err
}

// AnnouncePrefix registers an exposed prefix and reports failures to monitor.
func AnnouncePrefix(client ndn.Client, name enc.Name, monitor *AnnounceMonitor) {
	client.AnnouncePrefix(ndn.Announcement{
		Name:   name,
		Expose: true,
		OnError: func(err error) {
			monitor.record(fmt.Errorf("announce %s: %w", name.String(), err))
		},
	})
}

// WaitAnnouncements waits for route registration to settle or fail.
func WaitAnnouncements(monitor *AnnounceMonitor) error {
	timer := time.NewTimer(routeSettleWait)
	defer timer.Stop()
	select {
	case <-monitor.failed:
		return monitor.Err()
	case <-timer.C:
		return monitor.Err()
	}
}

// WithdrawPrefixes withdraws announced prefixes and waits briefly for cleanup.
func WithdrawPrefixes(client ndn.Client, names []enc.Name) {
	for _, name := range names {
		name := name
		client.WithdrawPrefix(name, func(err error) {
			fmt.Fprintf(os.Stderr, "withdraw %s: %v\n", name.String(), err)
		})
	}
	time.Sleep(withdrawWait)
}
