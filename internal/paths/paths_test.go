package paths

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func writeAt(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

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
	if got := ExpandHome("~/x"); got != filepath.Join(home, "x") {
		t.Errorf("expandHome = %q", got)
	}
	if got := ExpandHome("~other"); got != "~other" {
		t.Errorf("ExpandHome(~other) = %q", got)
	}
}

func TestCompletePath(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"alpha", "alps", "beta", ".hidden", "file"} {
		if d == "file" {
			writeAt(t, filepath.Join(root, d), "x")
			continue
		}
		if err := os.MkdirAll(filepath.Join(root, d, "inner"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", root)
	for line, want := range map[string][]string{
		root + "/al":  {root + "/alpha/", root + "/alps/"},
		root + "/":    {root + "/alpha/", root + "/alps/", root + "/beta/"},
		root + "/.":   {root + "/.hidden/"},
		root + "/fi":  nil, // a file, not a folder
		"~/be":        {"~/beta/"},
		"~/alpha/":    {"~/alpha/inner/"},
		"~":           {"~/"},
		"/does/not/x": nil,
	} {
		if got := Complete(line); !slices.Equal(got, want) {
			t.Errorf("Complete(%q) = %v, want %v", line, got, want)
		}
	}
}
