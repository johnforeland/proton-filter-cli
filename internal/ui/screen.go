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
	height := len(rows) + len(header)
	draw := func(first bool) {
		if !first {
			fmt.Fprintf(out, "\x1b[%dA", height)
		}
		fmt.Fprint(out, "\r\x1b[J")
		for _, h := range header {
			fmt.Fprintf(out, "%s\r\n", h)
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
				rows[sel].On = !rows[sel].On
			}
		case "\r", "\n":
			if sel < 0 {
				continue
			}
			if rows[sel].Toggle {
				rows[sel].On = !rows[sel].On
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
