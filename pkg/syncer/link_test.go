package syncer

import (
	"os"
	"path/filepath"
	"testing"
)

func TestApplyToLocal_DoesNotWriteThroughLinks(t *testing.T) {
	dir, target := t.TempDir(), filepath.Join(t.TempDir(), "target")
	if err := os.WriteFile(target, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "a.sieve")); err != nil {
		t.Skip(err)
	}
	res, err := ApplyToLocal(dir, &Plan{Updates: []Item{{Name: "a", Source: "new;", Dest: "mine"}}, Creates: []Item{{Name: "b", Source: "keep;"}}})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(target); string(got) != "mine" {
		t.Errorf("the target changed to %q", got)
	}
	if len(res.Errors) != 1 || res.Updated != 0 || res.Created != 1 {
		t.Errorf("result = %+v", res)
	}
}
