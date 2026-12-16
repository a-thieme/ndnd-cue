package enroll

import (
	"bytes"
	"fmt"
	"os"
	"time"

	enc "github.com/named-data/ndnd/std/encoding"
	"github.com/named-data/ndnd/std/ndn"
	spec "github.com/named-data/ndnd/std/ndn/spec_2022"
	"github.com/named-data/ndnd/std/security"
	"github.com/named-data/ndnd/std/security/signer"
)

const (
	maxCertificateChainDepth   = 4
	maxCertificateFetchRetries = 3
	certificateFetchLifetime   = 3 * time.Second
)

// CertificateFetchFunc fetches a certificate Data wire by its key name.
type CertificateFetchFunc func(name enc.Name) ([]byte, error)

type certificateFetcher func(name enc.Name) (*certEntry, error)

type certEntry struct {
	data     ndn.Data
	covered  enc.Wire
	wire     []byte
	keyName  enc.Name
	identity enc.Name
}

func parseCertificate(wire []byte) (*certEntry, error) {
	if len(wire) == 0 {
		return nil, fmt.Errorf("empty certificate data")
	}
	raw := append([]byte(nil), wire...)
	data, covered, err := spec.Spec{}.ReadData(enc.NewBufferView(raw))
	if err != nil {
		return nil, fmt.Errorf("invalid certificate data")
	}
	contentType, ok := data.ContentType().Get()
	if !ok || contentType != ndn.ContentTypeKey {
		return nil, fmt.Errorf("data is not a certificate")
	}
	keyName, err := security.GetKeyNameFromCertName(data.Name())
	if err != nil {
		return nil, fmt.Errorf("certificate name does not contain a key name")
	}
	identity, err := security.GetIdentityFromKeyName(keyName)
	if err != nil {
		return nil, fmt.Errorf("certificate key name is invalid")
	}
	return &certEntry{
		data:     data,
		covered:  covered,
		wire:     raw,
		keyName:  keyName,
		identity: identity,
	}, nil
}

func loadRootCertificate(path string) (*certEntry, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("enroll: cannot read CA root certificate %s", path)
	}
	var wires [][]byte
	if len(content) > 0 && content[0] == 0x06 {
		wires = append(wires, content)
	} else {
		wires = security.PemDecode(content)
	}

	var lastErr error
	for _, wire := range wires {
		entry, err := parseCertificate(wire)
		if err != nil {
			lastErr = err
			continue
		}
		if entry.data.Signature() == nil {
			return nil, fmt.Errorf("enroll: CA root certificate has no signature")
		}
		if security.CertIsExpired(entry.data) {
			return nil, fmt.Errorf("enroll: CA root certificate is expired or not yet valid")
		}
		return entry, nil
	}
	if lastErr != nil {
		return nil, fmt.Errorf("enroll: CA root certificate is invalid: %w", lastErr)
	}
	return nil, fmt.Errorf("enroll: CA root certificate file contains no certificate")
}

func parseCertificateBundle(content []byte) []*certEntry {
	if len(content) == 0 {
		return nil
	}
	if content[0] == 0x06 {
		entry, err := parseCertificate(content)
		if err != nil {
			return nil
		}
		return []*certEntry{entry}
	}
	var entries []*certEntry
	for _, wire := range security.PemDecode(content) {
		entry, err := parseCertificate(wire)
		if err != nil {
			continue
		}
		entries = append(entries, entry)
	}
	return entries
}

