// Command local exchanges signed factory-floor messages over a private forwarder.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"semantic-context/examples/internal/runner"
	"semantic-context/exchange"
	"semantic-context/semantic"
	"semantic-context/trust"

	cueerrors "cuelang.org/go/cue/errors"
	enc "github.com/named-data/ndnd/std/encoding"
	"github.com/named-data/ndnd/std/ndn"
	spec "github.com/named-data/ndnd/std/ndn/spec_2022"
	"github.com/named-data/ndnd/std/security"
	"github.com/named-data/ndnd/std/security/signer"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	producerPolicy, err := semantic.LoadDir("examples")
	if err != nil {
		return err
	}
	consumerPolicy, err := semantic.LoadDir("examples")
	if err != nil {
		return err
	}
	lvs, err := os.ReadFile("examples/demo.lvs.tlv")
	if err != nil {
		return err
	}
	socket, stopForwarder, err := startForwarder()
	if err != nil {
		return err
	}
	defer stopForwarder()
	producer, err := runner.StartEngine(socket)
	if err != nil {
		return err
	}
	defer runner.StopEngine(producer)
	consumer, err := runner.StartEngine(socket)
	if err != nil {
		return err
	}
	defer runner.StopEngine(consumer)

	root, rootWire, err := issue("root", nil)
	if err != nil {
		return err
	}
	anchor, _, err := spec.Spec{}.ReadData(enc.NewWireView(rootWire))
	if err != nil {
		return err
	}
	keys := make(map[string]ndn.Signer)
	for _, role := range []string{"coordinator", "robot", "participant"} {
		key, cert, err := issue(role, root)
		if err != nil {
			return err
		}
		keys[role] = key
		if err := serve(producer, key.KeyName(), cert); err != nil {
			return err
		}
	}
	fetch := runner.ExpressFetch(consumer)
	verifier, err := trust.NewVerifier(anchor, lvs, fetch)
	if err != nil {
		return err
	}

	const (
		accepted = "accepted"
		badSkill = "rejected by CUE"
		badRole  = "rejected by LVS"
	)
	for _, example := range []struct {
		name, message, role, outcome, seed string
	}{
		{"/sim/robots/team1%5Fcarrier/task", "#CarrierTask", "coordinator", accepted, `{
			"task_id":"navigate-pickup", "skill":"navigate", "tool":"move_base_to",
			"execution_pose":[12.2,9.83,0.0,0.0,0.0,0.7071067811865476,0.7071067811865476],
			"frame_id":"world", "subtask":"Drive to the pick face of slot 1E2-F-2."}`},
		{"/sim/robots/team2%5Fcarrier/task", "#CarrierTask", "coordinator", accepted, `{
			"task_id":"collect-bin", "skill":"collect_bin", "subtask":"Collect bin 9276 from slot 1E2-F-2.",
			"operation":{
				"mission_id":"mission-team2", "revision":0.0, "command":"Bring bin 9276 to DOCK.",
				"order":{"bin_id":"9276", "slot":"1E2-F-2", "to":"DOCK"}, "destination":"DOCK",
				"teammates":[{"agent_id":"team2-observer", "objective":"inspect_stock"}], "reports":[]}}`},
		{"/sim/robots/team1%5Fcarrier/result", "#CarrierResult", "robot", accepted, `{
			"ok":true, "robot_id":"team1_carrier", "skill":"navigate", "detail":"Arrived at the pick face."}`},
		{"/sim/robots/team1%5Fobserver/peer", "#PeerMessage", "robot", accepted, `{
			"peer_message":{"from":"team1_carrier", "text":"Is that 9276?",
			"exchange_id":"ep1-team1-carrier-peer-1", "mission_id":"mission-team1"}}`},
		{"/sim/robots/team1%5Fobserver/task", "#ObserverTask", "coordinator", badSkill, `{
			"task_id":"carry-bin", "skill":"carry", "tool":"pick_carry",
			"pick_pose":[1.0,2.0,0.0,0.0,0.0,0.0,1.0], "subtask":"Pick up the bin."}`},
		{"/sim/robots/team2%5Fobserver/task", "#ObserverTask", "participant", badRole, `{
			"task_id":"observe-survey", "skill":"observe", "tool":"perceive", "subtask":"Check stock."}`},
	} {
		name, err := enc.NameFromStr(example.name)
		if err != nil {
			return err
		}
		ctx, message, err := consumerPolicy.ResolveMessage(name)
		if err != nil || ctx.String() != "/semantic-context/robot-factory-floor/v=1" || message != example.message {
			return fmt.Errorf("unexpected resolution for %s: %s %s (%v)", example.name, ctx, message, err)
		}
		key := keys[example.role]
		seed := []byte(example.seed)
		var packet *ndn.EncodedData
		if example.outcome == badSkill {
			// Bypass sender validation only here to exercise the receiver's CUE gate.
			packet, err = spec.Spec{}.MakeData(name, &ndn.DataConfig{}, enc.Wire{seed}, key)
		} else {
			packet, err = exchange.MakeData(producerPolicy, name, seed, key)
		}
		if err != nil {
			return fmt.Errorf("produce %s: %w", example.name, err)
		}
		if err := serve(producer, name, packet.Wire); err != nil {
			return err
		}
		data, covered, err := fetch(name, false)
		if err != nil {
			return err
		}
		content, err := exchange.Receive(consumerPolicy, name, data, covered, verifier.Verify)
		var ok bool
		switch example.outcome {
		case accepted:
			ok = err == nil && len(content) > 0
		case badSkill:
			var cueErr cueerrors.Error
			ok = content == nil && errors.As(err, &cueErr) && strings.Contains(err.Error(), `skill: invalid value "carry"`)
		case badRole:
			ok = content == nil && errors.Is(err, trust.ErrSchema)
		}
		if !ok {
			return fmt.Errorf("expected %s for %s, received %d bytes, error: %v", example.outcome, example.name, len(content), err)
		}
		fmt.Printf("%s: %s -> %s\n", example.outcome, example.name, message)
	}
	return nil
}

