package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/johnforeland/proton-filter-cli/v2/pkg/syncer"

	"github.com/johnforeland/proton-filter-cli/v2/internal/ui"
)

// The fake API has one filter, "old", with the script "keep;".

// screenAnswers makes showScreen answer for the person. Each step names
// rows to tick or untick (by the start of their text) and the action to
// choose; an empty action presses Esc. It records every screen shown.
type screenStep struct {
	toggle []string
	choose string
}

type shown struct {
	header []string
	rows   []ui.Row
}

func screenAnswers(t *testing.T, steps ...screenStep) *[]shown {
	t.Helper()
	var seen []shown
	old, oldLive := d.showScreen, d.showLive
	t.Cleanup(func() { d.showScreen, d.showLive = old, oldLive })
	d.showLive = func(header func([]ui.Row) []string, rows []ui.Row) (int, []ui.Row, bool) {
		return d.showScreen(header(rows), rows)
	}
	d.showScreen = func(header []string, rows []ui.Row) (int, []ui.Row, bool) {
		seen = append(seen, shown{header, append([]ui.Row(nil), rows...)})
		if len(steps) == 0 {
			t.Errorf("unexpected screen %q", plain(strings.Join(header, " / ")))
			return -1, rows, false
		}
		step := steps[0]
		steps = steps[1:]
		rows = append([]ui.Row(nil), rows...)
		find := func(text string) int {
			for i, r := range rows {
				if strings.HasPrefix(plain(r.Text), text) {
					return i
				}
			}
			t.Fatalf("no row %q in %+v", text, rows)
			return -1
		}
		for _, text := range step.toggle {
			i := find(text)
			if !rows[i].Selectable() {
				t.Errorf("row %q can't be ticked", text)
				continue
			}
			rows[i].On = !rows[i].On
		}
		if step.choose == "" {
			return -1, rows, false
		}
		return find(step.choose), rows, true
	}
	return &seen
}

func fixTime(t *testing.T) {
	old := d.now
	d.now = func() time.Time { return time.Date(2026, 12, 20, 14, 30, 5, 0, time.UTC) }
	t.Cleanup(func() { d.now = old })
}

