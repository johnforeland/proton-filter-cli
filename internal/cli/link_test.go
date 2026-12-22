package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCopy_ToLocalDoesNotWriteThroughLinks(t *testing.T) {
	signedIn(t)
	dir, target := t.TempDir(), filepath.Join(t.TempDir(), "target")
	if err := os.WriteFile(target, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "old.sieve")); err != nil {
		t.Skip(err)
	}
	stdout(t, func() {
		if exit := runCopy([]string{"--from", "proton", "--to", "local", "old", "--no-confirm", "--filters-dir", dir}); exit != 1 {
			t.Errorf("exit = %d, want 1", exit)
		}
	})
	if got, _ := os.ReadFile(target); string(got) != "mine" {
		t.Errorf("the target changed to %q", got)
	}
}
