package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/johnforeland/proton-filter-cli/v2/pkg/credentials"
)

// The fake API serves one filter, "old", with the script "keep;".

// signedIn starts the fake API with a saved session.
func signedIn(t *testing.T) *fakeAPI {
	t.Helper()
	f := &fakeAPI{validRefresh: "token"}
	setup(t, f)
	save(t, credentials.Keyring{}, "default", "uid", "token")
	d.colour = false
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
	old := d.interactive
	d.interactive = func() bool { return true }
	t.Cleanup(func() { d.interactive = old })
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

func TestUnifiedDiff_Colour(t *testing.T) {
	old := d.colour
	d.colour = true
	t.Cleanup(func() { d.colour = old })
	got := strings.Join(unifiedDiff("x", "a\nnew", "a\nold"), "\n")
	for _, want := range []string{green("+new"), red("-old"), bold("--- a/proton/x.sieve"), paint("36", "@@ -1,2 +1,2 @@")} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing from\n%q", want, got)
		}
	}
	if got := strings.Join(unifiedDiff("x", "a", "a"), "\n"); !strings.Contains(got, dim("No differences.")) {
		t.Errorf("same: %q", got)
	}
}

func TestList_DiffAtTerminal(t *testing.T) {
	signedIn(t)
	atTerminal(t)
	d.colour = false
	dir := dirWith(t, map[string]string{"old": "stop;"})
	gridAnswers(t)
	out := stdout(t, func() {
		if exit := runList([]string{"--filters-dir", dir, "--diff"}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if !strings.Contains(out, "+stop;") {
		t.Errorf("no diff:\n%s", out)
	}
}

// What couldn't be written isn't recorded in filters.json.
func TestSyncToLocal_StateLeavesOutWhatFailed(t *testing.T) {
	f := signedIn(t)
	f.disabled = true
	dir := dirWith(t, map[string]string{})
	// A folder where the file would go, so creating it fails.
	if err := os.Mkdir(filepath.Join(dir, "old.sieve"), 0o700); err != nil {
		t.Fatal(err)
	}
	stdout(t, func() {
		if exit := runSync([]string{"--to", "local", "--no-confirm", "--filters-dir", dir}); exit != 1 {
			t.Errorf("exit = %d, want 1", exit)
		}
	})
	if s := stateIn(t, dir); s != nil && (len(s.Disabled) != 0 || len(s.Order) != 0) {
		t.Errorf("filters.json = %+v", s)
	}
}
