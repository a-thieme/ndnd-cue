package semantic

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"unicode/utf8"

	"cuelang.org/go/cue"
	"github.com/named-data/ndnd/std/encoding"
	"github.com/named-data/ndnd/std/ndn"
)

// Generate unifies a partial JSON object with the context payload schema and
// returns a concrete JSON object. A nil seed is treated as an empty object.
func (p *Policy) Generate(name encoding.Name, input []byte) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	matched, err := p.resolveLocked(name)
	if err != nil {
		return nil, err
	}
	if input == nil {
		input = []byte("{}")
	}
	dataValue, _, err := p.compileJSONObject(input)
	if err != nil {
		return nil, fmt.Errorf("semantic: invalid seed payload: %w", err)
	}

	schema := p.rules[matched].payload
	unified := schema.Unify(dataValue)
	if err := unified.Err(); err != nil {
		return nil, fmt.Errorf("semantic: seed payload is inconsistent with schema: %w", err)
	}
	if err := unified.Validate(cue.Concrete(true)); err != nil {
		return nil, fmt.Errorf("semantic: generated payload is incomplete: %w", err)
	}
	output, err := unified.MarshalJSON()
	if err != nil {
		return nil, fmt.Errorf("semantic: export generated payload: %w", err)
	}
	if err := p.validateWithSchemaLocked(schema, output); err != nil {
		return nil, fmt.Errorf("semantic: generated payload failed receive validation: %w", err)
	}
	return output, nil
}

// Validate checks a received JSON object against the rule matching name.
func (p *Policy) Validate(name encoding.Name, payload []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	matched, err := p.resolveLocked(name)
	if err != nil {
		return err
	}
	return p.validateWithSchemaLocked(p.rules[matched].payload, payload)
}

// ValidateData validates the content of a received Data packet using its
// received Name and Content.
func (p *Policy) ValidateData(data ndn.Data) error {
	if data == nil {
		return fmt.Errorf("semantic: nil Data")
	}
	return p.Validate(data.Name(), data.Content().Join())
}

// InvalidJSON distinguishes receive-side JSON errors from schema failures.
type InvalidJSON struct{ Err error }

func (e *InvalidJSON) Error() string { return "semantic: invalid payload JSON: " + e.Err.Error() }
func (e *InvalidJSON) Unwrap() error { return e.Err }

func (p *Policy) validateWithSchemaLocked(schema cue.Value, payload []byte) error {
	dataValue, raw, err := p.compileJSONObject(payload)
	if err != nil {
		return &InvalidJSON{Err: err}
	}
	unified := schema.Unify(dataValue)
	if err := unified.Err(); err != nil {
		return fmt.Errorf("semantic: payload does not match schema: %w", err)
	}
	if err := unified.Validate(cue.Concrete(true)); err != nil {
		return fmt.Errorf("semantic: payload is incomplete: %w", err)
	}
	if err := checkRequiredFields(unified, raw, "$"); err != nil {
		return fmt.Errorf("semantic: payload is missing required data: %w", err)
	}
	return nil
}

func (p *Policy) compileJSONObject(input []byte) (cue.Value, map[string]any, error) {
	raw, canonical, err := parseJSONObject(input)
	if err != nil {
		return cue.Value{}, nil, err
	}
	value := p.runtime.CompileBytes(canonical)
	if err := value.Err(); err != nil {
		return cue.Value{}, nil, fmt.Errorf("compile JSON object: %w", err)
	}
	return value, raw, nil
}

func parseJSONObject(input []byte) (map[string]any, []byte, error) {
	if !utf8.Valid(input) {
		return nil, nil, fmt.Errorf("payload is not valid UTF-8")
	}
	decoder := json.NewDecoder(bytes.NewReader(input))
	decoder.UseNumber()
	value, err := decodeJSONValue(decoder)
	if err != nil {
		return nil, nil, err
	}
	if token, err := decoder.Token(); err != io.EOF {
		if err != nil {
			return nil, nil, err
		}
		return nil, nil, fmt.Errorf("unexpected trailing JSON token %v", token)
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("payload must be a JSON object")
	}
	canonical, err := json.Marshal(object)
	if err != nil {
		return nil, nil, fmt.Errorf("normalize JSON object: %w", err)
	}
	return object, canonical, nil
}

func decodeJSONValue(decoder *json.Decoder) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		switch token.(type) {
		case nil, bool, string, json.Number:
			return token, nil
		default:
			return nil, fmt.Errorf("unexpected JSON token %v", token)
		}
	}

	switch delim {
	case '{':
		object := make(map[string]any)
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			key, ok := keyToken.(string)
			if !ok {
				return nil, fmt.Errorf("JSON object key is not a string")
			}
			if _, exists := object[key]; exists {
				return nil, fmt.Errorf("duplicate JSON object key %q", key)
			}
			value, err := decodeJSONValue(decoder)
			if err != nil {
				return nil, err
			}
			object[key] = value
		}
		end, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		if end != json.Delim('}') {
			return nil, fmt.Errorf("unterminated JSON object")
		}
		return object, nil
	case '[':
		list := make([]any, 0)
		for decoder.More() {
			value, err := decodeJSONValue(decoder)
			if err != nil {
				return nil, err
			}
			list = append(list, value)
		}
		end, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		if end != json.Delim(']') {
			return nil, fmt.Errorf("unterminated JSON array")
		}
		return list, nil
	default:
		return nil, fmt.Errorf("unexpected JSON delimiter %q", delim)
	}
}

func isDataField(selector cue.Selector) bool {
	if selector.IsDefinition() {
		return false
	}
	switch selector.LabelType() {
	case cue.HiddenLabel, cue.HiddenDefinitionLabel:
		return false
	}
	if selector.LabelType() != cue.StringLabel || selector.ConstraintType() == cue.PatternConstraint {
		return false
	}
	return true
}

func checkRequiredFields(value cue.Value, raw any, path string) error {
	if resolved, ok := value.Default(); ok {
		value = resolved
	}

	switch value.Kind() {
	case cue.StructKind:
		object, ok := raw.(map[string]any)
		if !ok {
			return nil
		}
		iter, err := value.Fields(cue.Optional(true))
		if err != nil {
			return fmt.Errorf("inspect %s: %w", path, err)
		}
		for iter.Next() {
			selector := iter.Selector()
			if !isDataField(selector) {
				continue
			}
			label := selector.Unquoted()
			child, present := object[label]
			childPath := path + "." + label
			if !present {
				if iter.IsOptional() {
					continue
				}
				return fmt.Errorf("required field %s is missing", childPath)
			}
			if err := checkRequiredFields(iter.Value(), child, childPath); err != nil {
				return err
			}
		}
	case cue.ListKind:
		list, ok := raw.([]any)
		if !ok {
			return nil
		}
		iter, err := value.List()
		if err != nil {
			return fmt.Errorf("inspect %s: %w", path, err)
		}
		for i := 0; iter.Next(); i++ {
			if i >= len(list) {
				break
			}
			if err := checkRequiredFields(iter.Value(), list[i], fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	}
	return nil
}