// VerifyIssuedCertificate parses and verifies an issued certificate against the
// configured root, fetching any missing issuer certificate by key name with fetch.
// It applies the same identity, key, public key, validity, and chain checks used by Run.
func VerifyIssuedCertificate(
	rootWire []byte,
	issuedWire []byte,
	intermediateWires [][]byte,
	expectedIdentity enc.Name,
	expectedKey enc.Name,
	expectedPub []byte,
	fetch CertificateFetchFunc,
) error {
	root, err := parseCertificate(rootWire)
	if err != nil {
		return fmt.Errorf("CA root certificate is invalid: %w", err)
	}
	issued, err := parseCertificate(issuedWire)
	if err != nil {
		return fmt.Errorf("issued certificate is invalid: %w", err)
	}
	intermediates := make([]*certEntry, 0, len(intermediateWires))
	for _, wire := range intermediateWires {
		entry, err := parseCertificate(wire)
		if err != nil {
			return fmt.Errorf("intermediate certificate is invalid: %w", err)
		}
		intermediates = append(intermediates, entry)
	}
	var certFetch certificateFetcher
	if fetch != nil {
		certFetch = func(name enc.Name) (*certEntry, error) {
			wire, err := fetch(name)
			if err != nil {
				return nil, err
			}
			entry, err := parseCertificate(wire)
			if err != nil {
				return nil, err
			}
			return entry, nil
		}
	}
	return verifyIssuedCertificate(root, intermediates, issued, expectedIdentity, expectedKey, expectedPub, certFetch)
}

