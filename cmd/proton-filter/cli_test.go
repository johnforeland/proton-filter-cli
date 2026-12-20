package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/johnforeland/proton-filter-cli/pkg/credentials"
)

func captureHelp(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := helpOut
	helpOut = &buf
	t.Cleanup(func() { helpOut = old })
	return &buf
}

func TestHelp_ListsEveryCommand(t *testing.T) {
	setup(t, &fakeAPI{})
	for _, args := range [][]string{{"--help"}, {"-h"}, {"help"}} {
		buf := captureHelp(t)
		if exit := dispatch(args); exit != 0 {
			t.Errorf("%v: exit = %d, want 0", args, exit)
		}
		for _, name := range []string{"login", "lint", "list", "fetch", "update", "sync"} {
			if !strings.Contains(buf.String(), "  "+name+":") {
				t.Errorf("%v: %s is missing from\n%s", args, name, buf)
			}
		}
		for _, gone := range []string{"  check:", "  filter:", "  current:"} {
			if strings.Contains(buf.String(), gone) {
				t.Errorf("%v: %q is still listed", args, gone)
			}
		}
	}
}

func TestHelp_PerCommand(t *testing.T) {
	setup(t, &fakeAPI{})
	want := map[string][]string{
		"login":        {"--password", "PROTON_USERNAME"},
		"lint":         {"--filters-dir <dir>"},
		"list":         {"--diff", "--filters-dir <dir>", "PROTON_ACCESS_TOKEN"},
		"fetch":        {"--all", "--dry-run", "--yes", "--filters-dir <dir>"},
		"update":       {"--dry-run", "--skip-lint", "--yes", "AVAILABLE COMMANDS", "  local:"},
		"update local": {"--dry-run", "--yes", "--filters-dir <dir>"},
		"sync":         {"--dry-run", "--skip-lint", "--yes", "--filters-dir <dir>", "AVAILABLE COMMANDS", "  local:"},
		"sync local":   {"--dry-run", "--yes", "--filters-dir <dir>"},
	}
	for path, wants := range want {
		words := strings.Fields(path)
		for _, args := range [][]string{append(words, "--help"), append(words, "-h"), append([]string{"help"}, words...)} {
			buf := captureHelp(t)
			if exit := dispatch(args); exit != 0 {
				t.Errorf("%v: exit = %d, want 0", args, exit)
			}
			out := buf.String()
			for _, s := range append(wants, "USAGE", path+" ", "[flags]", "INHERITED FLAGS", "--profile <name>", "--credentials-file <file>") {
				if !strings.Contains(out, s) {
					t.Errorf("%v: %q is missing from\n%s", args, s, out)
				}
			}
			if _, own, found := strings.Cut(out, "\nFLAGS\n"); found {
				own, _, _ = strings.Cut(own, "INHERITED FLAGS")
				if strings.Contains(own, "--profile") || strings.Contains(own, "--credentials-file") {
					t.Errorf("%v: a common flag is listed as the command's own:\n%s", args, own)
				}
			}
		}
	}
}

func TestDispatch_OldFilterCommands(t *testing.T) {
	setup(t, &fakeAPI{})
	captureHelp(t)
	for _, args := range [][]string{{"filter", "lint"}, {"filter", "sync", "--dry-run"}, {"filter", "current"}} {
		if exit := dispatch(args); exit != 1 {
			t.Errorf("%v: exit = %d, want 1", args, exit)
		}
	}
}

func TestDispatch_Unknown(t *testing.T) {
	setup(t, &fakeAPI{})
	captureHelp(t)
	for _, args := range [][]string{{"bogus"}, {"help", "bogus"}, {"sync", "--nope"}, {"sync", "--delete"}, {"update", "bogus"}, {"sync", "local", "extra"}, {"check"}, {"current"}, {"filter"}} {
		if exit := dispatch(args); exit != 1 {
			t.Errorf("%v: exit = %d, want 1", args, exit)
		}
	}
}

// Every menu entry that runs something is a command line that runs as typed.
func TestMenu_EntriesAreCommands(t *testing.T) {
	setup(t, &fakeAPI{})
	captureHelp(t)
	var walk func(items []menuItem)
	walk = func(items []menuItem) {
		for _, m := range items {
			if m.gap() {
				continue
			}
			if m.sub != nil {
				if m.args != nil {
					t.Errorf("menu entry %q has both a submenu and a command", m.label)
				}
				walk(m.sub)
				continue
			}
			if len(m.args) == 0 || commandFor(m.args) == nil || commandFor(m.args).run == nil {
				t.Fatalf("menu entry %q: no such command %v", m.label, m.args)
			}
			// Flags parse in order, so a bad one fails before --help is reached.
			if exit := dispatch(append(append([]string{}, m.args...), "--help")); exit != 0 {
				t.Errorf("menu entry %q: %v doesn't parse", m.label, m.args)
			}
		}
	}
	walk(menu)

	var top []string
	for _, m := range menu {
		top = append(top, m.label)
	}
	want := []string{"login", "", "lint", "list", "dry-run", "", "fetch", "", "update", "update local", "", "sync", "sync local"}
	if !slices.Equal(top, want) {
		t.Errorf("main menu = %q, want %q", top, want)
	}
	// A label is the command it runs, apart from login's and dry-run's.
	for _, m := range menu {
		if m.args != nil && m.label != "dry-run" && strings.Join(m.args, " ") != m.label {
			t.Errorf("menu entry %q runs %v", m.label, m.args)
		}
	}
}

