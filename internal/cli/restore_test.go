package cli

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/johnforeland/proton-filter-cli/internal/backup"
)

// backupAt saves a backup of side in the default profile's backup folder.
func backupAt(t *testing.T, side string, at time.Time, scripts map[string]string) string {
	t.Helper()
	app, _ := d.appDir()
	dir := backup.Dir(filepath.Join(app, "default", "backups"), side, at)
	ev := backup.Event{Event: "sync", Side: side, Changes: []backup.Change{backup.NewChange("a", "update", "x", "y")}}
	if err := backup.Write(dir, 10, scripts, ev, at); err != nil {
		t.Fatal(err)
	}
	return filepath.Base(dir)
}

func TestRestore_LocalFromScreen(t *testing.T) {
	signedIn(t)
	atTerminal(t)
	fixTime(t)
	older := backupAt(t, "local", time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), map[string]string{"one": "stop;"})
	backupAt(t, "local", time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC), map[string]string{"one": "keep;", "two": "keep;"})
	dir := dirWith(t, map[string]string{"one": "keep;", "three": "keep;"})

	seen := screenAnswers(t,
		screenStep{choose: "local   2026-12-01"},
		screenStep{choose: "Go to confirmation"},
		screenStep{choose: "Start restore now"},
	)
	var exit int
	stdout(t, func() { exit = runRestore([]string{"--filters-dir", dir}) })
	if exit != 0 {
		t.Fatalf("exit = %d", exit)
	}
	if rows := (*seen)[0].rows; !strings.HasPrefix(plain(rows[0].Text), "local   2026-12-02") {
		t.Errorf("first row = %q, want the newest backup first", plain(rows[0].Text))
	}
	if got := plain((*seen)[1].header[0]); got != "Restore local from 2026-12-01 09:00:00 UTC" {
		t.Errorf("title = %q", got)
	}
	if got := contents(t, dir); len(got) != 1 || got["one"] != "stop;\n" {
		t.Errorf("files = %q, want only one.sieve as in %s", got, older)
	}
	app, _ := d.appDir()
	now := contents(t, filepath.Join(app, "default", "backups", "local", "20261220T143005Z"))
	if now["one"] != "keep;" || now["three"] != "keep;" {
		t.Errorf("the files from before the restore weren't backed up: %q", now)
	}
	events, _ := backup.List(filepath.Join(app, "default", "backups"), "local")
	if events[0].Event.Event != "restore" || events[0].Event.From != "backup" {
		t.Errorf("event = %+v, want a restore event", events[0].Event)
	}
}

func TestRestore_ProtonByName(t *testing.T) {
	f := syncAtTerminal(t)
	fixTime(t)
	name := backupAt(t, "proton", time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), map[string]string{"old": "keep;", "gone": "keep;"})
	backupAt(t, "local", time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC), map[string]string{"x": "keep;"})

	out := stdout(t, func() {
		if exit := runRestore([]string{"--dry-run", name}); exit != 0 {
			t.Errorf("dry run: exit = %d", exit)
		}
	})
	if !strings.Contains(plain(out), "Restore proton from 2026-12-01 09:00:00 UTC") || !strings.Contains(plain(out), "gone") {
		t.Errorf("dry run printed %q", out)
	}
	if len(f.mutations()) != 0 {
		t.Errorf("a dry run changed %v", f.mutations())
	}

	f.calls = nil
	stdout(t, func() {
		if exit := runRestore([]string{"--no-confirm", name}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if m := f.mutations(); !slices.Equal(m, []string{"POST"}) {
		t.Errorf("mutations = %v, want one create (the fake already has old)", m)
	}
}

func TestRestore_Refusals(t *testing.T) {
	signedIn(t)
	atTerminal(t)
	fixTime(t)
	dir := dirWith(t, nil)
	out := stdout(t, func() {
		if exit := runRestore([]string{"--filters-dir", dir}); exit != 0 {
			t.Errorf("no backups: exit = %d", exit)
		}
	})
	if !strings.Contains(out, "No backups yet.") {
		t.Errorf("printed %q", out)
	}

	name := backupAt(t, "local", time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), map[string]string{"a": "keep;"})
	backupAt(t, "proton", time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), map[string]string{"a": "keep;"})
	d.interactive = func() bool { return false }
	for _, args := range [][]string{
		{"--filters-dir", dir},                          // no terminal, no name
		{"--filters-dir", dir, "nope"},                  // unknown name
		{"--filters-dir", dir, name},                    // both sides have it
		{"--filters-dir", dir, "--side", "mars"},        // not a side
		{"--filters-dir", dir, "a", "b"},                // two names
		{"--filters-dir", dir, "--side", "local", name}, // no terminal, no --no-confirm
	} {
		var exit int
		stdout(t, func() { exit = runRestore(args) })
		if exit != 1 {
			t.Errorf("%v: exit = %d, want 1", args, exit)
		}
	}
	if got := contents(t, dir); len(got) != 0 {
		t.Errorf("a refused restore wrote %q", got)
	}
}
