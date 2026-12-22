package cli

import (
	"github.com/johnforeland/proton-filter-cli/v2/internal/ui"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The fake API has one filter, "old", with the script "keep;".

// noBackups fails the test if any backup was written.
func noBackups(t *testing.T) {
	t.Helper()
	app, _ := d.appDir()
	if _, err := os.Stat(filepath.Join(app, "default", "backups")); err == nil {
		t.Error("a backup was made")
	}
}

func TestCopy_PartialFailureSaysWhatWorked(t *testing.T) {
	f := signedIn(t)
	f.failWrite = "POST"
	dir := dirWith(t, map[string]string{"new": "stop;", "old": "stop;"})
	out := stdout(t, func() {
		if exit := runCopy([]string{"--from", "local", "--to", "proton", "--all", "--no-confirm", "--filters-dir", dir}); exit != 1 {
			t.Errorf("exit = %d, want 1", exit)
		}
	})
	got := plain(out)
	if !strings.Contains(got, "Copied the following filter to Proton:\n\n- old") || strings.Contains(got, "- new") {
		t.Errorf("should list only what worked:\n%s", got)
	}
	if !strings.Contains(got, "Old Proton filters are backed up in") {
		t.Errorf("the backup isn't named:\n%s", got)
	}
}

func TestDelete_PartialFailureSaysWhatWorked(t *testing.T) {
	f := signedIn(t)
	f.failWrite = "DELETE"
	dir := dirWith(t, map[string]string{"old": "stop;"})
	out := stdout(t, func() {
		if exit := runDelete([]string{"--from", "both", "old", "--no-confirm", "--filters-dir", dir}); exit != 1 {
			t.Errorf("exit = %d, want 1", exit)
		}
	})
	got := plain(out)
	for _, want := range []string{"Deleted the following filter locally only:", "Old local filters are backed up in", "Old Proton filters are backed up in"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing:\n%s", want, got)
		}
	}
}

func TestCopy_RejectedScriptLeavesNoBackup(t *testing.T) {
	for name, tt := range map[string]struct {
		script string
		reject bool
	}{
		"lint":   {script: "frobnicate;"},
		"proton": {script: "stop;", reject: true},
	} {
		t.Run(name, func(t *testing.T) {
			f := signedIn(t)
			f.reject = tt.reject
			dir := dirWith(t, map[string]string{"new": tt.script})
			stdout(t, func() {
				if exit := runCopy([]string{"--from", "local", "--to", "proton", "new", "--no-confirm", "--filters-dir", dir}); exit != 1 {
					t.Errorf("exit = %d, want 1", exit)
				}
			})
			if m := f.mutations(); len(m) != 0 {
				t.Errorf("mutations = %v", m)
			}
			if name == "lint" && len(f.calls) != 0 {
				t.Errorf("lint should stop before signing in: %v", f.calls)
			}
			noBackups(t)
		})
	}
}

// A filter edited on Proton while a screen is open stops the command.
func TestChangedOnProtonStopsBeforeChanging(t *testing.T) {
	for name, run := range map[string]func(t *testing.T, dir string) int{
		"sync": func(t *testing.T, dir string) int {
			screenAnswers(t, screenStep{choose: "Sync filters"})
			return runSync([]string{"--to", "proton", "--filters-dir", dir})
		},
		"copy": func(t *testing.T, dir string) int {
			screenAnswers(t, screenStep{choose: "Start copy now"})
			return runCopy([]string{"--from", "local", "--to", "proton", "new", "--filters-dir", dir})
		},
		"delete": func(t *testing.T, dir string) int {
			screenAnswers(t, screenStep{choose: "Delete now"})
			return runDelete([]string{"--from", "proton", "old", "--filters-dir", dir})
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := signedIn(t)
			atTerminal(t)
			f.changed = true
			dir := dirWith(t, map[string]string{"new": "stop;"})
			stdout(t, func() {
				if exit := run(t, dir); exit != 1 {
					t.Errorf("exit = %d, want 1", exit)
				}
			})
			if m := f.mutations(); len(m) != 0 {
				t.Errorf("mutations = %v", m)
			}
			noBackups(t)
		})
	}
}

// Sync changes what it listed, without listing again.
func TestSync_ListsOnce(t *testing.T) {
	f := signedIn(t)
	dir := dirWith(t, map[string]string{"new": "stop;"})
	stdout(t, func() { runSync([]string{"--to", "proton", "--no-confirm", "--filters-dir", dir}) })
	if f.lists != 1 || !slices.Equal(f.mutations(), []string{"DELETE", "POST"}) {
		t.Errorf("lists = %d, mutations = %v", f.lists, f.mutations())
	}
}

func TestLocalChangedSinceListed_ChangesNothing(t *testing.T) {
	signedIn(t)
	atTerminal(t)
	dir := dirWith(t, map[string]string{"mine": "stop;"})
	d.showScreen = func(_ []string, rows []ui.Row) (int, []ui.Row, bool) {
		t.Fatal("unexpected screen")
		return 0, rows, false
	}
	old := d.showLive
	t.Cleanup(func() { d.showLive = old })
	d.showLive = func(_ func([]ui.Row) []string, rows []ui.Row) (int, []ui.Row, bool) {
		// Edited while the choice screen is open.
		if err := os.WriteFile(filepath.Join(dir, "mine.sieve"), []byte("keep;"), 0o644); err != nil {
			t.Fatal(err)
		}
		return 4, rows, true // Sync filters
	}
	stdout(t, func() {
		if exit := runSync([]string{"--to", "local", "--filters-dir", dir}); exit != 1 {
			t.Errorf("exit = %d, want 1", exit)
		}
	})
	if got := contents(t, dir); len(got) != 1 || got["mine"] != "keep;" {
		t.Errorf("files = %q, want only the edited one", got)
	}
	noBackups(t)
}

func TestCopy_ChecksBeforeAnythingElse(t *testing.T) {
	f := signedIn(t)
	dir := dirWith(t, map[string]string{"bad": "if {{{"})
	for _, extra := range []string{"--dry-run", "--no-confirm"} {
		stdout(t, func() {
			if exit := runCopy([]string{"--to", "proton", "bad", extra, "--filters-dir", dir}); exit != 1 {
				t.Errorf("%s: exit = %d, want 1", extra, exit)
			}
		})
	}
	if len(f.calls) != 0 {
		t.Errorf("the session was used for a script that fails lint: %v", f.calls)
	}
	noBackups(t)
}

func TestDelete_RepeatedName(t *testing.T) {
	f := signedIn(t)
	out := stdout(t, func() {
		if exit := runDelete([]string{"--from", "proton", "old", "old", "--no-confirm", "--filters-dir", t.TempDir()}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if m := f.mutations(); !slices.Equal(m, []string{"DELETE"}) || strings.Count(plain(out), "- old") != 1 {
		t.Errorf("mutations = %v, output:\n%s", m, out)
	}
}

func TestHelp_RunTakesNames(t *testing.T) {
	setup(t, &fakeAPI{})
	out := captureHelp(t)
	dispatch([]string{"run", "--help"})
	if !strings.Contains(out.String(), "run [name...] [flags]") {
		t.Errorf("help:\n%s", out)
	}
}
