package ui

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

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

func TestGrid_Keys(t *testing.T) {
	rows := [][]Cell{
		{{Text: "alpha"}, {Kind: CellCheck}, {Kind: CellCheck}, {Kind: CellButton, Text: "view"}},
		{{Text: "beta"}, {Text: "—"}, {Kind: CellCheck}, {Text: "same"}},
	}
	actions := []Row{{Text: "Go"}, {Text: "Cancel"}}

	// The cursor starts on the first thing that can be chosen. Right moves to
	// the next, ticking one box clears the other in its row, and down skips
	// cells that can't be chosen.
	k := keys{" ", "\x1b[C", " ", "\x1b[B", " ", "\x1b[B", "\r"}
	ev, after, ok := Grid(&k, &bytes.Buffer{}, Styler{}, []string{"title"}, []string{"Name", "A", "B", "C"}, rows, actions, GridPos{}, 100, 0)
	if !ok || ev.Action != 0 {
		t.Fatalf("event = %+v, ok = %v; want action 0", ev, ok)
	}
	if after[0][1].On || !after[0][2].On {
		t.Errorf("row 0 = %+v; want only the second box ticked", after[0])
	}
	if !after[1][2].On {
		t.Errorf("row 1 = %+v; want its box ticked", after[1])
	}
	if rows[0][1].On || rows[0][2].On {
		t.Error("the caller's cells were changed")
	}

	// Enter on a button reports its place; the cursor comes back there.
	k = keys{"\x1b[C", "\x1b[C", "\r"}
	ev, _, ok = Grid(&k, &bytes.Buffer{}, Styler{}, nil, []string{"Name", "A", "B", "C"}, rows, actions, GridPos{}, 100, 0)
	if !ok || ev.Action != -1 || ev.Pos != (GridPos{R: 0, C: 3}) {
		t.Errorf("button: %+v, %v", ev, ok)
	}
	k = keys{"\r"}
	ev, _, _ = Grid(&k, &bytes.Buffer{}, Styler{}, nil, []string{"Name", "A", "B", "C"}, rows, actions, ev.Pos, 100, 0)
	if ev.Pos != (GridPos{R: 0, C: 3}) {
		t.Errorf("start at %+v, want the button's place", ev.Pos)
	}

	// Disabled boxes are skipped; up wraps to the last action; esc stops.
	dis := [][]Cell{{{Text: "x"}, {Kind: CellCheck, Disabled: true}, {Kind: CellCheck}}}
	k = keys{"\x1b[A", "\r"}
	ev, _, ok = Grid(&k, &bytes.Buffer{}, Styler{}, nil, []string{"N", "A", "B"}, dis, actions, GridPos{}, 100, 0)
	if !ok || ev.Action != 1 {
		t.Errorf("up from the top: %+v", ev)
	}
	k = keys{"\x1b"}
	if _, _, ok = Grid(&k, &bytes.Buffer{}, Styler{}, nil, []string{"N", "A", "B"}, dis, actions, GridPos{}, 100, 0); ok {
		t.Error("esc chose something")
	}
}

func TestGrid_Narrow(t *testing.T) {
	long := strings.Repeat("n", 60)
	rows := [][]Cell{{{Text: long}, {Kind: CellCheck}}}
	var out bytes.Buffer
	k := keys{"\x1b"}
	Grid(&k, &out, Styler{}, nil, []string{"Name", "A"}, rows, nil, GridPos{}, 40, 0)
	if strings.Contains(out.String(), long) || !strings.Contains(out.String(), "…") {
		t.Errorf("a long name wasn't shortened:\n%s", out.String())
	}
}

// Screens and tables don't print a line of key hints.
func TestScreens_HaveNoKeyHints(t *testing.T) {
	var out bytes.Buffer
	k := keys{"\r"}
	Screen(&k, &out, []string{"title", ""}, []Row{{Text: "One"}, {Text: "Two"}}, 0, 0)
	k = keys{"\x1b"}
	Grid(&k, &out, Styler{}, []string{"title"}, []string{"Name", "A"}, [][]Cell{{{Text: "x"}, {Kind: CellCheck}}}, nil, GridPos{}, 80, 0)
	for _, hint := range []string{"to move", "to tick", "to choose", "to go back", "↑/↓"} {
		if strings.Contains(out.String(), hint) {
			t.Errorf("a key hint (%q) is still shown:\n%s", hint, out.String())
		}
	}
}
