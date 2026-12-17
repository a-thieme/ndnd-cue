// Package semantic loads CUE payload contexts and maps full NDN names to them.
package semantic

import (
	"fmt"
	"os"
	"strings"
	"sync"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"
	"github.com/named-data/ndnd/std/encoding"
)

type contextDef struct {
	source  string
	name    encoding.Name
	payload cue.Value
}

type ruleComponent struct {
	wildcard bool
	literal  encoding.Component
}

type rule struct {
	pattern  string
	dataName []ruleComponent
	context  encoding.Name
	payload  cue.Value
}

// Policy is an immutable name-to-context mapping with loaded CUE schemas.
// It is safe for concurrent use; CUE runtime calls are serialized internally.
type Policy struct {
	mu       sync.Mutex
	runtime  *cue.Context
	contexts []contextDef
	rules    []rule
}

// Load reads standalone context CUE files and one application policy CUE file.
func Load(contextPaths []string, policyPath string) (*Policy, error) {
	contexts := make([]source, len(contextPaths))
	for i, path := range contextPaths {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("semantic: read context %s: %w", path, err)
		}
		contexts[i] = source{path, b}
	}
	b, err := os.ReadFile(policyPath)
	if err != nil {
		return nil, fmt.Errorf("semantic: read policy %s: %w", policyPath, err)
	}
	return compile(contexts, source{policyPath, b})
}

// LoadSources compiles standalone CUE documents from memory, for example
// from go:embed. Each context declares its own name and #Payload.
func LoadSources(contexts [][]byte, policy []byte) (*Policy, error) {
	sources := make([]source, len(contexts))
	for i, b := range contexts {
		sources[i] = source{fmt.Sprintf("context-%d.cue", i+1), b}
	}
	return compile(sources, source{"policy.cue", policy})
}

type source struct {
	path string
	body []byte
}

func compile(contexts []source, policy source) (*Policy, error) {
	if len(contexts) == 0 {
		return nil, fmt.Errorf("semantic: at least one context file is required")
	}
	runtime := cuecontext.New()
	p := &Policy{runtime: runtime}
	for _, src := range contexts {
		def, err := loadContext(runtime, src.path, src.body)
		if err != nil {
			return nil, err
		}
		for _, existing := range p.contexts {
			if existing.name.Equal(def.name) {
				return nil, fmt.Errorf("semantic: duplicate context name %q in %s", def.name.String(), src.path)
			}
		}
		p.contexts = append(p.contexts, def)
	}
	if err := p.loadPolicy(policy.path, policy.body); err != nil {
		return nil, err
	}
	return p, nil
}

func loadContext(runtime *cue.Context, path string, source []byte) (contextDef, error) {
	value := runtime.CompileBytes(source, cue.Filename(path))
	if err := value.Err(); err != nil {
		return contextDef{}, fmt.Errorf("semantic: compile context %s: %w", path, err)
	}

	nameValue := value.LookupPath(cue.ParsePath("name"))
	if !nameValue.Exists() {
		return contextDef{}, fmt.Errorf("semantic: context %s has no name field", path)
	}
	nameText, err := nameValue.String()
	if err != nil {
		return contextDef{}, fmt.Errorf("semantic: context %s name must be a string: %w", path, err)
	}
	name, err := encoding.NameFromStr(nameText)
	if err != nil {
		return contextDef{}, fmt.Errorf("semantic: context %s has invalid name %q: %w", path, nameText, err)
	}

	payload := value.LookupPath(cue.ParsePath("#Payload"))
	if !payload.Exists() {
		return contextDef{}, fmt.Errorf("semantic: context %s has no #Payload definition", path)
	}
	if err := payload.Err(); err != nil {
		return contextDef{}, fmt.Errorf("semantic: context %s has invalid #Payload: %w", path, err)
	}
	if payload.IncompleteKind() != cue.StructKind {
		return contextDef{}, fmt.Errorf("semantic: context %s #Payload must be a struct or union of structs", path)
	}

	return contextDef{name: name, payload: payload, source: string(source)}, nil
}

// Rule preserves the original policy pattern, including escaped literals.
type Rule struct {
	DataName string `json:"data_name"`
	Context  string `json:"context"`
}

