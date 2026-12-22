// Package ui is the terminal side of the program: colours, tables, screens
// with checkboxes, a spinner and prompts. It knows nothing about Proton.
package ui

import (
	"os"
	"regexp"
	"unicode/utf8"

	"golang.org/x/term"
)

// Styler paints text with ANSI colours when On is set.
type Styler struct{ On bool }

// StdoutStyler is on when stdout is a terminal.
func StdoutStyler() Styler { return Styler{On: term.IsTerminal(int(os.Stdout.Fd()))} }

// Paint wraps s in the ANSI code, or returns it as is when off or empty.
func (st Styler) Paint(code, s string) string {
	if !st.On || s == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (st Styler) Red(s string) string    { return st.Paint("31", s) }
func (st Styler) Green(s string) string  { return st.Paint("32", s) }
func (st Styler) Yellow(s string) string { return st.Paint("33", s) }
func (st Styler) Dim(s string) string    { return st.Paint("2", s) }
func (st Styler) Bold(s string) string   { return st.Paint("1", s) }

// Heading is bold, underlined and yellow.
func (st Styler) Heading(s string) string { return st.Paint("1;4;33", s) }

// Colours for the three kinds of change.
func (st Styler) Create(s string) string { return st.Paint("92", s) }
func (st Styler) Update(s string) string { return st.Paint("38;5;39", s) }
func (st Styler) Delete(s string) string { return st.Paint("31", s) }

var ansi = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// Plain strips colour codes.
func Plain(s string) string { return ansi.ReplaceAllString(s, "") }

// VisibleLen is the width of s in runes, not counting colour codes.
func VisibleLen(s string) int { return utf8.RuneCountInString(Plain(s)) }

// TermHeight is the height of the terminal on stderr, or 0 when unknown.
func TermHeight() int {
	if _, h, err := term.GetSize(int(os.Stderr.Fd())); err == nil {
		return h
	}
	return 0
}

// TermWidth is the width of the terminal on stderr, or 100.
func TermWidth() int {
	if w, _, err := term.GetSize(int(os.Stderr.Fd())); err == nil && w > 20 {
		return w
	}
	return 100
}

// Fit shortens plain text to n runes, ending it with "…".
func Fit(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:max(0, n-1)]) + "…"
}
