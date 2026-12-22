package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/johnforeland/proton-filter-cli/v2/pkg/credentials"

	"github.com/johnforeland/proton-filter-cli/v2/internal/ui"
)

func captureHelp(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := d.helpOut
	d.helpOut = &buf
	t.Cleanup(func() { d.helpOut = old })
	return &buf
}

func TestHelp_ListsEveryCommand(t *testing.T) {
	setup(t, &fakeAPI{})
	for _, args := range [][]string{{"--help"}, {"-h"}, {"help"}} {
		buf := captureHelp(t)
		if exit := dispatch(args); exit != 0 {
			t.Errorf("%v: exit = %d, want 0", args, exit)
		}
		for _, name := range []string{"login", "logout", "lint", "list", "copy", "delete", "sync", "update", "version"} {
			if !strings.Contains(buf.String(), "  "+name+":") {
				t.Errorf("%v: %s is missing from\n%s", args, name, buf)
			}
		}
		for _, gone := range []string{"  settings:", "  init:", "  check:", "  filter:", "  current:", "  fetch:"} {
			if strings.Contains(buf.String(), gone) {
				t.Errorf("%v: %q is still listed", args, gone)
			}
		}
	}
}

func TestHelp_PerCommand(t *testing.T) {
	setup(t, &fakeAPI{})
	want := map[string][]string{
		"login":  {"--password", "PROTON_USERNAME"},
		"lint":   {"--filters-dir <dir>"},
		"list":   {"--diff", "--filters-dir <dir>", "PROTON_ACCESS_TOKEN"},
		"copy":   {"--to <side>", "--all", "--dry-run", "--no-confirm", "--skip-lint", "--filters-dir <dir>"},
		"delete": {"--from <side>", "--dry-run", "--no-confirm", "--filters-dir <dir>"},
		"sync":   {"--to <side>", "--dry-run", "--skip-lint", "--no-confirm", "--no-create", "--no-update", "--no-delete", "--filters-dir <dir>", "--backup-dir <dir>"},
	}
	for path, wants := range want {
		words := strings.Fields(path)
		for _, args := range [][]string{append(words, "--help"), append(words, "-h"), append([]string{"help"}, words...)} {
			buf := captureHelp(t)
			if exit := dispatch(args); exit != 0 {
				t.Errorf("%v: exit = %d, want 0", args, exit)
			}
			out := buf.String()
			for _, s := range append(wants, "USAGE", path+" ", "[flags]", "INHERITED FLAGS", "--account <name>", "--credentials-file <file>") {
				if !strings.Contains(out, s) {
					t.Errorf("%v: %q is missing from\n%s", args, s, out)
				}
			}
			if _, own, found := strings.Cut(out, "\nFLAGS\n"); found {
				own, _, _ = strings.Cut(own, "INHERITED FLAGS")
				if strings.Contains(own, "--account") || strings.Contains(own, "--credentials-file") {
					t.Errorf("%v: a common flag is listed as the command's own:\n%s", args, own)
				}
			}
		}
	}
}

func TestDispatch_OldFilterCommands(t *testing.T) {
	setup(t, &fakeAPI{})
	captureHelp(t)
	for _, args := range [][]string{{"filter", "lint"}, {"filter", "sync", "--dry-run"}, {"filter", "current"}, {"restore"}, {"fetch"}, {"sync", "cloud"}, {"sync", "local"}} {
		if exit := dispatch(args); exit != 1 {
			t.Errorf("%v: exit = %d, want 1", args, exit)
		}
	}
}

func TestDispatch_Unknown(t *testing.T) {
	setup(t, &fakeAPI{})
	captureHelp(t)
	for _, args := range [][]string{{"bogus"}, {"help", "bogus"}, {"sync", "--to", "proton", "--nope"}, {"sync", "--to", "proton", "--delete"}, {"sync", "--to", "proton", "--yes"}, {"sync", "--to", "proton", "extra"}, {"sync"}, {"sync", "--from", "local", "--to", "local"}, {"sync", "--to", "mars"}, {"copy", "--no-delete"}, {"delete", "--to", "local"}, {"check"}, {"current"}, {"filter"}} {
		if exit := dispatch(args); exit != 1 {
			t.Errorf("%v: exit = %d, want 1", args, exit)
		}
	}
}

// keys feeds one key per Read, as a terminal does.
type keys []string

func (k *keys) Read(p []byte) (int, error) {
	if len(*k) == 0 {
		return 0, io.EOF
	}
	n := copy(p, (*k)[0])
	*k = (*k)[1:]
	return n, nil
}

