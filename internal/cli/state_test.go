package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/johnforeland/proton-filter-cli/v2/pkg/sieve"
)

// The fake API has one filter, "old", with the script "keep;".

func stateIn(t *testing.T, dir string) *sieve.State {
	t.Helper()
	s, err := sieve.LoadState(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func writeState(t *testing.T, dir string, s *sieve.State) {
	t.Helper()
	if err := s.Save(dir); err != nil {
		t.Fatal(err)
	}
}

func writes(f *fakeAPI) []string {
	var out []string
	for _, c := range f.calls {
		if c != "list" && !strings.HasPrefix(c, "refresh ") {
			out = append(out, c)
		}
	}
	return out
}

func TestSync_StateDisables(t *testing.T) {
	f := signedIn(t)
	dir := dirWith(t, map[string]string{"old": "keep;"})
	writeState(t, dir, &sieve.State{Disabled: []string{"old"}})
	stdout(t, func() {
		if exit := runSync([]string{"--to", "proton", "--no-confirm", "--filters-dir", dir}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if got := writes(f); !slices.Equal(got, []string{"disable"}) {
		t.Errorf("writes = %q, want only the disable", got)
	}
}

func TestSync_NoStateLeavesADisabledFilter(t *testing.T) {
	f := signedIn(t)
	f.disabled = true
	dir := dirWith(t, map[string]string{"old": "keep;"})
	out := stdout(t, func() { runSync([]string{"--to", "proton", "--no-confirm", "--filters-dir", dir}) })
	if !strings.Contains(out, "Already in sync") || len(writes(f)) != 0 {
		t.Errorf("writes %q, output:\n%s", writes(f), out)
	}
}

// Copying a backup back keeps a disabled filter disabled.
func TestBackup_KeepsStatus(t *testing.T) {
	f := signedIn(t)
	f.disabled = true
	fixTime(t)
	dir := dirWith(t, map[string]string{})
	stdout(t, func() { runDelete([]string{"--from", "proton", "old", "--no-confirm", "--filters-dir", dir}) })
	app, _ := d.appDir()
	backup := filepath.Join(app, "default", "backups", "proton", "20261220T143005Z")
	if s := stateIn(t, backup); !s.IsDisabled("old") {
		t.Errorf("the backup's filters.json = %+v", s)
	}
}

func TestSync_ExitCodeAndDiff(t *testing.T) {
	signedIn(t)
	differs := dirWith(t, map[string]string{"old": "stop;"})
	same := dirWith(t, map[string]string{"old": "keep;"})
	for _, tt := range []struct {
		args []string
		want int
	}{
		{[]string{"--to", "proton", "--dry-run", "--exit-code", "--filters-dir", differs}, 2},
		{[]string{"--to", "proton", "--dry-run", "--exit-code", "--no-update", "--filters-dir", differs}, 0},
		{[]string{"--to", "proton", "--dry-run", "--exit-code", "--filters-dir", same}, 0},
		{[]string{"--to", "proton", "--exit-code", "--filters-dir", same}, 1}, // needs --dry-run
	} {
		stdout(t, func() {
			if exit := runSync(tt.args); exit != tt.want {
				t.Errorf("%v: exit = %d, want %d", tt.args, exit, tt.want)
			}
		})
	}
	out := stdout(t, func() { runSync([]string{"--to", "proton", "--dry-run", "--diff", "--filters-dir", differs}) })
	if !strings.Contains(out, "-keep;") || !strings.Contains(out, "+stop;") {
		t.Errorf("no diff:\n%s", out)
	}
	for dir, want := range map[string]int{differs: 2, same: 0} {
		stdout(t, func() {
			if exit := runList([]string{"--exit-code", "--filters-dir", dir}); exit != want {
				t.Errorf("list: exit = %d, want %d", exit, want)
			}
		})
	}
}

func TestSync_ViewChanges(t *testing.T) {
	f := syncAtTerminal(t)
	dir := dirWith(t, map[string]string{"old": "stop;"})
	gridAnswers(t, gridStep{press: "button old"}, gridStep{press: "Back"})
	seen := screenAnswers(t,
		screenStep{choose: "View changes"},
		screenStep{choose: "Back"}, // from the diff
		screenStep{choose: "Cancel"},
	)
	stdout(t, func() { runSync([]string{"--to", "proton", "--filters-dir", dir}) })
	if diff := plain(strings.Join((*seen)[1].header, "\n")); !strings.Contains(diff, "keep;") || !strings.Contains(diff, "stop;") {
		t.Errorf("the diff view:\n%s", diff)
	}
	if len(f.mutations()) != 0 {
		t.Errorf("changed %v", f.mutations())
	}
}

func TestSyncToLocal_WritesState(t *testing.T) {
	f := signedIn(t)
	f.disabled = true
	dir := dirWith(t, map[string]string{"old": "keep;"})
	stdout(t, func() { runSync([]string{"--to", "local", "--no-confirm", "--filters-dir", dir}) })
	want := &sieve.State{Order: []string{"old"}, Disabled: []string{"old"}}
	if got := stateIn(t, dir); !got.Equal(want) {
		t.Errorf("filters.json = %+v", got)
	}
	// Then there is nothing left to do.
	out := stdout(t, func() { runSync([]string{"--to", "local", "--no-confirm", "--filters-dir", dir}) })
	if !strings.Contains(out, "Already in sync") {
		t.Errorf("second sync:\n%s", out)
	}
}

func TestRename(t *testing.T) {
	f := signedIn(t)
	fixTime(t)
	dir := dirWith(t, map[string]string{"old": "stop;", "other": "stop;"})
	writeState(t, dir, &sieve.State{Order: []string{"old", "other"}, Disabled: []string{"old"}})

	// Names that are taken, missing or unusable change nothing.
	for _, args := range [][]string{{"old", "other"}, {"nope", "x"}, {"old", "a/b"}, {"old", "old"}, {"old", "a\u202eb"}, {"old"}} {
		stdout(t, func() {
			if exit := runRename(append(args, "--no-confirm", "--filters-dir", dir)); exit != 1 {
				t.Errorf("%v: exit = %d, want 1", args, exit)
			}
		})
	}
	if len(f.mutations()) != 0 {
		t.Fatalf("errors changed %v", f.mutations())
	}

	out := stdout(t, func() {
		if exit := runRename([]string{"old", "new", "--no-confirm", "--filters-dir", dir}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	got := contents(t, dir)
	if got["new"] != "stop;" || got["old"] != "" || !slices.Equal(f.mutations(), []string{"PUT"}) {
		t.Errorf("files %q, mutations %v", got, f.mutations())
	}
	if s := stateIn(t, dir); !slices.Equal(s.Order, []string{"new", "other"}) || !s.IsDisabled("new") {
		t.Errorf("filters.json = %+v", s)
	}
	if !strings.Contains(plain(out), "- old → new") {
		t.Errorf("output:\n%s", out)
	}
	noBackups(t)
}

func TestSync_NothingChosenMakesNoBackup(t *testing.T) {
	signedIn(t)
	dir := dirWith(t, map[string]string{"new": "keep;"})
	out := stdout(t, func() {
		if exit := runSync([]string{"--from", "local", "--to", "proton", "--no-create", "--no-delete", "--no-confirm", "--filters-dir", dir}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if !strings.Contains(out, "Nothing chosen") {
		t.Errorf("output:\n%s", out)
	}
	noBackups(t)
}

func TestRename_DisabledStaysDisabled(t *testing.T) {
	f := signedIn(t)
	f.disabled = true
	dir := dirWith(t, map[string]string{})
	stdout(t, func() {
		if exit := runRename([]string{"old", "new", "--no-confirm", "--filters-dir", dir}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if got := writes(f); !slices.Equal(got, []string{"PUT", "disable"}) {
		t.Errorf("writes = %q, want the rename, then the disable", got)
	}
}

func TestRename_ProtonFailureKeepsTheFile(t *testing.T) {
	f := signedIn(t)
	f.failWrite = "PUT"
	dir := dirWith(t, map[string]string{"old": "stop;"})
	stdout(t, func() {
		if exit := runRename([]string{"old", "new", "--no-confirm", "--filters-dir", dir}); exit != 1 {
			t.Errorf("exit = %d, want 1", exit)
		}
	})
	if _, err := os.Stat(filepath.Join(dir, "old.sieve")); err != nil {
		t.Errorf("the file was renamed: %v", err)
	}
}
