package main

import (
	"bytes"
	stdcontext "context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	ndcontext "ndnd-cue/context"
	"ndnd-cue/exchange"

	cueerrors "cuelang.org/go/cue/errors"
	enc "github.com/named-data/ndnd/std/encoding"
	"github.com/named-data/ndnd/std/engine"
	"github.com/named-data/ndnd/std/ndn"
	spec "github.com/named-data/ndnd/std/ndn/spec_2022"
	"github.com/named-data/ndnd/std/security"
	"github.com/named-data/ndnd/std/security/signer"
	"github.com/named-data/ndnd/std/types/optional"
	"github.com/named-data/ndnd/std/utils"
)

const forwarderConfig = `
core: {log_level: FATAL}
faces:
  udp: {enabled_unicast: false, port_unicast: 0, enabled_multicast: false}
  tcp: {enabled: false}
  unix: {enabled: true, socket_path: %q}
  websocket: {enabled: false}
  http3: {enabled: false}
fw: {threads: 1}
tables:
  content_store: {capacity: 0, admit: false, serve: false}
  rib: {readvertise_nlsr: false}
`

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	socket, stopForwarder, err := startForwarder()
	if err != nil {
		return err
	}
	defer stopForwarder()

	publisherEngine, err := startEngine(socket)
	if err != nil {
		return err
	}
	defer stopEngine(publisherEngine)
	producerEngine, err := startEngine(socket)
	if err != nil {
		return err
	}
	defer stopEngine(producerEngine)
	consumerEngine, err := startEngine(socket)
	if err != nil {
		return err
	}
	defer stopEngine(consumerEngine)

	creds, err := makeCredentials()
	if err != nil {
		return err
	}
	lvs, err := os.ReadFile("examples/demo.lvs.tlv")
	if err != nil {
		return fmt.Errorf("read examples/demo.lvs.tlv: %w", err)
	}
	policyBytes, err := os.ReadFile("examples/policy.cue")
	if err != nil {
		return fmt.Errorf("read examples/policy.cue: %w", err)
	}

	publisher, err := ndcontext.NewPublisher(creds.publisher)
	if err != nil {
		return err
	}
	published, err := publisher.PublishFiles("examples/warehouse.cue", "examples/aerial.cue")
	if err != nil {
		return err
	}
	if len(published) != 2 {
		return fmt.Errorf("expected 2 published contexts, got %d", len(published))
	}

	warehouseData, _, err := readPacket(published[0].Data)
	if err != nil {
		return err
	}
	warehouseSource := warehouseData.Content().Join()
	aerialData, _, err := readPacket(published[1].Data)
	if err != nil {
		return err
	}
	aerialSource := aerialData.Content().Join()

	for _, pub := range published {
		if err := attachExact(publisherEngine, pub.Name, pub.Data.Wire); err != nil {
			return err
		}
	}
	for _, cert := range creds.certs {
		if err := attachPrefix(publisherEngine, cert.name, cert.wire); err != nil {
			return err
		}
	}

	mismatchName, err := enc.NameFromStr("/semantic-context/mismatch/v=1")
	if err != nil {
		return err
	}
	mismatchSource := []byte(strings.Replace(string(warehouseSource), "/semantic-context/robots/v=1", "/semantic-context/mismatch/v=2", 1))
	if !bytes.Contains(mismatchSource, []byte("mismatch/v=2")) {
		return fmt.Errorf("construct wrong-name context source")
	}
	mismatchData, err := spec.Spec{}.MakeData(mismatchName, &ndn.DataConfig{}, enc.Wire{mismatchSource}, creds.publisher)
	if err != nil {
		return err
	}
	if err := attachExact(publisherEngine, mismatchName, mismatchData.Wire); err != nil {
		return err
	}

	untrustedName, err := enc.NameFromStr("/semantic-context/untrusted/v=1")
	if err != nil {
		return err
	}
	untrustedSource := []byte(strings.Replace(string(aerialSource), "/semantic-context/drones/v=1", "/semantic-context/untrusted/v=1", 1))
	if !bytes.Contains(untrustedSource, []byte("untrusted/v=1")) {
		return fmt.Errorf("construct untrusted context source")
	}
	untrustedData, err := spec.Spec{}.MakeData(untrustedName, &ndn.DataConfig{}, enc.Wire{untrustedSource}, creds.roguePublisher)
	if err != nil {
		return err
	}
	if err := attachExact(publisherEngine, untrustedName, untrustedData.Wire); err != nil {
		return err
	}

	// Producer peer: fetches its contexts by name only, then serves app messages.
	producerFetcher, err := ndcontext.NewFetcher(creds.anchor, lvs, expressFetch(producerEngine))
	if err != nil {
		return err
	}
	producerPolicy, err := ndcontext.Bootstrap(producerFetcher, policyBytes)
	if err != nil {
		return fmt.Errorf("producer bootstrap: %w", err)
	}

	names := make(map[string]enc.Name)
	for _, text := range []string{
		"/a/command",
		"/sim/drones/drone-1/dispatch",
		"/sim/drones/drone-2/dispatch",
		"/sim/drones/drone-3/dispatch",
	} {
		name, err := enc.NameFromStr(text)
		if err != nil {
			return err
		}
		names[text] = name
	}

	// Payloads copied from sim-shapes fixtures (main task_collect_bin and drone order_airlift).
	acceptedOrder, err := exchange.MakeData(producerPolicy, names["/a/command"], []byte(`{
  "task_id": "collect-bin",
  "skill": "collect_bin",
  "subtask": "Complete the operational objective.",
  "operation": {
    "mission_id": "mission-team1",
    "revision": 0,
    "command": "Bring bin 9276 to DOCK",
    "order": {
      "bin_id": "9276",
      "slot": "1E2-F-2",
      "to": "DOCK"
    },
    "destination": "DOCK",
    "teammates": [
      {
        "agent_id": "observer",
        "objective": "inspect_stock"
      }
    ],
    "reports": []
  }
}`), creds.coordinator)
	if err != nil {
		return err
	}
	acceptedJob, err := exchange.MakeData(producerPolicy, names["/sim/drones/drone-1/dispatch"], []byte(`{
  "kind": "airlift",
  "job_id": "airlift-1",
  "pickup": {
    "place": "PAD",
    "position": [
      0.0,
      0.0,
      0.0
    ],
    "approach": [
      0.0,
      0.0,
      0.0
    ]
  },
  "destination": {
    "position": [
      0.0,
      0.0,
      0.0
    ],
    "address": "house-1"
  },
  "description": null,
  "bin_id": "9276",
  "requested_as": "Take the delivered bin ...",
  "cruise_m": 12.0,
  "departures": [
    0.0,
    1.0
  ]
}`), creds.coordinator)
	if err != nil {
		return err
	}
	jobData, _, err := readPacket(acceptedJob)
	if err != nil {
		return err
	}
	jobContent := jobData.Content().Join()
	// Realistic wrong payload: a ferry order carrying the airlift-only pickup field.
	invalidContent := []byte(`{
  "kind": "ferry",
  "job_id": "flight-1",
  "home": [0.0, 0.0, 0.0],
  "pickup": {"place": "PAD", "position": [0.0, 0.0, 0.0]},
  "destination": {"position": [10.0, 10.0, 0.0]}
}`)
	invalidCue, err := spec.Spec{}.MakeData(names["/sim/drones/drone-2/dispatch"], &ndn.DataConfig{}, enc.Wire{invalidContent}, creds.coordinator)
	if err != nil {
		return err
	}
	invalidLVS, err := spec.Spec{}.MakeData(names["/sim/drones/drone-3/dispatch"], &ndn.DataConfig{}, enc.Wire{jobContent}, creds.participant)
	if err != nil {
		return err
	}

	for name, packet := range map[string]*ndn.EncodedData{
		"/a/command":                   acceptedOrder,
		"/sim/drones/drone-1/dispatch": acceptedJob,
		"/sim/drones/drone-2/dispatch": invalidCue,
		"/sim/drones/drone-3/dispatch": invalidLVS,
	} {
		if err := attachExact(producerEngine, names[name], packet.Wire); err != nil {
			return err
		}
	}

	// Consumer peer: independently bootstraps contexts by name only.
	consumerFetcher, err := ndcontext.NewFetcher(creds.anchor, lvs, expressFetch(consumerEngine))
	if err != nil {
		return err
	}
	consumerPolicy, err := ndcontext.Bootstrap(consumerFetcher, policyBytes)
	if err != nil {
		return fmt.Errorf("consumer bootstrap: %w", err)
	}

	receive := func(name enc.Name) ([]byte, error) {
		data, covered, err := expressFetch(consumerEngine)(name, false)
		if err != nil {
			return nil, err
		}
		return exchange.Receive(consumerPolicy, name, data, covered, consumerFetcher.Verify)
	}

	failed := false
	report := func(label, name string, ok bool, detail string) {
		if ok {
			fmt.Printf("%s: %s\n", label, name)
			return
		}
		failed = true
		fmt.Fprintf(os.Stderr, "unexpected %s: %s (%s)\n", label, name, detail)
	}

	for _, tc := range []struct {
		name     string
		wireName string
		context  string
	}{
		{"/a/command", "/a/command", "/semantic-context/robots/v=1"},
		{"/sim/drones/drone-1/dispatch", "/sim/drones/drone-1/dispatch", "/semantic-context/drones/v=1"},
	} {
		content, err := receive(names[tc.wireName])
		ok := err == nil && len(content) > 0
		detail := ""
		if err != nil {
			detail = err.Error()
		} else if len(content) == 0 {
			detail = "empty content"
		}
		report("accepted", tc.name+" -> "+tc.context, ok, detail)
	}

	content, err := receive(names["/sim/drones/drone-2/dispatch"])
	cueRejected := err != nil && content == nil
	if cueRejected {
		_, cueRejected = errors.AsType[cueerrors.Error](err)
	}
	detail := ""
	if err == nil {
		detail = "message accepted"
	}
	report("rejected by CUE", "/sim/drones/drone-2/dispatch", cueRejected, detail)

	content, err = receive(names["/sim/drones/drone-3/dispatch"])
	lvsRejected := err != nil && content == nil && errors.Is(err, ndcontext.ErrSchema)
	detail = ""
	if err == nil {
		detail = "message accepted"
	} else if !errors.Is(err, ndcontext.ErrSchema) {
		detail = err.Error()
	}
	report("rejected by LVS", "/sim/drones/drone-3/dispatch", lvsRejected, detail)

	source, err := consumerFetcher.Fetch(untrustedName)
	untrustedRejected := err != nil && source == nil && errors.Is(err, ndcontext.ErrUntrusted)
	detail = ""
	if err == nil {
		detail = "context accepted"
	} else if !errors.Is(err, ndcontext.ErrUntrusted) {
		detail = err.Error()
	}
	report("rejected at fetch", "/semantic-context/untrusted/v=1 (untrusted signer)", untrustedRejected, detail)

	source, err = consumerFetcher.Fetch(mismatchName)
	mismatchRejected := err != nil && source == nil && errors.Is(err, ndcontext.ErrName)
	detail = ""
	if err == nil {
		detail = "context accepted"
	} else if !errors.Is(err, ndcontext.ErrName) {
		detail = err.Error()
	}
	report("rejected at fetch", "/semantic-context/mismatch/v=1 (wrong CUE-declared name)", mismatchRejected, detail)

	if failed {
		return fmt.Errorf("one or more outcomes differed from expected")
	}
	return nil
}

