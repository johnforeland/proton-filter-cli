package credentials

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

// stores returns each store, backed by an in-memory keyring or a temp file.
func stores(t *testing.T) map[string]Store {
	t.Helper()
	keyring.MockInit()
	return map[string]Store{
		"keyring": Keyring{},
		"file":    File{Path: filepath.Join(t.TempDir(), "nested", "credentials.json")},
	}
}

func TestStore_SaveLoadPerAccount(t *testing.T) {
	for name, store := range stores(t) {
		t.Run(name, func(t *testing.T) {
			if got, err := store.Load("default"); got != nil || err != nil {
				t.Fatalf("empty store: %+v, %v", got, err)
			}
			for _, token := range []string{"first", "rotated"} {
				if err := store.Save("default", &Credentials{UID: "real", RefreshToken: token}); err != nil {
					t.Fatal(err)
				}
			}
			if err := store.Save("test", &Credentials{UID: "test", RefreshToken: "t"}); err != nil {
				t.Fatal(err)
			}

			for account, want := range map[string]Credentials{
				"default": {UID: "real", RefreshToken: "rotated"},
				"test":    {UID: "test", RefreshToken: "t"},
			} {
				got, err := store.Load(account)
				if err != nil || got == nil || *got != want {
					t.Errorf("Load(%q) = %+v, %v; want %+v", account, got, err, want)
				}
			}
			if got, err := store.Load("other"); got != nil || err != nil {
				t.Errorf("Load(other) = %+v, %v; want nothing", got, err)
			}
		})
	}
}

func TestStore_Refuses(t *testing.T) {
	for name, store := range stores(t) {
		t.Run(name, func(t *testing.T) {
			if err := store.Save("default", &Credentials{UID: "uid"}); err == nil {
				t.Error("saved credentials without a refresh token")
			}
			for _, account := range []string{"", "Default", "../x", "..", ".hidden", "a/b", "a b", strings.Repeat("a", 129)} {
				if err := store.Save(account, &Credentials{UID: "u", RefreshToken: "r"}); err == nil {
					t.Errorf("saved under account %q", account)
				}
				if _, err := store.Load(account); err == nil {
					t.Errorf("loaded account %q", account)
				}
			}
		})
	}
}

func TestKeyring_DamagedEntry(t *testing.T) {
	keyring.MockInit()
	if err := keyring.Set(keyringService, "default", "not json"); err != nil {
		t.Fatal(err)
	}
	if _, err := (Keyring{}).Load("default"); err == nil || !strings.Contains(err.Error(), "login --account default") {
		t.Errorf("err = %v, want advice to log in again", err)
	}
}

func TestFile_Permissions(t *testing.T) {
	f := File{Path: filepath.Join(t.TempDir(), "dir", "credentials.json")}
	if err := f.Save("default", &Credentials{UID: "u", RefreshToken: "r"}); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]os.FileMode{f.Path: 0o600, filepath.Dir(f.Path): 0o700} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != want {
			t.Errorf("%s mode = %o, want %o", path, info.Mode().Perm(), want)
		}
	}
	leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(f.Path), "*.tmp"))
	if len(leftovers) != 0 {
		t.Errorf("temp files left behind: %v", leftovers)
	}
}

func TestFile_Damaged(t *testing.T) {
	f := File{Path: filepath.Join(t.TempDir(), "credentials.json")}
	if err := os.WriteFile(f.Path, []byte(`{"accounts":{"default":{"uid":"u"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Load("default"); err == nil {
		t.Error("loaded a account without a refresh token")
	}
	if err := os.WriteFile(f.Path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Load("default"); err == nil {
		t.Error("loaded a broken file")
	}
}

// A file of any other shape is refused rather than read as empty, so saving
// can't overwrite it.
func TestFile_RefusesOtherFormats(t *testing.T) {
	for _, content := range []string{
		`{"token":"x"}`,
		`{}`,
		`{"accounts":{},"uid":"u"}`,
		`[]`,
	} {
		f := File{Path: filepath.Join(t.TempDir(), "credentials.json")}
		if err := os.WriteFile(f.Path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Load("default"); err == nil {
			t.Errorf("%s: Load accepted it", content)
		}
		if err := f.Save("default", &Credentials{UID: "new", RefreshToken: "new"}); err == nil {
			t.Errorf("%s: Save overwrote it", content)
		}
		if data, _ := os.ReadFile(f.Path); string(data) != content {
			t.Errorf("%s: file changed to %s", content, data)
		}
	}
}

func TestFile_RefusesOpenPermissions(t *testing.T) {
	f := File{Path: filepath.Join(t.TempDir(), "credentials.json")}
	if err := f.Save("default", &Credentials{UID: "u", RefreshToken: "r"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(f.Path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Load("default"); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Fatalf("Load error = %v, want a chmod hint", err)
	}
	if err := f.Save("other", &Credentials{UID: "u", RefreshToken: "r"}); err == nil {
		t.Fatal("Save over an open file succeeded")
	}
	if err := os.Chmod(f.Path, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Load("default"); err != nil {
		t.Fatal(err)
	}
}

func TestStore_Delete(t *testing.T) {
	for name, store := range stores(t) {
		t.Run(name, func(t *testing.T) {
			if err := store.Delete("default"); err != nil {
				t.Errorf("deleting nothing: %v", err)
			}
			for _, account := range []string{"default", "test"} {
				if err := store.Save(account, &Credentials{UID: "u", RefreshToken: account}); err != nil {
					t.Fatal(err)
				}
			}
			if err := store.Delete("default"); err != nil {
				t.Fatal(err)
			}
			if got, err := store.Load("default"); got != nil || err != nil {
				t.Errorf("default = %+v, %v; want nothing", got, err)
			}
			if got, err := store.Load("test"); err != nil || got == nil || got.RefreshToken != "test" {
				t.Errorf("test = %+v, %v; want it kept", got, err)
			}
		})
	}
}
