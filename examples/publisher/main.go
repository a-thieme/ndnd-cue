package main

import (
	stdcontext "context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"syscall"

	"ndnd-cue/context"
	"ndnd-cue/examples/config"
	"ndnd-cue/examples/internal/runner"
	"ndnd-cue/semantic"

	enc "github.com/named-data/ndnd/std/encoding"
	"github.com/named-data/ndnd/std/ndn"
	"github.com/named-data/ndnd/std/object"
	"github.com/named-data/ndnd/std/object/storage"
)

var contextNameField = regexp.MustCompile(`(?m)^(\s*name\s*:\s*)"([^"]*)"`)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "publisher:", err)
		os.Exit(1)
	}
}

func run() error {
	configPath := flag.String("config", "publisher.yaml", "publisher YAML config path")
	flag.Parse()

	cfg, err := config.LoadPublisherConfig(*configPath)
	if err != nil {
		return err
	}
	identity, err := runner.LoadIdentity(cfg.KeychainDir, cfg.SignerIdentity)
	if err != nil {
		return err
	}

	contextPaths := cfg.ContextFiles
	if cfg.RoutablePrefix != "" {
		prefix, err := enc.NameFromStr(cfg.RoutablePrefix)
		if err != nil {
			return fmt.Errorf("routable_prefix: %w", err)
		}
		tempDir, err := os.MkdirTemp("", "ndnd-cue-publisher-")
		if err != nil {
			return fmt.Errorf("create context temp dir: %w", err)
		}
		defer os.RemoveAll(tempDir)
		contextPaths, err = preparePrefixedContexts(cfg.ContextFiles, prefix, tempDir)
		if err != nil {
			return err
		}
	}

	publisher, err := context.NewPublisher(identity.Signer)
	if err != nil {
		return err
	}
	published, err := publisher.PublishFiles(contextPaths...)
	if err != nil {
		return err
	}

	engine, err := runner.StartEngine(cfg.Forwarder)
	if err != nil {
		return err
	}
	defer runner.StopEngine(engine)

	// The forwarder signs management responses with its own key; application
	// Data trust still uses the peer's configured anchor and LVS schema.
	engine.SetCmdSec(identity.Signer, func(enc.Name, enc.Wire, ndn.Signature) bool {
		return true
	})

	store := storage.NewMemoryStore()
	client := object.NewClient(engine, store, nil)
	if err := client.Start(); err != nil {
		return fmt.Errorf("start object client: %w", err)
	}
	defer func() {
		if err := client.Stop(); err != nil {
			fmt.Fprintln(os.Stderr, "publisher: stop object client:", err)
		}
	}()

	if err := store.Put(identity.CertData.Name(), identity.CertWire); err != nil {
		return fmt.Errorf("store certificate: %w", err)
	}
	announceNames := []enc.Name{identity.KeyName}
	for _, pub := range published {
		if err := store.Put(pub.Name, pub.Data.Wire.Join()); err != nil {
			return fmt.Errorf("store context %s: %w", pub.Name.String(), err)
		}
		announceNames = append(announceNames, pub.Name)
	}

	monitor := runner.NewAnnounceMonitor()
	for _, name := range announceNames {
		runner.AnnouncePrefix(client, name, monitor)
	}
	defer runner.WithdrawPrefixes(client, announceNames)
	if err := runner.WaitAnnouncements(monitor); err != nil {
		return err
	}

	for _, pub := range published {
		fmt.Printf("published: %s\n", pub.Name.String())
	}
	fmt.Println("serving; press Ctrl-C to stop")

	ctx, stop := signal.NotifyContext(stdcontext.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
	return nil
}

func preparePrefixedContexts(files []string, prefix enc.Name, dir string) ([]string, error) {
	paths := make([]string, len(files))
	for i, path := range files {
		source, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read context %s: %w", path, err)
		}
		declared, err := semantic.ContextName(source)
		if err != nil {
			return nil, fmt.Errorf("read context name in %s: %w", path, err)
		}
		combined := append(prefix.Clone(), declared...)
		rewritten, err := rewriteContextName(source, declared, combined)
		if err != nil {
			return nil, fmt.Errorf("prefix context %s: %w", path, err)
		}
		target := filepath.Join(dir, fmt.Sprintf("%d-%s", i, filepath.Base(path)))
		if err := os.WriteFile(target, rewritten, 0o600); err != nil {
			return nil, fmt.Errorf("write prefixed context %s: %w", path, err)
		}
		paths[i] = target
	}
	return paths, nil
}

func rewriteContextName(source []byte, current, replacement enc.Name) ([]byte, error) {
	match := contextNameField.FindSubmatchIndex(source)
	if match == nil {
		return nil, fmt.Errorf("context CUE has no top-level name field")
	}
	quoted := string(source[match[4]:match[5]])
	declared, err := enc.NameFromStr(quoted)
	if err != nil || !declared.Equal(current) {
		return nil, fmt.Errorf("context CUE name field %q does not match %s", quoted, current.String())
	}
	out := make([]byte, 0, len(source)+len(replacement.String())-len(quoted))
	out = append(out, source[:match[4]]...)
	out = append(out, replacement.String()...)
	out = append(out, source[match[5]:]...)
	return out, nil
}