func startForwarder() (string, func(), error) {
	if _, err := exec.LookPath("ndnd"); err != nil {
		return "", nil, fmt.Errorf("examples/local requires ndnd on PATH: %w", err)
	}
	dir, err := os.MkdirTemp("", "ndnd-cue-local-")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() {
		if err := os.RemoveAll(dir); err != nil {
			fmt.Fprintf(os.Stderr, "remove temp dir: %v\n", err)
		}
	}
	socket := filepath.Join(dir, "fw.sock")
	config := fmt.Sprintf(forwarderConfig, socket)
	if err := os.WriteFile(filepath.Join(dir, "fw.yml"), []byte(config), 0o600); err != nil {
		cleanup()
		return "", nil, err
	}
	ctx, cancel := stdcontext.WithCancel(stdcontext.Background())
	cmd := exec.CommandContext(ctx, "ndnd", "fw", "run", "fw.yml")
	cmd.Dir = dir
	cmd.Env = []string{"HOME=" + dir}
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Start(); err != nil {
		cancel()
		cleanup()
		return "", nil, fmt.Errorf("start ndnd: %w", err)
	}
	stopped := false
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		_ = cmd.Wait()
		cleanup()
	}
	for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if info, err := os.Stat(socket); err == nil && info.Mode()&os.ModeSocket != 0 {
			return socket, stop, nil
		}
		if time.Now().After(deadline) {
			stop()
			return "", nil, fmt.Errorf("ndnd did not open its private Unix socket")
		}
	}
}

