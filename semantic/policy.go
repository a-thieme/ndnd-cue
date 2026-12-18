// Package semantic loads CUE payload contexts and maps full NDN names to them.
package semantic

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"
	cueerrors "cuelang.org/go/cue/errors"
	"github.com/named-data/ndnd/std/encoding"
)

var messageName = regexp.MustCompile(`^#[A-Za-z][A-Za-z0-9_]*$`)

type contextDef struct {
	source string
	name   encoding.Name
	value  cue.Value // the whole context; messages are its top-level definitions
}

type ruleComponent struct {
	wildcard bool
	literal  encoding.Component
}

type rule struct {
	pattern  string
	dataName []ruleComponent
	context  encoding.Name
	message  string // definition name inside the context, e.g. "#CarrierTask"
	payload  cue.Value
}

// Policy maps each matching name to a context and a message definition.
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
// from go:embed. Each context declares its own name and its message definitions.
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
	rules, err := parsePolicyRules(runtime, policy.path, policy.body)
	if err != nil {
		return nil, err
	}
	p := &Policy{runtime: runtime, rules: rules}
	for _, src := range contexts {
		def, err := loadContext(runtime, src.path, src.body)
		if err != nil {
			// CUE can report a conflict at the document level before a
			// definition can be looked up (even before name is available).
			path := cueerrors.Path(err)
			for i, r := range rules {
				if len(path) > 0 && path[0] == r.message && (def.name.Equal(r.context) || len(contexts) == 1) {
					return nil, fmt.Errorf("semantic: policy %s rule %d: message %s is invalid: %w", policy.path, i+1, r.message, err)
				}
			}
			return nil, err
		}
		for _, existing := range p.contexts {
			if existing.name.Equal(def.name) {
				return nil, fmt.Errorf("semantic: duplicate context name %q in %s", def.name.String(), src.path)
			}
		}
		p.contexts = append(p.contexts, def)
	}
	if err := p.bindMessages(policy.path); err != nil {
		return nil, err
	}
	return p, nil
}

func loadContext(runtime *cue.Context, path string, source []byte) (contextDef, error) {
	value := runtime.CompileBytes(source, cue.Filename(path))
	nameValue := value.LookupPath(cue.ParsePath("name"))
	if !nameValue.Exists() {
		if err := value.Err(); err != nil {
			return contextDef{}, fmt.Errorf("semantic: compile context %s: %w", path, err)
		}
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

	if err := value.Err(); err != nil {
		return contextDef{name: name}, fmt.Errorf("semantic: compile context %s: %w", path, err)
	}
	return contextDef{name: name, value: value, source: string(source)}, nil
}

// Rule preserves the original policy pattern, including escaped literals.
type Rule struct {
	DataName string `json:"data_name"`
	Context  string `json:"context"`
	Message  string `json:"message"`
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
		rules[i] = Rule{r.pattern, r.context.String(), r.message}
	}
	return rules
}

func parsePolicyRules(runtime *cue.Context, path string, source []byte) ([]rule, error) {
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

	var rules []rule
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
		message, err := ruleStringField(ruleValue, "message")
		if err != nil {
			return nil, fmt.Errorf("semantic: policy %s rule %d: %w", path, count, err)
		}
		if !messageName.MatchString(message) {
			return nil, fmt.Errorf("semantic: policy %s rule %d has invalid message %q: want a definition name such as #Task", path, count, message)
		}

		dataName, err := parseDataName(dataNameText)
		if err != nil {
			return nil, fmt.Errorf("semantic: policy %s rule %d: %w", path, count, err)
		}
		context, err := encoding.NameFromStr(contextText)
		if err != nil {
			return nil, fmt.Errorf("semantic: policy %s rule %d has invalid context name %q: %w", path, count, contextText, err)
		}

		for i := range rules {
			if namesOverlap(rules[i].dataName, dataName) {
				return nil, fmt.Errorf("semantic: policy %s rule %d overlaps rule %d", path, count, i+1)
			}
		}
		rules = append(rules, rule{pattern: dataNameText, dataName: dataName, context: context, message: message})
	}
	if count == 0 {
		return nil, fmt.Errorf("semantic: policy %s has no rules", path)
	}
	return rules, nil
}

func (p *Policy) bindMessages(path string) error {
	for i, parsed := range p.rules {
		context, ok := p.findContext(parsed.context)
		if !ok {
			return fmt.Errorf("semantic: policy %s rule %d references unknown context %q", path, i+1, parsed.context.String())
		}
		payload := context.value.LookupPath(cue.ParsePath(parsed.message))
		if !payload.Exists() {
			return fmt.Errorf("semantic: policy %s rule %d: context %q has no message %s", path, i+1, context.name.String(), parsed.message)
		}
		// Validate ignores incomplete errors: a message whose `if skill == ...`
		// guards await the document is incomplete (kind bottom) until unified.
		if err := payload.Validate(); err != nil {
			return fmt.Errorf("semantic: policy %s rule %d: message %s is invalid: %w", path, i+1, parsed.message, err)
		}
		if kind := payload.IncompleteKind(); kind != cue.StructKind && kind != cue.BottomKind {
			return fmt.Errorf("semantic: policy %s rule %d: message %s must be a struct", path, i+1, parsed.message)
		}
		p.rules[i].payload = payload
	}
	return nil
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
		if label != "data_name" && label != "context" && label != "message" {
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
	context, _, err := p.ResolveMessage(name)
	return context, err
}

// ResolveMessage returns the context name and message definition (for example
// "#CarrierTask") for exactly one full-length matching rule.
func (p *Policy) ResolveMessage(name encoding.Name) (encoding.Name, string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	matched, err := p.resolveLocked(name)
	if err != nil {
		return nil, "", err
	}
	return p.rules[matched].context.Clone(), p.rules[matched].message, nil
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
