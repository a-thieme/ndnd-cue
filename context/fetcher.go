package context

import (
	"errors"
	"fmt"

	"ndnd-cue/semantic"

	enc "github.com/named-data/ndnd/std/encoding"
	"github.com/named-data/ndnd/std/ndn"
	"github.com/named-data/ndnd/std/security"
	"github.com/named-data/ndnd/std/security/signer"
	"github.com/named-data/ndnd/std/security/trust_schema"
)

var (
	// ErrUntrusted means the signer certificate does not chain to the configured anchor.
	ErrUntrusted = errors.New("context: signer is not trusted")
	// ErrSignature means a Data or certificate signature is invalid.
	ErrSignature = errors.New("context: invalid signature")
	// ErrSchema means the LVS trust schema rejects the signer for the Data name.
	ErrSchema = errors.New("context: LVS schema rejects signer")
	// ErrName means the requested, Data, and CUE-declared names disagree.
	ErrName = errors.New("context: context name mismatch")
	// ErrContext means the context CUE source is malformed or invalid.
	ErrContext = errors.New("context: invalid context CUE")
)

// FetchFunc fetches one Data packet by name. Certificate requests set
// canBePrefix because a key name is a prefix of its certificate name.
type FetchFunc func(name enc.Name, canBePrefix bool) (ndn.Data, enc.Wire, error)

// Fetcher validates trust and fetches immutable semantic contexts by name.
type Fetcher struct {
	anchor    ndn.Data
	anchorKey enc.Name
	schema    *trust_schema.LvsSchema
	fetch     FetchFunc
}

// NewFetcher configures a fetcher with a trusted root certificate, compiled
// LVS trust schema bytes, and Data fetch callback.
func NewFetcher(anchor ndn.Data, lvsTLV []byte, fetch FetchFunc) (*Fetcher, error) {
	if anchor == nil {
		return nil, fmt.Errorf("context: trust anchor required")
	}
	if anchor.Signature() == nil {
		return nil, fmt.Errorf("context: trust anchor certificate must be signed")
	}
	if contentType, ok := anchor.ContentType().Get(); !ok || contentType != ndn.ContentTypeKey {
		return nil, fmt.Errorf("context: trust anchor must be a certificate")
	}
	anchorKey, err := security.GetKeyNameFromCertName(anchor.Name())
	if err != nil {
		return nil, fmt.Errorf("context: trust anchor has invalid certificate name %q: %w", anchor.Name().String(), err)
	}
	if len(lvsTLV) == 0 {
		return nil, fmt.Errorf("context: compiled LVS trust schema required")
	}
	schema, err := trust_schema.NewLvsSchema(lvsTLV)
	if err != nil {
		return nil, fmt.Errorf("context: parse LVS trust schema: %w", err)
	}
	if fetch == nil {
		return nil, fmt.Errorf("context: fetch callback required")
	}
	return &Fetcher{
		anchor:    anchor,
		anchorKey: anchorKey.Clone(),
		schema:    schema,
		fetch:     fetch,
	}, nil
}

// Verify checks the Data signature, its signer certificate chain to the
// configured anchor, and that the LVS schema authorizes the signer for
// data.Name(). It never compiles CUE.
func (f *Fetcher) Verify(data ndn.Data, covered enc.Wire) error {
	if f == nil || f.anchor == nil || f.schema == nil || f.fetch == nil {
		return fmt.Errorf("context: unconfigured fetcher")
	}
	if data == nil {
		return fmt.Errorf("%w: nil Data", ErrSignature)
	}
	sig := data.Signature()
	if sig == nil || len(sig.SigValue()) == 0 || covered.Length() == 0 {
		return fmt.Errorf("%w: keyed signature and signed bytes required", ErrSignature)
	}
	keyLocator := sig.KeyName()
	if len(keyLocator) == 0 {
		return fmt.Errorf("%w: missing signer key locator", ErrSignature)
	}
	cert, err := f.resolveCert(keyLocator, 8)
	if err != nil {
		return err
	}
	valid, err := signer.ValidateData(data, covered, cert)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrSignature, err)
	}
	if !valid {
		return fmt.Errorf("%w: %s signed by %s", ErrSignature, data.Name().String(), cert.Name().String())
	}
	if !f.schema.Check(data.Name(), cert.Name()) {
		return fmt.Errorf("%w: %s is not authorized for %s", ErrSchema, cert.Name().String(), data.Name().String())
	}
	return nil
}