func startEngine(socket string) (ndn.Engine, error) {
	e := engine.NewBasicEngine(engine.NewUnixFace(socket))
	if err := e.Start(); err != nil {
		_ = e.Face().Close()
		return nil, fmt.Errorf("start engine: %w", err)
	}
	return e, nil
}

func stopEngine(e ndn.Engine) {
	defer e.Face().Close()
	done := make(chan error, 1)
	go func() { done <- e.Stop() }()
	select {
	case err := <-done:
		if err != nil {
			fmt.Fprintf(os.Stderr, "stop engine: %v\n", err)
		}
	case <-time.After(time.Second):
		fmt.Fprintln(os.Stderr, "stop engine timed out")
	}
}

func expressFetch(e ndn.Engine) ndcontext.FetchFunc {
	return func(name enc.Name, canBePrefix bool) (ndn.Data, enc.Wire, error) {
		lifetime := 2 * time.Second
		interest, err := e.Spec().MakeInterest(name, &ndn.InterestConfig{
			Nonce:       utils.ConvertNonce(e.Timer().Nonce()),
			MustBeFresh: true,
			CanBePrefix: canBePrefix,
			Lifetime:    optional.Some(lifetime),
		}, nil, nil)
		if err != nil {
			return nil, nil, err
		}
		result := make(chan ndn.ExpressCallbackArgs, 1)
		if err := e.Express(interest, func(args ndn.ExpressCallbackArgs) { result <- args }); err != nil {
			return nil, nil, err
		}
		select {
		case args := <-result:
			if args.Result != ndn.InterestResultData {
				return nil, nil, fmt.Errorf("Interest %s: %v nack=%d error=%v", name.String(), args.Result, args.NackReason, args.Error)
			}
			return args.Data, args.SigCovered, nil
		case <-time.After(lifetime + time.Second):
			return nil, nil, fmt.Errorf("Interest %s timed out", name.String())
		}
	}
}

