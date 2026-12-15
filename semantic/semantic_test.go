package semantic_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/named-data/ndnd/std/encoding"
	"github.com/named-data/ndnd/std/ndn"
	"github.com/named-data/ndnd/std/types/optional"

	"ndnd-cue/semantic"
)

func testdataPath(name string) string {
	return filepath.Join("testdata", name)
}

func loadValidPolicy(t *testing.T) *semantic.Policy {
	t.Helper()
	p, err := semantic.Load(
		[]string{
			testdataPath("robots.cue"),
			testdataPath("drones.cue"),
			testdataPath("status.cue"),
		},
		testdataPath("policy.cue"),
	)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return p
}

func mustName(t *testing.T, text string) encoding.Name {
	t.Helper()
	name, err := encoding.NameFromStr(text)
	if err != nil {
		t.Fatalf("NameFromStr(%q): %v", text, err)
	}
	return name
}

func generateMap(t *testing.T, p *semantic.Policy, name encoding.Name, seed []byte) map[string]any {
	t.Helper()
	out, err := p.Generate(name, seed)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	var obj map[string]any
	if err := json.Unmarshal(out, &obj); err != nil {
		t.Fatalf("generated payload is not a JSON object: %v (%s)", err, out)
	}
	return obj
}

func TestResolveLiteralsWildcardAndTypedNames(t *testing.T) {
	p := loadValidPolicy(t)
	robots := mustName(t, "/semantic-context/robots/v=1")
	drones := mustName(t, "/semantic-context/drones/v=2")

	if got := mustName(t, "/semantic-context/drones/v=2"); got.At(-1).NumberVal() != 2 || !got.At(-1).IsVersion() {
		t.Fatalf("fixture context is not a typed version: %v", got)
	}

	matches := []struct {
		name string
		want encoding.Name
	}{
		{"/a/command", robots},
		{"/sim/robots/r1/telemetry", robots},
		{"/sim/robots/v=9/telemetry", robots},
		{"/sim/drones/d1/dispatch", drones},
		{"/escape/%2A", mustName(t, "/semantic-context/status/v=1")},
		{"/typed/v=1", mustName(t, "/semantic-context/status/v=1")},
	}
	for _, tc := range matches {
		got, err := p.Resolve(mustName(t, tc.name))
		if err != nil {
			t.Errorf("Resolve(%q): %v", tc.name, err)
			continue
		}
		if !got.Equal(tc.want) {
			t.Errorf("Resolve(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}

	typed := mustName(t, "/typed/v=1")
	if !typed.At(-1).IsVersion() {
		t.Fatalf("/typed/v=1 did not parse as a typed version component: %v", typed)
	}
	genericVersion := mustName(t, "/typed").Append(encoding.NewGenericComponent("v=1"))
	if _, err := p.Resolve(genericVersion); err == nil {
		t.Error("generic v=1 component matched a typed version rule")
	}

	nonMatches := []string{
		"/a/other",
		"/a/command/extra",
		"/sim/robots/r1",
		"/sim/robots/r1/extra/telemetry",
		"/escape/x",
		"/sim/drones/d1/telemetry",
	}
	for _, text := range nonMatches {
		if _, err := p.Resolve(mustName(t, text)); err == nil {
			t.Errorf("Resolve(%q) unexpectedly matched", text)
		}
	}
}

func TestLiteralUnderscore(t *testing.T) {
	path := writeTempFile(t, t.TempDir(), "policy.cue", `rules: [
		{data_name: "/literal/%5F", context: "/semantic-context/status/v=1"},
		{data_name: "/wild/_", context: "/semantic-context/status/v=1"},
	]`)
	p, err := semantic.Load([]string{testdataPath("status.cue")}, path)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"/literal/_", "/wild/_", "/wild/v=2"} {
		if _, err := p.Resolve(mustName(t, name)); err != nil {
			t.Errorf("Resolve(%q): %v", name, err)
		}
	}
	for _, name := range []string{"/literal/other", "/literal/32=_", "/wild/a/b"} {
		if _, err := p.Resolve(mustName(t, name)); err == nil {
			t.Errorf("Resolve(%q) unexpectedly matched", name)
		}
	}
}

func TestLoadRejectsInvalidPolicies(t *testing.T) {
	validContext := `name: "/context/v=1"
#Payload: {kind: "x"}
`
	validPolicy := `rules: [{data_name: "/a", context: "/context/v=1"}]
`

	tests := []struct {
		name     string
		contexts map[string]string
		policy   string
	}{
		{
			name:     "overlap wildcard and literal",
			contexts: map[string]string{"ctx.cue": validContext},
			policy: `rules: [
	{data_name: "/a/_", context: "/context/v=1"},
	{data_name: "/a/b", context: "/context/v=1"},
]
`,
		},
		{
			name:     "duplicate rule",
			contexts: map[string]string{"ctx.cue": validContext},
			policy: `rules: [
	{data_name: "/a", context: "/context/v=1"},
	{data_name: "/a", context: "/context/v=1"},
]
`,
		},
		{
			name: "duplicate context",
			contexts: map[string]string{
				"one.cue": validContext,
				"two.cue": validContext,
			},
			policy: validPolicy,
		},
		{
			name:     "unknown context",
			contexts: map[string]string{"ctx.cue": validContext},
			policy: `rules: [{data_name: "/a", context: "/missing/v=1"}]
`,
		},
		{
			name:     "empty rules",
			contexts: map[string]string{"ctx.cue": validContext},
			policy: `rules: []
`,
		},
		{
			name:     "missing rules",
			contexts: map[string]string{"ctx.cue": validContext},
			policy: `other: 1
`,
		},
		{
			name:     "malformed data_name",
			contexts: map[string]string{"ctx.cue": validContext},
			policy: `rules: [{data_name: "/a/%ZZ", context: "/context/v=1"}]
`,
		},
		{
			name:     "non absolute data_name",
			contexts: map[string]string{"ctx.cue": validContext},
			policy: `rules: [{data_name: "a/b", context: "/context/v=1"}]
`,
		},
		{
			name:     "missing rule field",
			contexts: map[string]string{"ctx.cue": validContext},
			policy: `rules: [{data_name: "/a"}]
`,
		},
		{
			name:     "non string rule field",
			contexts: map[string]string{"ctx.cue": validContext},
			policy: `rules: [{data_name: 1, context: "/context/v=1"}]
`,
		},
		{
			name:     "extra rule field",
			contexts: map[string]string{"ctx.cue": validContext},
			policy: `rules: [{data_name: "/a", context: "/context/v=1", extra: true}]
`,
		},
		{
			name:     "missing payload",
			contexts: map[string]string{"ctx.cue": `name: "/context/v=1"`},
			policy:   validPolicy,
		},
		{
			name: "non struct payload",
			contexts: map[string]string{"ctx.cue": `name: "/context/v=1"
#Payload: "not-a-struct"
`},
			policy: validPolicy,
		},
		{
			name: "malformed context name",
			contexts: map[string]string{"ctx.cue": `name: "/context/%ZZ"
#Payload: {kind: "x"}
`},
			policy: validPolicy,
		},
		{
			name: "malformed cue",
			contexts: map[string]string{"ctx.cue": `name: "/context/v=1"
#Payload: {
`},
			policy: validPolicy,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			var contextPaths []string
			for filename, content := range tc.contexts {
				contextPaths = append(contextPaths, writeTempFile(t, dir, filename, content))
			}
			policyPath := writeTempFile(t, dir, "policy.cue", tc.policy)
			if _, err := semantic.Load(contextPaths, policyPath); err == nil {
				t.Fatal("Load unexpectedly succeeded")
			}
		})
	}

	t.Run("missing files", func(t *testing.T) {
		dir := t.TempDir()
		ctxPath := writeTempFile(t, dir, "ctx.cue", validContext)
		if _, err := semantic.Load([]string{ctxPath}, filepath.Join(dir, "missing.cue")); err == nil {
			t.Fatal("Load unexpectedly succeeded with missing policy file")
		}
		if _, err := semantic.Load([]string{filepath.Join(dir, "missing.cue")}, writeTempFile(t, dir, "policy.cue", validPolicy)); err == nil {
			t.Fatal("Load unexpectedly succeeded with missing context file")
		}
	})
}

func writeTempFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

func TestGenerateFillsDefaultsAndLiterals(t *testing.T) {
	p := loadValidPolicy(t)
	command := mustName(t, "/a/command")
	status := mustName(t, "/a/status")

	obj := generateMap(t, p, status, nil)
	if obj["kind"] != "heartbeat" || obj["mode"] != "safe" {
		t.Fatalf("nil seed status = %#v", obj)
	}

	obj = generateMap(t, p, command, []byte(`{"target":"dock"}`))
	if obj["kind"] != "command" || obj["mode"] != "safe" || obj["target"] != "dock" {
		t.Fatalf("generated command = %#v", obj)
	}
	if _, exists := obj["speed"]; exists {
		t.Fatalf("optional speed was unexpectedly generated: %#v", obj)
	}
	if _, exists := obj["tag"]; exists {
		t.Fatalf("optional default tag was unexpectedly generated: %#v", obj)
	}

	obj = generateMap(t, p, command, []byte(`{"target":"dock","speed":2,"nested":{"value":7}}`))
	if obj["kind"] != "command" || obj["mode"] != "safe" || obj["target"] != "dock" || obj["speed"] != float64(2) {
		t.Fatalf("generated command = %#v", obj)
	}
	nested, ok := obj["nested"].(map[string]any)
	if !ok {
		t.Fatalf("nested = %#v", obj["nested"])
	}
	if nested["note"] != "n" || nested["value"] != float64(7) {
		t.Fatalf("generated nested = %#v", nested)
	}

	obj = generateMap(t, p, command, []byte(`{"target":"dock","waypoints":[{"x":9}]}`))
	waypoints, ok := obj["waypoints"].([]any)
	if !ok || len(waypoints) != 1 {
		t.Fatalf("generated waypoints = %#v", obj["waypoints"])
	}
	waypoint, ok := waypoints[0].(map[string]any)
	if !ok || waypoint["note"] != "wp" || waypoint["x"] != float64(9) {
		t.Fatalf("generated waypoint = %#v", waypoints[0])
	}

	unionName := mustName(t, "/sim/drones/d1/dispatch")
	obj = generateMap(t, p, unionName, []byte(`{"kind":"dispatch","drone":"d1","x":3}`))
	if obj["kind"] != "dispatch" || obj["drone"] != "d1" || obj["x"] != float64(3) {
		t.Fatalf("generated union dispatch = %#v", obj)
	}
	obj = generateMap(t, p, unionName, []byte(`{"kind":"inventory","drone":"d1","bin":"b7"}`))
	if obj["kind"] != "inventory" || obj["bin"] != "b7" {
		t.Fatalf("generated union inventory = %#v", obj)
	}

	// Generation may supply the branch literal, even though receive validation
	// requires the sender to have supplied it.
	obj = generateMap(t, p, unionName, []byte(`{"drone":"d1","x":3}`))
	if obj["kind"] != "dispatch" {
		t.Fatalf("generated union without kind = %#v", obj)
	}
}

func TestGenerateRejectsInvalidSeeds(t *testing.T) {
	p := loadValidPolicy(t)
	command := mustName(t, "/a/command")
	unionName := mustName(t, "/sim/drones/d1/dispatch")

	tests := []struct {
		name string
		seed []byte
	}{
		{"nil with missing required", nil},
		{"missing required", []byte(`{"kind":"command","mode":"safe"}`)},
		{"wrong literal", []byte(`{"kind":"other","target":"dock"}`)},
		{"wrong type", []byte(`{"target":1}`)},
		{"unknown field", []byte(`{"target":"dock","unknown":true}`)},
		{"malformed JSON", []byte(`{"target":`)},
		{"duplicate key", []byte(`{"target":"a","target":"b"}`)},
		{"duplicate nested key", []byte(`{"target":"dock","nested":{"value":1,"value":2}}`)},
		{"non object", []byte(`["target"]`)},
		{"empty non-nil", []byte(``)},
		{"invalid UTF-8", []byte{'{', '"', 'a', '"', ':', '"', 0xff, '"', '}'}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			name := command
			seed := tc.seed
			if tc.name == "nil with missing required" || tc.name == "missing required" || tc.name == "wrong literal" || tc.name == "wrong type" || tc.name == "unknown field" {
				// These are already command cases.
			}
			if _, err := p.Generate(name, seed); err == nil {
				t.Fatal("Generate unexpectedly succeeded")
			}
		})
	}

	t.Run("union missing branch field", func(t *testing.T) {
		if _, err := p.Generate(unionName, []byte(`{"kind":"dispatch","drone":"d1"}`)); err == nil {
			t.Fatal("Generate unexpectedly succeeded")
		}
		if _, err := p.Generate(unionName, []byte(`{"kind":"dispatch","drone":"d1","x":3,"bin":"b"}`)); err == nil {
			t.Fatal("Generate unexpectedly succeeded")
		}
	})
}

