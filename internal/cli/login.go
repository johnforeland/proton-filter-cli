package cli

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/johnforeland/proton-filter-cli/v2/internal/account"
	"github.com/johnforeland/proton-filter-cli/v2/internal/paths"
	"github.com/johnforeland/proton-filter-cli/v2/internal/qrcode"
	"golang.org/x/term"

	"github.com/johnforeland/proton-filter-cli/v2/pkg/auth"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/credentials"

	"github.com/johnforeland/proton-filter-cli/v2/internal/ui"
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
		creds, err := d.loginWithQR(d.apiBase, showQR)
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
	creds, err := auth.LoginWithVerification(d.apiBase, username, pw, promptTOTP, waitForCAPTCHA)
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

// showQR draws the code to scan, on stderr so stdout stays clean.
func showQR(code string) error {
	qr, err := qrcode.New(code, qrcode.Low)
	if err != nil {
		return fmt.Errorf("draw the QR code: %w", err)
	}
	stopSpinner()
	fmt.Fprintln(os.Stderr, "1. Open Proton Mail on a phone")
	fmt.Fprintln(os.Stderr, "2. Settings → Sign in on another device")
	fmt.Fprintln(os.Stderr, "3. Scan code to login")
	fmt.Fprintln(os.Stderr)
	// Black on white whatever the terminal's theme: a light-on-dark code is
	// inverted, and not every scanner reads that.
	start, end := "", ""
	if term.IsTerminal(int(os.Stderr.Fd())) {
		start, end = "\x1b[30;107m", "\x1b[0m"
	}
	for _, line := range ui.HalfBlocks(qr.Bitmap()) {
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

// saveLogin saves a new session and ends the one it replaces, so no session
// is left on Proton that nothing here remembers.
func saveLogin(common *commonFlags, creds *auth.Credentials) int {
	store := common.store()
	name, cwd, err := loginAccount(common, creds)
	if err == nil {
		err = account.Create(cwd, name)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		_ = auth.Revoke(d.apiBase, creds.UID, creds.AccessToken)
		return 1
	}
	old, err := replaceSession(store, name, &credentials.Credentials{UID: creds.UID, RefreshToken: creds.RefreshToken})
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: saving the session: %v\n", err)
		_ = auth.Revoke(d.apiBase, creds.UID, creds.AccessToken)
		return 1
	}
	if old != nil && old.UID != creds.UID {
		endSession(old)
	}
	d.activeAccount = name
	fmt.Fprintf(os.Stderr, "\nLogin successful. Session saved to %s.\nFilters folder: %s\n",
		store.Describe(name), paths.Tilde(account.FiltersDir(cwd, name)))
	return 0
}

// loginAccount names the account a new session belongs to: what --account
// says, or the user name Proton gives.
func loginAccount(common *commonFlags, creds *auth.Credentials) (name, cwd string, err error) {
	if cwd, err = d.cwd(); err != nil {
		return "", "", err
	}
	if common.set["account"] {
		return common.account, cwd, nil
	}
	spin("Signing in…")
	username, err := d.username(d.apiBase, creds.UID, creds.AccessToken)
	stopSpinner()
	if err != nil {
		return "", "", err
	}
	name = strings.ToLower(username)
	if err := credentials.CheckAccount(name); err != nil {
		return "", "", fmt.Errorf("%w; pass --account with a name for it", err)
	}
	return name, cwd, nil
}

// replaceSession saves the account's new session and returns the one it had,
// if that could be read.
func replaceSession(store credentials.Store, account string, next *credentials.Credentials) (old *credentials.Credentials, err error) {
	release, err := lockAccount(account)
	if err != nil {
		return nil, err
	}
	defer release()
	old, _ = store.Load(account) // a damaged entry is what login repairs
	return old, store.Save(account, next)
}

// endSession signs out a session that is no longer saved.
func endSession(old *credentials.Credentials) {
	spin("Signing out the previous session…")
	access, _, err := auth.RefreshTokens(d.apiBase, old.UID, old.RefreshToken)
	if err == nil {
		err = auth.Revoke(d.apiBase, old.UID, access)
	}
	stopSpinner()
	if err != nil && !errors.Is(err, auth.ErrSessionExpired) {
		fmt.Fprintf(os.Stderr, "warning: the previous session is still active on Proton: %v\n", err)
	}
}

// waitForCAPTCHA prints the CAPTCHA link and waits for Enter. It reads
// /dev/tty, which works even when stdin is not the terminal (as in git hooks).
func waitForCAPTCHA(url string) error {
	stopSpinner()
	return ui.WaitForCAPTCHA("", url)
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
