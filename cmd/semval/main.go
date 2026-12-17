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
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"ndnd-cue/semantic"

	cueerrors "cuelang.org/go/cue/errors"
	"github.com/named-data/ndnd/std/encoding"
)

type registry struct {
	policy  *semantic.Policy
	sources map[string]string
}

func load(dir string) (*registry, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, entry := range entries {
		if !entry.IsDir() && entry.Name() != "policy.cue" && filepath.Ext(entry.Name()) == ".cue" {
			paths = append(paths, filepath.Join(dir, entry.Name()))
		}
	}
	p, err := semantic.Load(paths, filepath.Join(dir, "policy.cue"))
	if err != nil {
		return nil, err
	}
	return &registry{p, p.Sources()}, nil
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
	defer func() {
		if v := recover(); v != nil {
			out = failure("schema", context, fmt.Sprintf("validation failed: %v", v))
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
		resolved, err := r.policy.Resolve(name)
		if err != nil {
			return failure("no_rule", nil, err.Error())
		}
		context = resolved.String()
		if req.Op == "context_for" {
			return r.source(resolved.String())
		}
		if req.Content == nil {
			return failure("invalid_json", context, "content must be a JSON string")
		}
		if err := r.policy.Validate(name, []byte(*req.Content)); err != nil {
			var invalid *semantic.InvalidJSON
			if errors.As(err, &invalid) {
				return failure("invalid_json", context, err.Error())
			}
			message := err.Error()
			var cueErr cueerrors.Error
			if errors.As(err, &cueErr) {
				message = strings.TrimSpace(cueerrors.Details(err, nil))
			}
			return failure("schema", context, message)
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
	r, err := load(*dir)
	if err != nil {
		log.Fatal(err)
	}
	if err := r.serve(os.Stdin, os.Stdout); err != nil {
		log.Fatal(err)
	}
}
