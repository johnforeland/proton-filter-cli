package ui

import (
	"fmt"
	"io"
	"strings"
)

// PathPrompt reads a line while showing up to maxSuggestions folders that
// match it below. Typing narrows the list, Up and Down pick one, Tab accepts
// the pick (or completes what the matches share), Enter accepts a picked
// folder or, with none picked, ends the line. Esc or Ctrl+C gives up.
// The terminal must be in raw mode.
func PathPrompt(in io.Reader, out io.Writer, st Styler, prompt string, suggest func(string) []string) (string, bool) {
	return HintPrompt(in, out, st, prompt, "", suggest)
}

// HintPrompt is PathPrompt with a dim line of hint text under the prompt.
// With no suggestions to make (suggest returns nil) it is a plain line prompt
// that Esc can leave.
func HintPrompt(in io.Reader, out io.Writer, st Styler, prompt, hint string, suggest func(string) []string) (string, bool) {
	const maxSuggestions = 8
	var text []rune
	sel := -1
	var cands []string
	below := 0 // suggestion lines on screen under the prompt

	draw := func() {
		cands = suggest(string(text))
		if sel >= len(cands) {
			sel = -1
		}
		shown := cands
		if len(shown) > maxSuggestions {
			shown = shown[:maxSuggestions]
		}
		fmt.Fprint(out, "\r\x1b[J"+prompt+string(text))
		extra := 0
		if hint != "" {
			fmt.Fprintf(out, "\r\n%s", st.Dim(hint))
			extra = 1
		}
		for i, c := range shown {
			name := strings.TrimSuffix(c, "/")
			name = name[strings.LastIndex(name, "/")+1:] + "/"
			if i == sel {
				fmt.Fprintf(out, "\r\n\x1b[36m>\x1b[0m %s", name)
			} else {
				fmt.Fprintf(out, "\r\n  %s", st.Dim(name))
			}
		}
		if len(cands) > len(shown) {
			fmt.Fprintf(out, "\r\n  %s", st.Dim(fmt.Sprintf("… %d more", len(cands)-len(shown))))
			below = len(shown) + 1
		} else {
			below = len(shown)
		}
		below += extra
		if below > 0 {
			fmt.Fprintf(out, "\x1b[%dA", below)
		}
		fmt.Fprintf(out, "\x1b[%dG", VisibleLen(prompt)+len(text)+1)
	}
	// The prompt and its list go away when it ends, so a screen that comes
	// next starts clean.
	finish := func(ok bool) (string, bool) {
		fmt.Fprint(out, "\r\x1b[J")
		return string(text), ok
	}
	accept := func(c string) { text, sel = []rune(c), -1 }

	draw()
	buf := make([]byte, 64)
	for {
		n, err := in.Read(buf)
		if err != nil || n == 0 {
			return finish(false)
		}
		for _, key := range keyTokens(string(buf[:n])) {
			switch key {
			case "\x1b[A", "\x1bOA":
				if n := min(len(cands), maxSuggestions); n > 0 {
					if sel < 0 {
						sel = n - 1
					} else {
						sel = (sel - 1 + n) % n
					}
				}
			case "\x1b[B", "\x1bOB":
				if len(cands) > 0 {
					sel = (sel + 1) % min(len(cands), maxSuggestions)
				}
			case "\t":
				switch {
				case sel >= 0:
					accept(cands[sel])
				case len(cands) == 1:
					accept(cands[0])
				case len(cands) > 1:
					if common := commonPrefix(cands); len(common) > len(text) {
						text = []rune(common)
					} else {
						sel = 0
					}
				}
			case "\r", "\n":
				if sel >= 0 {
					accept(cands[sel])
					break
				}
				return finish(true)
			case "\x7f", "\b":
				if len(text) > 0 {
					text, sel = text[:len(text)-1], -1
				}
			case "\x15":
				text, sel = nil, -1
			case "\x1b", "\x03", "\x04":
				return finish(false)
			default:
				if r := []rune(key); len(r) == 1 && r[0] >= ' ' && r[0] != 0x7f {
					text = append(text, r[0])
					sel = -1
				}
			}
		}
		draw()
	}
}

// keyTokens splits what one read returned into keys: an escape sequence such
// as an arrow, or one character. A paste or fast typing arrives together.
func keyTokens(chunk string) []string {
	var out []string
	rs := []rune(chunk)
	for i := 0; i < len(rs); i++ {
		if rs[i] == 0x1b && i+1 < len(rs) && (rs[i+1] == '[' || rs[i+1] == 'O') {
			j := i + 2
			for j < len(rs) && (rs[j] < 'A' || rs[j] > '~') && j-i < 8 {
				j++
			}
			if j < len(rs) {
				out = append(out, string(rs[i:j+1]))
				i = j
				continue
			}
		}
		out = append(out, string(rs[i]))
	}
	return out
}

func commonPrefix(items []string) string {
	prefix := items[0]
	for _, it := range items[1:] {
		for !strings.HasPrefix(it, prefix) {
			prefix = prefix[:len(prefix)-1]
		}
	}
	return prefix
}
