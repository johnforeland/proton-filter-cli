package cli

import (
	"encoding/json"

	"github.com/johnforeland/proton-filter-cli/v2/pkg/credentials"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/johnforeland/proton-filter-cli/v2/internal/ui"

	"github.com/johnforeland/proton-filter-cli/v2/internal/paths"
)

// The fake API has one filter, "old", with the script "keep;".

func TestCopy_Named(t *testing.T) {
	f := signedIn(t)
	fixTime(t)
	dir := dirWith(t, map[string]string{"new": "stop;", "old": "stop;"})

	// No direction, or both names and --all, is an error that changes nothing.
	for _, args := range [][]string{
		{"new", "--no-confirm"},
		{"--from", "local", "--to", "proton", "--all", "new"},
		{"--from", "local", "--to", "proton", "nope", "--no-confirm"},
		{"--from", "local", "--to", "proton", "new"}, // no terminal, no --no-confirm
	} {
		stdout(t, func() {
			if exit := runCopy(append(args, "--filters-dir", dir)); exit != 1 {
				t.Errorf("%v: exit = %d, want 1", args, exit)
			}
		})
	}
	if m := f.mutations(); len(m) != 0 {
		t.Errorf("errors changed %v", m)
	}

	// Local → Proton: "new" is created, "old" is updated.
	stdout(t, func() {
		if exit := runCopy([]string{"--from", "local", "--to", "proton", "new", "old", "--no-confirm", "--filters-dir", dir}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if m := f.mutations(); !slices.Equal(m, []string{"POST", "PUT"}) {
		t.Errorf("mutations = %v, want a create and an update", m)
	}
	app, _ := d.appDir()
	b, err := os.ReadFile(filepath.Join(app, "default", "backups", "proton", "20261220T143005Z", "old.sieve"))
	if err != nil || string(b) != "keep;" {
		t.Errorf("backup of Proton = %q, %v", b, err)
	}
}

func TestCopy_ToLocal(t *testing.T) {
	signedIn(t)
	dir := dirWith(t, map[string]string{"old": "stop;", "mine": "stop;"})
	stdout(t, func() {
		if exit := runCopy([]string{"--to", "local", "--all", "--no-confirm", "--filters-dir", dir}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	got := contents(t, dir)
	if got["old"] != "keep;\n" || got["mine"] != "stop;" || len(got) != 2 {
		t.Errorf("files = %q; want old replaced, mine kept", got)
	}

	// Rules that are already the same are not copied again.
	out := stdout(t, func() {
		if exit := runCopy([]string{"--to", "local", "--all", "--no-confirm", "--filters-dir", dir}); exit != 0 {
			t.Errorf("same: exit = %d", exit)
		}
	})
	if !strings.Contains(out, "Nothing to copy") {
		t.Errorf("same rules:\n%s", out)
	}

	// A dry run changes nothing.
	dir = dirWith(t, map[string]string{"old": "stop;"})
	stdout(t, func() { runCopy([]string{"--to", "local", "--all", "--dry-run", "--filters-dir", dir}) })
	if got := contents(t, dir)["old"]; got != "stop;" {
		t.Errorf("dry run wrote %q", got)
	}
}

func TestCopy_Grid(t *testing.T) {
	f := signedIn(t)
	atTerminal(t)
	fixTime(t)
	dir := dirWith(t, map[string]string{"new": "stop;", "old": "stop;"})

	shown := gridAnswers(t,
		gridStep{press: "Go to confirmation"}, // nothing ticked yet
		gridStep{tick: [][2]string{{"old", "Proton"}}, press: "button old"},
		gridStep{tick: [][2]string{{"new", "Local"}}, press: "Go to confirmation"},
	)
	screens := screenAnswers(t,
		screenStep{choose: "Back"}, // from the diff
		screenStep{choose: "Start copy now"},
	)
	out := stdout(t, func() {
		if exit := runCopy([]string{"--filters-dir", dir}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	_ = out
	diffView := plain(strings.Join((*screens)[0].header, "\n"))
	if !strings.Contains(diffView, "Proton") || !strings.Contains(diffView, "keep;") || !strings.Contains(diffView, "stop;") || strings.Contains(diffView, "diff --git") {
		t.Errorf("the diff view:\n%s", diffView)
	}
	if m := f.mutations(); !slices.Equal(m, []string{"POST"}) {
		t.Errorf("mutations = %v, want only the create of new", m)
	}
	if got := contents(t, dir)["old"]; got != "keep;\n" {
		t.Errorf("old.sieve = %q, want Proton's version", got)
	}
	// The ticks were remembered across the diff view.
	if len(*shown) != 3 {
		t.Fatalf("grids shown = %d, want 3", len(*shown))
	}
	// Rows are new, old: the tick on old → Proton survived the diff view.
	if !(*shown)[2][1][2].On {
		t.Error("the tick on old's Proton box was forgotten after viewing the diff")
	}
	confirm := plain(strings.Join((*screens)[1].header, "\n"))
	for _, want := range []string{"Confirm copy", "Copy the following filter from local → Proton:", "- new", "Copy the following filter from Proton → local:", "- old"} {
		if !strings.Contains(confirm, want) {
			t.Errorf("%q is missing from the confirmation:\n%s", want, confirm)
		}
	}
	if strings.Contains(confirm, "Backup") {
		t.Errorf("the confirmation talks about backups:\n%s", confirm)
	}
	if !strings.Contains(out, "Old local filters are backed up in") || !strings.Contains(out, "Old Proton filters are backed up in") {
		t.Errorf("the result doesn't say where the backups are:\n%s", out)
	}
	// Both sides were backed up before anything changed.
	app, _ := d.appDir()
	for _, side := range []string{"local", "proton"} {
		if _, err := os.Stat(filepath.Join(app, "default", "backups", side, "20261220T143005Z")); err != nil {
			t.Errorf("no backup of the %s side: %v", side, err)
		}
	}
}

func TestCopy_GridCancel(t *testing.T) {
	f := signedIn(t)
	atTerminal(t)
	dir := dirWith(t, map[string]string{"new": "stop;"})
	gridAnswers(t, gridStep{tick: [][2]string{{"new", "Local"}}, press: "Cancel"})
	d.skipPause = false
	stdout(t, func() {
		if exit := runCopy([]string{"--filters-dir", dir}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if len(f.mutations()) != 0 || !d.skipPause {
		t.Errorf("cancel: mutations %v, skipPause %v", f.mutations(), d.skipPause)
	}
}

func TestCopy_GridDirectionLimit(t *testing.T) {
	signedIn(t)
	atTerminal(t)
	dir := dirWith(t, map[string]string{"old": "stop;"})
	shown := gridAnswers(t, gridStep{press: "Cancel"})
	stdout(t, func() { runCopy([]string{"--from", "local", "--filters-dir", dir}) })
	row := (*shown)[0][0]
	if row[1].Disabled || !row[2].Disabled {
		t.Errorf("--from local: local box disabled = %v, proton box disabled = %v", row[1].Disabled, row[2].Disabled)
	}
}

func TestDelete_Named(t *testing.T) {
	f := signedIn(t)
	dir := dirWith(t, map[string]string{"old": "stop;", "mine": "stop;"})

	for _, args := range [][]string{
		{"old"}, // no --from
		{"--from", "mars", "old"},
		{"--from", "local", "nope", "--no-confirm"},
		{"--from", "proton", "mine", "--no-confirm"}, // only exists locally
		{"--from", "local", "mine"},                  // no terminal, no --no-confirm
	} {
		stdout(t, func() {
			if exit := runDelete(append(args, "--filters-dir", dir)); exit != 1 {
				t.Errorf("%v: exit = %d, want 1", args, exit)
			}
		})
	}
	if len(f.mutations()) != 0 || len(contents(t, dir)) != 2 {
		t.Errorf("errors deleted something: %v, %q", f.mutations(), contents(t, dir))
	}

	stdout(t, func() {
		if exit := runDelete([]string{"--from", "local", "mine", "--dry-run", "--filters-dir", dir}); exit != 0 {
			t.Errorf("dry run: exit = %d", exit)
		}
	})
	if len(contents(t, dir)) != 2 {
		t.Error("a dry run deleted a file")
	}

	stdout(t, func() {
		if exit := runDelete([]string{"--from", "both", "old", "mine", "--no-confirm", "--filters-dir", dir}); exit != 0 {
			t.Errorf("both: exit = %d", exit)
		}
	})
	if got := contents(t, dir); len(got) != 0 {
		t.Errorf("files left: %q", got)
	}
	if m := f.mutations(); !slices.Equal(m, []string{"DELETE"}) {
		t.Errorf("mutations = %v, want one DELETE", m)
	}
}

func TestDelete_Grid(t *testing.T) {
	f := signedIn(t)
	atTerminal(t)
	dir := dirWith(t, map[string]string{"old": "stop;", "mine": "stop;", "keepme": "stop;"})

	shown := gridAnswers(t,
		gridStep{tick: [][2]string{{"old", "Both"}, {"mine", "Local"}}, press: "Go to confirmation"},
	)
	screens := screenAnswers(t, screenStep{choose: "Delete now"})
	stdout(t, func() {
		if exit := runDelete([]string{"--filters-dir", dir}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if got := contents(t, dir); len(got) != 1 || got["keepme"] == "" {
		t.Errorf("files left = %q, want only keepme", got)
	}
	if m := f.mutations(); !slices.Equal(m, []string{"DELETE"}) {
		t.Errorf("mutations = %v", m)
	}
	// "Both" can only be ticked for a rule that exists on both sides.
	for _, r := range (*shown)[0] {
		if r[0].Text == "mine" && r[3].Kind != ui.CellText {
			t.Errorf("Both is offered for a local-only rule: %+v", r[3])
		}
		if r[0].Text == "old" && !r[3].Active() {
			t.Errorf("Both is not offered for a rule on both sides: %+v", r[3])
		}
	}
	confirm := plain(strings.Join((*screens)[0].header, "\n"))
	for _, want := range []string{"Confirm delete", "Delete the following filter locally only:", "- mine", "Delete the following filter locally and on Proton:", "- old"} {
		if !strings.Contains(confirm, want) {
			t.Errorf("%q is missing from the confirmation:\n%s", want, confirm)
		}
	}
}

func TestList_Interactive(t *testing.T) {
	signedIn(t)
	atTerminal(t)
	d.colour = false
	dir := dirWith(t, map[string]string{"old": "keep;\nstop;", "new": "stop;"})
	shown := gridAnswers(t,
		gridStep{press: "button old"},
		gridStep{press: "Back"},
	)
	screens := screenAnswers(t, screenStep{choose: "Back"})
	d.skipPause = false
	out := stdout(t, func() {
		if exit := runList([]string{"--filters-dir", dir}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if len(*shown) != 2 || len(*screens) != 1 {
		t.Errorf("grids %d, screens %d; want the list shown again after the diff", len(*shown), len(*screens))
	}
	_ = out
	if diffView := plain(strings.Join((*screens)[0].header, "\n")); !strings.Contains(diffView, "stop;") || strings.Contains(diffView, "diff --git") {
		t.Errorf("the diff:\n%s", diffView)
	}
	if !d.skipPause {
		t.Error("going back from the list still shows 'Press any key'")
	}
	var names []string
	for _, r := range (*shown)[0] {
		names = append(names, r[0].Text)
	}
	if !slices.Equal(names, []string{"new", "old"}) {
		t.Errorf("rows = %v", names)
	}
}

func TestSyncToProton_DryRunRow(t *testing.T) {
	f := syncAtTerminal(t)
	dir := writeFilters(t, "new")
	seen := screenAnswers(t,
		screenStep{toggle: []string{"Delete"}, choose: "Verify with a dry-run"},
		screenStep{choose: "Cancel"},
	)
	out := stdout(t, func() { runSync([]string{"--to", "proton", "--filters-dir", dir}) })
	_ = out
	if len(f.mutations()) != 0 || len(*seen) != 2 {
		t.Errorf("mutations %v, screens %d", f.mutations(), len(*seen))
	}
	// The dry run honoured the unticked Delete: its table has nothing to delete.
	if dry := plain(strings.Join((*seen)[1].header, "\n")); strings.Contains(dry, "old") {
		t.Errorf("the dry run lists the unticked delete:\n%s", dry)
	}
}

func TestSyncFromProton(t *testing.T) {
	syncAtTerminal(t)
	dir := dirWith(t, map[string]string{"mine": "stop;"})
	screenAnswers(t, screenStep{choose: "Sync filters"})
	stdout(t, func() {
		if exit := runSync([]string{"--from", "proton", "--filters-dir", dir}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if got := contents(t, dir); len(got) != 2 || got["filters.json"] == "" || got["old"] != "keep;\n" {
		t.Errorf("files = %q, want only old.sieve from Proton", got)
	}
}

func readEvent(t *testing.T, dir string) event {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "event.json"))
	if err != nil {
		t.Fatalf("no event.json in %s: %v", dir, err)
	}
	var ev event
	if err := json.Unmarshal(data, &ev); err != nil {
		t.Fatalf("event.json: %v\n%s", err, data)
	}
	return ev
}

// With no local files, a sync to Proton warns and goes ahead when asked; it
// doesn't refuse, because the backup makes it easy to revert.
func TestSyncToProton_NoLocalFilesWarnsInsteadOfRefusing(t *testing.T) {
	f := syncAtTerminal(t)
	fixTime(t)
	dir := t.TempDir()
	seen := screenAnswers(t,
		screenStep{choose: "Sync filters"},
	)
	stdout(t, func() {
		if exit := runSync([]string{"--to", "proton", "--filters-dir", dir}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if m := f.mutations(); !slices.Equal(m, []string{"DELETE"}) {
		t.Errorf("mutations = %v, want the one filter deleted", m)
	}
	for i, s := range *seen {
		if h := plain(strings.Join(s.header, "\n")); !strings.Contains(h, "Warning: there are no local filters, so syncing will delete all 1 filters on Proton.") {
			t.Errorf("screen %d has no warning:\n%s", i, h)
		}
	}
	app, _ := d.appDir()
	ev := readEvent(t, filepath.Join(app, "default", "backups", "proton", "20261220T143005Z"))
	if ev.Event != "sync" || ev.Side != "proton" || ev.From != "local" || ev.To != "proton" || ev.Time != "2026-12-20T14:30:05Z" {
		t.Errorf("event = %+v", ev)
	}
	if len(ev.Changes) != 1 || ev.Changes[0].Name != "old" || ev.Changes[0].Action != "delete" ||
		!slices.Contains(ev.Changes[0].Diff, "-keep;") {
		t.Errorf("changes = %+v", ev.Changes)
	}
}

// With nobody asked, deleting everything on Proton needs --allow-empty.
func TestSyncToProton_NoLocalFilesNoConfirm(t *testing.T) {
	f := signedIn(t)
	fixTime(t)
	dir := t.TempDir()
	sync := func(want int, flags ...string) {
		stdout(t, func() {
			args := append([]string{"--to", "proton", "--filters-dir", dir}, flags...)
			if exit := runSync(args); exit != want {
				t.Errorf("%v: exit = %d, want %d", flags, exit, want)
			}
		})
	}
	sync(1, "--no-confirm")
	sync(0, "--no-confirm", "--no-delete")
	sync(0, "--dry-run")
	if m := f.mutations(); len(m) != 0 {
		t.Fatalf("mutations = %v, want none", m)
	}
	noBackups(t)
	sync(0, "--no-confirm", "--allow-empty")
	if m := f.mutations(); !slices.Equal(m, []string{"DELETE"}) {
		t.Errorf("mutations = %v", m)
	}
}

// Syncing to local with nothing on Proton warns, and deletes the local files
// after backing them up.
func TestSyncToLocal_NothingOnProtonWarns(t *testing.T) {
	f := &fakeAPI{validRefresh: "token"}
	setup(t, f)
	f.empty = true
	save(t, credentials.Keyring{}, "default", "uid", "token")
	old := d.interactive
	d.interactive = func() bool { return true }
	t.Cleanup(func() { d.interactive = old })
	fixTime(t)
	dir := dirWith(t, map[string]string{"mine": "stop;"})
	seen := screenAnswers(t, screenStep{choose: "Sync filters"})
	stdout(t, func() {
		if exit := runSync([]string{"--to", "local", "--filters-dir", dir}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if h := plain(strings.Join((*seen)[0].header, "\n")); !strings.Contains(h, "there are no filters on Proton, so syncing will delete all 1 local filters") {
		t.Errorf("warning missing:\n%s", h)
	}
	if got := contents(t, dir); len(got) != 0 {
		t.Errorf("files left: %q", got)
	}
	app, _ := d.appDir()
	backup := filepath.Join(app, "default", "backups", "local", "20261220T143005Z")
	if b, err := os.ReadFile(filepath.Join(backup, "mine.sieve")); err != nil || string(b) != "stop;" {
		t.Errorf("backup = %q, %v", b, err)
	}
}

// Copying even one filter to local backs up the local filters first, with an
// event that says what ran.
func TestCopy_BacksUpTheChangedSide(t *testing.T) {
	signedIn(t)
	fixTime(t)
	dir := dirWith(t, map[string]string{"mine": "stop;"})
	out := stdout(t, func() {
		if exit := runCopy([]string{"--from", "proton", "--to", "local", "old", "--no-confirm", "--filters-dir", dir}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	app, _ := d.appDir()
	backup := filepath.Join(app, "default", "backups", "local", "20261220T143005Z")
	if b, err := os.ReadFile(filepath.Join(backup, "mine.sieve")); err != nil || string(b) != "stop;" {
		t.Errorf("local backup = %q, %v", b, err)
	}
	ev := readEvent(t, backup)
	if ev.Event != "copy" || ev.Side != "local" || ev.From != "proton" || len(ev.Changes) != 1 || ev.Changes[0].Action != "create" {
		t.Errorf("event = %+v", ev)
	}
	if !strings.Contains(out, "Old local filters are backed up in "+paths.Tilde(backup)) {
		t.Errorf("no backup notice in:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(app, "default", "backups", "proton")); err == nil {
		t.Error("the Proton side was backed up though it didn't change")
	}
}

func TestDelete_EventAndNotice(t *testing.T) {
	signedIn(t)
	fixTime(t)
	dir := dirWith(t, map[string]string{"old": "stop;"})
	out := stdout(t, func() {
		runDelete([]string{"--from", "both", "old", "--dry-run", "--filters-dir", dir})
	})
	if strings.Contains(out, "backed up") || strings.Contains(out, "Backup") {
		t.Errorf("a dry run says nothing about backups:\n%s", out)
	}
	stdout(t, func() {
		if exit := runDelete([]string{"--from", "both", "old", "--no-confirm", "--filters-dir", dir}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	app, _ := d.appDir()
	for side, want := range map[string]string{"local": "stop;", "proton": "keep;"} {
		ev := readEvent(t, filepath.Join(app, "default", "backups", side, "20261220T143005Z"))
		if ev.Event != "delete" || ev.Side != side || len(ev.Changes) != 1 || ev.Changes[0].Action != "delete" {
			t.Errorf("%s event = %+v", side, ev)
		}
		if !slices.Contains(ev.Changes[0].Diff, map[string]string{"local": "+", "proton": "-"}[side]+want) {
			t.Errorf("%s diff = %q", side, ev.Changes[0].Diff)
		}
	}
}
