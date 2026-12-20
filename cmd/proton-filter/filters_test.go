package main

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/johnforeland/proton-filter-cli/pkg/credentials"
)

// The fake API serves one filter, "old", with the script "keep;".

// signedIn starts the fake API with a saved session.
func signedIn(t *testing.T) *fakeAPI {
	t.Helper()
	f := &fakeAPI{validRefresh: "token"}
	setup(t, f)
	save(t, credentials.Keyring{}, "default", "uid", "token")
	colour = false
	return f
}

// stdout runs fn with a fresh session (the fake accepts each refresh token
// once) and returns what it printed.
func stdout(t *testing.T, fn func()) string {
	t.Helper()
	save(t, credentials.Keyring{}, "default", "uid", "token")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	fn()
	os.Stdout = old
	w.Close()
	return <-done
}

// dirWith writes the given files (name → script) and returns the folder.
func dirWith(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, script := range files {
		if err := os.WriteFile(filepath.Join(dir, name+".sieve"), []byte(script), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// contents reads every .sieve file in dir.
func contents(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[strings.TrimSuffix(e.Name(), ".sieve")] = string(b)
	}
	return out
}

func atTerminal(t *testing.T) {
	old := interactive
	interactive = func() bool { return true }
	t.Cleanup(func() { interactive = old })
}

func TestDiffLines(t *testing.T) {
	got := diffLines("a\nb\nc\n", "a\nx\nc")
	if want := []string{"  a", "- x", "+ b", "  c"}; !slices.Equal(got, want) {
		t.Errorf("diff = %q, want %q", got, want)
	}
	if p, m := diffCount("a\nb", "a\nb\n"); p != 0 || m != 0 {
		t.Errorf("same script: +%d -%d", p, m)
	}
	if p, m := diffCount("a\nb", ""); p != 2 || m != 0 {
		t.Errorf("only local: +%d -%d", p, m)
	}
}

func TestList_Table(t *testing.T) {
	signedIn(t)
	dir := dirWith(t, map[string]string{"old": "keep;\nstop;", "new": "stop;"})
	var exit int
	out := stdout(t, func() { exit = runList([]string{"--filters-dir", dir, "--diff"}) })
	if exit != 0 {
		t.Fatalf("exit = %d", exit)
	}
	for _, want := range []string{"Name", "Status", "Diff", "│", "only local", "differs", "+1 -0", "+stop;"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is missing from\n%s", want, out)
		}
	}
	if strings.Contains(out, "ID") {
		t.Errorf("the table still shows IDs:\n%s", out)
	}
}

func TestFileName(t *testing.T) {
	for _, bad := range []string{"", ".hidden", "../up", "a/b", `a\b`, " padded"} {
		if _, err := fileName(bad); err == nil {
			t.Errorf("fileName(%q) accepted", bad)
		}
	}
	if got, err := fileName("Social Media"); err != nil || got != "Social Media.sieve" {
		t.Errorf("fileName = %q, %v", got, err)
	}
}

func TestUnifiedDiff(t *testing.T) {
	colour = false
	local := "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\nk\nl\nLOCAL\nm"
	remote := "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\nk\nl\nPROTON\nm"
	got := strings.Join(unifiedDiff("spam", local, remote), "\n")
	for _, want := range []string{
		"diff --git a/proton/spam.sieve b/local/spam.sieve",
		"--- a/proton/spam.sieve", "+++ b/local/spam.sieve",
		"@@ -10,5 +10,5 @@", "-PROTON", "+LOCAL", " k",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing from\n%s", want, got)
		}
	}
	if strings.Contains(got, "\n a\n") {
		t.Errorf("lines far from a change are shown:\n%s", got)
	}

	// Two far-apart changes make two hunks; a missing side is /dev/null.
	two := strings.Join(unifiedDiff("x", "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\nX", "A\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\nB"), "\n")
	if n := strings.Count(two, "@@ -"); n != 2 {
		t.Errorf("hunks = %d, want 2:\n%s", n, two)
	}
	if got := strings.Join(unifiedDiff("new", "keep;", ""), "\n"); !strings.Contains(got, "--- /dev/null") || !strings.Contains(got, "+keep;") {
		t.Errorf("new file:\n%s", got)
	}
	if got := strings.Join(unifiedDiff("same", "a", "a\n"), "\n"); !strings.Contains(got, "No differences.") {
		t.Errorf("same:\n%s", got)
	}
}