func TestValidateChecksActualPayload(t *testing.T) {
	p := loadValidPolicy(t)
	command := mustName(t, "/a/command")
	status := mustName(t, "/a/status")
	valid := []struct {
		name    string
		payload string
	}{
		{"/a/command", `{"kind":"command","mode":"safe","target":"dock"}`},
		{"/a/command", `{"kind":"command","mode":"fast","target":"dock","speed":3}`},
		{"/a/command", `{"kind":"command","mode":"safe","target":"dock","nested":{"note":"n","value":4}}`},
		{"/a/command", `{"kind":"command","mode":"safe","target":"dock","tag":"custom"}`},
		{"/a/command", `{"kind":"command","mode":"safe","target":"dock","waypoints":[]}`},
		{"/a/command", `{"kind":"command","mode":"safe","target":"dock","waypoints":[{"note":"wp","x":1}]}`},
		{"/a/status", `{"kind":"heartbeat","mode":"safe"}`},
		{"/sim/drones/d1/dispatch", `{"kind":"dispatch","drone":"d1","x":3}`},
		{"/sim/drones/d1/dispatch", `{"kind":"inventory","drone":"d1","bin":"b7"}`},
	}
	for _, tc := range valid {
		if err := p.Validate(mustName(t, tc.name), []byte(tc.payload)); err != nil {
			t.Errorf("Validate(%s, %s): %v", tc.name, tc.payload, err)
		}
	}

	invalid := []struct {
		name    string
		payload string
	}{
		{"/a/command", `{"mode":"safe","target":"dock"}`},                                 // literal supplied only by schema
		{"/a/command", `{"kind":"command","target":"dock"}`},                              // regular default missing
		{"/a/command", `{"kind":"command","mode":"safe"}`},                                // required field missing
		{"/a/command", `{"kind":"wrong","mode":"safe","target":"dock"}`},                  // wrong literal
		{"/a/command", `{"kind":"command","mode":"safe","target":"dock","x":1}`},          // unknown field
		{"/a/command", `{"kind":"command","mode":"safe","target":"dock","speed":"fast"}`}, // wrong optional type
		{"/a/command", `{"kind":"command","mode":"safe","target":"dock","nested":{"value":1}}`},
		{"/a/command", `{"kind":"command","mode":"safe","target":"dock","nested":{"note":"n"}}`},
		{"/a/command", `{"kind":"command","mode":"safe","target":"dock","nested":{"note":"n","value":1,"z":2}}`},
		{"/a/command", `{"kind":"command","mode":"safe","target":"dock","waypoints":[{"note":"wp","x":1,"z":2}]}`},
		{"/a/command", `{"kind":"command","mode":"safe","target":"dock","waypoints":[{"x":1}]}`},
		{"/a/command", `{"kind":"command","mode":"safe","target":"dock","target":"other"}`},
		{"/a/command", `{"kind":"command","mode":"safe","target":"dock"} trailing`},
		{"/a/command", `{"kind":"command","mode":"safe","target":"dock","nested":{"value":1,"value":2}}`},
		{"/a/command", `[]`},
		{"/a/command", ``},
		{"/a/command", string([]byte{'{', '"', 'k', '"', ':', '"', 0xff, '"', '}'})},
		{"/sim/drones/d1/dispatch", `{"kind":"dispatch","drone":"d1"}`},
		{"/sim/drones/d1/dispatch", `{"drone":"d1","x":3}`},
		{"/sim/drones/d1/dispatch", `{"kind":"dispatch","drone":"d1","x":3,"bin":"b"}`},
	}
	for _, tc := range invalid {
		if err := p.Validate(mustName(t, tc.name), []byte(tc.payload)); err == nil {
			t.Errorf("Validate(%s, %s) unexpectedly succeeded", tc.name, tc.payload)
		}
	}

	// Optional absent and valid generated output are accepted.
	if err := p.Validate(command, []byte(`{"kind":"command","mode":"safe","target":"dock"}`)); err != nil {
		t.Errorf("Validate minimal command: %v", err)
	}
	out, err := p.Generate(command, []byte(`{"target":"dock"}`))
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if err := p.Validate(command, out); err != nil {
		t.Errorf("generated output does not validate: %v", err)
	}
	if err := p.Validate(status, []byte(`{"kind":"heartbeat","mode":"safe"}`)); err != nil {
		t.Errorf("Validate status: %v", err)
	}

}

