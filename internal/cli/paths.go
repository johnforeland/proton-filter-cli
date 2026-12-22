package cli

import (
	"io"
	"os"

	"golang.org/x/term"

	"github.com/johnforeland/proton-filter-cli/v2/internal/paths"

	"github.com/johnforeland/proton-filter-cli/v2/internal/ui"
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

// defaultReadSetting asks for the value of a setting, with a hint that Esc
// goes back. A path setting suggests folders as you type. It returns false on
// Esc.
func defaultReadSetting(prompt string, path bool) (string, bool) {
	if !d.interactive() {
		v, err := d.readLine(prompt)
		return v, err == nil
	}
	fd := int(os.Stdin.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		v, err := d.readLine(prompt)
		return v, err == nil
	}
	defer term.Restore(fd, state)
	suggest := func(string) []string { return nil }
	if path {
		suggest = paths.Complete
	}
	return ui.HintPrompt(os.Stdin, os.Stderr, style(), prompt, "(esc to go back)", suggest)
}
