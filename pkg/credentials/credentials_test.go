package credentials

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveAndLoad(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested")
	path := filepath.Join(dir, "credentials.json")
	for _, token := range []string{"first", "rotated"} {
		want := Credentials{UID: "uid", RefreshToken: token}
		if err := Save(path, &want); err != nil {
			t.Fatal(err)
		}
		got, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if *got != want {
			t.Errorf("loaded %+v, want %+v", *got, want)
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %o, want 600", info.Mode().Perm())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("temporary files left behind: %v", entries)
	}
}

func TestLoad_MissingFileIsNotAnError(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "none.json"))
	if c != nil || err != nil {
		t.Errorf("Load = %v, %v; want nil, nil", c, err)
	}
}

func TestLoad_Invalid(t *testing.T) {
	for _, content := range []string{"", "not json", `{"uid":"u"}`, `{"refresh_token":"r"}`} {
		path := filepath.Join(t.TempDir(), "credentials.json")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Errorf("Load accepted %q", content)
		}
	}
}

func TestSave_RefusesEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "credentials.json")
	for _, c := range []*Credentials{nil, {}, {UID: "u"}, {RefreshToken: "r"}} {
		if err := Save(path, c); err == nil {
			t.Errorf("Save accepted %+v", c)
		}
	}
}
