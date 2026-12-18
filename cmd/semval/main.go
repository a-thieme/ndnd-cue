package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"semantic-context/semantic"

	cueerrors "cuelang.org/go/cue/errors"
	"github.com/named-data/ndnd/std/encoding"
)

type registry struct {
	policy  *semantic.Policy
	sources map[string]string
}

type request struct {
	Op       string  `json:"op"`
	Name     string  `json:"name"`
	DataName string  `json:"data_name"`
	Content  *string `json:"content"`
}

type response map[string]any

func failure(kind string, context any, message string) response {
	return response{"ok": false, "kind": kind, "context": context, "error": message}
}

// A violation is the structured form of one CUE error: where and why, never the text.
type violation struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

var fieldPath = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.([A-Za-z_][A-Za-z0-9_]*|[0-9]{1,3}))*$`)

// reasonOf classifies a CUE error message as one of the closed NACK reasons.
func reasonOf(message string) string {
	switch {
	case strings.Contains(message, "field is required but not present"):
		return "missing"
	case strings.Contains(message, "field not allowed"):
		return "not_allowed"
	case strings.Contains(message, "mismatched types"):
		return "wrong_type"
	case strings.Contains(message, "out of bound"), strings.Contains(message, "incompatible list lengths"):
		return "out_of_bounds"
	case strings.Contains(message, "conflicting values"):
		return "conflict"
	}
	return "invalid_value"
}

// violations lists up to five distinct (path, reason) pairs. The leading
// definition name is dropped; "$" is the message root.
func violations(err error) []violation {
	var out []violation
	seen := map[violation]bool{}
	for _, e := range cueerrors.Errors(err) {
		format, args := e.Msg()
		path := strings.Join(e.Path(), ".")
		if first, rest, ok := strings.Cut(path, "."); strings.HasPrefix(first, "#") {
			path = rest
			if !ok {
				path = ""
			}
		}
		if !fieldPath.MatchString(path) {
			path = "$"
		}
		v := violation{path, reasonOf(fmt.Sprintf(format, args...))}
		if !seen[v] && len(out) < 5 {
			seen[v] = true
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		out = append(out, violation{"$", "invalid_value"})
	}
	return out
}

func (r *registry) source(name string) response {
	source, ok := r.sources[name]
	if !ok {
		return failure("no_rule", nil, fmt.Sprintf("unknown context %q", name))
	}
	return response{"ok": true, "name": name, "source": source}
}

func (r *registry) handle(line []byte) (out response) {
	// A panic in a name decoder or CUE must not break subsequent exchanges.
	var context any
	var message string
	defer func() {
		if v := recover(); v != nil {
			out = failure("schema", context, fmt.Sprintf("validation failed: %v", v))
		}
		if message != "" {
			out["message"] = message
		}
	}()
	var req request
	if !utf8.Valid(line) {
		return failure("invalid_json", nil, "request is not valid UTF-8")
	}
	if err := json.Unmarshal(line, &req); err != nil {
		return failure("invalid_json", nil, err.Error())
	}
	switch req.Op {
	case "list":
		return response{"ok": true, "rules": r.policy.Rules(), "contexts": slices.Sorted(maps.Keys(r.sources))}
	case "context":
		return r.source(req.Name)
	case "context_for", "validate":
		name, err := encoding.NameFromStr(req.DataName)
		if err != nil {
			return failure("no_rule", nil, err.Error())
		}
		resolved, definition, err := r.policy.ResolveMessage(name)
		if err != nil {
			return failure("no_rule", nil, err.Error())
		}
		context = resolved.String()
		message = definition
		if req.Op == "context_for" {
			return r.source(resolved.String())
		}
		if req.Content == nil {
			return failure("invalid_json", context, "content must be a JSON string")
		}
		if err := r.policy.Validate(name, []byte(*req.Content)); err != nil {
			var invalid *semantic.InvalidJSON
			if errors.As(err, &invalid) {
				out := failure("invalid_json", context, err.Error())
				out["violations"] = []violation{{"$", "invalid_value"}}
				return out
			}
			detail := err.Error()
			var cueErr cueerrors.Error
			bad := []violation{{"$", "invalid_value"}}
			if errors.As(err, &cueErr) {
				detail = strings.TrimSpace(cueerrors.Details(err, nil))
				bad = violations(err)
			}
			out := failure("schema", context, detail)
			out["violations"] = bad
			return out
		}
		return response{"ok": true, "context": context}
	default:
		return failure("invalid_json", nil, fmt.Sprintf("unknown operation %q", req.Op))
	}
}

func (r *registry) serve(in io.Reader, out io.Writer) error {
	reader := bufio.NewReader(in)
	encoder := json.NewEncoder(out)
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			if writeErr := encoder.Encode(r.handle(line)); writeErr != nil {
				return writeErr
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func main() {
	log.SetFlags(0)
	if len(os.Args) < 2 || os.Args[1] != "serve" {
		log.Fatal("usage: semval serve --contexts <dir>")
	}
	flags := flag.NewFlagSet("serve", flag.ExitOnError)
	dir := flags.String("contexts", "contexts", "directory containing policy.cue and contexts")
	flags.Parse(os.Args[2:])
	if flags.NArg() != 0 {
		log.Fatal("usage: semval serve --contexts <dir>")
	}
	policy, err := semantic.LoadDir(*dir)
	if err != nil {
		log.Fatal(err)
	}
	r := registry{policy, policy.Sources()}
	if err := r.serve(os.Stdin, os.Stdout); err != nil {
		log.Fatal(err)
	}
}