func TestSyncToProton_Screens(t *testing.T) {
	dir := writeFilters(t, "new") // "new" is only local; "old" only in the cloud
	f := syncAtTerminal(t)
	fixTime(t)

	seen := screenAnswers(t,
		screenStep{choose: "Verify with a dry-run"},
		screenStep{choose: "Sync filters"},
	)
	out := stdout(t, func() {
		if exit := runSync([]string{"--to", "proton", "--filters-dir", dir}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if m := f.mutations(); !slices.Equal(m, []string{"DELETE", "POST"}) {
		t.Errorf("mutations = %v, want DELETE then POST", m)
	}
	if len(*seen) != 2 {
		t.Fatalf("screens = %d, want 2", len(*seen))
	}
	choice := (*seen)[0]
	if got := plain(choice.header[0]); got != "Sync local → Proton" {
		t.Errorf("title = %q", got)
	}
	if table := plain(strings.Join(choice.header, "\n")); !strings.Contains(table, "new") || !strings.Contains(table, "old") || strings.Contains(table, "Backup") {
		t.Errorf("the screen should show the table and no backup note:\n%s", table)
	}
	var texts []string
	for _, r := range choice.rows {
		texts = append(texts, plain(r.Text))
	}
	want := []string{"Create 1 filter", "Update 0 filters", "Delete 1 filter that only exist in Proton", "", "Sync filters", "Verify with a dry-run", "View changes", "Cancel"}
	if !slices.Equal(texts, want) {
		t.Errorf("rows = %q, want %q", texts, want)
	}
	if !choice.rows[0].On || !choice.rows[2].On || choice.rows[1].Selectable() || choice.rows[1].On {
		t.Errorf("checkboxes = %+v; want create and delete ticked, update disabled", choice.rows[:3])
	}
	dry := plain(strings.Join((*seen)[1].header, "\n"))
	for _, s := range []string{"✅ Sieve filters are valid", "✅ Proton dry-run succeeded"} {
		if !strings.Contains(dry, s) {
			t.Errorf("%q is missing from the dry run:\n%s", s, dry)
		}
	}
	for _, s := range []string{"Created 1 filter, updated 0 filters, deleted 1 filter on Proton Mail.", "Old Proton filters are backed up in", filepath.Join("default", "backups", "proton", "20261220T143005Z")} {
		if !strings.Contains(plain(out), s) {
			t.Errorf("%q is missing from the result:\n%s", s, out)
		}
	}

	// The backup holds the cloud rules from before the sync.
	app, _ := d.appDir()
	b, err := os.ReadFile(filepath.Join(app, "default", "backups", "proton", "20261220T143005Z", "old.sieve"))
	if err != nil || string(b) != "keep;" {
		t.Errorf("backup = %q, %v", b, err)
	}
}

func TestSyncToProton_UntickDelete(t *testing.T) {
	dir := writeFilters(t, "new")
	f := syncAtTerminal(t)
	screenAnswers(t,
		screenStep{toggle: []string{"Delete"}, choose: "Sync filters"},
	)
	stdout(t, func() { runSync([]string{"--to", "proton", "--filters-dir", dir}) })
	if m := f.mutations(); !slices.Equal(m, []string{"POST"}) {
		t.Errorf("mutations = %v, want only the create", m)
	}
}

func TestSyncToProton_CancelAndBack(t *testing.T) {
	dir := writeFilters(t, "new")
	f := syncAtTerminal(t)
	screenAnswers(t,
		screenStep{choose: "Verify with a dry-run"},
		screenStep{choose: "Cancel"},
	)
	d.skipPause = false
	stdout(t, func() {
		if exit := runSync([]string{"--to", "proton", "--filters-dir", dir}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if len(f.mutations()) != 0 {
		t.Errorf("cancel changed %v", f.mutations())
	}
	if !d.skipPause {
		t.Error("cancel would still show 'Press any key'")
	}
	app, _ := d.appDir()
	if _, err := os.Stat(filepath.Join(app, "default", "backups")); err == nil {
		t.Error("a backup was made though nothing changed")
	}
}

func TestSyncToProton_Flags(t *testing.T) {
	dir := writeFilters(t, "new")

	f := syncAtTerminal(t)
	screenAnswers(t) // no screens
	stdout(t, func() {
		if exit := runSync([]string{"--to", "proton", "--filters-dir", dir, "--no-delete", "--no-confirm"}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if m := f.mutations(); !slices.Equal(m, []string{"POST"}) {
		t.Errorf("--no-delete --no-confirm: mutations = %v", m)
	}

	syncAtTerminal(t)
	seen := screenAnswers(t, screenStep{choose: "Cancel"})
	stdout(t, func() { runSync([]string{"--to", "proton", "--filters-dir", dir, "--no-create"}) })
	if rows := (*seen)[0].rows; rows[0].On || !rows[2].On {
		t.Errorf("--no-create: create ticked = %v, delete ticked = %v", rows[0].On, rows[2].On)
	}

	f = syncAtTerminal(t)
	d.interactive = func() bool { return false }
	stdout(t, func() {
		if exit := runSync([]string{"--to", "proton", "--filters-dir", dir}); exit != 1 {
			t.Errorf("no terminal: exit = %d, want 1", exit)
		}
	})
	if len(f.mutations()) != 0 {
		t.Errorf("no terminal: changed %v", f.mutations())
	}
}

func TestSyncToLocal_Screens(t *testing.T) {
	signedIn(t)
	atTerminal(t)
	fixTime(t)
	dir := dirWith(t, map[string]string{"old": "stop;", "mine": "stop;"})
	seen := screenAnswers(t,
		screenStep{choose: "Sync filters"},
	)
	stdout(t, func() {
		if exit := runSync([]string{"--to", "local", "--filters-dir", dir}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if got := plain((*seen)[0].header[0]); got != "Sync Proton → local" {
		t.Errorf("title = %q", got)
	}
	if got := plain((*seen)[0].rows[2].Text); got != "Delete 1 filter that only exist locally" {
		t.Errorf("delete row = %q", got)
	}
	if got := contents(t, dir); len(got) != 2 || got["filters.json"] == "" || got["old"] != "keep;\n" {
		t.Errorf("files = %q, want only old.sieve from Proton", got)
	}
	app, _ := d.appDir()
	backup := contents(t, filepath.Join(app, "default", "backups", "local", "20261220T143005Z"))
	if backup["old"] != "stop;" || backup["mine"] != "stop;" {
		t.Errorf("backup = %q, want both local files as they were", backup)
	}
}

func TestSync_DetailsTable(t *testing.T) {
	d.colour = false
	p := &syncPlan{toProton: true, Plan: &syncer.Plan{
		Creates: []item{{Name: "a", Source: "x"}, {Name: "b", Source: "x"}},
		Updates: []item{{Name: "c", Source: "x\ny", Dest: "x"}},
	}}
	got := p.details()
	for _, s := range []string{"Create", "Update", "Delete", "a", "b", "c  +1 -0", "none"} {
		if !strings.Contains(got, s) {
			t.Errorf("%q is missing from\n%s", s, got)
		}
	}
	if lines := strings.Count(got, "\n"); lines != 6 {
		t.Errorf("table has %d lines, want 6 (one header row, one row of rules):\n%s", lines, got)
	}
}

func TestBackups_KeepsTheNewest(t *testing.T) {
	root := t.TempDir()
	for i, stamp := range []string{"20261201T000000Z", "20261202T000000Z", "20261203T000000Z"} {
		dir := filepath.Join(root, "proton", stamp)
		if _, err := writeBackup(dir, 2, map[string]string{"r": string(rune('a' + i))}, nil, event{Event: "sync"}); err != nil {
			t.Fatal(err)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(root, "proton"))
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	if want := []string{"20261202T000000Z", "20261203T000000Z"}; !slices.Equal(got, want) {
		t.Errorf("backups = %v, want %v", got, want)
	}
	if _, err := os.Stat(filepath.Join(root, "proton", "20261203T000000Z", "event.json")); err != nil {
		t.Errorf("no event.json in a backup: %v", err)
	}
}

func TestSettings(t *testing.T) {
	setup(t, &fakeAPI{})
	d.colour = false
	stdout(t, func() {
		if exit := runSettings([]string{"backups-kept", "3"}); exit != 0 {
			t.Errorf("set: exit = %d", exit)
		}
		for _, bad := range [][]string{{"backups-kept", "0"}, {"backups-kept", "-1"}, {"backups-kept", "x"}, {"colour", "red"}, {"backup-path", " "}, {"one"}} {
			if exit := runSettings(bad); exit != 1 {
				t.Errorf("%v: exit = %d, want 1", bad, exit)
			}
		}
	})
	s, err := loadSettings("default")
	if err != nil || s.BackupsKept != 3 || !strings.HasSuffix(s.BackupDir, "backups") {
		t.Errorf("settings = %+v, %v", s, err)
	}
	out := stdout(t, func() { runSettings(nil) })
	if !strings.Contains(out, "backups-kept   3") {
		t.Errorf("settings output:\n%s", out)
	}
}

func TestScreen_Keys(t *testing.T) {
	rows := []ui.Row{
		{Text: "Create", Toggle: true, On: true},
		{Text: "Update", Toggle: true, Disabled: true},
		{Text: "Delete", Toggle: true, On: true},
		{},
		{Text: "Go"},
		{Text: "Cancel"},
	}
	// Down skips the disabled row and the gap; space unticks; enter on an
	// action chooses it.
	k := keys{"\x1b[B", " ", "\x1b[B", "\r"}
	i, after, ok := ui.Screen(&k, &bytes.Buffer{}, []string{"title"}, rows, 0, 0)
	if !ok || i != 4 || after[2].On || !after[0].On || after[1].On {
		t.Errorf("got %d, %v, rows %+v", i, ok, after)
	}
	k = keys{"\x1b"}
	if _, _, ok := ui.Screen(&k, &bytes.Buffer{}, nil, rows, 0, 0); ok {
		t.Error("esc chose something")
	}
}

// The header is made again after every key, so the table follows the boxes.
func TestScreen_LiveHeader(t *testing.T) {
	rows := []ui.Row{{Text: "Create", Toggle: true, On: true}, {}, {Text: "Go"}}
	header := func(rows []ui.Row) []string {
		if rows[0].On {
			return []string{"with create", "(two", "lines)"}
		}
		return []string{"without"}
	}
	var out bytes.Buffer
	k := keys{" ", "\x1b[B", "\r"}
	i, after, ok := ui.LiveScreen(&k, &out, header, rows, 0, 0)
	if !ok || i != 2 || after[0].On {
		t.Fatalf("got %d, %v, %+v", i, ok, after)
	}
	text := plain(out.String())
	if !strings.Contains(text, "with create") || !strings.Contains(text, "without") {
		t.Errorf("both headers should have been drawn:\n%q", text)
	}
	// Going from three header lines to one moves the cursor up by what was drawn.
	if !strings.Contains(out.String(), "\x1b[6A") {
		t.Errorf("the redraw should go up 6 lines (3 header + 3 rows): %q", out.String())
	}
}

func TestSettings_SaveAndCancel(t *testing.T) {
	signedIn(t)
	atTerminal(t)
	oldRead := d.readSetting
	t.Cleanup(func() { d.readSetting = oldRead })
	answers := map[string]string{"backups-kept: ": "4"}
	d.readSetting = func(prompt string, path bool) (string, bool) {
		v, ok := answers[prompt]
		return v, ok
	}

	// Cancel throws the edit away.
	screenAnswers(t, screenStep{choose: "backups-kept"}, screenStep{choose: "Cancel"})
	stdout(t, func() { runSettings(nil) })
	if s, _ := loadSettings("default"); s.BackupsKept == 4 {
		t.Error("Cancel saved the change")
	}

	// Esc in the prompt changes nothing; Save keeps the edit.
	answers["filters-path: "] = ""
	delete(answers, "filters-path: ")
	seen := screenAnswers(t,
		screenStep{choose: "filters-path"},
		screenStep{choose: "backups-kept"},
		screenStep{choose: "Save"},
	)
	stdout(t, func() { runSettings(nil) })
	if s, _ := loadSettings("default"); s.BackupsKept != 4 {
		t.Errorf("backups-kept = %d after Save, want 4", s.BackupsKept)
	}
	if got := plain((*seen)[2].rows[2].Text); !strings.HasSuffix(got, "4") {
		t.Errorf("the edit isn't shown before saving: %q", got)
	}
}

// Ticking All filters ticks every box, and clearing one clears All filters.
func TestScreen_AllRow(t *testing.T) {
	rows := []ui.Row{{Text: "All", Toggle: true, All: true}, {Text: "a", Toggle: true}, {Text: "b", Toggle: true}, {}, {Text: "Go"}}
	k := keys{" ", "\x1b[B", " ", "\x1b[B", "\x1b[B", "\r"} // tick All, clear a, go to Go
	_, after, _ := ui.Screen(&k, &bytes.Buffer{}, nil, rows, 0, 0)
	if after[0].On || after[1].On || !after[2].On {
		t.Errorf("after clearing a: %+v", after[:3])
	}
	k = keys{" ", "\x1b[B", "\x1b[B", "\x1b[B", "\r"}
	if i, after, _ := ui.Screen(&k, &bytes.Buffer{}, nil, rows, 0, 0); i != 4 || !after[0].On || !after[1].On || !after[2].On {
		t.Errorf("All should tick every box: %d %+v", i, after[:3])
	}
}
