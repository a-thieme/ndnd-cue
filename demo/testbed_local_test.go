//go:build testbed && integration

package demo

import (
	"context"
	"crypto/elliptic"
	"testing"
	"time"

	enc "github.com/named-data/ndnd/std/encoding"
	"github.com/named-data/ndnd/std/engine"
	"github.com/named-data/ndnd/std/object/storage"
	"github.com/named-data/ndnd/std/security"
	"github.com/named-data/ndnd/std/security/keychain"
	"github.com/named-data/ndnd/std/security/signer"
)

// Exercise the directory loader, signed RIB commands and all four exchanges.
// The private forwarder does not enforce Testbed authorization or propagation.
func TestTestbedLocal(t *testing.T) {
	dir := t.TempDir()
	kc, err := keychain.NewKeyChainDir(dir, storage.NewMemoryStore())
	check(t, err)
	ca, err := signer.KeygenEcc(security.MakeKeyName(name(t, "/ndn")), elliptic.P256())
	check(t, err)
	key, err := signer.KeygenEcc(security.MakeKeyName(name(t, "/ndn/demo.invalid")), elliptic.P256())
	check(t, err)
	request, err := signer.MarshalSecretToData(key)
	check(t, err)
	cert, err := security.SignCert(security.SignCertArgs{
		Signer: ca, Data: request, IssuerId: enc.NewGenericComponent("NDNCERT"),
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
	})
	check(t, err)
	check(t, kc.InsertKey(key))
	check(t, kc.InsertCert(cert.Join()))
	loaded := routeSigner(t, dir, "demo.invalid")
	if !loaded.KeyLocator().Prefix(-2).Equal(key.KeyName()) {
		t.Fatal("expected certificate name as management KeyLocator")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	socket := privateForwarder(t, ctx)
	runTestbed(t, loaded, engine.NewBasicEngine(engine.NewUnixFace(socket)), engine.NewBasicEngine(engine.NewUnixFace(socket)))
}
