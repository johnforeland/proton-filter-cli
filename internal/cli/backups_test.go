package cli

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/johnforeland/proton-filter-cli/v2/internal/ui"
)

func TestWhen(t *testing.T) {
	now := time.Date(2026, 12, 21, 20, 0, 0, 0, time.Local)
	for _, tt := range []struct {
		at   time.Time
		want string
	}{
		{time.Date(2026, 12, 21, 19, 33, 17, 0, time.Local), "today, 19:33:17"},
		{time.Date(2026, 12, 20, 20, 30, 15, 0, time.Local), "yesterday, 20:30:15"},
		{time.Date(2026, 12, 14, 19, 33, 17, 0, time.Local), "14th December, 19:33:17"},
		{time.Date(2026, 12, 2, 20, 30, 15, 0, time.Local), "2nd December, 20:30:15"},
		{time.Date(2026, 12, 3, 8, 0, 0, 0, time.Local), "3rd December, 08:00:00"},
		{time.Date(2026, 12, 11, 8, 0, 0, 0, time.Local), "11th December, 08:00:00"},
		{time.Date(2025, 12, 22, 8, 0, 0, 0, time.Local), "22nd December 2025, 08:00:00"},
	} {
		if got := when(tt.at, now); got != tt.want {
			t.Errorf("when(%v) = %q, want %q", tt.at, got, tt.want)
		}
	}
}

func TestBackup_ListsAndOpens(t *testing.T) {
	signedIn(t)
	atTerminal(t)
	fixTime(t)
	dir := dirWith(t, map[string]string{"new": "stop;"})
	stdout(t, func() { runSync([]string{"--to", "proton", "--filters-dir", dir, "--no-confirm"}) })

	var opened []string
	old, oldBox := d.openFolder, d.showBox
	t.Cleanup(func() { d.openFolder, d.showBox = old, oldBox })
	d.openFolder = func(dir string) error { opened = append(opened, dir); return nil }
	var cols []string
	var shown int
	d.showBox = func(header, c []string, rows [][]ui.Cell, actions []ui.Row, at ui.GridPos) (ui.GridEvent, [][]ui.Cell, bool) {
		cols = c
		shown++
		if shown == 1 { // open the one Proton backup, then go back
			return ui.GridEvent{Pos: ui.GridPos{R: 0, C: 0}, Action: -1}, rows, true
		}
		return ui.GridEvent{Action: 0}, rows, true
	}
	d.skipPause = false
	stdout(t, func() {
		if exit := runBackup(nil); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if strings.Join(cols, ",") != "Proton,local" {
		t.Errorf("columns = %v", cols)
	}
	app, _ := d.appDir()
	if want := filepath.Join(app, "default", "backups", "proton", "20261220T143005Z"); len(opened) != 1 || opened[0] != want {
		t.Errorf("opened %v, want [%s]", opened, want)
	}
	if shown != 2 || !d.skipPause {
		t.Errorf("the screen stays until Back: shown %d, skipPause %v", shown, d.skipPause)
	}
}

func TestBackup_None(t *testing.T) {
	signedIn(t)
	atTerminal(t)
	if out := stdout(t, func() { runBackup(nil) }); !strings.Contains(out, "No backups yet.") {
		t.Errorf("out = %q", out)
	}
}