func issue(role string, root ndn.Signer) (ndn.Signer, enc.Wire, error) {
	identity, err := enc.NameFromStr("/demo/" + role)
	if err != nil {
		return nil, nil, err
	}
	key, err := signer.KeygenEd25519(security.MakeKeyName(identity))
	if err != nil {
		return nil, nil, err
	}
	if root == nil {
		root = key
	}
	request, err := signer.MarshalSecretToData(key)
	if err != nil {
		return nil, nil, err
	}
	wire, err := security.SignCert(security.SignCertArgs{
		Signer: root, Data: request, IssuerId: enc.NewGenericComponent("root"),
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
	})
	return key, wire, err
}

// The registered name is the exact application name or the certificate's key name.
func serve(e ndn.Engine, name enc.Name, wire enc.Wire) error {
	err := e.AttachHandler(name, func(args ndn.InterestHandlerArgs) {
		if args.Interest.Name().Equal(name) {
			if err := args.Reply(wire); err != nil {
				fmt.Fprintf(os.Stderr, "reply %s: %v\n", name, err)
			}
		}
	})
	if err != nil {
		return err
	}
	return e.RegisterRoute(name)
}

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

func startForwarder() (string, func(), error) {
	if _, err := exec.LookPath("ndnd"); err != nil {
		return "", nil, fmt.Errorf("examples/local requires ndnd on PATH: %w", err)
	}
	dir, err := os.MkdirTemp("", "semantic-context-local-")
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
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, "ndnd", "fw", "run", "fw.yml")
	cmd.Dir = dir
	cmd.Env = []string{"HOME=" + dir}
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Start(); err != nil {
		cancel()
		cleanup()
		return "", nil, fmt.Errorf("start ndnd: %w", err)
	}
	stop := func() {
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
