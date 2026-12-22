package sieve

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFile(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.sieve", "old")
	if err := WriteFile(dir, "a", "new;\n\n"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "a.sieve")); string(got) != "new;\n" {
		t.Errorf("a.sieve = %q", got)
	}
	if err := WriteFile(dir, "../a", "x"); err == nil {
		t.Error("an unsafe name was written")
	}
}

func TestWriteFile_RefusesLinks(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	writeFile(t, outside, "target", "mine")
	// One link to a file, and one to nothing yet.
	for name, target := range map[string]string{"a": "target", "b": "missing"} {
		if err := os.Symlink(filepath.Join(outside, target), filepath.Join(dir, name+".sieve")); err != nil {
			t.Skip(err)
		}
		if err := WriteFile(dir, name, "new;"); err == nil {
			t.Errorf("%s: wrote through a link", name)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(outside, "target")); string(got) != "mine" {
		t.Errorf("the target changed to %q", got)
	}
	if _, err := os.Stat(filepath.Join(outside, "missing")); err == nil {
		t.Error("a file was made through a link")
	}
}

func TestStateSave_Link(t *testing.T) {
	dir, target := t.TempDir(), filepath.Join(t.TempDir(), "target")
	if err := os.WriteFile(target, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, StateFile)); err != nil {
		t.Fatal(err)
	}
	if err := (&State{Order: []string{"a"}}).Save(dir); err == nil {
		t.Error("wrote through a link")
	}
	if got, _ := os.ReadFile(target); string(got) != "keep" {
		t.Errorf("target = %q", got)
	}
}

// A write replaces the file whole, so a crash can't leave half a script.
func TestWriteFile_ReplacesTheFile(t *testing.T) {
	dir := t.TempDir()
	file, before := filepath.Join(dir, "a.sieve"), filepath.Join(dir, "before")
	writeFile(t, dir, "a.sieve", "old")
	if err := os.Chmod(file, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(file, before); err != nil {
		t.Skip(err)
	}
	if err := WriteFile(dir, "a", "new;"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(before); string(got) != "old" {
		t.Errorf("the file was rewritten in place: %q", got)
	}
	if fi, err := os.Stat(file); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, %v; want it kept", fi.Mode(), err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Errorf("left behind: %v", entries)
	}
}