// Every menu entry is a command line that runs as typed.
func TestMenu_EntriesAreCommands(t *testing.T) {
	setup(t, &fakeAPI{})
	captureHelp(t)
	var shown []string
	for _, m := range menu {
		switch {
		case m.gap():
			shown = append(shown, "")
		case m.group != "":
			shown = append(shown, "["+m.group+"]")
		case len(m.args) == 0:
			shown = append(shown, m.label)
		default:
			shown = append(shown, m.label)
			cmd := commandFor(m.args)
			if cmd == nil || cmd.run == nil {
				t.Fatalf("menu entry %q: no such command %v", m.label, m.args)
			}
			// Flags parse in order, so a bad one fails before --help is reached.
			if exit := dispatch(append(append([]string{}, m.args...), "--help")); exit != 0 {
				t.Errorf("menu entry %q: %v doesn't parse", m.label, m.args)
			}
			if m.description() == "" {
				t.Errorf("menu entry %q has no description", m.label)
			}
		}
	}
	want := []string{"[sync]", "sync to proton", "sync to local", "", "[manage]", "copy", "delete", "rename", "run", "backup", "", "[verify]", "lint", "list", "", "[general]", "login", "logout", "update", "choose account", "", "quit"}
	if !slices.Equal(shown, want) {
		t.Errorf("menu = %q, want %q", shown, want)
	}
}

func TestMenu_Layout(t *testing.T) {
	setup(t, &fakeAPI{})
	save(t, credentials.Keyring{}, "default", "uid", "token")
	d.activeAccount = "default"
	d.colour = false
	rows := menuRows(menu, "update")
	var text []string
	for _, r := range rows {
		text = append(text, plain(r.Text))
	}
	for _, want := range []string{"[sync]", "sync to proton  Make Proton match local filters", "sync to local   Make local filters match Proton", "copy            Copy filters", "login           Sign in and save the session", "update          Update to the newest release", "quit"} {
		if !slices.Contains(text, want) {
			t.Errorf("%q is missing from the menu:\n%s", want, strings.Join(text, "\n"))
		}
	}
	if !rows[0].Title || rows[0].Selectable() {
		t.Errorf("the menu should start with a title that can't be chosen, with no gap of its own: %+v", rows[0])
	}
	for _, r := range rows {
		if r.Focus != (plain(r.Text) == "update          Update to the newest release") {
			t.Errorf("focus on %q", r.Text)
		}
	}
}

// menuAnswers makes the menu pick entries by label, then quit.
func menuAnswers(t *testing.T, labels ...string) {
	t.Helper()
	old := d.showScreen
	t.Cleanup(func() { d.showScreen = old })
	d.showScreen = func(header []string, rows []ui.Row) (int, []ui.Row, bool) {
		if len(labels) == 0 {
			return -1, rows, false
		}
		want := labels[0]
		labels = labels[1:]
		for i, r := range rows {
			if r.Selectable() && strings.HasPrefix(plain(r.Text), want) {
				return i, rows, true
			}
		}
		t.Fatalf("no menu entry %q", want)
		return -1, rows, false
	}
}

func TestRunMenu(t *testing.T) {
	setup(t, &fakeAPI{})
	captureHelp(t)
	d.colour = false
	var ran []string
	oldWait := d.waitForKey
	d.waitForKey = func() { ran = append(ran, "wait") }
	t.Cleanup(func() { d.waitForKey = oldWait })

	// A command runs, the menu waits for a key, and comes back; quit ends.
	menuAnswers(t, "lint", "quit")
	if exit := runMenu(); exit != 0 {
		t.Errorf("exit = %d", exit)
	}
	if !slices.Equal(ran, []string{"wait"}) {
		t.Errorf("after a command the menu did %v, want one wait", ran)
	}

	// Esc quits.
	menuAnswers(t)
	if exit := runMenu(); exit != 0 {
		t.Errorf("esc: exit = %d", exit)
	}
}

func syncAtTerminal(t *testing.T) *fakeAPI {
	t.Helper()
	f := &fakeAPI{validRefresh: "token"}
	setup(t, f)
	save(t, credentials.Keyring{}, "default", "uid", "token")
	old := d.interactive
	d.interactive = func() bool { return true }
	t.Cleanup(func() { d.interactive = old })
	return f
}

func TestSync_NothingToDoDoesntAsk(t *testing.T) {
	f := syncAtTerminal(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "old.sieve"), []byte("keep;"), 0o600); err != nil {
		t.Fatal(err)
	}
	seen := screenAnswers(t)
	if exit := runSync([]string{"--to", "proton", "--filters-dir", dir}); exit != 0 {
		t.Errorf("exit = %d", exit)
	}
	if len(*seen) != 0 || len(f.mutations()) != 0 {
		t.Errorf("asked %v, mutations %v", len(*seen), f.mutations())
	}
}