func attachExact(e ndn.Engine, name enc.Name, wire enc.Wire) error {
	err := e.AttachHandler(name, func(args ndn.InterestHandlerArgs) {
		if args.Interest.Name().Equal(name) {
			if err := args.Reply(wire); err != nil {
				fmt.Fprintf(os.Stderr, "reply %s: %v\n", name.String(), err)
			}
		}
	})
	if err != nil {
		return err
	}
	return e.RegisterRoute(name)
}

func attachPrefix(e ndn.Engine, name enc.Name, wire enc.Wire) error {
	err := e.AttachHandler(name, func(args ndn.InterestHandlerArgs) {
		if err := args.Reply(wire); err != nil {
			fmt.Fprintf(os.Stderr, "reply %s: %v\n", name.String(), err)
		}
	})
	if err != nil {
		return err
	}
	return e.RegisterRoute(name)
}

func readPacket(packet *ndn.EncodedData) (ndn.Data, enc.Wire, error) {
	return spec.Spec{}.ReadData(enc.NewWireView(packet.Wire))
}

type credentials struct {
	anchor         ndn.Data
	publisher      ndn.Signer
	coordinator    ndn.Signer
	participant    ndn.Signer
	roguePublisher ndn.Signer
	certs          []certAsset
}

type certAsset struct {
	name enc.Name
	wire enc.Wire
}

func makeCredentials() (*credentials, error) {
	keygen := func(name string) (ndn.Signer, error) {
		parsed, err := enc.NameFromStr(name)
		if err != nil {
			return nil, err
		}
		return signer.KeygenEd25519(security.MakeKeyName(parsed))
	}
	issue := func(root, subject ndn.Signer) (ndn.Data, enc.Wire, error) {
		request, err := signer.MarshalSecretToData(subject)
		if err != nil {
			return nil, nil, err
		}
		wire, err := security.SignCert(security.SignCertArgs{
			Signer:    root,
			Data:      request,
			IssuerId:  enc.NewGenericComponent("root"),
			NotBefore: time.Now().Add(-time.Minute),
			NotAfter:  time.Now().Add(time.Hour),
		})
		if err != nil {
			return nil, nil, err
		}
		cert, _, err := spec.Spec{}.ReadData(enc.NewWireView(wire))
		if err != nil {
			return nil, nil, err
		}
		return cert, wire, nil
	}

	root, err := keygen("/demo/root")
	if err != nil {
		return nil, err
	}
	anchor, _, err := issue(root, root)
	if err != nil {
		return nil, err
	}
	publisher, err := keygen("/demo/publisher")
	if err != nil {
		return nil, err
	}
	_, publisherWire, err := issue(root, publisher)
	if err != nil {
		return nil, err
	}
	coordinator, err := keygen("/demo/coordinator")
	if err != nil {
		return nil, err
	}
	_, coordinatorWire, err := issue(root, coordinator)
	if err != nil {
		return nil, err
	}
	participant, err := keygen("/demo/participant")
	if err != nil {
		return nil, err
	}
	_, participantWire, err := issue(root, participant)
	if err != nil {
		return nil, err
	}
	rogueRoot, err := keygen("/rogue/root")
	if err != nil {
		return nil, err
	}
	_, rogueRootWire, err := issue(rogueRoot, rogueRoot)
	if err != nil {
		return nil, err
	}
	roguePublisher, err := keygen("/rogue/publisher")
	if err != nil {
		return nil, err
	}
	_, roguePublisherWire, err := issue(rogueRoot, roguePublisher)
	if err != nil {
		return nil, err
	}

	certs := []certAsset{
		{name: publisher.KeyName(), wire: publisherWire},
		{name: coordinator.KeyName(), wire: coordinatorWire},
		{name: participant.KeyName(), wire: participantWire},
		{name: rogueRoot.KeyName(), wire: rogueRootWire},
		{name: roguePublisher.KeyName(), wire: roguePublisherWire},
	}
	return &credentials{
		anchor:         anchor,
		publisher:      publisher,
		coordinator:    coordinator,
		participant:    participant,
		roguePublisher: roguePublisher,
		certs:          certs,
	}, nil
}
