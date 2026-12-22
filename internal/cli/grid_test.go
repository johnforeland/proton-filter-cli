package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/johnforeland/proton-filter-cli/v2/internal/ui"
)

// gridStep is one answer to a grid: boxes to tick, then what to press.
type gridStep struct {
	tick  [][2]string // {row name, column title}
	press string      // an action's text, "button <row name>", or "" for Esc
}

// gridAnswers makes showGrid answer for the person, and records what it showed.
func gridAnswers(t *testing.T, steps ...gridStep) *[][][]ui.Cell {
	t.Helper()
	var shown [][][]ui.Cell
	old := d.showGrid
	t.Cleanup(func() { d.showGrid = old })
	d.showGrid = func(header, cols []string, rows [][]ui.Cell, actions []ui.Row, at ui.GridPos) (ui.GridEvent, [][]ui.Cell, bool) {
		shown = append(shown, rows)
		if len(steps) == 0 {
			t.Errorf("unexpected grid %q", plain(strings.Join(header, " / ")))
			return ui.GridEvent{Action: -1}, rows, false
		}
		step := steps[0]
		steps = steps[1:]
		cp := make([][]ui.Cell, len(rows))
		for i, r := range rows {
			cp[i] = append([]ui.Cell(nil), r...)
		}
		rowOf := func(name string) int {
			for i, r := range cp {
				if r[0].Text == name {
					return i
				}
			}
			t.Fatalf("no row %q", name)
			return -1
		}
		for _, tk := range step.tick {
			r := rowOf(tk[0])
			c := slices.Index(cols, tk[1])
			if c < 0 || !cp[r][c].Active() {
				t.Errorf("can't tick %q in %q", tk[0], tk[1])
				continue
			}
			on := !cp[r][c].On
			for i := range cp[r] {
				if cp[r][i].Kind == ui.CellCheck {
					cp[r][i].On = false
				}
			}
			cp[r][c].On = on
		}
		if after, ok := strings.CutPrefix(step.press, "button "); ok {
			r := rowOf(after)
			for c, cl := range cp[r] {
				if cl.Kind == ui.CellButton {
					return ui.GridEvent{Pos: ui.GridPos{R: r, C: c}, Action: -1}, cp, true
				}
			}
			t.Fatalf("row %q has no button", after)
		}
		for i, a := range actions {
			if step.press != "" && strings.HasPrefix(a.Text, step.press) {
				return ui.GridEvent{Pos: ui.GridPos{R: len(cp) + i}, Action: i}, cp, true
			}
		}
		if step.press != "" {
			t.Fatalf("no action %q", step.press)
		}
		return ui.GridEvent{Action: -1}, cp, false
	}
	return &shown
}

func TestDirection(t *testing.T) {
	for _, tt := range []struct {
		from, to, src, dst string
		bad                bool
	}{
		{"local", "proton", "local", "proton", false},
		{"proton", "local", "proton", "local", false},
		{"", "proton", "local", "proton", false},
		{"proton", "", "proton", "local", false},
		{"", "", "", "", false},
		{"local", "local", "", "", true},
		{"mars", "", "", "", true},
		{"", "both", "", "", true},
	} {
		src, dst, err := direction(tt.from, tt.to)
		if (err != nil) != tt.bad || src != tt.src || dst != tt.dst {
			t.Errorf("direction(%q, %q) = %q, %q, %v", tt.from, tt.to, src, dst, err)
		}
	}
}

func TestFiltersPathSetting(t *testing.T) {
	setup(t, &fakeAPI{})
	d.colour = false
	app, _ := d.appDir()
	if s, _ := loadSettings("default"); s.FiltersDir != filepath.Join(app, "default", "filters") {
		t.Errorf("default filters-path = %q, want the app folder's filters", s.FiltersDir)
	}
	dir := dirWith(t, map[string]string{"a": "keep;\n"})
	stdout(t, func() {
		if exit := runSettings([]string{"filters-path", dir}); exit != 0 {
			t.Errorf("settings: exit = %d", exit)
		}
		// With no --filters-dir, lint reads the setting.
		if exit := runCheck(nil); exit != 0 {
			t.Errorf("lint with the setting: exit = %d", exit)
		}
		if exit := runCheck([]string{"--filters-dir", t.TempDir()}); exit != 1 {
			t.Errorf("--filters-dir overrides the setting: exit = %d, want 1 (no files)", exit)
		}
	})
}

func TestResolveDir_CreatesTheSettingsFolder(t *testing.T) {
	setup(t, &fakeAPI{})
	dir, ok := resolveDir("", "default")
	if !ok {
		t.Fatal("resolveDir failed")
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.Errorf("the default filters folder wasn't created: %v", err)
	}
	// A folder given with --filters-dir is used as is, never created.
	missing := filepath.Join(t.TempDir(), "nope")
	if got, _ := resolveDir(missing, "default"); got != missing {
		t.Errorf("resolveDir(%q) = %q", missing, got)
	}
	if _, err := os.Stat(missing); err == nil {
		t.Error("--filters-dir was created")
	}
}

// Each profile has its own folder with its own settings, filters and backups.
func TestProfiles_HaveSeparateFoldersAndSettings(t *testing.T) {
	setup(t, &fakeAPI{})
	d.colour = false
	app, _ := d.appDir()
	for _, profile := range []string{"default", "work"} {
		s, err := loadSettings(profile)
		if err != nil {
			t.Fatal(err)
		}
		if s.FiltersDir != filepath.Join(app, profile, "filters") || s.BackupDir != filepath.Join(app, profile, "backups") {
			t.Errorf("%s: settings = %+v", profile, s)
		}
		if got := backupDir(s, "proton"); !strings.HasPrefix(got, filepath.Join(app, profile, "backups", "proton")) {
			t.Errorf("%s: backup goes to %s", profile, got)
		}
	}
	stdout(t, func() {
		if exit := runSettings([]string{"--profile", "work", "backups-kept", "3"}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	work, _ := loadSettings("work")
	def, _ := loadSettings("default")
	if work.BackupsKept != 3 || def.BackupsKept != 10 {
		t.Errorf("work keeps %d, default keeps %d; want 3 and 10", work.BackupsKept, def.BackupsKept)
	}
	if _, err := os.Stat(filepath.Join(app, "work", "settings.json")); err != nil {
		t.Errorf("no settings file in the profile's folder: %v", err)
	}
	// The default profile's filters folder is made on demand, and only its own.
	dir, _ := resolveDir("", "work")
	if dir != filepath.Join(app, "work", "filters") {
		t.Errorf("work's filters folder = %q", dir)
	}
	if _, err := os.Stat(filepath.Join(app, "default", "filters")); err == nil {
		t.Error("resolving work's folder made default's")
	}
}

// The settings file from before profiles had their own still sets how many
// backups to keep.
func TestSettings_LegacyFileKeepsBackupCount(t *testing.T) {
	setup(t, &fakeAPI{})
	app, _ := d.appDir()
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "settings.json"), []byte(`{"backup_dir":"/elsewhere","backups_kept":4}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, _ := loadSettings("default")
	if s.BackupsKept != 4 || s.BackupDir != filepath.Join(app, "default", "backups") {
		t.Errorf("settings = %+v", s)
	}
}
