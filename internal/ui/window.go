package ui

import (
	"fmt"
	"strings"
)

// A screen is redrawn by moving the cursor up over it, which only works while
// all of it is in view, so no line may wrap and no screen may be taller than
// the terminal. A width or height of 0 means no limit.

// wrap splits a line into lines no wider than width, keeping its colours.
func wrap(s string, width int) []string {
	if width <= 0 || VisibleLen(s) <= width {
		return []string{s}
	}
	var out []string
	var b strings.Builder
	open, n := "", 0 // the colour codes in force, and the runes in this line
	text := func(part string) {
		for _, r := range part {
			if n == width {
				if open != "" {
					b.WriteString("\x1b[0m")
				}
				out = append(out, b.String())
				b.Reset()
				b.WriteString(open)
				n = 0
			}
			b.WriteRune(r)
			n++
		}
	}
	at := 0
	for _, m := range ansi.FindAllStringIndex(s, -1) {
		text(s[at:m[0]])
		code := s[m[0]:m[1]]
		b.WriteString(code)
		if code == "\x1b[0m" {
			open = ""
		} else {
			open += code
		}
		at = m[1]
	}
	text(s[at:])
	return append(out, b.String())
}

// clip shortens a line to width, ending it with "…".
func clip(s string, width int) string {
	if width <= 1 || VisibleLen(s) <= width {
		return s
	}
	cut := wrap(s, width-1)[0]
	if ansi.MatchString(cut) {
		cut += "\x1b[0m"
	}
	return cut + "…"
}

// flatten is the header as the lines it takes on screen.
func flatten(header []string, width int) []string {
	var out []string
	for _, h := range header {
		for _, l := range strings.Split(h, "\n") {
			out = append(out, wrap(l, width)...)
		}
	}
	return out
}

// view is the part of a list shown in a space of so many lines.
type view struct{ off int }

// shown is how many of total lines a space holds. When they don't all fit,
// two lines go to the markers that say how many are above and below.
func shown(total, space int) int {
	if total <= space {
		return total
	}
	return max(1, space-2)
}

// scroll moves the view by step lines, and reports whether it could.
func (v *view) scroll(step, total, space int) bool {
	was := v.off
	v.off = max(0, min(v.off+step, total-shown(total, space)))
	return v.off != was
}

// follow moves the view so that line at is in it.
func (v *view) follow(at, total, space int) {
	v.off = max(min(v.off, at), at-shown(total, space)+1)
	v.scroll(0, total, space)
}

// cut is the lines in view, between markers for what is left out.
func (v *view) cut(lines []string, space int) []string {
	v.scroll(0, len(lines), space)
	n := shown(len(lines), space)
	var out []string
	if v.off > 0 {
		out = append(out, fmt.Sprintf("\x1b[2m  ↑ %d\x1b[0m", v.off))
	}
	out = append(out, lines[v.off:v.off+n]...)
	if below := len(lines) - v.off - n; below > 0 {
		out = append(out, fmt.Sprintf("\x1b[2m  ↓ %d\x1b[0m", below))
	}
	return out
}

// usable is the lines a screen may take: the cursor rests on the line after
// it. Very small terminals are treated as holding a few lines.
func usable(height int) int { return max(8, height-1) }
