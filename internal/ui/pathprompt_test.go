package ui

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestPathPrompt(t *testing.T) {
	folders := []string{"alpha/", "alps/", "beta/"}
	suggest := func(text string) []string {
		var out []string
		for _, f := range folders {
			if strings.HasPrefix(f, text) {
				out = append(out, f)
			}
		}
		return out
	}
	run := func(in ...string) (string, bool, string) {
		var out bytes.Buffer
		k := keys(in)
		text, ok := PathPrompt(&k, &out, Styler{}, "Folder: ", suggest)
		return text, ok, out.String()
	}

	// Typing lists the matching folders as you go.
	text, ok, out := run("a", "l", "\r")
	if !ok || text != "al" || !strings.Contains(out, "alpha/") || !strings.Contains(out, "alps/") {
		t.Errorf("typed: %q, %v\n%q", text, ok, out)
	}
	// Tab completes what the matches share, then the second Tab picks the first.
	if text, _, _ := run("a", "\t", "\r"); text != "alp" {
		t.Errorf("tab on a: %q, want alp", text)
	}
	if text, _, _ := run("a", "\t", "\t", "\t", "\r"); text != "alpha/" {
		t.Errorf("tab, tab, tab: %q, want alpha/", text)
	}
	// A single match is accepted by Tab.
	if text, _, _ := run("b", "\t", "\r"); text != "beta/" {
		t.Errorf("single match: %q", text)
	}
	// Down picks, Enter accepts the pick, a second Enter ends the line.
	if text, _, _ := run("a", "\x1b[B", "\x1b[B", "\r", "\r"); text != "alps/" {
		t.Errorf("down, down, enter, enter: %q, want alps/", text)
	}
	// Up from nothing picks the last; with nothing picked Enter just ends.
	if text, _, _ := run("a", "\x1b[A", "\r", "\r"); text != "alps/" {
		t.Errorf("up: %q", text)
	}
	if text, _, _ := run("zzz", "\r"); text != "zzz" {
		t.Errorf("no matches: %q", text)
	}
	// Backspace, Ctrl+U, Esc.
	if text, _, _ := run("a", "l", "\x7f", "\r"); text != "a" {
		t.Errorf("backspace: %q", text)
	}
	if text, _, _ := run("abc", "\x15", "b", "\r"); text != "b" {
		t.Errorf("ctrl-u: %q", text)
	}
	if _, ok, _ := run("a", "\x1b"); ok {
		t.Error("esc was accepted")
	}
	if _, ok, _ := run("a"); ok {
		t.Error("end of input was accepted")
	}
	// A long list is cut, and says so.
	many := func(string) []string {
		var out []string
		for i := 0; i < 12; i++ {
			out = append(out, fmt.Sprintf("d%02d/", i))
		}
		return out
	}
	var buf bytes.Buffer
	k := keys{"\r"}
	PathPrompt(&k, &buf, Styler{}, "Folder: ", many)
	if !strings.Contains(buf.String(), "d07/") || strings.Contains(buf.String(), "d08/") || !strings.Contains(Plain(buf.String()), "… 4 more") {
		t.Errorf("long list:\n%q", buf.String())
	}
}

// Keys that arrive in one read, such as a pasted path with its newline, all
// count.
func TestPathPrompt_KeysTogether(t *testing.T) {
	suggest := func(string) []string { return nil }
	var out bytes.Buffer
	k := keys{"~/proton\r"}
	if text, ok := PathPrompt(&k, &out, Styler{}, "Folder: ", suggest); !ok || text != "~/proton" {
		t.Errorf("paste: %q, %v", text, ok)
	}
	folders := func(text string) []string {
		var r []string
		for _, f := range []string{"alpha/", "alps/"} {
			if strings.HasPrefix(f, text) {
				r = append(r, f)
			}
		}
		return r
	}
	k = keys{"a\x1b[B\r\r"}
	if text, ok := PathPrompt(&k, &out, Styler{}, "Folder: ", folders); !ok || text != "alpha/" {
		t.Errorf("typed, down, enter, enter in one go: %q, %v", text, ok)
	}
	if got := keyTokens("a\x1b[Bb\x1bOA\x1b"); !slices.Equal(got, []string{"a", "\x1b[B", "b", "\x1bOA", "\x1b"}) {
		t.Errorf("tokens = %q", got)
	}
}
