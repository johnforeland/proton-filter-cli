package ui

import (
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

// A grid is rows of cells with a cursor that moves between them, followed by
// action rows. Checkboxes in one Row work like radio buttons: ticking one
// clears the others in that Row.

type CellKind int

const (
	CellText   CellKind = iota // shown, never chosen
	CellCheck                  // a checkbox
	CellButton                 // chosen with Enter
)

type Cell struct {
	Text     string
	Kind     CellKind
	On       bool
	Disabled bool
}

func (c Cell) Active() bool { return c.Kind != CellText && !c.Disabled }

func (c Cell) shown() string {
	if c.Kind == CellCheck {
		if c.On {
			return "[x]"
		}
		return "[ ]"
	}
	return c.Text
}

// GridPos is the cursor: r counts the rows, then the actions.
type GridPos struct{ R, C int }

// GridEvent says what ended the grid: an action Row (action >= 0) or a button
// Cell at pos.
type GridEvent struct {
	Pos    GridPos
	Action int
}

// ShowGrid shows the grid on the terminal. It returns what
// was chosen, the cells as the person left them, and false on Esc.
func ShowGrid(st Styler, header, cols []string, rows [][]Cell, actions []Row, at GridPos) (GridEvent, [][]Cell, bool) {
	fd := int(os.Stdin.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return GridEvent{}, rows, false
	}
	defer term.Restore(fd, state)
	return Grid(os.Stdin, os.Stderr, st, header, cols, rows, actions, at, TermWidth(), TermHeight())
}

// grid shows header lines, a Row of column titles, the rows and the actions.
// Arrows (or hjkl) move, Space ticks a checkbox or presses a button, Enter
// does the same or chooses an action, and Esc, q or Ctrl+C goes back. The
// terminal must be in raw mode.
func Grid(in io.Reader, out io.Writer, st Styler, header, cols []string, rows [][]Cell, actions []Row, at GridPos, width, height int) (GridEvent, [][]Cell, bool) {
	return grid(in, out, st, header, cols, rows, actions, at, width, height, false)
}

// BoxGrid is a Grid drawn as a bordered table: the cursor shows as ">" inside
// the cell it is on.
func BoxGrid(in io.Reader, out io.Writer, st Styler, header, cols []string, rows [][]Cell, actions []Row, at GridPos, width, height int) (GridEvent, [][]Cell, bool) {
	return grid(in, out, st, header, cols, rows, actions, at, width, height, true)
}

// ShowBoxGrid shows a BoxGrid on the terminal.
func ShowBoxGrid(st Styler, header, cols []string, rows [][]Cell, actions []Row, at GridPos) (GridEvent, [][]Cell, bool) {
	fd := int(os.Stdin.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return GridEvent{}, rows, false
	}
	defer term.Restore(fd, state)
	return BoxGrid(os.Stdin, os.Stderr, st, header, cols, rows, actions, at, TermWidth(), TermHeight())
}

func grid(in io.Reader, out io.Writer, st Styler, header, cols []string, rows [][]Cell, actions []Row, at GridPos, width, height int, boxed bool) (GridEvent, [][]Cell, bool) {
	cp := make([][]Cell, len(rows))
	for i, r := range rows {
		cp[i] = append([]Cell(nil), r...)
	}
	rows = cp
	total := len(rows) + len(actions)

	active := func(p GridPos) bool {
		if p.R < len(rows) {
			return p.C >= 0 && p.C < len(rows[p.R]) && rows[p.R][p.C].Active()
		}
		return p.C == 0 && actions[p.R-len(rows)].Selectable()
	}
	nearest := func(r, c int) (GridPos, bool) {
		best, found := GridPos{}, false
		width := 1
		if r < len(rows) {
			width = len(rows[r])
		}
		for k := 0; k < width; k++ {
			if p := (GridPos{r, k}); active(p) && (!found || abs(k-c) < abs(best.C-c)) {
				best, found = p, true
			}
		}
		return best, found
	}
	pos := at
	if !active(pos) {
		pos = GridPos{}
		for r := 0; r < total; r++ {
			if p, ok := nearest(r, 0); ok {
				pos = p
				break
			}
		}
	}
	vertical := func(step int) {
		for i := 1; i <= total; i++ {
			r := (pos.R + step*i%total + total) % total
			if p, ok := nearest(r, pos.C); ok {
				pos = p
				return
			}
		}
	}
	horizontal := func(step int) {
		if pos.R >= len(rows) {
			return
		}
		for c := pos.C + step; c >= 0 && c < len(rows[pos.R]); c += step {
			if active(GridPos{pos.R, c}) {
				pos.C = c
				return
			}
		}
	}

	// Column widths; the first column gives way on a narrow terminal.
	widths := make([]int, len(cols))
	for i, t := range cols {
		widths[i] = VisibleLen(t)
	}
	for _, r := range rows {
		for i, c := range r {
			widths[i] = max(widths[i], VisibleLen(c.shown()))
		}
	}
	others := 0
	for _, w := range widths[1:] {
		others += w + 3
	}
	widths[0] = min(widths[0], max(10, width-others-4))

	header = flatten(header, width)
	build := func() (top, body, bottom []string) {
		if boxed {
			return buildBox(st, header, cols, rows, actions, pos, widths)
		}
		top = append(top, header...)
		var b strings.Builder
		b.WriteString("  ")
		for i, t := range cols {
			b.WriteString(st.Bold(t) + strings.Repeat(" ", max(0, widths[i]-VisibleLen(t))) + "   ")
		}
		top = append(top, strings.TrimRight(b.String(), " "))
		for r, cells := range rows {
			b.Reset()
			if pos.R == r {
				b.WriteString("\x1b[36m>\x1b[0m ")
			} else {
				b.WriteString("  ")
			}
			for c, cl := range cells {
				text := cl.shown()
				if c == 0 {
					text = Fit(text, widths[0])
				}
				pad := strings.Repeat(" ", max(0, widths[c]-VisibleLen(text)))
				switch {
				case pos.R == r && pos.C == c:
					text = "\x1b[7m" + text + "\x1b[0m"
				case cl.Disabled || cl.Kind == CellText:
					text = "\x1b[2m" + Plain(text) + "\x1b[0m"
					if cl.Kind == CellText && ansi.MatchString(cl.Text) {
						text = cl.Text
					}
				}
				b.WriteString(text + pad + "   ")
			}
			body = append(body, strings.TrimRight(b.String(), " "))
		}
		bottom = append(bottom, "")
		for i, a := range actions {
			text := a.Text
			switch {
			case a.Text == "":
			case pos.R == len(rows)+i:
				text = "\x1b[36m>\x1b[0m " + text
			default:
				text = "  " + text
			}
			bottom = append(bottom, text)
		}
		return top, body, bottom
	}

	drawn := 0
	var list view
	draw := func(first bool) {
		if !first {
			fmt.Fprintf(out, "\x1b[%dA", drawn)
		}
		fmt.Fprint(out, "\r\x1b[J")
		top, body, bottom := build()
		if space := usable(height) - len(top) - len(bottom); height > 0 && len(body) > space {
			space = max(3, space)
			if pos.R < len(rows) {
				list.follow(pos.R, len(body), space)
			}
			body = list.cut(body, space)
		}
		lines := append(append(top, body...), bottom...)
		drawn = len(lines)
		for _, l := range lines {
			fmt.Fprintf(out, "%s\r\n", clip(l, width))
		}
	}
	clear := func() { fmt.Fprintf(out, "\x1b[%dA\r\x1b[J", drawn) }

	fmt.Fprint(out, "\x1b[?25l")
	defer fmt.Fprint(out, "\x1b[?25h")
	draw(true)
	buf := make([]byte, 16)
	for {
		n, err := in.Read(buf)
		if err != nil || n == 0 {
			clear()
			return GridEvent{Pos: pos, Action: -1}, rows, false
		}
		switch key := string(buf[:n]); key {
		case "\x1b[A", "\x1bOA", "k":
			vertical(-1)
		case "\x1b[B", "\x1bOB", "j":
			vertical(1)
		case "\x1b[D", "\x1bOD", "h":
			horizontal(-1)
		case "\x1b[C", "\x1bOC", "l":
			horizontal(1)
		case " ", "\r", "\n":
			if !active(pos) {
				break
			}
			if pos.R >= len(rows) {
				if key == " " {
					break
				}
				clear()
				return GridEvent{Pos: pos, Action: pos.R - len(rows)}, rows, true
			}
			switch cl := &rows[pos.R][pos.C]; cl.Kind {
			case CellCheck:
				on := !cl.On
				for i := range rows[pos.R] {
					if rows[pos.R][i].Kind == CellCheck {
						rows[pos.R][i].On = false
					}
				}
				cl.On = on
			case CellButton:
				clear()
				return GridEvent{Pos: pos, Action: -1}, rows, true
			}
		case "\x1b", "q", "\x03":
			clear()
			return GridEvent{Pos: pos, Action: -1}, rows, false
		}
		draw(false)
	}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// buildBox draws the grid as a bordered table, then the actions.
func buildBox(st Styler, header, cols []string, rows [][]Cell, actions []Row, pos GridPos, widths []int) (top, body, bottom []string) {
	top = append(top, header...)
	w := make([]int, len(widths))
	for i := range widths {
		w[i] = widths[i] + 2
	}
	rule := func(l, m, r string) string {
		parts := make([]string, len(w))
		for i := range w {
			parts[i] = strings.Repeat("─", w[i]+2)
		}
		return l + strings.Join(parts, m) + r
	}
	row := func(texts []string) string {
		var b strings.Builder
		b.WriteString("│")
		for i, t := range texts {
			b.WriteString(" " + t + strings.Repeat(" ", max(0, w[i]-VisibleLen(t))) + " │")
		}
		return b.String()
	}
	titles := make([]string, len(cols))
	for i, t := range cols {
		titles[i] = st.Bold(t)
	}
	top = append(top, rule("┌", "┬", "┐"), row(titles), rule("├", "┼", "┤"))
	for r, cells := range rows {
		texts := make([]string, len(cells))
		for c, cl := range cells {
			text := cl.shown()
			switch {
			case pos.R == r && pos.C == c:
				text = "\x1b[36m>\x1b[0m " + text
			case cl.Disabled || cl.Kind == CellText:
				text = "  \x1b[2m" + Plain(text) + "\x1b[0m"
			default:
				text = "  " + text
			}
			texts[c] = text
		}
		body = append(body, row(texts))
	}
	bottom = append(bottom, rule("└", "┴", "┘"), "")
	for i, a := range actions {
		text := a.Text
		switch {
		case a.Text == "":
		case pos.R == len(rows)+i:
			text = "\x1b[36m>\x1b[0m " + text
		default:
			text = "  " + text
		}
		bottom = append(bottom, text)
	}
	return top, body, bottom
}
