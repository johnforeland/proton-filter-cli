package main

import (
	"bytes"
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
	for _, want := range []string{"NAME", "STATUS", "DIFF", "only local", "differs", "+1 -0", "+ stop;"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is missing from\n%s", want, out)
		}
	}
	if strings.Contains(out, "ID") {
		t.Errorf("the table still shows IDs:\n%s", out)
	}
}

func TestUpdate_OnlyChangesFiltersOnBothSides(t *testing.T) {
	f := signedIn(t)
	dir := dirWith(t, map[string]string{"old": "stop;", "new": "stop;"})
	stdout(t, func() {
		if exit := runUpdate([]string{"--filters-dir", dir, "--no-confirm"}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if m := f.mutations(); !slices.Equal(m, []string{"PUT"}) {
		t.Errorf("mutations = %v, want one PUT", m)
	}
}

func TestUpdateLocal(t *testing.T) {
	signedIn(t)
	dir := dirWith(t, map[string]string{"old": "stop;", "mine": "stop;"})

	stdout(t, func() {
		if exit := runUpdateLocal([]string{"--filters-dir", dir}); exit != 1 {
			t.Errorf("no terminal, no --no-confirm: exit = %d, want 1", exit)
		}
	})
	if got := contents(t, dir)["old"]; got != "stop;" {
		t.Errorf("no --no-confirm: old.sieve = %q, want unchanged", got)
	}

	stdout(t, func() {
		if exit := runUpdateLocal([]string{"--filters-dir", dir, "--no-confirm"}); exit != 0 {
			t.Errorf("--no-confirm: exit = %d", exit)
		}
	})
	if got := contents(t, dir); got["old"] != "keep;\n" || got["mine"] != "stop;" || len(got) != 2 {
		t.Errorf("files = %q; want old updated, mine kept, nothing added", got)
	}
}

func TestSyncLocal(t *testing.T) {
	signedIn(t)
	dir := dirWith(t, map[string]string{"old": "stop;", "mine": "stop;"})

	stdout(t, func() {
		if exit := runSyncLocal([]string{"--filters-dir", dir, "--dry-run"}); exit != 0 {
			t.Errorf("dry run: exit = %d", exit)
		}
	})
	if got := contents(t, dir); len(got) != 2 || got["old"] != "stop;" {
		t.Errorf("dry run changed files: %q", got)
	}

	atTerminal(t)
	titles := answer(t, "View details", "Write files")
	stdout(t, func() {
		if exit := runSyncLocal([]string{"--filters-dir", dir}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if len(*titles) != 2 || !strings.Contains((*titles)[0], "0 new, 1 overwritten, 1 deleted") {
		t.Errorf("questions = %q", *titles)
	}
	if got := contents(t, dir); len(got) != 1 || got["old"] != "keep;\n" {
		t.Errorf("files = %q, want only old.sieve from Proton", got)
	}
}

func TestFetch(t *testing.T) {
	signedIn(t)

	stdout(t, func() {
		if exit := runFetch([]string{"--filters-dir", t.TempDir()}); exit != 1 {
			t.Errorf("no names, no terminal: exit = %d, want 1", exit)
		}
		save(t, credentials.Keyring{}, "default", "uid", "token")
		if exit := runFetch([]string{"--filters-dir", t.TempDir(), "nope"}); exit != 1 {
			t.Errorf("unknown name: exit = %d, want 1", exit)
		}
	})

	// A new file is written without asking, even into a missing folder.
	dir := filepath.Join(t.TempDir(), "filters")
	stdout(t, func() {
		if exit := runFetch([]string{"--filters-dir", dir, "old"}); exit != 0 {
			t.Errorf("new file: exit = %d", exit)
		}
	})
	if got := contents(t, dir)["old"]; got != "keep;\n" {
		t.Errorf("new file: old.sieve = %q", got)
	}

	// An overwrite asks first.
	dir = dirWith(t, map[string]string{"old": "stop;"})
	stdout(t, func() {
		if exit := runFetch([]string{"--filters-dir", dir, "old"}); exit != 1 {
			t.Errorf("overwrite without terminal: exit = %d, want 1", exit)
		}
	})
	if got := contents(t, dir)["old"]; got != "stop;" {
		t.Errorf("overwrite without --no-confirm: old.sieve = %q", got)
	}

	// In a terminal, pick from the list; the differing filter is red.
	atTerminal(t)
	var shown []string
	oldMany := chooseMany
	t.Cleanup(func() { chooseMany = oldMany })
	chooseMany = func(_ string, items []string) ([]int, bool) {
		shown = items
		return []int{0}, true
	}
	answer(t, "Write files")
	stdout(t, func() {
		if exit := runFetch([]string{"--filters-dir", dir}); exit != 0 {
			t.Errorf("picked: exit = %d", exit)
		}
	})
	if len(shown) != 1 || !strings.Contains(shown[0], "\x1b[31m") || !strings.Contains(shown[0], "differs locally") {
		t.Errorf("list = %q, want old in red", shown)
	}
	if got := contents(t, dir)["old"]; got != "keep;\n" {
		t.Errorf("picked: old.sieve = %q", got)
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

func TestPick_SkipsGaps(t *testing.T) {
	items := []string{"a", "", "b"}
	for _, tt := range []struct {
		keys keys
		want int
	}{
		{keys{"\x1b[B", "\r"}, 2},
		{keys{"\x1b[A", "\r"}, 2},
		{keys{"\x1b[B", "\x1b[B", "\r"}, 0},
	} {
		got, ok := pick(&tt.keys, &bytes.Buffer{}, "title", items)
		if !ok || got != tt.want {
			t.Errorf("pick = %d, %v; want %d", got, ok, tt.want)
		}
	}
}

func TestPickMany(t *testing.T) {
	items := []string{"a", "b", "c"}
	for _, tt := range []struct {
		name string
		keys keys
		want []int
		ok   bool
	}{
		{"tick two", keys{" ", "\x1b[B", "\x1b[B", " ", "\r"}, []int{0, 2}, true},
		{"untick", keys{" ", " ", "\r"}, nil, true},
		{"a ticks all", keys{"a", "\r"}, []int{0, 1, 2}, true},
		{"a twice clears", keys{"a", "a", "\r"}, nil, true},
		{"esc stops", keys{" ", "\x1b"}, nil, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := pickMany(&tt.keys, &bytes.Buffer{}, "title", items)
			if ok != tt.ok || !slices.Equal(got, tt.want) {
				t.Errorf("pickMany = %v, %v; want %v, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestSyncCloud_WithoutDeletion(t *testing.T) {
	// The fake has "old"; the folder has "new". A full sync deletes old.
	dir := writeFilters(t, "new")

	f := syncAtTerminal(t)
	titles := answer(t, "Start without deletion")
	stdout(t, func() {
		if exit := runSync([]string{"--filters-dir", dir}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if len(*titles) != 1 || !strings.HasPrefix((*titles)[0], "Sync to cloud: 1 new, 0 changed, 1 deleted") {
		t.Errorf("question = %q", *titles)
	}
	if m := f.mutations(); !slices.Equal(m, []string{"POST"}) {
		t.Errorf("mutations = %v, want only the create", m)
	}

	// --no-delete --no-confirm: no question, no deletion.
	f = syncAtTerminal(t)
	titles = answer(t)
	stdout(t, func() {
		if exit := runSync([]string{"--filters-dir", dir, "--no-delete", "--no-confirm"}); exit != 0 {
			t.Errorf("--no-delete --no-confirm: exit = %d", exit)
		}
	})
	if len(*titles) != 0 || !slices.Equal(f.mutations(), []string{"POST"}) {
		t.Errorf("--no-delete --no-confirm: asked %q, mutations %v", *titles, f.mutations())
	}

	// --no-delete still asks, and doesn't offer the choice it already made.
	syncAtTerminal(t)
	var offered []string
	old := choose
	t.Cleanup(func() { choose = old })
	choose = func(_ string, items []string) (int, bool) {
		offered = items
		return len(items) - 1, true
	}
	stdout(t, func() { runSync([]string{"--filters-dir", dir, "--no-delete"}) })
	if want := []string{"Start sync", "View details", "Stop"}; !slices.Equal(offered, want) {
		t.Errorf("--no-delete offered %q, want %q", offered, want)
	}
}

func TestSyncLocal_WithoutDeletion(t *testing.T) {
	signedIn(t)
	atTerminal(t)
	dir := dirWith(t, map[string]string{"old": "stop;", "mine": "stop;"})
	answer(t, "Start without deletion")
	stdout(t, func() {
		if exit := runSyncLocal([]string{"--filters-dir", dir}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if got := contents(t, dir); got["old"] != "keep;\n" || got["mine"] != "stop;" {
		t.Errorf("files = %q, want old updated and mine kept", got)
	}
}
