package paths

import (
	"path/filepath"
	"testing"
)

func TestTilde(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for in, want := range map[string]string{
		home:                          "~",
		filepath.Join(home, "a", "b"): "~/a/b",
		home + "x":                    home + "x",
		"/elsewhere/a":                "/elsewhere/a",
	} {
		if got := Tilde(in); got != want {
			t.Errorf("Tilde(%q) = %q, want %q", in, got, want)
		}
	}
}
