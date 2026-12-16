package enroll

import (
	"context"
	"crypto/elliptic"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	enc "github.com/named-data/ndnd/std/encoding"
	"github.com/named-data/ndnd/std/engine"
	"github.com/named-data/ndnd/std/engine/face"
	"github.com/named-data/ndnd/std/ndn"
	"github.com/named-data/ndnd/std/object"
	"github.com/named-data/ndnd/std/object/storage"
	"github.com/named-data/ndnd/std/security"
	"github.com/named-data/ndnd/std/security/keychain"
	"github.com/named-data/ndnd/std/security/ndncert"
	"github.com/named-data/ndnd/std/security/ndncert/tlv"
	sig "github.com/named-data/ndnd/std/security/signer"
	"github.com/named-data/ndnd/std/types/optional"
)

// Result reports an enrollment or an existing valid certificate.
type Result struct {
	CertName    enc.Name
	KeychainDir string
	Reused      bool
}

// Run enrolls one identity derived from the configured CA prefix and domain,
// or returns an existing valid certificate without making network requests.
func Run(ctx context.Context, cfg *Config) (result *Result, err error) {
	if cfg == nil {
		return nil, fmt.Errorf("config: nil config")
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	normalized := cfg.normalized()
	if ctx == nil {
		ctx = context.Background()
	}

	runCtx, cancel := context.WithTimeout(ctx, normalized.Timeout)
	defer cancel()

	root, err := loadRootCertificate(normalized.CARootCert)
	if err != nil {
		return nil, err
	}
	identity := root.identity.Append(enc.NewGenericComponent(normalized.Domain))

	existingKC, keychainExists, err := openExistingKeychain(normalized.KeychainDir)
	if err != nil {
		return nil, err
	}
	if keychainExists {
		if certName, ok := findValidCertificate(existingKC, root, identity); ok {
			return &Result{
				CertName:    certName,
				KeychainDir: normalized.KeychainDir,
				Reused:      true,
			}, nil
		}
	}

	challenge, err := NewDNSChallenge(ChallengeConfig{
		Domain:     normalized.Domain,
		Cloudflare: normalized.Cloudflare,
		Resolvers:  normalized.Resolvers,
		Context:    runCtx,
	})
	if err != nil {
		return nil, err
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), cleanupTimeout)
		cleanupErr := challenge.Cleanup(cleanupCtx)
		cleanupCancel()
		if cleanupErr != nil {
			if err != nil {
				err = fmt.Errorf("%w; %v", err, cleanupErr)
			} else {
				err = cleanupErr
				result = nil
			}
		}
	}()

	err = challenge.Preflight(runCtx)
	if err != nil {
		return nil, err
	}

	rawFace := face.NewWebSocketFace(normalized.TestbedURL, false)
	ndnEngine := engine.NewBasicEngine(newSerializedFace(rawFace))
	var stopOnce sync.Once
	stopEngine := func() {
		stopOnce.Do(func() {
			if ndnEngine.IsRunning() {
				stopped := make(chan struct{}, 1)
				go func() {
					_ = ndnEngine.Stop()
					stopped <- struct{}{}
				}()
				select {
				case <-stopped:
				case <-time.After(2 * time.Second):
				}
			}
			_ = ndnEngine.Face().Close()
		})
	}
	defer stopEngine()

	if err := ndnEngine.Start(); err != nil {
		stopEngine()
		return nil, fmt.Errorf("enroll: connect to Testbed WSS endpoint: %w", err)
	}

	client, err := ndncert.NewClient(ndnEngine, root.wire)
	if err != nil {
		return nil, fmt.Errorf("enroll: initialize NDNCERT client: %w", err)
	}
	if !client.CaPrefix().Equal(root.identity) {
		return nil, fmt.Errorf("enroll: CA prefix does not match the configured CA root certificate")
	}

	keyName := security.MakeKeyName(identity)
	keySigner, err := sig.KeygenEcc(keyName, elliptic.P256())
	if err != nil {
		return nil, fmt.Errorf("enroll: generate identity key: %w", err)
	}
	client.SetSigner(keySigner)

	var intermediates []*certEntry
	dnsChallenge := &ndncert.ChallengeDns{
		DomainCallback: func(string) string {
			return normalized.Domain
		},
		ConfirmationCallback: challenge.Confirm,
	}
	args := ndncert.RequestCertArgs{
		Challenge:    dnsChallenge,
		DisableProbe: true,
		OnProfile: func(profile *tlv.CaProfile) error {
			if profile != nil && len(profile.CaCert) > 0 {
				intermediates = parseCertificateBundle(profile.CaCert.Join())
			}
			return nil
		},
		OnChooseKey: func([]enc.Name) int {
			return 0
		},
		OnKeyChosen: func(enc.Name) error {
			return nil
		},
	}

	type requestOutcome struct {
		result *ndncert.RequestCertResult
		err    error
	}
	requestCh := make(chan requestOutcome, 1)
	go func() {
		requestResult, requestErr := client.RequestCert(args)
		requestCh <- requestOutcome{result: requestResult, err: requestErr}
	}()

	var certResult *ndncert.RequestCertResult
	var requestErr error
	select {
	case outcome := <-requestCh:
		certResult = outcome.result
		requestErr = outcome.err
	case <-runCtx.Done():
		stopEngine()
		select {
		case <-requestCh:
		case <-time.After(2 * time.Second):
		}
		return nil, fmt.Errorf("enroll: enrollment timed out: %w", runCtx.Err())
	}

	if requestErr != nil {
		if challengeErr := challenge.Err(); challengeErr != nil {
			return nil, challengeErr
		}
		return nil, fmt.Errorf("enroll: NDNCERT enrollment failed: %w", requestErr)
	}
	if certResult == nil || len(certResult.CertWire) == 0 || certResult.Signer == nil {
		return nil, fmt.Errorf("enroll: NDNCERT enrollment returned no certificate")
	}
	if !certResult.Signer.KeyName().Equal(keyName) {
		return nil, fmt.Errorf("enroll: NDNCERT returned a certificate for a different key")
	}
	issuedPub, err := certResult.Signer.Public()
	if err != nil {
		return nil, fmt.Errorf("enroll: cannot read issued key public key")
	}
	issuedWire := certResult.CertWire.Join()
	issued, err := parseCertificate(issuedWire)
	if err != nil {
		return nil, fmt.Errorf("enroll: issued certificate is invalid: %w", err)
	}
	if certResult.CertData != nil && !certResult.CertData.Name().Equal(issued.data.Name()) {
		return nil, fmt.Errorf("enroll: issued certificate name mismatch")
	}
	var certStore ndn.Store
	if existingKC != nil {
		certStore = existingKC.Store()
	}
	certFetcher := makeEngineCertificateFetcher(runCtx, ndnEngine, certStore)
	if err := verifyIssuedCertificate(root, intermediates, issued, identity, keyName, issuedPub, certFetcher); err != nil {
		return nil, fmt.Errorf("enroll: verify issued certificate: %w", err)
	}

	if existingKC == nil {
		if err := os.MkdirAll(normalized.KeychainDir, 0700); err != nil {
			return nil, fmt.Errorf("enroll: cannot create keychain directory")
		}
		if err := os.Chmod(normalized.KeychainDir, 0700); err != nil {
			return nil, fmt.Errorf("enroll: cannot secure keychain directory")
		}
		existingKC, err = keychain.NewKeyChainDir(normalized.KeychainDir, storage.NewMemoryStore())
		if err != nil {
			return nil, fmt.Errorf("enroll: cannot open keychain: %w", err)
		}
	}
	if err := existingKC.InsertCert(issuedWire); err != nil {
		return nil, fmt.Errorf("enroll: cannot save certificate: %w", err)
	}
	if err := existingKC.InsertKey(certResult.Signer); err != nil {
		return nil, fmt.Errorf("enroll: cannot save identity key: %w", err)
	}

	return &Result{
		CertName:    issued.data.Name().Clone(),
		KeychainDir: normalized.KeychainDir,
		Reused:      false,
	}, nil
}

