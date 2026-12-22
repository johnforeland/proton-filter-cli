package cli

import (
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
