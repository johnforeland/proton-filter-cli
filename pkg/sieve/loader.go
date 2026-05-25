package sieve

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// LoadDir reads all *.sieve files from dir and returns a map of
// filter name (filename without the .sieve extension) to script content.
// Returns an empty map if dir contains no .sieve files.
func LoadDir(dir string) (map[string]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("reading filters directory %q: %w", dir, err)
	}

	result := make(map[string]string)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".sieve") {
			continue
		}
		path := filepath.Join(dir, name)
		content, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("reading filter file %q: %w", path, err)
		}
		filterName := strings.TrimSuffix(name, ".sieve")
		result[filterName] = string(content)
	}
	return result, nil
}
