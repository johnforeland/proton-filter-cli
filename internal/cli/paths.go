package cli

import (
	"io"
	"os"

	"golang.org/x/term"

	"github.com/johnforeland/proton-filter-cli/internal/paths"

	"github.com/johnforeland/proton-filter-cli/internal/ui"
)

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
	text, ok := ui.PathPrompt(os.Stdin, os.Stderr, style(), prompt, paths.Complete)
	if !ok {
		return "", io.EOF
	}
	return text, nil
}