// Sources returns the exact context documents keyed by canonical name.
func (p *Policy) Sources() map[string]string {
	sources := make(map[string]string, len(p.contexts))
	for _, def := range p.contexts {
		sources[def.name.String()] = def.source
	}
	return sources
}

// Rules returns a copy of the rules in policy order.
func (p *Policy) Rules() []Rule {
	rules := make([]Rule, len(p.rules))
	for i, r := range p.rules {
		rules[i] = Rule{r.pattern, r.context.String()}
	}
	return rules
}

type parsedRule struct {
	pattern     string
	dataName    []ruleComponent
	contextName encoding.Name
}

func parsePolicyRules(runtime *cue.Context, path string, source []byte) ([]parsedRule, error) {
	value := runtime.CompileBytes(source, cue.Filename(path))
	if err := value.Err(); err != nil {
		return nil, fmt.Errorf("semantic: compile policy %s: %w", path, err)
	}

	rulesValue := value.LookupPath(cue.ParsePath("rules"))
	if !rulesValue.Exists() {
		return nil, fmt.Errorf("semantic: policy %s has no rules list", path)
	}
	if rulesValue.IncompleteKind() != cue.ListKind {
		return nil, fmt.Errorf("semantic: policy %s rules must be a list", path)
	}
	iter, err := rulesValue.List()
	if err != nil {
		return nil, fmt.Errorf("semantic: policy %s rules must be a list: %w", path, err)
	}

	var rules []parsedRule
	count := 0
	for iter.Next() {
		count++
		ruleValue := iter.Value()
		if ruleValue.IncompleteKind() != cue.StructKind {
			return nil, fmt.Errorf("semantic: policy %s rule %d must be a struct", path, count)
		}
		if err := checkRuleFields(ruleValue); err != nil {
			return nil, fmt.Errorf("semantic: policy %s rule %d: %w", path, count, err)
		}
		dataNameText, err := ruleStringField(ruleValue, "data_name")
		if err != nil {
			return nil, fmt.Errorf("semantic: policy %s rule %d: %w", path, count, err)
		}
		contextText, err := ruleStringField(ruleValue, "context")
		if err != nil {
			return nil, fmt.Errorf("semantic: policy %s rule %d: %w", path, count, err)
		}

		dataName, err := parseDataName(dataNameText)
		if err != nil {
			return nil, fmt.Errorf("semantic: policy %s rule %d: %w", path, count, err)
		}
		contextName, err := encoding.NameFromStr(contextText)
		if err != nil {
			return nil, fmt.Errorf("semantic: policy %s rule %d has invalid context name %q: %w", path, count, contextText, err)
		}

		for i := range rules {
			if namesOverlap(rules[i].dataName, dataName) {
				return nil, fmt.Errorf("semantic: policy %s rule %d overlaps rule %d", path, count, i+1)
			}
		}
		rules = append(rules, parsedRule{pattern: dataNameText, dataName: dataName, contextName: contextName})
	}
	if count == 0 {
		return nil, fmt.Errorf("semantic: policy %s has no rules", path)
	}
	return rules, nil
}

func (p *Policy) loadPolicy(path string, source []byte) error {
	rules, err := parsePolicyRules(p.runtime, path, source)
	if err != nil {
		return err
	}
	for i, parsed := range rules {
		context, ok := p.findContext(parsed.contextName)
		if !ok {
			return fmt.Errorf("semantic: policy %s rule %d references unknown context %q", path, i+1, parsed.contextName.String())
		}
		p.rules = append(p.rules, rule{
			pattern:  parsed.pattern,
			dataName: parsed.dataName,
			context:  context.name,
			payload:  context.payload,
		})
	}
	return nil
}

// ContextName validates one standalone context CUE source and returns its
// declared NDN name.
func ContextName(source []byte) (encoding.Name, error) {
	def, err := loadContext(cuecontext.New(), "context.cue", source)
	if err != nil {
		return nil, err
	}
	return def.name.Clone(), nil
}

