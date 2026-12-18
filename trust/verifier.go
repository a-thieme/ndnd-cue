// Package trust verifies signed application Data against a pinned root and LVS schema.
package trust

import (
	"errors"
	"fmt"

	enc "github.com/named-data/ndnd/std/encoding"
	"github.com/named-data/ndnd/std/ndn"
	"github.com/named-data/ndnd/std/security"
	"github.com/named-data/ndnd/std/security/signer"
	"github.com/named-data/ndnd/std/security/trust_schema"
)

var (
	// ErrUntrusted means the signer certificate does not chain to the configured anchor.
	ErrUntrusted = errors.New("trust: signer is not trusted")
	// ErrSignature means a Data or certificate signature is invalid.
	ErrSignature = errors.New("trust: invalid signature")
	// ErrSchema means the LVS trust schema rejects the signer for the Data name.
	ErrSchema = errors.New("trust: LVS schema rejects signer")
)

// FetchFunc retrieves a packet and its signed bytes. Certificate requests set
// canBePrefix because a key name is a prefix of its certificate name.
type FetchFunc func(name enc.Name, canBePrefix bool) (ndn.Data, enc.Wire, error)

// Verifier authenticates Data and authorizes the signer for its name.
type Verifier struct {
	anchor    ndn.Data
	anchorKey enc.Name
	schema    *trust_schema.LvsSchema
	fetch     FetchFunc
}

// NewVerifier pins a root certificate and loads a compiled LVS schema.
// Only non-anchor certificates are requested through fetch.
func NewVerifier(anchor ndn.Data, lvsTLV []byte, fetch FetchFunc) (*Verifier, error) {
	if anchor == nil || anchor.Signature() == nil {
		return nil, fmt.Errorf("trust: signed trust anchor required")
	}
	if contentType, ok := anchor.ContentType().Get(); !ok || contentType != ndn.ContentTypeKey {
		return nil, fmt.Errorf("trust: trust anchor must be a certificate")
	}
	anchorKey, err := security.GetKeyNameFromCertName(anchor.Name())
	if err != nil {
		return nil, fmt.Errorf("trust: invalid anchor certificate name %q: %w", anchor.Name(), err)
	}
	if len(lvsTLV) == 0 {
		return nil, fmt.Errorf("trust: compiled LVS trust schema required")
	}
	schema, err := trust_schema.NewLvsSchema(lvsTLV)
	if err != nil {
		return nil, fmt.Errorf("trust: parse LVS trust schema: %w", err)
	}
	if fetch == nil {
		return nil, fmt.Errorf("trust: certificate fetch callback required")
	}
	return &Verifier{anchor: anchor, anchorKey: anchorKey.Clone(), schema: schema, fetch: fetch}, nil
}

// Verify checks the signature over covered, the signer's certificate chain
// to the pinned anchor, and LVS authorization at each link and for data.Name().
func (v *Verifier) Verify(data ndn.Data, covered enc.Wire) error {
	if v == nil || v.anchor == nil || v.schema == nil || v.fetch == nil {
		return fmt.Errorf("trust: unconfigured verifier")
	}
	return v.verify(data, covered, 8)
}

func (v *Verifier) verify(data ndn.Data, covered enc.Wire, depth int) error {
	if depth <= 0 {
		return fmt.Errorf("%w: certificate chain too deep", ErrUntrusted)
	}
	if data == nil || data.Signature() == nil || len(data.Signature().SigValue()) == 0 || covered.Length() == 0 {
		return fmt.Errorf("%w: keyed signature and signed bytes required", ErrSignature)
	}
	locator := data.Signature().KeyName()
	if len(locator) == 0 {
		return fmt.Errorf("%w: missing signer key locator", ErrSignature)
	}
	key, full, err := normalizeKeyLocator(locator)
	if err != nil {
		return fmt.Errorf("%w: invalid key locator %s: %v", ErrUntrusted, locator, err)
	}
	pinned := key.Equal(v.anchorKey)
	cert := v.anchor
	var certCovered enc.Wire
	if !pinned {
		cert, certCovered, err = v.fetch(key, true)
		if err != nil {
			return fmt.Errorf("%w: fetch certificate %s: %v", ErrUntrusted, key, err)
		}
		if cert == nil {
			return fmt.Errorf("%w: nil certificate for %s", ErrUntrusted, key)
		}
		if typ, ok := cert.ContentType().Get(); !ok || typ != ndn.ContentTypeKey {
			return fmt.Errorf("%w: fetched Data %s is not a certificate", ErrUntrusted, cert.Name())
		}
		certKey, err := security.GetKeyNameFromCertName(cert.Name())
		if err != nil || !certKey.Equal(key) {
			return fmt.Errorf("%w: certificate %s does not match key locator %s", ErrUntrusted, cert.Name(), locator)
		}
	}
	if full && !cert.Name().Equal(locator) {
		return fmt.Errorf("%w: certificate %s does not match key locator %s", ErrUntrusted, cert.Name(), locator)
	}
	if security.CertIsExpired(cert) {
		return fmt.Errorf("%w: certificate expired or not yet valid: %s", ErrUntrusted, cert.Name())
	}
	valid, err := signer.ValidateData(data, covered, cert)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrSignature, err)
	}
	if !valid {
		return fmt.Errorf("%w: %s signed by %s", ErrSignature, data.Name(), cert.Name())
	}
	if !pinned {
		issuer, _, err := normalizeKeyLocator(cert.Signature().KeyName())
		if err != nil {
			return fmt.Errorf("%w: invalid issuer for certificate %s: %v", ErrUntrusted, cert.Name(), err)
		}
		if issuer.Equal(key) {
			return fmt.Errorf("%w: self-signed certificate %s is not the configured trust anchor", ErrUntrusted, cert.Name())
		}
		if err := v.verify(cert, certCovered, depth-1); err != nil {
			return err
		}
	}
	if !v.schema.Check(data.Name(), cert.Name()) {
		return fmt.Errorf("%w: %s is not authorized for %s", ErrSchema, cert.Name(), data.Name())
	}
	return nil
}

func normalizeKeyLocator(name enc.Name) (enc.Name, bool, error) {
	locator := name
	if len(locator) > 0 && locator.At(-1).Typ == enc.TypeImplicitSha256DigestComponent {
		locator = locator.Prefix(-1)
	}
	for i := len(locator) - 2; i >= 0; i-- {
		comp := locator.At(i)
		if comp.String() == "KEY" || comp.IsKeyword("KEY") {
			return locator.Prefix(i + 2).Clone(), len(locator) > i+2, nil
		}
	}
	return nil, false, fmt.Errorf("key locator does not contain a key name")
}
