package sieve

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestState_SaveAndLoad(t *testing.T) {
	dir := t.TempDir()
	if s, err := LoadState(dir); s != nil || err != nil {
		t.Fatalf("no file: %+v, %v", s, err)
	}
	s := &State{Order: []string{"b", "a"}, Disabled: []string{"a"}}
	if err := s.Save(dir); err != nil {
		t.Fatal(err)
	}
	got, err := LoadState(dir)
	if err != nil || !got.Equal(s) {
		t.Fatalf("loaded %+v, %v", got, err)
	}
	for _, bad := range []string{"{", `{"disable": ["a"]}`} {
		if err := os.WriteFile(filepath.Join(dir, StateFile), []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadState(dir); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
}

func TestState_SortRenameUnknown(t *testing.T) {
	s := &State{Order: []string{"c", "missing", "a"}, Disabled: []string{"a"}}
	if got := s.Sort([]string{"a", "b", "c", "d"}); !slices.Equal(got, []string{"c", "a", "b", "d"}) {
		t.Errorf("sort = %v; unlisted names keep their order, at the end", got)
	}
	if got := s.Unknown(map[string]string{"a": "", "c": ""}); !slices.Equal(got, []string{"missing"}) {
		t.Errorf("unknown = %v", got)
	}
	s.Rename("a", "z")
	if !slices.Equal(s.Order, []string{"c", "missing", "z"}) || !s.IsDisabled("z") || s.IsDisabled("a") {
		t.Errorf("after rename: %+v", s)
	}
}