func makeEngineCertificateFetcher(ctx context.Context, ndnEngine ndn.Engine, store ndn.Store) certificateFetcher {
	return func(name enc.Name) (*certEntry, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		lifetime := certificateFetchLifetime
		if deadline, ok := ctx.Deadline(); ok {
			remaining := time.Until(deadline)
			if remaining <= 0 {
				return nil, context.DeadlineExceeded
			}
			if remaining < lifetime {
				lifetime = remaining
			}
		}
		result := make(chan ndn.ExpressCallbackArgs, 1)
		object.ExpressR(ndnEngine, ndn.ExpressRArgs{
			Name: name,
			Config: &ndn.InterestConfig{
				CanBePrefix: true,
				MustBeFresh: true,
				Lifetime:    optional.Some(lifetime),
			},
			Retries:  maxCertificateFetchRetries,
			TryStore: store,
			Callback: func(args ndn.ExpressCallbackArgs) {
				result <- args
			},
		})
		timer := time.NewTimer(time.Duration(maxCertificateFetchRetries+2)*lifetime + time.Second)
		defer timer.Stop()
		select {
		case args := <-result:
			if args.Error != nil {
				return nil, fmt.Errorf("fetch certificate %s: %w", name.String(), args.Error)
			}
			if args.Result != ndn.InterestResultData {
				return nil, fmt.Errorf("fetch certificate %s: result %s", name.String(), args.Result.String())
			}
			if args.Data == nil {
				return nil, fmt.Errorf("fetch certificate %s: nil Data", name.String())
			}
			raw := args.RawData.Join()
			if len(raw) == 0 {
				return nil, fmt.Errorf("fetch certificate %s: missing wire data", name.String())
			}
			entry, err := parseCertificate(raw)
			if err != nil {
				return nil, fmt.Errorf("fetch certificate %s: %w", name.String(), err)
			}
			if !entry.keyName.Equal(name) {
				return nil, fmt.Errorf("fetch certificate %s: received certificate for key %s", name.String(), entry.keyName.String())
			}
			return entry, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			return nil, fmt.Errorf("fetch certificate %s: timed out", name.String())
		}
	}
}

func openExistingKeychain(dir string) (ndn.KeyChain, bool, error) {
	info, err := os.Stat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("enroll: cannot inspect keychain directory")
	}
	if !info.IsDir() {
		return nil, false, fmt.Errorf("enroll: keychain path is not a directory")
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return nil, false, fmt.Errorf("enroll: cannot secure keychain directory")
	}
	kc, err := keychain.NewKeyChainDir(dir, storage.NewMemoryStore())
	if err != nil {
		return nil, false, fmt.Errorf("enroll: cannot open keychain: %w", err)
	}
	return kc, true, nil
}

type serializedFace struct {
	ndn.Face
	mu sync.Mutex
}

func newSerializedFace(inner ndn.Face) ndn.Face {
	return &serializedFace{Face: inner}
}

func (f *serializedFace) Send(pkt enc.Wire) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Face.Send(pkt)
}
