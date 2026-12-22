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

// WaitForCAPTCHA prints the CAPTCHA link, after prefix, and waits for Enter.
// It reads /dev/tty, which works even when stdin is not the terminal (as in
// git hooks).
func WaitForCAPTCHA(prefix, url string) error {
	tty, err := os.Open("/dev/tty")
	if err != nil {
		//lint:ignore ST1005 the message starts with a name
		return fmt.Errorf("Proton asks for a CAPTCHA and there is no terminal to ask in: %w", err)
	}
	defer tty.Close()
	fmt.Fprintf(os.Stderr, "%sProton asks for a CAPTCHA. Open this link, solve it, then press Enter here:\n\n  %s\n\n", prefix, url)
	_, err = bufio.NewReader(tty).ReadString('\n')
	return err
}