// Fetch fetches a context by exact name. Signature, certificate chain, LVS
// authorization, and all name checks run before CUE is compiled or bytes are
// returned. Any failure returns nil bytes and an error.
func (f *Fetcher) Fetch(name enc.Name) ([]byte, error) {
	if f == nil || f.anchor == nil || f.schema == nil || f.fetch == nil {
		return nil, fmt.Errorf("context: unconfigured fetcher")
	}
	if len(name) == 0 {
		return nil, fmt.Errorf("%w: empty context name", ErrName)
	}
	data, covered, err := f.fetch(name, false)
	if err != nil {
		return nil, fmt.Errorf("context: fetch %s: %w", name.String(), err)
	}
	if data == nil {
		return nil, fmt.Errorf("context: fetch %s: nil Data", name.String())
	}
	if err := f.Verify(data, covered); err != nil {
		return nil, err
	}
	if !data.Name().Equal(name) {
		return nil, fmt.Errorf("%w: requested %s, received Data %s", ErrName, name.String(), data.Name().String())
	}
	source := data.Content().Join()
	declared, err := semantic.ContextName(source)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrContext, err)
	}
	if !declared.Equal(name) || !declared.Equal(data.Name()) {
		return nil, fmt.Errorf("%w: requested %s, Data %s, CUE declares %s", ErrName, name.String(), data.Name().String(), declared.String())
	}
	return append([]byte(nil), source...), nil
}

func (f *Fetcher) resolveCert(locator enc.Name, depth int) (ndn.Data, error) {
	if depth <= 0 {
		return nil, fmt.Errorf("%w: certificate chain too deep", ErrUntrusted)
	}
	keyName, locatorIsCert, err := normalizeKeyLocator(locator)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid key locator %s: %v", ErrUntrusted, locator.String(), err)
	}
	if keyName.Equal(f.anchorKey) {
		if locatorIsCert && !f.anchor.Name().Equal(locator) {
			return nil, fmt.Errorf("%w: trust anchor %s does not match key locator %s", ErrUntrusted, f.anchor.Name().String(), locator.String())
		}
		if security.CertIsExpired(f.anchor) {
			return nil, fmt.Errorf("%w: trust anchor expired: %s", ErrUntrusted, f.anchor.Name().String())
		}
		return f.anchor, nil
	}

	cert, covered, err := f.fetch(keyName, true)
	if err != nil {
		return nil, fmt.Errorf("%w: fetch certificate %s: %v", ErrUntrusted, keyName.String(), err)
	}
	if cert == nil {
		return nil, fmt.Errorf("%w: nil certificate for %s", ErrUntrusted, keyName.String())
	}
	if contentType, ok := cert.ContentType().Get(); !ok || contentType != ndn.ContentTypeKey {
		return nil, fmt.Errorf("%w: fetched Data %s is not a certificate", ErrUntrusted, cert.Name().String())
	}
	if security.CertIsExpired(cert) {
		return nil, fmt.Errorf("%w: certificate expired: %s", ErrUntrusted, cert.Name().String())
	}
	certKey, err := security.GetKeyNameFromCertName(cert.Name())
	if err != nil {
		return nil, fmt.Errorf("%w: certificate %s has invalid name: %v", ErrUntrusted, cert.Name().String(), err)
	}
	if !certKey.Equal(keyName) {
		return nil, fmt.Errorf("%w: certificate %s does not match key locator %s", ErrUntrusted, cert.Name().String(), locator.String())
	}
	if locatorIsCert && !cert.Name().Equal(locator) {
		return nil, fmt.Errorf("%w: certificate %s does not match key locator %s", ErrUntrusted, cert.Name().String(), locator.String())
	}
	sig := cert.Signature()
	if sig == nil || len(sig.SigValue()) == 0 || covered.Length() == 0 {
		return nil, fmt.Errorf("%w: certificate %s has no valid signature", ErrSignature, cert.Name().String())
	}
	issuerLocator := sig.KeyName()
	if len(issuerLocator) == 0 {
		return nil, fmt.Errorf("%w: certificate %s has no issuer key locator", ErrUntrusted, cert.Name().String())
	}
	issuerKey, _, err := normalizeKeyLocator(issuerLocator)
	if err != nil {
		return nil, fmt.Errorf("%w: certificate %s has invalid issuer key locator %s: %v", ErrUntrusted, cert.Name().String(), issuerLocator.String(), err)
	}
	if issuerKey.Equal(certKey) {
		return nil, fmt.Errorf("%w: self-signed certificate %s is not the configured trust anchor", ErrUntrusted, cert.Name().String())
	}
	parent, err := f.resolveCert(issuerLocator, depth-1)
	if err != nil {
		return nil, err
	}
	valid, err := signer.ValidateData(cert, covered, parent)
	if err != nil {
		return nil, fmt.Errorf("%w: certificate %s: %v", ErrSignature, cert.Name().String(), err)
	}
	if !valid {
		return nil, fmt.Errorf("%w: certificate %s signed by %s", ErrSignature, cert.Name().String(), parent.Name().String())
	}
	if !f.schema.Check(cert.Name(), parent.Name()) {
		return nil, fmt.Errorf("%w: certificate %s is not authorized by %s", ErrSchema, cert.Name().String(), parent.Name().String())
	}
	return cert, nil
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
