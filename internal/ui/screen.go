package ui

import (
	"fmt"
	"io"
	"os"

	"golang.org/x/term"
)

// ---- screens ----

// Row is one line of a screen: a checkbox, an action, or a gap ("").
type Row struct {
	Text     string
	Toggle   bool
	On       bool
	Disabled bool // can't be chosen or ticked
	Title    bool // a group title: flush left, never chosen
	Focus    bool // the cursor starts here
	All      bool // a toggle that ticks or clears every other toggle
}

func (r Row) Selectable() bool { return r.Text != "" && !r.Disabled && !r.Title }

// Show shows header lines and rows, and returns the action chosen
// (its index) with the checkboxes as the person left them; ok is false if
// they pressed Esc.
func Show(header []string, rows []Row) (int, []Row, bool) {
	fd := int(os.Stdin.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return 0, rows, false
	}
	defer term.Restore(fd, state)
	return Screen(os.Stdin, os.Stderr, header, rows, TermWidth(), TermHeight())
}

// Screen runs Show on in and out. The terminal must be in raw mode.
// Arrow keys (or j/k) move, Space or Enter ticks a checkbox, Enter chooses
// an action, and Esc, q or Ctrl+C goes back. With no header there is no key
// hint either, so a menu is only its rows.
//
// In a terminal too short for all of it, the rows follow the cursor and the
// header scrolls: with Left, Right, Page Up and Page Down, and with Up and
// Down past the first and last row.
func Screen(in io.Reader, out io.Writer, header []string, rows []Row, width, height int) (int, []Row, bool) {
	return LiveScreen(in, out, func([]Row) []string { return header }, rows, width, height)
}

// ShowLive is Show with a header made from the rows as they are now, so it
// changes when a box is ticked.
func ShowLive(header func([]Row) []string, rows []Row) (int, []Row, bool) {
	fd := int(os.Stdin.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return 0, rows, false
	}
	defer term.Restore(fd, state)
	return LiveScreen(os.Stdin, os.Stderr, header, rows, TermWidth(), TermHeight())
}

// LiveScreen is Screen with a header that is made again after every key.
func LiveScreen(in io.Reader, out io.Writer, makeHeader func([]Row) []string, rows []Row, width, height int) (int, []Row, bool) {
	rows = append([]Row(nil), rows...)
	sel := -1
	move := func(step int) {
		for range rows {
			sel = (sel + step + len(rows)) % len(rows)
			if rows[sel].Selectable() {
				return
			}
		}
	}
	move(1)
	for i, r := range rows {
		if r.Focus && r.Selectable() {
			sel = i
		}
	}
	// toggle ticks or clears a box. An All box sets every box to its own
	// state, and clearing any other box clears the All box.
	toggle := func(i int) {
		rows[i].On = !rows[i].On
		for j := range rows {
			switch {
			case rows[i].All && rows[j].Toggle && !rows[j].Disabled:
				rows[j].On = rows[i].On
			case !rows[i].On && rows[j].All:
				rows[j].On = false
			}
		}
	}
	// What is on screen: the lines drawn, the part of the header and of the
	// rows in view, and how much room each has.
	drawn := 0
	var head, list view
	headTotal, headSpace := 0, 0
	// alone reports that no row beyond the cursor in that direction can be
	// chosen.
	alone := func(step int) bool {
		for i := sel + step; i >= 0 && i < len(rows); i += step {
			if rows[i].Selectable() {
				return false
			}
		}
		return true
	}
	draw := func(first bool) {
		if !first {
			fmt.Fprintf(out, "\x1b[%dA", drawn)
		}
		fmt.Fprint(out, "\r\x1b[J")
		header := flatten(makeHeader(rows), width)
		var lines []string
		for i, r := range rows {
			if r.Title {
				lines = append(lines, clip(r.Text, width))
				continue
			}
			text := r.Text
			if r.Toggle {
				box := "[ ]"
				if r.On {
					box = "[x]"
				}
				if r.Disabled {
					box = "\x1b[2m" + box + "\x1b[0m"
				}
				text = box + " " + text
			}
			mark := "  "
			if i == sel {
				mark = "\x1b[36m>\x1b[0m "
			}
			lines = append(lines, clip(mark+text, width))
		}
		headTotal, headSpace = len(header), len(header)
		if room := usable(height); height > 0 && len(header)+len(lines) > room {
			// The rows get what they need, but leave the header a third.
			space := min(len(lines), room-min(len(header), max(3, room/3)))
			headSpace = min(len(header), room-space)
			if sel >= 0 {
				list.follow(sel, len(lines), space)
				// Show titles and gaps at either end along with their rows.
				if alone(-1) && sel < shown(len(lines), space) {
					list.off = 0
				}
			}
			header = head.cut(header, headSpace)
			lines = list.cut(lines, space)
		}
		drawn = len(header) + len(lines)
		for _, l := range append(header, lines...) {
			fmt.Fprintf(out, "%s\r\n", l)
		}
	}
	clear := func() { fmt.Fprintf(out, "\x1b[%dA\r\x1b[J", drawn) }
	// step moves the cursor, or scrolls the header when there is no further
	// row to move to and more header that way.
	step := func(by int) {
		if alone(by) && head.scroll(by, headTotal, headSpace) {
			return
		}
		move(by)
	}
	page := func(by int) { head.scroll(by*shown(headTotal, headSpace), headTotal, headSpace) }

	fmt.Fprint(out, "\x1b[?25l")
	defer fmt.Fprint(out, "\x1b[?25h")
	draw(true)
	buf := make([]byte, 16)
	for {
		n, err := in.Read(buf)
		if err != nil || n == 0 {
			clear()
			return -1, rows, false
		}
		switch key := string(buf[:n]); key {
		case "\x1b[A", "\x1bOA", "k":
			step(-1)
		case "\x1b[B", "\x1bOB", "j":
			step(1)
		case "\x1b[D", "\x1bOD", "h", "\x1b[5~":
			page(-1)
		case "\x1b[C", "\x1bOC", "l", "\x1b[6~":
			page(1)
		case " ", "x":
			if sel >= 0 && rows[sel].Toggle {
				toggle(sel)
			}
		case "\r", "\n":
			if sel < 0 {
				continue
			}
			if rows[sel].Toggle {
				toggle(sel)
				break
			}
			clear()
			return sel, rows, true
		case "\x1b", "q", "\x03":
			clear()
			return -1, rows, false
		}
		draw(false)
	}
}
