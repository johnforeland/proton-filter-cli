package ui

import (
	"fmt"
	"io"
	"os"
	"strings"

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
	return Screen(os.Stdin, os.Stderr, header, rows)
}

// Screen runs Show on in and out. The terminal must be in raw mode.
// Arrow keys (or j/k) move, Space or Enter ticks a checkbox, Enter chooses
// an action, and Esc, q or Ctrl+C goes back. With no header there is no key
// hint either, so a menu is only its rows.
func Screen(in io.Reader, out io.Writer, header []string, rows []Row) (int, []Row, bool) {
	return LiveScreen(in, out, func([]Row) []string { return header }, rows)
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
	return LiveScreen(os.Stdin, os.Stderr, header, rows)
}

// LiveScreen is Screen with a header that is made again after every key.
func LiveScreen(in io.Reader, out io.Writer, makeHeader func([]Row) []string, rows []Row) (int, []Row, bool) {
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
	height := 0
	draw := func(first bool) {
		if !first {
			fmt.Fprintf(out, "\x1b[%dA", height)
		}
		fmt.Fprint(out, "\r\x1b[J")
		header := makeHeader(rows)
		height = len(rows)
		for _, h := range header {
			height += strings.Count(h, "\n") + 1
		}
		for _, h := range header {
			// A header line may hold several lines, such as a table.
			fmt.Fprintf(out, "%s\r\n", strings.ReplaceAll(h, "\n", "\r\n"))
		}
		for i, r := range rows {
			if r.Title {
				fmt.Fprintf(out, "%s\r\n", r.Text)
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
			if i == sel {
				fmt.Fprintf(out, "\x1b[36m>\x1b[0m %s\r\n", text)
			} else {
				fmt.Fprintf(out, "  %s\r\n", text)
			}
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
			return -1, rows, false
		}
		switch key := string(buf[:n]); key {
		case "\x1b[A", "\x1bOA", "k":
			move(-1)
		case "\x1b[B", "\x1bOB", "j":
			move(1)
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