func verifyIssuedCertificate(
	root *certEntry,
	intermediates []*certEntry,
	issued *certEntry,
	expectedIdentity enc.Name,
	expectedKey enc.Name,
	expectedPub []byte,
	fetch certificateFetcher,
) error {
	if root == nil || issued == nil {
		return fmt.Errorf("missing certificate")
	}
	if root.data.Signature() == nil || len(root.data.Signature().SigValue()) == 0 {
		return fmt.Errorf("CA root certificate has no signature")
	}
	if security.CertIsExpired(root.data) {
		return fmt.Errorf("CA root certificate %s is expired or not yet valid", root.keyName.String())
	}
	if root.keyName.Equal(issued.keyName) {
		return fmt.Errorf("issued certificate uses the CA root key")
	}
	if !issued.keyName.Equal(expectedKey) {
		return fmt.Errorf("issued certificate key name does not match the generated key")
	}
	identityFromKey, err := security.GetIdentityFromKeyName(expectedKey)
	if err != nil || !identityFromKey.Equal(expectedIdentity) || !issued.identity.Equal(expectedIdentity) {
		return fmt.Errorf("issued certificate identity does not match %s", expectedIdentity.String())
	}
	if !expectedIdentity.IsPrefix(issued.data.Name()) {
		return fmt.Errorf("issued certificate name is outside %s", expectedIdentity.String())
	}
	if !bytes.Equal(issued.data.Content().Join(), expectedPub) {
		return fmt.Errorf("issued certificate public key does not match the generated key")
	}
	if issued.data.Signature() == nil || len(issued.data.Signature().SigValue()) == 0 {
		return fmt.Errorf("issued certificate has no signature")
	}
	if security.CertIsExpired(issued.data) {
		return fmt.Errorf("issued certificate is expired or not yet valid")
	}

	certs := map[string]*certEntry{}
	certs[root.keyName.TlvStr()] = root
	for _, intermediate := range intermediates {
		if intermediate == nil || intermediate.keyName.Equal(root.keyName) {
			continue
		}
		key := intermediate.keyName.TlvStr()
		if _, exists := certs[key]; !exists {
			certs[key] = intermediate
		}
	}
	visited := map[string]bool{}
	if err := verifyCertEntry(root, certs, issued, visited, maxCertificateChainDepth, fetch); err != nil {
		return err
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

func verifyCertEntry(root *certEntry, certs map[string]*certEntry, entry *certEntry, visited map[string]bool, depth int, fetch certificateFetcher) error {
	if entry == nil {
		return fmt.Errorf("missing certificate in chain")
	}
	if security.CertIsExpired(entry.data) {
		return fmt.Errorf("certificate %s is expired or not yet valid", entry.keyName.String())
	}
	sig := entry.data.Signature()
	if sig == nil || len(sig.SigValue()) == 0 {
		return fmt.Errorf("certificate %s has no signature", entry.keyName.String())
	}
	issuerLocator := sig.KeyName()
	if len(issuerLocator) == 0 {
		return fmt.Errorf("certificate %s has no key locator", entry.keyName.String())
	}
	issuerKey, locatorIsCert := issuerLocator, false
	if issuerLocator.Equal(root.data.Name()) {
		issuerKey = root.keyName.Clone()
		locatorIsCert = true
	} else {
		var err error
		issuerKey, locatorIsCert, err = normalizeKeyLocator(issuerLocator)
		if err != nil {
			return fmt.Errorf("certificate %s has invalid key locator %s: %v", entry.keyName.String(), issuerLocator.String(), err)
		}
	}
	if issuerKey.Equal(entry.keyName) {
		if entry.keyName.Equal(root.keyName) {
			return nil
		}
		return fmt.Errorf("certificate %s is self-signed but is not the configured CA root", entry.keyName.String())
	}
	if issuerKey.Equal(root.keyName) {
		valid, err := signer.ValidateData(entry.data, entry.covered, root.data)
		if err != nil || !valid {
			return fmt.Errorf("certificate %s is not validly signed by the configured CA root", entry.keyName.String())
		}
		return nil
	}

	if depth <= 0 {
		return fmt.Errorf("certificate %s missing issuer certificate %s: chain exceeds maximum depth of %d", entry.keyName.String(), issuerLocator.String(), maxCertificateChainDepth)
	}
	issuer, ok := certs[issuerKey.TlvStr()]
	if ok && locatorIsCert && !issuer.data.Name().Equal(issuerLocator) {
		ok = false
	}
	if !ok {
		if fetch == nil {
			return fmt.Errorf("certificate %s missing issuer certificate %s", entry.keyName.String(), issuerLocator.String())
		}
		fetched, err := fetch(issuerKey)
		if err != nil {
			return fmt.Errorf("certificate %s missing issuer certificate %s: %w", entry.keyName.String(), issuerLocator.String(), err)
		}
		if fetched == nil {
			return fmt.Errorf("certificate %s missing issuer certificate %s: empty certificate", entry.keyName.String(), issuerLocator.String())
		}
		if !fetched.keyName.Equal(issuerKey) {
			return fmt.Errorf("certificate %s missing issuer certificate %s: fetched certificate is for %s", entry.keyName.String(), issuerLocator.String(), fetched.keyName.String())
		}
		if locatorIsCert && !fetched.data.Name().Equal(issuerLocator) {
			return fmt.Errorf("certificate %s missing issuer certificate %s: fetched certificate %s does not match key locator", entry.keyName.String(), issuerLocator.String(), fetched.data.Name().String())
		}
		certs[issuerKey.TlvStr()] = fetched
		issuer = fetched
	}
	if security.CertIsExpired(issuer.data) {
		return fmt.Errorf("issuer certificate %s is expired or not yet valid (for certificate %s)", issuer.keyName.String(), entry.keyName.String())
	}
	valid, err := signer.ValidateData(entry.data, entry.covered, issuer.data)
	if err != nil || !valid {
		return fmt.Errorf("certificate %s is not validly signed by issuer %s", entry.keyName.String(), issuer.keyName.String())
	}
	if visited[issuer.keyName.TlvStr()] {
		return fmt.Errorf("certificate chain contains a loop at %s", issuer.keyName.String())
	}
	visited[issuer.keyName.TlvStr()] = true
	return verifyCertEntry(root, certs, issuer, visited, depth-1, fetch)
}

func findValidCertificate(kc ndn.KeyChain, root *certEntry, identity enc.Name) (enc.Name, bool) {
	if kc == nil || root == nil {
		return nil, false
	}
	for _, id := range kc.Identities() {
		if !id.Name().Equal(identity) {
			continue
		}
		for _, key := range id.Keys() {
			signer := key.Signer()
			if signer == nil {
				continue
			}
			pub, err := signer.Public()
			if err != nil {
				continue
			}
			for _, uniqueCert := range key.UniqueCerts() {
				wire, err := kc.Store().Get(uniqueCert.Prefix(-1), true)
				if err != nil || len(wire) == 0 {
					continue
				}
				entry, err := parseCertificate(wire)
				if err != nil {
					continue
				}
				if err := verifyIssuedCertificate(root, nil, entry, identity, key.KeyName(), pub, nil); err != nil {
					continue
				}
				return entry.data.Name().Clone(), true
			}
		}
	}
	return nil, false
}
