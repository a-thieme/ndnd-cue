package enroll

import (
	"bytes"
	"fmt"
	"os"

	enc "github.com/named-data/ndnd/std/encoding"
	"github.com/named-data/ndnd/std/ndn"
	spec "github.com/named-data/ndnd/std/ndn/spec_2022"
	"github.com/named-data/ndnd/std/security"
	"github.com/named-data/ndnd/std/security/signer"
)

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

// VerifyIssuedCertificate parses and verifies an issued certificate against the
// configured root. It requires the issued certificate to be signed by the root,
// with a key locator naming either the root key name or the exact root
// certificate name, and applies the same identity, key, public key, validity,
// and signature checks used by Run.
func VerifyIssuedCertificate(
	rootWire []byte,
	issuedWire []byte,
	expectedIdentity enc.Name,
	expectedKey enc.Name,
	expectedPub []byte,
) error {
	root, err := parseCertificate(rootWire)
	if err != nil {
		return fmt.Errorf("CA root certificate is invalid: %w", err)
	}
	issued, err := parseCertificate(issuedWire)
	if err != nil {
		return fmt.Errorf("issued certificate is invalid: %w", err)
	}
	return verifyIssuedCertificate(root, issued, expectedIdentity, expectedKey, expectedPub)
}

func verifyIssuedCertificate(
	root *certEntry,
	issued *certEntry,
	expectedIdentity enc.Name,
	expectedKey enc.Name,
	expectedPub []byte,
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
	sig := issued.data.Signature()
	if sig == nil || len(sig.SigValue()) == 0 {
		return fmt.Errorf("issued certificate has no signature")
	}
	if security.CertIsExpired(issued.data) {
		return fmt.Errorf("issued certificate is expired or not yet valid")
	}
	locator := sig.KeyName()
	if len(locator) == 0 {
		return fmt.Errorf("issued certificate has no key locator; expected CA root key %s or certificate %s", root.keyName.String(), root.data.Name().String())
	}
	if !locator.Equal(root.keyName) && !locator.Equal(root.data.Name()) {
		return fmt.Errorf("issued certificate key locator %s does not match CA root key %s or certificate %s", locator.String(), root.keyName.String(), root.data.Name().String())
	}
	valid, err := signer.ValidateData(issued.data, issued.covered, root.data)
	if err != nil || !valid {
		return fmt.Errorf("issued certificate key locator %s is not validly signed by the configured CA root", locator.String())
	}
	return nil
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
				if err := verifyIssuedCertificate(root, entry, identity, key.KeyName(), pub); err != nil {
					continue
				}
				return entry.data.Name().Clone(), true
			}
		}
	}
	return nil, false
}
