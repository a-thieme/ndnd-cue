package semantic

import (
	"os"
	"path/filepath"
)

// LoadDir loads policy.cue and treats every other .cue file directly in dir
// as a standalone context document.
func LoadDir(dir string) (*Policy, error) {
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
	return Load(paths, filepath.Join(dir, "policy.cue"))
}
