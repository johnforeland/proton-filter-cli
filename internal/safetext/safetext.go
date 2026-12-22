// Package safetext keeps filter names and scripts from disguising what is on
// the screen: control characters can move the cursor or clear a line, and
// Unicode direction overrides can show text in another order than it is read
// by Proton.
package safetext

import (
	"fmt"
	"strings"
	"unicode"
)

// Hidden reports whether r changes how the text around it is shown.
func Hidden(r rune) bool {
	return unicode.IsControl(r) || (r >= '\u202a' && r <= '\u202e') || (r >= '\u2066' && r <= '\u2069')
}

// Clean drops every hidden rune, for a message from a server.
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if Hidden(r) {
			return -1
		}
		return r
	}, s)
}

// Visible shows every hidden rune of one line as an escape, such as \x1b or
// \u202e. Tabs stay as they are.
func Visible(line string) string {
	var b strings.Builder
	for _, r := range line {
		switch {
		case r == '\t' || !Hidden(r):
			b.WriteRune(r)
		case r == '\r':
			b.WriteString(`\r`)
		case r < 0x100:
			fmt.Fprintf(&b, `\x%02x`, r)
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	return b.String()
}
