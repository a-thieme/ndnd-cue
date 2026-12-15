package semantic_test

import (
	"encoding/json"
	"reflect"
	"sync"
	"testing"

	"ndnd-cue/semantic"

	enc "github.com/named-data/ndnd/std/encoding"
	"github.com/named-data/ndnd/std/ndn"
)

// Exercise optional, nested and union fields beyond the two demo schemas.
var contexts = [][]byte{
	[]byte(`name: "/command/v=1"
#Payload: {
	kind: "command"
	mode: *"safe" | string
	target!: string
	speed?: int
	tag?: *"default" | string
	waypoints?: [...{note: "wp", x!: int}]
	nested?: {note: "n", value!: int}
}`),
	[]byte(`name: "/event/v=2"
#Payload: {kind: "dispatch", drone!: string, x!: int} | {kind: "inventory", drone!: string, bin!: string}`),
	[]byte(`name: "/status"
#Payload: {kind: "heartbeat", mode: *"safe" | string}`),
}

func policy(t *testing.T) *semantic.Policy {
	t.Helper()
	p, err := semantic.LoadSources(contexts, []byte(`rules: [
		{data_name: "/command", context: "/command/v=1"},
		{data_name: "/robots/_/task", context: "/command/v=1"},
		{data_name: "/drones/_/event", context: "/event/v=2"},
		{data_name: "/status", context: "/status"},
		{data_name: "/literal/%5F", context: "/status"},
		{data_name: "/escape/%2A", context: "/status"},
		{data_name: "/typed/v=1", context: "/status"},
	]`))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func name(t *testing.T, text string) enc.Name {
	t.Helper()
	n, err := enc.NameFromStr(text)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestResolve(t *testing.T) {
	p := policy(t)
	for data, context := range map[string]string{
		"/command":         "/command/v=1",
		"/robots/r1/task":  "/command/v=1",
		"/robots/v=9/task": "/command/v=1",
		"/robots/_/task":   "/command/v=1",
		"/drones/d1/event": "/event/v=2",
		"/literal/_":       "/status",
		"/escape/%2A":      "/status",
		"/typed/v=1":       "/status",
	} {
		got, err := p.Resolve(name(t, data))
		if err != nil || !got.Equal(name(t, context)) {
			t.Errorf("Resolve(%q) = %v, %v; want %s", data, got, err, context)
		}
	}
	generic := name(t, "/typed").Append(enc.NewGenericComponent("v=1"))
	if _, err := p.Resolve(generic); err == nil {
		t.Error("generic v=1 matched typed version")
	}
	for _, data := range []string{"/unknown", "/command/extra", "/robots/r1", "/robots/r1/r2/task", "/drones/d1/task", "/literal/x", "/literal/32=_", "/escape/x"} {
		if _, err := p.Resolve(name(t, data)); err == nil {
			t.Errorf("unexpected match for %s", data)
		}
	}
}

func TestInvalidPolicy(t *testing.T) {
	for label, rules := range map[string]string{
		"overlap":         `rules: [{data_name: "/a/_", context: "/status"}, {data_name: "/a/b", context: "/event/v=2"}]`,
		"duplicate":       `rules: [{data_name: "/a", context: "/status"}, {data_name: "/a", context: "/status"}]`,
		"unknown context": `rules: [{data_name: "/a", context: "/missing"}]`,
		"empty":           `rules: []`,
		"missing":         `other: 1`,
		"not list":        `rules: "x"`,
		"mixed default":   `rules: *[{data_name: "/a", context: "/status"}] | string`,
		"malformed":       `rules: [{data_name: "/a/%ZZ", context: "/status"}]`,
		"relative":        `rules: [{data_name: "a/b", context: "/status"}]`,
		"missing field":   `rules: [{data_name: "/a"}]`,
		"wrong type":      `rules: [{data_name: 1, context: "/status"}]`,
		"extra field":     `rules: [{data_name: "/a", context: "/status", extra: true}]`,
		"optional field":  `rules: [{data_name?: "/a", context: "/status"}]`,
	} {
		if _, err := semantic.LoadSources(contexts, []byte(rules)); err == nil {
			t.Errorf("accepted %s policy", label)
		}
	}
	rules := []byte(`rules: [{data_name: "/a", context: "/status"}]`)
	for _, invalid := range []string{
		string(contexts[2]), // duplicate context
		`name: "/other"`, `name: "/other", #Payload: "not a struct"`,
		`name: "/%ZZ", #Payload: {}`, `name: "/other", #Payload: {`,
	} {
		if _, err := semantic.LoadSources(append(contexts, []byte(invalid)), rules); err == nil {
			t.Errorf("accepted invalid context %s", invalid)
		}
	}
}

func TestGenerationAndReceipt(t *testing.T) {
	p := policy(t)
	for _, tc := range []struct{ name, seed, want string }{
		{"/status", "", `{"kind":"heartbeat","mode":"safe"}`},
		{"/command", `{"target":"dock"}`, `{"kind":"command","mode":"safe","target":"dock"}`},
		{"/command", `{"target":"dock","speed":2,"nested":{"value":7}}`,
			`{"kind":"command","mode":"safe","target":"dock","speed":2,"nested":{"value":7,"note":"n"}}`},
		{"/command", `{"target":"dock","waypoints":[{"x":9}]}`,
			`{"kind":"command","mode":"safe","target":"dock","waypoints":[{"x":9,"note":"wp"}]}`},
		{"/drones/d1/event", `{"drone":"d1","x":3}`, `{"kind":"dispatch","drone":"d1","x":3}`},
		{"/drones/d1/event", `{"drone":"d1","bin":"b7"}`, `{"kind":"inventory","drone":"d1","bin":"b7"}`},
	} {
		n := name(t, tc.name)
		var seed []byte
		if tc.seed != "" {
			seed = []byte(tc.seed)
		}
		if err := p.Validate(n, seed); err == nil {
			t.Errorf("accepted incomplete seed %s on receipt", seed)
		}
		out, err := p.Generate(n, seed)
		if err != nil {
			t.Fatalf("Generate(%s): %v", seed, err)
		}
		var got, want map[string]any
		if json.Unmarshal(out, &got) != nil || json.Unmarshal([]byte(tc.want), &want) != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("generated %s, want %s", out, tc.want)
		}
		if err := p.Validate(n, out); err != nil {
			t.Errorf("generated %s: %v", out, err)
		}
	}
}

func TestRejectInvalidSeedsAndPayloads(t *testing.T) {
	p := policy(t)
	command := name(t, "/command")
	for _, input := range [][]byte{
		nil, {}, []byte(`[]`), []byte(`{"target":`), []byte(`{"target":"dock"} trailing`),
		[]byte("{\"target\":\"\xff\"}"), []byte(`{"target":"a","target":"b"}`),
		[]byte(`{"kind":"command","mode":"safe","target":"dock","nested":{"note":"n","value":1,"value":2}}`),
		[]byte(`{"kind":"command","mode":"safe","target":"dock"} {}`),
		[]byte(`{"kind":"command","mode":"safe"}`), []byte(`{"kind":"wrong","target":"dock"}`),
		[]byte(`{"target":1}`), []byte(`{"target":"dock","unknown":true}`),
		[]byte(`{"kind":"command","mode":"safe","target":"dock","speed":"fast"}`),
		[]byte(`{"kind":"command","mode":"safe","target":"dock","nested":{"note":"n"}}`),
		[]byte(`{"kind":"command","mode":"safe","target":"dock","nested":{"note":"n","value":1,"z":2}}`),
		[]byte(`{"kind":"command","mode":"safe","target":"dock","waypoints":[{"note":"wp","x":1,"z":2}]}`),
	} {
		if _, err := p.Generate(command, input); err == nil {
			t.Errorf("generated from invalid seed %q", input)
		}
		if err := p.Validate(command, input); err == nil {
			t.Errorf("accepted invalid payload %q", input)
		}
	}
	event := name(t, "/drones/d1/event")
	for _, input := range []string{`{"kind":"dispatch","drone":"d1"}`, `{"kind":"dispatch","drone":"d1","x":3,"bin":"b"}`} {
		if _, err := p.Generate(event, []byte(input)); err == nil || p.Validate(event, []byte(input)) == nil {
			t.Errorf("accepted invalid union branch %s", input)
		}
	}
}

func TestDefaultBranchOnlyFillsFieldsDuringGeneration(t *testing.T) {
	const branch = `*{a: 1} | {b!: int}`
	for _, tc := range []struct{ schema, seed, want string }{
		{branch, `{}`, `{"a":1}`},
		{`{nested: ` + branch + `}`, `{"nested":{}}`, `{"nested":{"a":1}}`},
		{`{items: [...(` + branch + `)]}`, `{"items":[{}]}`, `{"items":[{"a":1}]}`},
	} {
		ctx := []byte(`name: "/ctx", #Payload: ` + tc.schema)
		p, err := semantic.LoadSources([][]byte{ctx}, []byte(`rules: [{data_name: "/data", context: "/ctx"}]`))
		if err != nil {
			t.Fatal(err)
		}
		n := name(t, "/data")
		out, err := p.Generate(n, []byte(tc.seed))
		if err != nil || string(out) != tc.want {
			t.Errorf("Generate(%s) = %s, %v; want %s", tc.seed, out, err, tc.want)
		}
		if err := p.Validate(n, []byte(tc.seed)); err == nil {
			t.Errorf("Validate accepted %s without the default branch's a field", tc.seed)
		}
	}
}

func TestValidateDoesNotFillMissingFields(t *testing.T) {
	p := policy(t)
	command := name(t, "/command")
	for _, input := range []string{
		`{"mode":"safe","target":"dock"}`, `{"kind":"command","target":"dock"}`,
		`{"kind":"command","mode":"safe","target":"dock","nested":{"value":1}}`,
		`{"kind":"command","mode":"safe","target":"dock","waypoints":[{"x":1}]}`,
	} {
		if err := p.Validate(command, []byte(input)); err == nil {
			t.Errorf("accepted missing field in %s", input)
		}
	}
	for _, input := range []string{
		`{"kind":"command","mode":"fast","target":"dock","speed":3}`,
		`{"kind":"command","mode":"safe","target":"dock","tag":"custom","waypoints":[]}`,
	} {
		if err := p.Validate(command, []byte(input)); err != nil {
			t.Errorf("rejected optional fields: %v", err)
		}
	}
}

type packet struct {
	ndn.Data
	name    enc.Name
	content string
}

func (d packet) Name() enc.Name    { return d.name }
func (d packet) Content() enc.Wire { return enc.Wire{[]byte(d.content)} }

func TestLoadSourcesValidateDataUsesReceivedNameAndContent(t *testing.T) {
	p := policy(t)
	d := packet{name: name(t, "/robots/r1/task"), content: `{"kind":"command","mode":"safe","target":"dock"}`}
	if err := p.ValidateData(d); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []ndn.Data{
		nil,
		packet{name: d.name, content: `{}`},
		packet{name: name(t, "/other"), content: d.content},
	} {
		if p.ValidateData(invalid) == nil {
			t.Errorf("accepted invalid Data: %v", invalid)
		}
	}
}

func TestLoadSourcesConcurrentUse(t *testing.T) {
	p := policy(t)
	command := name(t, "/command")
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 25 {
				if _, err := p.Resolve(command); err != nil {
					t.Error(err)
				}
				out, err := p.Generate(command, []byte(`{"target":"dock"}`))
				if err != nil {
					t.Error(err)
					return
				}
				if err := p.Validate(command, out); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
}
