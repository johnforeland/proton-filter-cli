package main

import (
	"bytes"
	"io"
	"strings"
	"testing"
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
		for _, c := range commands {
			if !strings.Contains(buf.String(), "  "+c.name+":") {
				t.Errorf("%v: %s is missing from\n%s", args, c.name, buf)
			}
		}
	}
}

func TestHelp_PerCommand(t *testing.T) {
	setup(t, &fakeAPI{})
	want := map[string][]string{
		"login": {"--password", "PROTON_USERNAME"},
		"sync":  {"--dry-run", "--delete", "--filters-dir <dir>", "--skip-local-check", "PROTON_ACCESS_TOKEN"},
		"list":  {"PROTON_ACCESS_TOKEN"},
		"check": {"--filters-dir <dir>"},
	}
	for _, c := range commands {
		for _, args := range [][]string{{c.name, "--help"}, {c.name, "-h"}, {"help", c.name}} {
			buf := captureHelp(t)
			if exit := dispatch(args); exit != 0 {
				t.Errorf("%v: exit = %d, want 0", args, exit)
			}
			out := buf.String()
			for _, s := range append(want[c.name], "USAGE", c.name+" [flags]", "INHERITED FLAGS", "--profile <name>", "--credentials-file <file>") {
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

func TestDispatch_Unknown(t *testing.T) {
	setup(t, &fakeAPI{})
	captureHelp(t)
	for _, args := range [][]string{{"bogus"}, {"help", "bogus"}, {"sync", "--nope"}} {
		if exit := dispatch(args); exit != 1 {
			t.Errorf("%v: exit = %d, want 1", args, exit)
		}
	}
}

// Every menu entry is a command line that runs as typed.
func TestMenu_EntriesAreCommands(t *testing.T) {
	setup(t, &fakeAPI{})
	captureHelp(t)
	for i, m := range menu {
		if lookup(m.args[0]) == nil {
			t.Fatalf("menu entry %v: no such command", m.args)
		}
		// Flags parse in order, so a bad one fails before --help is reached.
		if exit := dispatch(append(append([]string{}, m.args...), "--help")); exit != 0 {
			t.Errorf("menu entry %v doesn't parse", m.args)
		}
		if label := menuLabel(i); !strings.HasPrefix(label, strings.Join(m.args, " ")) {
			t.Errorf("label %q doesn't start with the command line", label)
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
			got, ok := pick(&tt.keys, &out, items)
			if got != tt.want || ok != tt.ok {
				t.Errorf("pick = %d, %v; want %d, %v", got, ok, tt.want, tt.ok)
			}
			if !strings.HasSuffix(out.String(), "\x1b[?25h") {
				t.Error("the cursor isn't shown again")
			}
		})
	}
}
