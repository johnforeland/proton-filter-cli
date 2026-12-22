package account

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestList(t *testing.T) {
	cwd := t.TempDir()
	if got, err := List(cwd); err != nil || len(got) != 0 {
		t.Fatalf("empty folder = %v, %v", got, err)
	}
	for _, name := range []string{"work", "jane.doe@pm.me"} {
		if err := Create(cwd, name); err != nil {
			t.Fatal(err)
		}
	}
	// Not accounts: no filters folder, hidden, an unusable name, a file
	// named filters, and a link.
	for _, dir := range []string{"nofilters", ".hidden/filters", "Upper/filters", "file"} {
		if err := os.MkdirAll(filepath.Join(cwd, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(cwd, "file", "filters"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(cwd, "work"), filepath.Join(cwd, "linked")); err != nil {
		t.Logf("no links here: %v", err)
	}
	got, err := List(cwd)
	if want := []string{"jane.doe@pm.me", "work"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("List = %v, %v; want %v", got, err, want)
	}
	for _, bad := range []string{"", "..", "../x", "a/b", "Upper"} {
		if err := Create(cwd, bad); err == nil || Exists(cwd, bad) {
			t.Errorf("%q was accepted", bad)
		}
	}
}
