package ui

import (
	"bufio"
	"fmt"
	"os"

	"golang.org/x/term"
)

// Interactive reports whether there is a person at a terminal to ask.
func Interactive() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stderr.Fd()))
}

// ReadLine asks for a line of text on the terminal.
func ReadLine(prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt)
	return bufio.NewReader(os.Stdin).ReadString('\n')
}

// WaitForKey keeps output on screen until the person presses a key.
func WaitForKey() {
	fmt.Fprint(os.Stderr, "\x1b[2mPress any key to continue…\x1b[0m")
	defer fmt.Fprint(os.Stderr, "\r\x1b[K")
	fd := int(os.Stdin.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return
	}
	defer term.Restore(fd, state)
	_, _ = os.Stdin.Read(make([]byte, 16))
}