// answer makes choose pick the given entries, in order, by label.
func answer(t *testing.T, picks ...string) *[]string {
	t.Helper()
	var titles []string
	old := choose
	t.Cleanup(func() { choose = old })
	choose = func(title string, items []string) (int, bool) {
		titles = append(titles, title)
		if len(picks) == 0 {
			return 0, false
		}
		want := picks[0]
		picks = picks[1:]
		for i, item := range items {
			if strings.HasPrefix(item, want) {
				return i, true
			}
		}
		t.Fatalf("%q: no entry %q in %q", title, want, items)
		return 0, false
	}
	return &titles
}

func TestMenuChoice(t *testing.T) {
	for _, tt := range []struct {
		picks []string
		want  []string
	}{
		{[]string{"login", "qr"}, []string{"login"}},
		{[]string{"login", "password"}, []string{"login", "--password"}},
		{[]string{"lint"}, []string{"lint"}},
		{[]string{"list"}, []string{"list"}},
		{[]string{"dry-run"}, []string{"sync", "--dry-run"}},
		{[]string{"fetch"}, []string{"fetch"}},
		{[]string{"update  "}, []string{"update"}},
		{[]string{"update local"}, []string{"update", "local"}},
		{[]string{"sync  "}, []string{"sync"}},
		{[]string{"sync local"}, []string{"sync", "local"}},
		{[]string{"login", "back", "list"}, []string{"list"}},
	} {
		answer(t, tt.picks...)
		got, ok := menuChoice(menu, "What do you want to run?")
		if !ok || !slices.Equal(got, tt.want) {
			t.Errorf("%v: got %v, %v; want %v", tt.picks, got, ok, tt.want)
		}
	}
	answer(t, "quit")
	if _, ok := menuChoice(menu, "What do you want to run?"); ok {
		t.Error("quit chose something")
	}
}

func syncAtTerminal(t *testing.T) *fakeAPI {
	t.Helper()
	f := &fakeAPI{validRefresh: "token"}
	setup(t, f)
	save(t, credentials.Keyring{}, "default", "uid", "token")
	old := interactive
	interactive = func() bool { return true }
	t.Cleanup(func() { interactive = old })
	return f
}

func TestSync_AsksFirst(t *testing.T) {
	dir := writeFilters(t, "new")

	f := syncAtTerminal(t)
	titles := answer(t, "Stop")
	if exit := runSync([]string{"--filters-dir", dir}); exit != 0 {
		t.Errorf("stop: exit = %d", exit)
	}
	if m := f.mutations(); len(m) != 0 {
		t.Errorf("stop: changed %v", m)
	}
	if len(*titles) != 1 || !strings.Contains((*titles)[0], "1 new, 0 changed, 1 deleted") {
		t.Errorf("question = %q", *titles)
	}

	f = syncAtTerminal(t)
	answer(t, "View details", "View details", "Start sync")
	if exit := runSync([]string{"--filters-dir", dir}); exit != 0 {
		t.Errorf("start: exit = %d", exit)
	}
	if m := f.mutations(); !slices.Equal(m, []string{"DELETE", "POST"}) {
		t.Errorf("start: mutations = %v, want DELETE then POST", m)
	}

	f = syncAtTerminal(t)
	titles = answer(t)
	if exit := runSync([]string{"--filters-dir", dir, "--yes"}); exit != 0 {
		t.Errorf("--yes: exit = %d", exit)
	}
	if len(*titles) != 0 || len(f.mutations()) != 2 {
		t.Errorf("--yes: asked %q, mutations %v", *titles, f.mutations())
	}

	f = syncAtTerminal(t)
	titles = answer(t)
	if exit := runSync([]string{"--filters-dir", dir, "--dry-run"}); exit != 0 {
		t.Errorf("--dry-run: exit = %d", exit)
	}
	if len(*titles) != 0 || len(f.mutations()) != 0 {
		t.Errorf("--dry-run: asked %q, mutations %v", *titles, f.mutations())
	}
}

func TestSync_NothingToDoDoesntAsk(t *testing.T) {
	f := syncAtTerminal(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "old.sieve"), []byte("keep;"), 0o600); err != nil {
		t.Fatal(err)
	}
	titles := answer(t)
	if exit := runSync([]string{"--filters-dir", dir}); exit != 0 {
		t.Errorf("exit = %d", exit)
	}
	if len(*titles) != 0 || len(f.mutations()) != 0 {
		t.Errorf("asked %q, mutations %v", *titles, f.mutations())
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

func TestPick(t *testing.T) {
	items := []string{"a", "b", "c"}
	for _, tt := range []struct {
		name string
		keys keys
		want int
		ok   bool
	}{
		{"enter picks the first", keys{"\r"}, 0, true},
		{"down twice", keys{"\x1b[B", "\x1b[B", "\r"}, 2, true},
		{"j and k", keys{"j", "j", "k", "\r"}, 1, true},
		{"up wraps to the last", keys{"\x1b[A", "\r"}, 2, true},
		{"down wraps to the first", keys{"\x1b[B", "\x1b[B", "\x1b[B", "\r"}, 0, true},
		{"other keys are ignored", keys{"x", "\x1b[C", "\r"}, 0, true},
		{"esc cancels", keys{"\x1b[B", "\x1b"}, 0, false},
		{"q cancels", keys{"q"}, 0, false},
		{"ctrl+c cancels", keys{"\x03"}, 0, false},
		{"end of input cancels", keys{"\x1b[B"}, 0, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			got, ok := pick(&tt.keys, &out, "title", items)
			if got != tt.want || ok != tt.ok {
				t.Errorf("pick = %d, %v; want %d, %v", got, ok, tt.want, tt.ok)
			}
			if !strings.HasSuffix(out.String(), "\x1b[?25h") {
				t.Error("the cursor isn't shown again")
			}
		})
	}
}
