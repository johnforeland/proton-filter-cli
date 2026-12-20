package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestGrid_Keys(t *testing.T) {
	rows := [][]cell{
		{{text: "alpha"}, {kind: cellCheck}, {kind: cellCheck}, {kind: cellButton, text: "view"}},
		{{text: "beta"}, {text: "—"}, {kind: cellCheck}, {text: "same"}},
	}
	actions := []row{{text: "Go"}, {text: "Cancel"}}

	// The cursor starts on the first thing that can be chosen. Right moves to
	// the next, ticking one box clears the other in its row, and down skips
	// cells that can't be chosen.
	k := keys{" ", "\x1b[C", " ", "\x1b[B", " ", "\x1b[B", "\r"}
	ev, after, ok := grid(&k, &bytes.Buffer{}, []string{"title"}, []string{"Name", "A", "B", "C"}, rows, actions, gridPos{}, 100)
	if !ok || ev.action != 0 {
		t.Fatalf("event = %+v, ok = %v; want action 0", ev, ok)
	}
	if after[0][1].on || !after[0][2].on {
		t.Errorf("row 0 = %+v; want only the second box ticked", after[0])
	}
	if !after[1][2].on {
		t.Errorf("row 1 = %+v; want its box ticked", after[1])
	}
	if rows[0][1].on || rows[0][2].on {
		t.Error("the caller's cells were changed")
	}

	// Enter on a button reports its place; the cursor comes back there.
	k = keys{"\x1b[C", "\x1b[C", "\r"}
	ev, _, ok = grid(&k, &bytes.Buffer{}, nil, []string{"Name", "A", "B", "C"}, rows, actions, gridPos{}, 100)
	if !ok || ev.action != -1 || ev.pos != (gridPos{0, 3}) {
		t.Errorf("button: %+v, %v", ev, ok)
	}
	k = keys{"\r"}
	ev, _, _ = grid(&k, &bytes.Buffer{}, nil, []string{"Name", "A", "B", "C"}, rows, actions, ev.pos, 100)
	if ev.pos != (gridPos{0, 3}) {
		t.Errorf("start at %+v, want the button's place", ev.pos)
	}

	// Disabled boxes are skipped; up wraps to the last action; esc stops.
	dis := [][]cell{{{text: "x"}, {kind: cellCheck, disabled: true}, {kind: cellCheck}}}
	k = keys{"\x1b[A", "\r"}
	ev, _, ok = grid(&k, &bytes.Buffer{}, nil, []string{"N", "A", "B"}, dis, actions, gridPos{}, 100)
	if !ok || ev.action != 1 {
		t.Errorf("up from the top: %+v", ev)
	}
	k = keys{"\x1b"}
	if _, _, ok = grid(&k, &bytes.Buffer{}, nil, []string{"N", "A", "B"}, dis, actions, gridPos{}, 100); ok {
		t.Error("esc chose something")
	}
}

// gridStep is one answer to a grid: boxes to tick, then what to press.
type gridStep struct {
	tick  [][2]string // {row name, column title}
	press string      // an action's text, "button <row name>", or "" for Esc
}

// gridAnswers makes showGrid answer for the person, and records what it showed.
func gridAnswers(t *testing.T, steps ...gridStep) *[][][]cell {
	t.Helper()
	var shown [][][]cell
	old := showGrid
	t.Cleanup(func() { showGrid = old })
	showGrid = func(header, cols []string, rows [][]cell, actions []row, at gridPos) (gridEvent, [][]cell, bool) {
		shown = append(shown, rows)
		if len(steps) == 0 {
			t.Errorf("unexpected grid %q", plain(strings.Join(header, " / ")))
			return gridEvent{action: -1}, rows, false
		}
		step := steps[0]
		steps = steps[1:]
		cp := make([][]cell, len(rows))
		for i, r := range rows {
			cp[i] = append([]cell(nil), r...)
		}
		rowOf := func(name string) int {
			for i, r := range cp {
				if r[0].text == name {
					return i
				}
			}
			t.Fatalf("no row %q", name)
			return -1
		}
		for _, tk := range step.tick {
			r := rowOf(tk[0])
			c := slices.Index(cols, tk[1])
			if c < 0 || !cp[r][c].active() {
				t.Errorf("can't tick %q in %q", tk[0], tk[1])
				continue
			}
			on := !cp[r][c].on
			for i := range cp[r] {
				if cp[r][i].kind == cellCheck {
					cp[r][i].on = false
				}
			}
			cp[r][c].on = on
		}
		if after, ok := strings.CutPrefix(step.press, "button "); ok {
			r := rowOf(after)
			for c, cl := range cp[r] {
				if cl.kind == cellButton {
					return gridEvent{pos: gridPos{r, c}, action: -1}, cp, true
				}
			}
			t.Fatalf("row %q has no button", after)
		}
		for i, a := range actions {
			if step.press != "" && strings.HasPrefix(a.text, step.press) {
				return gridEvent{pos: gridPos{len(cp) + i, 0}, action: i}, cp, true
			}
		}
		if step.press != "" {
			t.Fatalf("no action %q", step.press)
		}
		return gridEvent{action: -1}, cp, false
	}
	return &shown
}

func TestGrid_Narrow(t *testing.T) {
	long := strings.Repeat("n", 60)
	rows := [][]cell{{{text: long}, {kind: cellCheck}}}
	var out bytes.Buffer
	k := keys{"\x1b"}
	grid(&k, &out, nil, []string{"Name", "A"}, rows, nil, gridPos{}, 40)
	if strings.Contains(out.String(), long) || !strings.Contains(out.String(), "…") {
		t.Errorf("a long name wasn't shortened:\n%s", out.String())
	}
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
	colour = false
	app, _ := appDir()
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
	colour = false
	app, _ := appDir()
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
	app, _ := appDir()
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

// Screens and tables don't print a line of key hints.
func TestScreens_HaveNoKeyHints(t *testing.T) {
	var out bytes.Buffer
	k := keys{"\r"}
	screen(&k, &out, []string{"title", ""}, []row{{text: "One"}, {text: "Two"}})
	k = keys{"\x1b"}
	grid(&k, &out, []string{"title"}, []string{"Name", "A"}, [][]cell{{{text: "x"}, {kind: cellCheck}}}, nil, gridPos{}, 80)
	for _, hint := range []string{"to move", "to tick", "to choose", "to go back", "↑/↓"} {
		if strings.Contains(out.String(), hint) {
			t.Errorf("a key hint (%q) is still shown:\n%s", hint, out.String())
		}
	}
}
