package cli

import (
	"io"
	"os"

	"golang.org/x/term"

	"github.com/johnforeland/proton-filter-cli/internal/paths"

	"github.com/johnforeland/proton-filter-cli/internal/ui"
)

// readPath asks for a folder, listing matching folders as you type. Outside
// a terminal it reads a plain line.
func defaultReadPath(prompt string) (string, error) {
	if !d.interactive() {
		return d.readLine(prompt)
	}
	fd := int(os.Stdin.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return d.readLine(prompt)
	}
	defer term.Restore(fd, state)
	text, ok := ui.PathPrompt(os.Stdin, os.Stderr, style(), prompt, paths.Complete)
	if !ok {
		return "", io.EOF
	}
	return text, nil
}