type fakeData struct {
	name    encoding.Name
	content []byte
}

func (d fakeData) Name() encoding.Name { return d.name }
func (d fakeData) ContentType() optional.Optional[ndn.ContentType] {
	return optional.Optional[ndn.ContentType]{}
}
func (d fakeData) Freshness() optional.Optional[time.Duration] {
	return optional.Optional[time.Duration]{}
}
func (d fakeData) FinalBlockID() optional.Optional[encoding.Component] {
	return optional.Optional[encoding.Component]{}
}
func (d fakeData) Content() encoding.Wire     { return encoding.Wire{d.content} }
func (d fakeData) Signature() ndn.Signature   { return nil }
func (d fakeData) CrossSchema() encoding.Wire { return nil }

func TestValidateDataUsesReceivedNameAndContent(t *testing.T) {
	p := loadValidPolicy(t)
	command := mustName(t, "/a/command")
	valid := []byte(`{"kind":"command","mode":"safe","target":"dock"}`)

	if err := p.ValidateData(fakeData{name: command, content: valid}); err != nil {
		t.Fatalf("ValidateData valid: %v", err)
	}
	if err := p.ValidateData(fakeData{name: command, content: []byte(`{"target":"dock"}`)}); err == nil {
		t.Fatal("ValidateData accepted invalid content")
	}
	otherName := mustName(t, "/not/mapped")
	if err := p.ValidateData(fakeData{name: otherName, content: valid}); err == nil {
		t.Fatal("ValidateData accepted an unmapped received name")
	}
	robots := mustName(t, "/sim/robots/r1/telemetry")
	if err := p.ValidateData(fakeData{name: robots, content: valid}); err != nil {
		t.Fatalf("ValidateData wildcard name: %v", err)
	}
	if err := p.ValidateData(nil); err == nil {
		t.Fatal("ValidateData accepted nil data")
	}
}

func TestConcurrentUse(t *testing.T) {
	p := loadValidPolicy(t)
	command := mustName(t, "/a/command")
	payload := []byte(`{"kind":"command","mode":"safe","target":"dock"}`)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				if _, err := p.Resolve(command); err != nil {
					errs <- err
					return
				}
				if err := p.Validate(command, payload); err != nil {
					errs <- err
					return
				}
				if _, err := p.Generate(command, []byte(`{"target":"dock"}`)); err != nil {
					errs <- err
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("concurrent use: %v", err)
	}
}
