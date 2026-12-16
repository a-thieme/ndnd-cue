package context

import (
	"fmt"

	"ndnd-cue/semantic"
)

// Bootstrap fetches every context named by an application policy CUE source
// and compiles the policy with semantic.LoadSources. Peers read no context
// files and hold no embedded context schema bytes.
func Bootstrap(fetcher *Fetcher, policy []byte) (*semantic.Policy, error) {
	if fetcher == nil {
		return nil, fmt.Errorf("context: nil fetcher")
	}
	names, err := semantic.PolicyContexts(policy)
	if err != nil {
		return nil, fmt.Errorf("context: bootstrap policy: %w", err)
	}
	sources := make([][]byte, len(names))
	for i, name := range names {
		source, err := fetcher.Fetch(name)
		if err != nil {
			return nil, fmt.Errorf("context: bootstrap %s: %w", name.String(), err)
		}
		sources[i] = source
	}
	compiled, err := semantic.LoadSources(sources, policy)
	if err != nil {
		return nil, fmt.Errorf("context: bootstrap policy: %w", err)
	}
	return compiled, nil
}
