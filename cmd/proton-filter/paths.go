package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/term"
)

// tilde shows a path under the home folder as ~/…, for people to read.
func tilde(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" || home == string(filepath.Separator) {
		return path
	}
	switch {
	case path == home:
		return "~"
	case strings.HasPrefix(path, home+string(filepath.Separator)):
		return "~" + path[len(home):]
	}
	return path
}

// expandHome turns a leading ~ or ~/ into the home folder.
func expandHome(path string) string {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	return filepath.Join(home, path[1:])
}

// absPath makes a typed folder absolute: ~ is the home folder, and a
// relative path is relative to the current folder.
func absPath(path string) (string, error) {
	abs, err := filepath.Abs(expandHome(strings.TrimSpace(path)))
	return filepath.Clean(abs), err
}

// shellQuote quotes a path so it can be pasted into a shell. A leading ~ is
// kept outside the quotes only when it can be: the program expands '~/x'
// itself, so the quotes are safe to keep.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// completePath suggests folders for what has been typed so far, as full
// replacement lines, the way a shell completes a path. Only folders are
// offered, each ending in "/".
func completePath(line string) []string {
	dir, base := "", line
	if i := strings.LastIndex(line, "/"); i >= 0 {
		dir, base = line[:i+1], line[i+1:]
	}
	look := dir
	if look == "" {
		look = "."
	}
	if line == "~" {
		return []string{"~/"}
	}
	entries, err := os.ReadDir(expandHome(look))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, base) || (strings.HasPrefix(name, ".") && !strings.HasPrefix(base, ".")) {
			continue
		}
		// Follow links, so a link to a folder is offered too.
		if fi, err := os.Stat(filepath.Join(expandHome(look), name)); err != nil || !fi.IsDir() {
			continue
		}
		out = append(out, dir+name+"/")
	}
	slices.Sort(out)
	return out
}

// readPath asks for a folder, listing matching folders as you type. Outside
// a terminal it reads a plain line. A variable so tests can answer.
var readPath = func(prompt string) (string, error) {
	if !interactive() {
		return readLine(prompt)
	}
	fd := int(os.Stdin.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return readLine(prompt)
	}
	defer term.Restore(fd, state)
	text, ok := pathPrompt(os.Stdin, os.Stderr, prompt, completePath)
	if !ok {
		return "", io.EOF
	}
	return text, nil
}

// pathPrompt reads a line while showing up to maxSuggestions folders that
// match it below. Typing narrows the list, Up and Down pick one, Tab accepts
// the pick (or completes what the matches share), Enter accepts a picked
// folder or, with none picked, ends the line. Esc or Ctrl+C gives up.
// The terminal must be in raw mode.
func pathPrompt(in io.Reader, out io.Writer, prompt string, suggest func(string) []string) (string, bool) {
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
		for i, c := range shown {
			name := strings.TrimSuffix(c, "/")
			name = name[strings.LastIndex(name, "/")+1:] + "/"
			if i == sel {
				fmt.Fprintf(out, "\r\n\x1b[36m>\x1b[0m %s", name)
			} else {
				fmt.Fprintf(out, "\r\n  %s", dim(name))
			}
		}
		if len(cands) > len(shown) {
			fmt.Fprintf(out, "\r\n  %s", dim(fmt.Sprintf("… %d more", len(cands)-len(shown))))
			below = len(shown) + 1
		} else {
			below = len(shown)
		}
		if below > 0 {
			fmt.Fprintf(out, "\x1b[%dA", below)
		}
		fmt.Fprintf(out, "\x1b[%dG", visibleLen(prompt)+len(text)+1)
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
