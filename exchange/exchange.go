// Package exchange binds semantic JSON to signed ndnd Data packets.
// Applications own transport, credentials and trust policy.
package exchange

import (
	"errors"
	"fmt"

	"semantic-context/semantic"

	enc "github.com/named-data/ndnd/std/encoding"
	"github.com/named-data/ndnd/std/ndn"
	spec "github.com/named-data/ndnd/std/ndn/spec_2022"
	"github.com/named-data/ndnd/std/types/optional"
)

func keyed(t ndn.SigType) bool {
	switch t {
	case ndn.SignatureEd25519, ndn.SignatureSha256WithEcdsa, ndn.SignatureSha256WithRsa, ndn.SignatureHmacWithSha256:
		return true
	}
	return false
}

// MakeData generates concrete JSON from seed (nil means {}) before signing.
// The returned packet's Wire is ready for an ndnd Interest handler's Reply.
func MakeData(policy *semantic.Policy, name enc.Name, seed []byte, signer ndn.Signer) (*ndn.EncodedData, error) {
	if policy == nil || signer == nil || !keyed(signer.Type()) {
		return nil, errors.New("exchange: policy and keyed signer required")
	}
	content, err := policy.Generate(name, seed)
	if err != nil {
		return nil, err
	}
	config := &ndn.DataConfig{ContentType: optional.Some(ndn.ContentTypeBlob)}
	packet, err := spec.Spec{}.MakeData(name, config, enc.Wire{content}, signer)
	if err != nil {
		return nil, fmt.Errorf("encode Data: %w", err)
	}
	return packet, nil
}

// Receive checks the exact expected name, calls verify, then validates the
// received JSON. Pass unmodified Data and SigCovered from the same ndnd
// callback or ReadData call. The returned content may alias the packet.
//
// verify must return nil only after checking the signature over covered with
// a trusted key and authorizing that key for data.Name(). It must not mutate
// the packet. A missing verifier is an error; CUE does not establish trust.
func Receive(policy *semantic.Policy, expected enc.Name, data ndn.Data, covered enc.Wire, verify func(ndn.Data, enc.Wire) error) ([]byte, error) {
	if policy == nil || data == nil || verify == nil {
		return nil, errors.New("exchange: policy, Data and verifier required")
	}
	if !data.Name().Equal(expected) {
		return nil, fmt.Errorf("received Data name %q does not match configured name %q", data.Name().String(), expected.String())
	}
	sig := data.Signature()
	if sig == nil || !keyed(sig.SigType()) || len(sig.SigValue()) == 0 || covered.Length() == 0 {
		return nil, errors.New("exchange: keyed signature and signed bytes required")
	}
	if err := verify(data, covered); err != nil {
		return nil, err
	}
	if err := policy.ValidateData(data); err != nil {
		return nil, fmt.Errorf("received Data %q rejected by policy: %w", data.Name().String(), err)
	}
	return data.Content().Join(), nil
}
