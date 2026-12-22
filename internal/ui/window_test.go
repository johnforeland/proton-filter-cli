package ui

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// frames are the screens drawn, one per redraw, as plain lines.
func frames(out string) [][]string {
	var all [][]string
	for _, part := range strings.Split(out, "\r\x1b[J")[1:] {
		if i := strings.LastIndex(part, "\r\n"); i >= 0 {
			all = append(all, strings.Split(Plain(part[:i]), "\r\n"))
		}
	}
	return all
}

// fits fails the test for a frame that doesn't fit a width by height terminal.
func fits(t *testing.T, drawn [][]string, width, height int) {
	t.Helper()
	if len(drawn) == 0 {
		t.Fatal("nothing was drawn")
	}
	for _, f := range drawn {
		if len(f) >= height {
			t.Fatalf("%d lines in a terminal of %d:\n%s", len(f), height, strings.Join(f, "\n"))
		}
		for _, l := range f {
			if VisibleLen(l) > width {
				t.Fatalf("a line of %d in a terminal %d wide: %q", VisibleLen(l), width, l)
			}
		}
	}
}

func repeat(key string, n int) keys {
	var k keys
	for range n {
		k = append(k, key)
	}
	return k
}

func TestScreen_ManyRowsFollowTheCursor(t *testing.T) {
	var rows []Row
	for i := range 50 {
		rows = append(rows, Row{Text: fmt.Sprintf("row%02d", i)})
	}
	var out bytes.Buffer
	k := append(repeat("\x1b[B", 30), "\r")
	i, _, ok := Screen(&k, &out, []string{"title", ""}, rows, 80, 12)
	if !ok || i != 30 {
		t.Fatalf("chose %d, %v", i, ok)
	}
	drawn := frames(out.String())
	fits(t, drawn, 80, 12)
	for n, f := range drawn {
		s := strings.Join(f, "\n")
		if f[0] != "title" || !strings.Contains(s, fmt.Sprintf("> row%02d", n)) {
			t.Fatalf("frame %d lacks the title or the cursor:\n%s", n, s)
		}
	}
	if s := strings.Join(drawn[len(drawn)-1], "\n"); !strings.Contains(s, "↑ ") || !strings.Contains(s, "↓ ") {
		t.Errorf("no markers:\n%s", s)
	}
}

func TestScreen_LongHeaderScrolls(t *testing.T) {
	var header []string
	for i := range 40 {
		header = append(header, fmt.Sprintf("line%02d", i))
	}
	for name, k := range map[string]keys{
		"arrows": repeat("\x1b[B", 60),
		"pages":  repeat("\x1b[6~", 20),
	} {
		var out bytes.Buffer
		k = append(k, "\r")
		if _, _, ok := Screen(&k, &out, header, []Row{{Text: "Back"}}, 80, 12); !ok {
			t.Fatalf("%s: left the screen", name)
		}
		drawn := frames(out.String())
		fits(t, drawn, 80, 12)
		last := strings.Join(drawn[len(drawn)-1], "\n")
		if !strings.Contains(drawn[0][0], "line00") || !strings.Contains(last, "line39") || !strings.Contains(last, "> Back") {
			t.Errorf("%s: the end isn't reached:\n%s", name, last)
		}
	}
}

// A header over a list of choices keeps the choices on screen.
func TestScreen_HeaderAndRows(t *testing.T) {
	header := []string{strings.Repeat("table\n", 30) + "end"}
	rows := []Row{{Text: "a", Toggle: true}, {Text: "b", Toggle: true}, {}, {Text: "Go"}}
	var out bytes.Buffer
	k := append(repeat("\x1b[B", 40), "\x1b")
	Screen(&k, &out, header, rows, 80, 12)
	drawn := frames(out.String())
	fits(t, drawn, 80, 12)
	for _, f := range drawn {
		if s := strings.Join(f, "\n"); !strings.Contains(s, "Go") || !strings.Contains(s, "] a") {
			t.Fatalf("the choices left the screen:\n%s", s)
		}
	}
}

func TestScreen_NarrowTerminal(t *testing.T) {
	warning := "Warning: " + strings.Repeat("x", 60) + " end"
	var out bytes.Buffer
	k := keys{"\x1b"}
	Screen(&k, &out, []string{"\x1b[33m" + warning + "\x1b[0m"}, []Row{{Text: strings.Repeat("y", 60)}}, 30, 24)
	drawn := frames(out.String())
	fits(t, drawn, 30, 24)
	if s := strings.Join(drawn[0], ""); !strings.Contains(s, "end") {
		t.Errorf("the header was cut, not wrapped: %q", s)
	}
}

func TestGrid_ManyRows(t *testing.T) {
	var rows [][]Cell
	for i := range 50 {
		rows = append(rows, []Cell{{Text: fmt.Sprintf("row%02d", i)}, {Kind: CellCheck}})
	}
	actions := []Row{{Text: "Go"}, {Text: "Cancel"}}
	for name, grid := range map[string]func(k *keys, out *bytes.Buffer){
		"plain": func(k *keys, out *bytes.Buffer) {
			Grid(k, out, Styler{}, []string{"title"}, []string{"Name", "A"}, rows, actions, GridPos{}, 80, 14)
		},
		"boxed": func(k *keys, out *bytes.Buffer) {
			BoxGrid(k, out, Styler{}, []string{"title"}, []string{"Name", "A"}, rows, actions, GridPos{}, 80, 14)
		},
	} {
		var out bytes.Buffer
		k := append(repeat("\x1b[B", 30), "\x1b")
		grid(&k, &out)
		drawn := frames(out.String())
		fits(t, drawn, 80, 14)
		for n, f := range drawn {
			s := strings.Join(f, "\n")
			row := fmt.Sprintf("row%02d", n)
			for _, want := range []string{"title", "Name", "Go", "Cancel", row} {
				if !strings.Contains(s, want) {
					t.Fatalf("%s: frame %d lacks %q:\n%s", name, n, want, s)
				}
			}
		}
	}
}
