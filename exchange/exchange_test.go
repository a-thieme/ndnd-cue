package exchange_test

import (
	"errors"
	"testing"

	"ndnd-cue/exchange"
	"ndnd-cue/semantic"

	enc "github.com/named-data/ndnd/std/encoding"
	"github.com/named-data/ndnd/std/ndn"
	spec "github.com/named-data/ndnd/std/ndn/spec_2022"
	"github.com/named-data/ndnd/std/security/signer"
)

type countingSigner struct {
	ndn.Signer
	calls int
}

func (s *countingSigner) Sign(w enc.Wire) ([]byte, error) {
	s.calls++
	return s.Signer.Sign(w)
}

func TestExchangeGates(t *testing.T) {
	policy, err := semantic.LoadSources([][]byte{[]byte(`name: "/ctx"
#Payload: {count: int & >=0}`)}, []byte(`rules: [{data_name: "/v=1", context: "/ctx"}]`))
	if err != nil {
		t.Fatal(err)
	}
	name := enc.Name{enc.NewVersionComponent(1)}
	other := enc.Name{enc.NewGenericComponent("v=1")}
	s, err := signer.KeygenEd25519(name)
	if err != nil {
		t.Fatal(err)
	}
	key := &countingSigner{Signer: s}
	for _, invalid := range []ndn.Signer{nil, signer.NewSha256Signer()} {
		if packet, err := exchange.MakeData(policy, name, []byte(`{"count":3}`), invalid); packet != nil || err == nil {
			t.Fatal("accepted absent or digest-only signer")
		}
	}
	if packet, err := exchange.MakeData(policy, name, []byte(`{"count":-1}`), key); packet != nil || err == nil || key.calls != 0 {
		t.Fatal("invalid seed must fail before signing")
	}

	// Deliberately invalid Content: verifier errors must take precedence.
	packet, err := spec.Spec{}.MakeData(name, &ndn.DataConfig{}, enc.Wire{[]byte(`{}`)}, key)
	if err != nil {
		t.Fatal(err)
	}
	data, covered, err := spec.Spec{}.ReadData(enc.NewWireView(packet.Wire))
	if err != nil {
		t.Fatal(err)
	}
	never := func(ndn.Data, enc.Wire) error {
		t.Fatal("unexpected trust verification")
		return nil
	}
	reject := func(payload []byte, err error) error {
		t.Helper()
		if payload != nil || err == nil {
			t.Fatalf("expected rejection without bytes, got %q, %v", payload, err)
		}
		return err
	}
	reject(exchange.Receive(policy, other, data, covered, never))
	reject(exchange.Receive(policy, name, nil, covered, never))
	reject(exchange.Receive(policy, name, data, nil, never))
	reject(exchange.Receive(policy, name, data, covered, nil))
	denied := errors.New("denied")
	verify := func(ndn.Data, enc.Wire) error { return denied }
	if err := reject(exchange.Receive(policy, name, data, covered, verify)); !errors.Is(err, denied) {
		t.Fatalf("trust must precede semantics: %v", err)
	}
}
