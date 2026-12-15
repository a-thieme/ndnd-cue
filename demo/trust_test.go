package demo

import (
	_ "embed"
	"errors"
	"testing"
	"time"

	"ndnd-cue/exchange"
	"ndnd-cue/semantic"

	enc "github.com/named-data/ndnd/std/encoding"
	"github.com/named-data/ndnd/std/ndn"
	spec "github.com/named-data/ndnd/std/ndn/spec_2022"
	"github.com/named-data/ndnd/std/security"
	"github.com/named-data/ndnd/std/security/signer"
	"github.com/named-data/ndnd/std/security/trust_schema"
)

//go:embed demo.lvs.tlv
var lvs []byte

var errLVS = errors.New("LVS forbids this signer for the Data name")
var errSignature = errors.New("invalid signature")

// Pin a fresh in-memory root. Only its two locally issued certificates are candidates.
func credentials(t *testing.T, lvs []byte) (ndn.Signer, ndn.Signer, func(ndn.Data, enc.Wire) error) {
	schema, err := trust_schema.NewLvsSchema(lvs)
	check(t, err)
	key := func(role string) ndn.Signer {
		name, err := enc.NameFromStr("/demo/" + role)
		check(t, err)
		k, err := signer.KeygenEd25519(security.MakeKeyName(name))
		check(t, err)
		return k
	}
	root := key("root")
	issue := func(k ndn.Signer) (ndn.Data, enc.Wire) {
		request, err := signer.MarshalSecretToData(k)
		check(t, err)
		wire, err := security.SignCert(security.SignCertArgs{
			Signer: root, Data: request, IssuerId: enc.NewGenericComponent("root"),
			NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		})
		check(t, err)
		cert, covered, err := spec.Spec{}.ReadData(enc.NewWireView(wire))
		check(t, err)
		return cert, covered
	}
	anchor, covered := issue(root)
	check(t, signature(anchor, covered, anchor))
	coordinator, participant := key("coordinator"), key("participant")
	certs := make(map[string]ndn.Data)
	for _, k := range []ndn.Signer{coordinator, participant} {
		cert, covered := issue(k)
		check(t, signature(cert, covered, anchor))
		if !schema.Check(cert.Name(), anchor.Name()) {
			t.Fatalf("LVS rejected certificate %s", cert.Name())
		}
		certs[k.KeyName().TlvStr()] = cert
	}

	verify := func(data ndn.Data, covered enc.Wire) error {
		cert := certs[data.Signature().KeyName().TlvStr()]
		if cert == nil || security.CertIsExpired(anchor) {
			return errors.New("unknown key or expired root")
		}
		if err := signature(data, covered, cert); err != nil {
			return err
		}
		if !schema.Check(data.Name(), cert.Name()) {
			return errLVS
		}
		return nil
	}
	return coordinator, participant, verify
}

func signature(data ndn.Data, covered enc.Wire, cert ndn.Data) error {
	key, err := security.GetKeyNameFromCertName(cert.Name())
	if err != nil || !key.Equal(data.Signature().KeyName()) || security.CertIsExpired(cert) {
		return errors.New("invalid signing certificate")
	}
	valid, err := signer.ValidateData(data, covered, cert)
	if err != nil {
		return err
	}
	if !valid {
		return errSignature
	}
	return nil
}

func TestSignedContent(t *testing.T) {
	coordinator, _, verify := credentials(t, lvs)
	policy, err := semantic.LoadSources([][]byte{warehouse, aerial}, rules)
	check(t, err)
	name, err := enc.NameFromStr("/a/command")
	check(t, err)
	// Deliberately non-canonical JSON: receipt must not regenerate the bytes.
	const content = ` {"task_id":"t1", "order":{"bin_id":"1064","to":"WORKCELL"}, "skill":"deliver_bin", "revision":0} `
	sign := func(k ndn.Signer) (ndn.Data, enc.Wire) {
		packet, err := spec.Spec{}.MakeData(name, &ndn.DataConfig{}, enc.Wire{[]byte(content)}, k)
		check(t, err)
		data, covered, err := spec.Spec{}.ReadData(enc.NewWireView(packet.Wire))
		check(t, err)
		return data, covered
	}
	data, covered := sign(coordinator)
	got, err := exchange.Receive(policy, name, data, covered, verify)
	check(t, err)
	if string(got) != content {
		t.Fatalf("changed Content: %q", got)
	}
	data.Content()[0][0] = '\t' // still valid JSON
	if got, err := exchange.Receive(policy, name, data, covered, verify); got != nil || !errors.Is(err, errSignature) {
		t.Fatalf("tampered Content: %q, %v", got, err)
	}
	impostor, err := signer.KeygenEd25519(coordinator.KeyName())
	check(t, err)
	if err := verify(sign(impostor)); !errors.Is(err, errSignature) {
		t.Fatalf("forged KeyLocator: %v", err)
	}
}
