package cli

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	qrcode "github.com/skip2/go-qrcode"
	"golang.org/x/term"

	"github.com/johnforeland/proton-filter-cli/pkg/auth"
	"github.com/johnforeland/proton-filter-cli/pkg/credentials"
)

// ---- login ----

func runLogin(args []string) int {
	fs, common := newFlagSet("login")
	password := fs.Bool("password", false, "Sign in with username and password instead of a QR code")
	if exit, ok := common.parse(fs, args); !ok {
		return exit
	}
	if !*password {
		spin("Asking Proton for a code…")
		creds, err := loginWithQR(apiBase, showQR)
		stopSpinner()
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: login failed: %v\n", err)
			return 1
		}
		return saveLogin(common, creds)
	}

	username := os.Getenv("PROTON_USERNAME")
	if username == "" {
		fmt.Fprint(os.Stderr, "Proton username: ")
		fmt.Scanln(&username)
	}
	if username == "" {
		fmt.Fprintln(os.Stderr, "error: username is required")
		return 1
	}

	var pw []byte
	if env := os.Getenv("PROTON_PASSWORD"); env != "" {
		pw = []byte(env)
	} else {
		fmt.Fprint(os.Stderr, "Proton password: ")
		var err error
		pw, err = term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr) // newline after hidden input
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: reading password: %v\n", err)
			return 1
		}
	}
	if len(pw) == 0 {
		fmt.Fprintln(os.Stderr, "error: password is required")
		return 1
	}

	spin("Signing in…")
	creds, err := auth.LoginWithVerification(apiBase, username, pw, promptTOTP, waitForCAPTCHA)
	stopSpinner()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: login failed: %v\n", err)
		return 1
	}
	return saveLogin(common, creds)
}

// typedCode is the part of a QR text that a person can type instead of
// scanning: the user code in "0:<code>:<key>:<client>". The key never shows.
func typedCode(qr string) string {
	parts := strings.Split(qr, ":")
	if len(parts) != 4 || parts[1] == "" {
		return ""
	}
	return parts[1]
}

// loginWithQR is a var so tests can replace the QR flow.
var loginWithQR = auth.LoginWithQR

// showQR draws the code to scan, on stderr so stdout stays clean.
func showQR(code string) error {
	qr, err := qrcode.New(code, qrcode.Low)
	if err != nil {
		return fmt.Errorf("draw the QR code: %w", err)
	}
	stopSpinner()
	fmt.Fprintln(os.Stderr, "Scan this with a Proton app that is signed in to the account:")
	fmt.Fprintln(os.Stderr, "(Proton Mail on a phone: Settings, then Sign in on another device.)")
	fmt.Fprintln(os.Stderr)
	// Black on white whatever the terminal's theme: a light-on-dark code is
	// inverted, and not every scanner reads that.
	start, end := "", ""
	if term.IsTerminal(int(os.Stderr.Fd())) {
		start, end = "\x1b[30;107m", "\x1b[0m"
	}
	for _, line := range halfBlocks(qr.Bitmap()) {
		fmt.Fprintln(os.Stderr, start+line+end)
	}
	fmt.Fprintln(os.Stderr)
	if c := typedCode(code); c != "" {
		fmt.Fprintf(os.Stderr, "Can't scan it? Enter this code on the other device: %s\n\n", c)
	}
	fmt.Fprintln(os.Stderr, "The code lasts 9 minutes. Ctrl+C stops.")
	spin("Waiting for approval…")
	return nil
}

// halfBlocks draws two rows of modules per line, since a terminal cell is
// about twice as tall as it is wide. Dark modules are drawn as blocks.
func halfBlocks(modules [][]bool) []string {
	var lines []string
	for y := 0; y < len(modules); y += 2 {
		var b strings.Builder
		for x := range modules[y] {
			upper := modules[y][x]
			lower := y+1 < len(modules) && modules[y+1][x]
			switch {
			case upper && lower:
				b.WriteString("█")
			case upper:
				b.WriteString("▀")
			case lower:
				b.WriteString("▄")
			default:
				b.WriteString(" ")
			}
		}
		lines = append(lines, b.String())
	}
	return lines
}

func saveLogin(common *commonFlags, creds *auth.Credentials) int {
	store := common.store()
	if err := store.Save(common.profile, &credentials.Credentials{UID: creds.UID, RefreshToken: creds.RefreshToken}); err != nil {
		fmt.Fprintf(os.Stderr, "error: saving the session: %v\n", err)
		return 1
	}
	fmt.Fprintf(os.Stderr, "Login successful. Session saved to %s.\n", store.Describe(common.profile))
	return 0
}

// waitForCAPTCHA prints the CAPTCHA link and waits for Enter. It reads
// /dev/tty, which works even when stdin is not the terminal (as in git hooks).
func waitForCAPTCHA(url string) error {
	tty, err := os.Open("/dev/tty")
	if err != nil {
		return fmt.Errorf("Proton asks for a CAPTCHA and there is no terminal to ask in: %w", err)
	}
	defer tty.Close()
	stopSpinner()
	fmt.Fprintf(os.Stderr, "Proton asks for a CAPTCHA. Open this link, solve it, then press Enter here:\n\n  %s\n\n", url)
	_, err = bufio.NewReader(tty).ReadString('\n')
	return err
}

// promptTOTP asks for a two-factor code on the terminal.
func promptTOTP() (string, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return "", auth.ErrTwoFactorRequired
	}
	stopSpinner()
	fmt.Fprint(os.Stderr, "Two-factor code: ")
	return bufio.NewReader(os.Stdin).ReadString('\n')
}
