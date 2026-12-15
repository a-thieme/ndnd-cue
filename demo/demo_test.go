package demo

import (
	_ "embed"
	"errors"
	"testing"

	"ndnd-cue/exchange"
	"ndnd-cue/semantic"

	cueerrors "cuelang.org/go/cue/errors"
	enc "github.com/named-data/ndnd/std/encoding"
	"github.com/named-data/ndnd/std/ndn"
	spec "github.com/named-data/ndnd/std/ndn/spec_2022"
)

//go:embed warehouse.cue
var warehouse []byte

//go:embed aerial.cue
var aerial []byte

//go:embed policy.cue
var rules []byte

func TestDemo(t *testing.T) {
	// In memory, decode the same wire a forwarder would deliver.
	runDemo(t, func(_ enc.Name, wire enc.Wire) (ndn.Data, enc.Wire) {
		data, covered, err := spec.Spec{}.ReadData(enc.NewWireView(wire))
		check(t, err)
		return data, covered
	})
}

type delivery func(enc.Name, enc.Wire) (ndn.Data, enc.Wire)

type demoNames struct {
	command, dispatch, wrongOrder, participantJob enc.Name
}

func name(t *testing.T, text string) enc.Name {
	t.Helper()
	n, err := enc.NameFromStr(text)
	check(t, err)
	return n
}

func runDemo(t *testing.T, deliver delivery) {
	dispatch := name(t, "/sim/drones/drone-1/dispatch")
	names := demoNames{name(t, "/a/command"), dispatch, dispatch, dispatch}
	runCases(t, names, rules, lvs, deliver)
}

func runCases(t *testing.T, names demoNames, rules, schema []byte, deliver delivery) {
	policy, err := semantic.LoadSources([][]byte{warehouse, aerial}, rules)
	check(t, err)
	coordinator, participant, verify := credentials(t, schema)

	// Consumer: authenticate the packet, then validate its original Content.
	receive := func(name enc.Name, packet *ndn.EncodedData) ([]byte, error) {
		data, covered := deliver(name, packet.Wire)
		return exchange.Receive(policy, name, data, covered, verify)
	}

	// Producer: MakeData calls policy.Generate to fill literals and defaults before signing.
	send := func(name enc.Name, seed string) []byte {
		packet, err := exchange.MakeData(policy, name, []byte(seed), coordinator)
		check(t, err)
		content, err := receive(name, packet)
		check(t, err)
		context, err := policy.Resolve(name)
		check(t, err)
		t.Logf("accepted coordinator %s → %s: %s", name, context, content)
		return content
	}
	order := send(names.command, `{"task_id":"t1","order":{"bin_id":"1064","to":"WORKCELL"}}`)
	job := send(names.dispatch, `{"job_id":"j2","bin_id":"1064","pickup":{"place":"WORKCELL"},"destination":{"address":"YARD-A"}}`)

	// Bypass generation to sign a valid warehouse order under the aerial name.
	wrong, err := spec.Spec{}.MakeData(names.wrongOrder, &ndn.DataConfig{}, enc.Wire{order}, coordinator)
	check(t, err)
	content, err := receive(names.wrongOrder, wrong)
	if _, ok := errors.AsType[cueerrors.Error](err); !ok || content != nil {
		t.Fatalf("expected CUE rejection, got %s, %v", content, err)
	}
	t.Log("CUE rejected coordinator: warehouse order under aerial name")

	// Same accepted aerial JSON, different root-certified signer.
	unauthorized, err := spec.Spec{}.MakeData(names.participantJob, &ndn.DataConfig{}, enc.Wire{job}, participant)
	check(t, err)
	content, err = receive(names.participantJob, unauthorized)
	if !errors.Is(err, errLVS) || content != nil {
		t.Fatalf("expected LVS rejection, got %s, %v", content, err)
	}
	t.Log("LVS rejected participant: valid aerial job, unauthorized signer")
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
