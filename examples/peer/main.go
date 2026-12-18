package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"semantic-context/examples/config"
	"semantic-context/examples/internal/runner"
	"semantic-context/exchange"
	"semantic-context/semantic"
	"semantic-context/trust"

	cueerrors "cuelang.org/go/cue/errors"
	enc "github.com/named-data/ndnd/std/encoding"
	"github.com/named-data/ndnd/std/ndn"
	"github.com/named-data/ndnd/std/object"
	"github.com/named-data/ndnd/std/object/storage"
)

type rejectionError struct {
	layer string
	err   error
}

func (e *rejectionError) Error() string {
	return e.err.Error()
}

func (e *rejectionError) Unwrap() error {
	return e.err
}

func main() {
	if err := run(); err != nil {
		var rejection *rejectionError
		if errors.As(err, &rejection) {
			fmt.Fprintf(os.Stderr, "rejected by %s: %v\n", rejection.layer, rejection.err)
		} else {
			fmt.Fprintln(os.Stderr, "peer:", err)
		}
		os.Exit(1)
	}
}

func run() error {
	configPath := flag.String("config", "peer.yaml", "peer YAML config path")
	flag.Parse()

	cfg, err := config.LoadPeerConfig(*configPath)
	if err != nil {
		return err
	}
	identity, err := runner.LoadIdentity(cfg.KeychainDir, cfg.SignerIdentity)
	if err != nil {
		return err
	}
	anchor, _, err := runner.LoadCertificate(cfg.TrustAnchorCert)
	if err != nil {
		return err
	}
	lvsTLV, err := os.ReadFile(cfg.LVSTLV)
	if err != nil {
		return fmt.Errorf("read lvs_tlv %s: %w", cfg.LVSTLV, err)
	}
	policy, err := semantic.LoadDir(cfg.ContextsDir)
	if err != nil {
		return fmt.Errorf("load contexts_dir: %w", err)
	}
	dataName, err := enc.NameFromStr(cfg.DataName)
	if err != nil {
		return fmt.Errorf("data_name: %w", err)
	}

	engine, err := runner.StartEngine(cfg.Forwarder)
	if err != nil {
		return err
	}
	defer runner.StopEngine(engine)

	if cfg.Mode == config.ModeProduce {
		// The forwarder signs management responses with its own key; application
		// Data trust still uses the configured anchor and LVS schema.
		engine.SetCmdSec(identity.Signer, func(enc.Name, enc.Wire, ndn.Signature) bool {
			return true
		})
	}

	fetch := runner.ExpressFetch(engine)
	verifier, err := trust.NewVerifier(anchor, lvsTLV, fetch)
	if err != nil {
		return err
	}

	if cfg.Mode == config.ModeConsume {
		data, covered, err := fetch(dataName, false)
		if err != nil {
			return &rejectionError{layer: "fetch", err: err}
		}
		content, err := exchange.Receive(policy, dataName, data, covered, verifier.Verify)
		if err != nil {
			return &rejectionError{layer: rejectionLayer(err), err: err}
		}
		if _, err := os.Stdout.Write(content); err != nil {
			return err
		}
		if len(content) == 0 || content[len(content)-1] != '\n' {
			fmt.Fprintln(os.Stdout)
		}
		return nil
	}

	seed, err := os.ReadFile(cfg.SeedFile)
	if err != nil {
		return fmt.Errorf("read seed_file %s: %w", cfg.SeedFile, err)
	}
	packet, err := exchange.MakeData(policy, dataName, seed, identity.Signer)
	if err != nil {
		return fmt.Errorf("generate application message: %w", err)
	}

	store := storage.NewMemoryStore()
	client := object.NewClient(engine, store, nil)
	if err := client.Start(); err != nil {
		return fmt.Errorf("start object client: %w", err)
	}
	defer func() {
		if err := client.Stop(); err != nil {
			fmt.Fprintln(os.Stderr, "peer: stop object client:", err)
		}
	}()

	if err := store.Put(identity.CertData.Name(), identity.CertWire); err != nil {
		return fmt.Errorf("store certificate: %w", err)
	}
	if err := store.Put(dataName, packet.Wire.Join()); err != nil {
		return fmt.Errorf("store application message: %w", err)
	}
	announceNames := []enc.Name{identity.KeyName, dataName}
	monitor := runner.NewAnnounceMonitor()
	for _, name := range announceNames {
		runner.AnnouncePrefix(client, name, monitor)
	}
	defer runner.WithdrawPrefixes(client, announceNames)
	if err := runner.WaitAnnouncements(monitor); err != nil {
		return err
	}

	fmt.Println(dataName.String())
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
	return nil
}

func rejectionLayer(err error) string {
	switch {
	case errors.Is(err, trust.ErrUntrusted):
		return "untrusted"
	case errors.Is(err, trust.ErrSignature):
		return "signature"
	case errors.Is(err, trust.ErrSchema):
		return "LVS"
	}
	if _, ok := errors.AsType[cueerrors.Error](err); ok {
		return "CUE"
	}
	if strings.Contains(err.Error(), "does not match configured name") {
		return "name"
	}
	return "exchange"
}