// PolicyContexts returns the distinct context names referenced by an
// application policy CUE source, in first-appearance order.
func PolicyContexts(source []byte) ([]encoding.Name, error) {
	rules, err := parsePolicyRules(cuecontext.New(), "policy.cue", source)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	var names []encoding.Name
	for _, parsed := range rules {
		key := parsed.contextName.TlvStr()
		if seen[key] {
			continue
		}
		seen[key] = true
		names = append(names, parsed.contextName.Clone())
	}
	return names, nil
}

func checkRuleFields(value cue.Value) error {
	iter, err := value.Fields(cue.Optional(true))
	if err != nil {
		return err
	}
	for iter.Next() {
		selector := iter.Selector()
		if selector.IsDefinition() {
			continue
		}
		if selector.LabelType() == cue.HiddenLabel || selector.LabelType() == cue.HiddenDefinitionLabel {
			continue
		}
		if selector.LabelType() != cue.StringLabel || selector.ConstraintType() == cue.PatternConstraint {
			return fmt.Errorf("unsupported rule field %q", selector.String())
		}
		label := selector.Unquoted()
		if label != "data_name" && label != "context" {
			return fmt.Errorf("unknown field %q", label)
		}
		if selector.ConstraintType() == cue.OptionalConstraint {
			return fmt.Errorf("field %q must not be optional", label)
		}
	}
	return nil
}

func ruleStringField(value cue.Value, name string) (string, error) {
	field := value.LookupPath(cue.ParsePath(name))
	if !field.Exists() {
		return "", fmt.Errorf("missing %s field", name)
	}
	text, err := field.String()
	if err != nil {
		return "", fmt.Errorf("%s field must be a concrete string: %w", name, err)
	}
	return text, nil
}

func (p *Policy) findContext(name encoding.Name) (contextDef, bool) {
	for _, def := range p.contexts {
		if def.name.Equal(name) {
			return def, true
		}
	}
	return contextDef{}, false
}

func parseDataName(text string) ([]ruleComponent, error) {
	if text == "" || text[0] != '/' {
		return nil, fmt.Errorf("data_name %q must be an absolute NDN name", text)
	}
	parts := strings.Split(text, "/")[1:]
	if len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}

	components := make([]ruleComponent, len(parts))
	for i, part := range parts {
		// Recognize only a raw component, before decoding %5F or a typed value.
		if part == "_" {
			components[i].wildcard = true
			continue
		}
		if strings.HasPrefix(part, "=") {
			return nil, fmt.Errorf("missing component type in data_name %q", text)
		}
		component, err := encoding.ComponentFromStr(part)
		if err != nil {
			return nil, fmt.Errorf("invalid data_name component %q: %w", part, err)
		}
		components[i].literal = component
	}
	return components, nil
}

func namesOverlap(left, right []ruleComponent) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if !left[i].compatible(right[i]) {
			return false
		}
	}
	return true
}

func (p ruleComponent) compatible(other ruleComponent) bool {
	if p.wildcard || other.wildcard {
		return true
	}
	return p.literal.Equal(other.literal)
}

func (p ruleComponent) matches(component encoding.Component) bool {
	return p.wildcard || p.literal.Equal(component)
}

func ruleMatches(dataName []ruleComponent, name encoding.Name) bool {
	if len(dataName) != len(name) {
		return false
	}
	for i := range dataName {
		if !dataName[i].matches(name[i]) {
			return false
		}
	}
	return true
}

// Resolve returns the context name for exactly one full-length matching rule.
func (p *Policy) Resolve(name encoding.Name) (encoding.Name, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	matched, err := p.resolveLocked(name)
	if err != nil {
		return nil, err
	}
	return p.rules[matched].context.Clone(), nil
}

func (p *Policy) resolveLocked(name encoding.Name) (int, error) {
	matched := -1
	for i := range p.rules {
		if !ruleMatches(p.rules[i].dataName, name) {
			continue
		}
		if matched >= 0 {
			return -1, fmt.Errorf("semantic: ambiguous policy match for %q", name.String())
		}
		matched = i
	}
	if matched < 0 {
		return -1, fmt.Errorf("semantic: no policy rule matches %q", name.String())
	}
	return matched, nil
}
