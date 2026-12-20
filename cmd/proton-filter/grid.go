package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

// A grid is rows of cells with a cursor that moves between them, followed by
// action rows. Checkboxes in one row work like radio buttons: ticking one
// clears the others in that row.

type cellKind int

const (
	cellText   cellKind = iota // shown, never chosen
	cellCheck                  // a checkbox
	cellButton                 // chosen with Enter
)

type cell struct {
	text     string
	kind     cellKind
	on       bool
	disabled bool
}

func (c cell) active() bool { return c.kind != cellText && !c.disabled }

func (c cell) shown() string {
	if c.kind == cellCheck {
		if c.on {
			return "[x]"
		}
		return "[ ]"
	}
	return c.text
}

// gridPos is the cursor: r counts the rows, then the actions.
type gridPos struct{ r, c int }

// gridEvent says what ended the grid: an action row (action >= 0) or a button
// cell at pos.
type gridEvent struct {
	pos    gridPos
	action int
}

// showGrid is a variable so tests can answer for the person. It returns what
// was chosen, the cells as the person left them, and false on Esc.
var showGrid = func(header, cols []string, rows [][]cell, actions []row, at gridPos) (gridEvent, [][]cell, bool) {
	fd := int(os.Stdin.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return gridEvent{}, rows, false
	}
	defer term.Restore(fd, state)
	return grid(os.Stdin, os.Stderr, header, cols, rows, actions, at, termWidth())
}

// grid shows header lines, a row of column titles, the rows and the actions.
// Arrows (or hjkl) move, Space ticks a checkbox or presses a button, Enter
// does the same or chooses an action, and Esc, q or Ctrl+C goes back. The
// terminal must be in raw mode.
func grid(in io.Reader, out io.Writer, header, cols []string, rows [][]cell, actions []row, at gridPos, width int) (gridEvent, [][]cell, bool) {
	cp := make([][]cell, len(rows))
	for i, r := range rows {
		cp[i] = append([]cell(nil), r...)
	}
	rows = cp
	total := len(rows) + len(actions)

	active := func(p gridPos) bool {
		if p.r < len(rows) {
			return p.c >= 0 && p.c < len(rows[p.r]) && rows[p.r][p.c].active()
		}
		return p.c == 0 && actions[p.r-len(rows)].selectable()
	}
	nearest := func(r, c int) (gridPos, bool) {
		best, found := gridPos{}, false
		width := 1
		if r < len(rows) {
			width = len(rows[r])
		}
		for k := 0; k < width; k++ {
			if p := (gridPos{r, k}); active(p) && (!found || abs(k-c) < abs(best.c-c)) {
				best, found = p, true
			}
		}
		return best, found
	}
	pos := at
	if !active(pos) {
		pos = gridPos{}
		for r := 0; r < total; r++ {
			if p, ok := nearest(r, 0); ok {
				pos = p
				break
			}
		}
	}
	vertical := func(step int) {
		for i := 1; i <= total; i++ {
			r := (pos.r + step*i%total + total) % total
			if p, ok := nearest(r, pos.c); ok {
				pos = p
				return
			}
		}
	}
	horizontal := func(step int) {
		if pos.r >= len(rows) {
			return
		}
		for c := pos.c + step; c >= 0 && c < len(rows[pos.r]); c += step {
			if active(gridPos{pos.r, c}) {
				pos.c = c
				return
			}
		}
	}

	// Column widths; the first column gives way on a narrow terminal.
	widths := make([]int, len(cols))
	for i, t := range cols {
		widths[i] = visibleLen(t)
	}
	for _, r := range rows {
		for i, c := range r {
			widths[i] = max(widths[i], visibleLen(c.shown()))
		}
	}
	others := 0
	for _, w := range widths[1:] {
		others += w + 3
	}
	widths[0] = min(widths[0], max(10, width-others-4))

	build := func() []string {
		var lines []string
		lines = append(lines, header...)
		lines = append(lines, "\x1b[2m(↑/↓/←/→ to move, space to tick or open, enter to choose, esc to go back)\x1b[0m")
		var b strings.Builder
		b.WriteString("  ")
		for i, t := range cols {
			b.WriteString(paint("1", t) + strings.Repeat(" ", max(0, widths[i]-visibleLen(t))) + "   ")
		}
		lines = append(lines, strings.TrimRight(b.String(), " "))
		for r, cells := range rows {
			b.Reset()
			if pos.r == r {
				b.WriteString("\x1b[36m>\x1b[0m ")
			} else {
				b.WriteString("  ")
			}
			for c, cl := range cells {
				text := cl.shown()
				if c == 0 {
					text = fit(text, widths[0])
				}
				pad := strings.Repeat(" ", max(0, widths[c]-visibleLen(text)))
				switch {
				case pos.r == r && pos.c == c:
					text = "\x1b[7m" + text + "\x1b[0m"
				case cl.disabled || cl.kind == cellText:
					text = "\x1b[2m" + plain(text) + "\x1b[0m"
					if cl.kind == cellText && ansi.MatchString(cl.text) {
						text = cl.text
					}
				}
				b.WriteString(text + pad + "   ")
			}
			lines = append(lines, strings.TrimRight(b.String(), " "))
		}
		lines = append(lines, "")
		for i, a := range actions {
			text := a.text
			switch {
			case a.text == "":
			case pos.r == len(rows)+i:
				text = "\x1b[36m>\x1b[0m " + text
			default:
				text = "  " + text
			}
			lines = append(lines, text)
		}
		return lines
	}

	height := len(build())
	draw := func(first bool) {
		if !first {
			fmt.Fprintf(out, "\x1b[%dA", height)
		}
		fmt.Fprint(out, "\r\x1b[J")
		for _, l := range build() {
			fmt.Fprintf(out, "%s\r\n", l)
		}
	}
	clear := func() { fmt.Fprintf(out, "\x1b[%dA\r\x1b[J", height) }

	fmt.Fprint(out, "\x1b[?25l")
	defer fmt.Fprint(out, "\x1b[?25h")
	draw(true)
	buf := make([]byte, 16)
	for {
		n, err := in.Read(buf)
		if err != nil || n == 0 {
			clear()
			return gridEvent{pos: pos, action: -1}, rows, false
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
			if pos.r >= len(rows) {
				if key == " " {
					break
				}
				clear()
				return gridEvent{pos: pos, action: pos.r - len(rows)}, rows, true
			}
			switch cl := &rows[pos.r][pos.c]; cl.kind {
			case cellCheck:
				on := !cl.on
				for i := range rows[pos.r] {
					if rows[pos.r][i].kind == cellCheck {
						rows[pos.r][i].on = false
					}
				}
				cl.on = on
			case cellButton:
				clear()
				return gridEvent{pos: pos, action: -1}, rows, true
			}
		case "\x1b", "q", "\x03":
			clear()
			return gridEvent{pos: pos, action: -1}, rows, false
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
