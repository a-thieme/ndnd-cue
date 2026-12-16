// Package context publishes semantic context CUE sources and fetches them back
// with explicit trust validation.
package context

import (
	"fmt"
	"os"
	"sync"

	"ndnd-cue/semantic"

	enc "github.com/named-data/ndnd/std/encoding"
	"github.com/named-data/ndnd/std/ndn"
	spec "github.com/named-data/ndnd/std/ndn/spec_2022"
	"github.com/named-data/ndnd/std/types/optional"
)

// Published is one immutable context Data packet and its declared name.
type Published struct {
	Name enc.Name
	Data *ndn.EncodedData
}

type publishedEntry struct {
	source    string
	published Published
}

// Publisher signs one immutable context Data per context CUE source.
type Publisher struct {
	signer    ndn.Signer
	mu        sync.Mutex
	published map[string]publishedEntry
}

// NewPublisher creates a publisher that signs context Data with signer.
func NewPublisher(signer ndn.Signer) (*Publisher, error) {
	if signer == nil || !keyed(signer.Type()) {
		return nil, fmt.Errorf("context: publisher requires a keyed signer")
	}
	return &Publisher{signer: signer, published: make(map[string]publishedEntry)}, nil
}

// PublishFiles reads standalone context CUE files, extracts each CUE name
// field, and returns one signed Data per context. Every context is read and
// validated before any Data is returned. Publishing different source bytes
// under an already published name is rejected.
func (p *Publisher) PublishFiles(paths ...string) ([]Published, error) {
	if p == nil || p.signer == nil {
		return nil, fmt.Errorf("context: nil publisher")
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("context: at least one context file is required")
	}

	type pending struct {
		path   string
		name   enc.Name
		key    string
		source []byte
	}
	items := make([]pending, 0, len(paths))
	seen := make(map[string]string)
	for _, path := range paths {
		source, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("context: read %s: %w", path, err)
		}
		name, err := semantic.ContextName(source)
		if err != nil {
			return nil, fmt.Errorf("context: publish %s: %w", path, err)
		}
		key := name.TlvStr()
		if previous, exists := seen[key]; exists {
			return nil, fmt.Errorf("context: duplicate context name %q in %s and %s", name.String(), previous, path)
		}
		seen[key] = path
		items = append(items, pending{path: path, name: name, key: key, source: source})
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	out := make([]Published, len(items))
	additions := make(map[string]publishedEntry)
	for i, item := range items {
		if entry, exists := p.published[item.key]; exists {
			if entry.source != string(item.source) {
				return nil, fmt.Errorf("context: immutable context %s changed content in %s", item.name.String(), item.path)
			}
			out[i] = entry.published
			continue
		}
		if entry, exists := additions[item.key]; exists {
			if entry.source != string(item.source) {
				return nil, fmt.Errorf("context: immutable context %s changed content in %s", item.name.String(), item.path)
			}
			out[i] = entry.published
			continue
		}
		packet, err := spec.Spec{}.MakeData(
			item.name,
			&ndn.DataConfig{ContentType: optional.Some(ndn.ContentTypeBlob)},
			enc.Wire{item.source},
			p.signer,
		)
		if err != nil {
			return nil, fmt.Errorf("context: sign %s: %w", item.name.String(), err)
		}
		published := Published{Name: item.name.Clone(), Data: packet}
		out[i] = published
		additions[item.key] = publishedEntry{source: string(item.source), published: published}
	}
	for key, entry := range additions {
		p.published[key] = entry
	}
	return out, nil
}

func keyed(t ndn.SigType) bool {
	switch t {
	case ndn.SignatureEd25519, ndn.SignatureSha256WithEcdsa, ndn.SignatureSha256WithRsa, ndn.SignatureHmacWithSha256:
		return true
	}
	return false
}
