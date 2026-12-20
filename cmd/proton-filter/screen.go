package main

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/term"
)

// ---- styled text ----

var ansi = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func plain(s string) string { return ansi.ReplaceAllString(s, "") }

func visibleLen(s string) int { return utf8.RuneCountInString(plain(s)) }

// heading is bold, underlined and yellow.
func heading(s string) string { return paint("1;4;33", s) }

// Colours for the three kinds of change.
func createColour(s string) string { return paint("92", s) }
func updateColour(s string) string { return paint("32", s) }
func deleteColour(s string) string { return paint("31", s) }

// termWidth is the width of the terminal on stderr, or 100.
func termWidth() int {
	if w, _, err := term.GetSize(int(os.Stderr.Fd())); err == nil && w > 20 {
		return w
	}
	return 100
}

// fit shortens plain text to n runes, ending it with "…".
func fit(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:max(0, n-1)]) + "…"
}

// ---- tables ----

// renderTable draws a table with borders. Cells may hold several lines and
// colour codes. With rowLines, a line separates every row.
func renderTable(headers []string, rows [][]string, rowLines bool) string {
	widths := make([]int, len(headers))
	measure := func(cells []string) {
		for i, c := range cells {
			for _, l := range strings.Split(c, "\n") {
				widths[i] = max(widths[i], visibleLen(l))
			}
		}
	}
	measure(headers)
	for _, r := range rows {
		measure(r)
	}
	var b strings.Builder
	rule := func(left, mid, right string) {
		b.WriteString(left)
		for i, w := range widths {
			if i > 0 {
				b.WriteString(mid)
			}
			b.WriteString(strings.Repeat("─", w+2))
		}
		b.WriteString(right + "\n")
	}
	line := func(cells []string) {
		split := make([][]string, len(cells))
		height := 1
		for i, c := range cells {
			split[i] = strings.Split(c, "\n")
			height = max(height, len(split[i]))
		}
		for h := 0; h < height; h++ {
			b.WriteString("│")
			for i, w := range widths {
				text := ""
				if h < len(split[i]) {
					text = split[i][h]
				}
				b.WriteString(" " + text + strings.Repeat(" ", w-visibleLen(text)) + " │")
			}
			b.WriteString("\n")
		}
	}
	rule("┌", "┬", "┐")
	line(headers)
	rule("├", "┼", "┤")
	for i, r := range rows {
		if i > 0 && rowLines {
			rule("├", "┼", "┤")
		}
		line(r)
	}
	rule("└", "┴", "┘")
	return b.String()
}

// ---- screens ----

// row is one line of a screen: a checkbox, an action, or a gap ("").
type row struct {
	text     string
	toggle   bool
	on       bool
	disabled bool // can't be chosen or ticked
	title    bool // a group title: flush left, never chosen
	focus    bool // the cursor starts here
}

func (r row) selectable() bool { return r.text != "" && !r.disabled && !r.title }

// showScreen shows header lines and rows, and returns the action chosen
// (its index) with the checkboxes as the person left them; ok is false if
// they pressed Esc. A variable so tests can answer for them.
var showScreen = func(header []string, rows []row) (int, []row, bool) {
	fd := int(os.Stdin.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return 0, rows, false
	}
	defer term.Restore(fd, state)
	return screen(os.Stdin, os.Stderr, header, rows)
}

// screen runs showScreen on in and out. The terminal must be in raw mode.
// Arrow keys (or j/k) move, Space or Enter ticks a checkbox, Enter chooses
// an action, and Esc, q or Ctrl+C goes back. With no header there is no key
// hint either, so a menu is only its rows.
func screen(in io.Reader, out io.Writer, header []string, rows []row) (int, []row, bool) {
	rows = append([]row(nil), rows...)
	sel := -1
	move := func(step int) {
		for range rows {
			sel = (sel + step + len(rows)) % len(rows)
			if rows[sel].selectable() {
				return
			}
		}
	}
	move(1)
	for i, r := range rows {
		if r.focus && r.selectable() {
			sel = i
		}
	}
	height := len(rows)
	if len(header) > 0 {
		height += len(header) + 1
	}
	draw := func(first bool) {
		if !first {
			fmt.Fprintf(out, "\x1b[%dA", height)
		}
		fmt.Fprint(out, "\r\x1b[J")
		for _, h := range header {
			fmt.Fprintf(out, "%s\r\n", h)
		}
		if len(header) > 0 {
			fmt.Fprint(out, "\x1b[2m(↑/↓ to move, space to tick, enter to choose, esc to go back)\x1b[0m\r\n")
		}
		for i, r := range rows {
			if r.title {
				fmt.Fprintf(out, "%s\r\n", r.text)
				continue
			}
			text := r.text
			if r.toggle {
				box := "[ ]"
				if r.on {
					box = "[x]"
				}
				if r.disabled {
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
			if sel >= 0 && rows[sel].toggle {
				rows[sel].on = !rows[sel].on
			}
		case "\r", "\n":
			if sel < 0 {
				continue
			}
			if rows[sel].toggle {
				rows[sel].on = !rows[sel].on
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
