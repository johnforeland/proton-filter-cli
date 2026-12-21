package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/johnforeland/proton-filter-cli/internal/ui"
)

// noBackups fails the test if anything was backed up.
func noBackups(t *testing.T) {
	t.Helper()
	app, _ := d.appDir()
	if found, _ := filepath.Glob(filepath.Join(app, "default", "backups", "*", "*")); len(found) != 0 {
		t.Errorf("backups were made: %v", found)
	}
}

// changeOnList switches the Proton filter off just before the nth listing, as
// if someone edited it while the command was running.
func changeOnList(f *fakeAPI, n int) {
	lists := 0
	f.onList = func() {
		if lists++; lists == n {
			f.disabled = true
		}
	}
}

func TestProtonChangedSinceListed_ChangesNothing(t *testing.T) {
	for _, tt := range []struct {
		name string
		at   int // the listing that is the check before changing
		run  func(dir string) int
	}{
		{"sync", 3, func(dir string) int {
			return runSync([]string{"--to", "proton", "--no-confirm", "--filters-dir", dir})
		}},
		{"copy", 3, func(dir string) int {
			return runCopy([]string{"--to", "proton", "--all", "--no-confirm", "--filters-dir", dir})
		}},
		{"delete", 2, func(dir string) int {
			return runDelete([]string{"--from", "proton", "old", "--no-confirm", "--filters-dir", dir})
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := signedIn(t)
			changeOnList(f, tt.at)
			dir := dirWith(t, map[string]string{"old": "stop;"})
			stdout(t, func() {
				if exit := tt.run(dir); exit != 1 {
					t.Errorf("exit = %d, want 1", exit)
				}
			})
			if m := f.mutations(); len(m) != 0 {
				t.Errorf("changed %v", m)
			}
			noBackups(t)
		})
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

func TestPartialFailure_SaysWhereTheBackupIs(t *testing.T) {
	for _, tt := range []struct {
		name string
		run  func(dir string) int
	}{
		{"copy", func(dir string) int {
			return runCopy([]string{"--to", "proton", "old", "--no-confirm", "--filters-dir", dir})
		}},
		{"delete", func(dir string) int {
			return runDelete([]string{"--from", "proton", "old", "--no-confirm", "--filters-dir", dir})
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := signedIn(t)
			f.failWrites = true
			dir := dirWith(t, map[string]string{"old": "stop;"})
			out := stdout(t, func() {
				if exit := tt.run(dir); exit != 1 {
					t.Errorf("exit = %d, want 1", exit)
				}
			})
			if !strings.Contains(plain(out), "Old Proton filters are backed up in") {
				t.Errorf("no backup location:\n%s", out)
			}
		})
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
