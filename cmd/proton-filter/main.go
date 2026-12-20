package main

import (
	"bufio"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	qrcode "github.com/skip2/go-qrcode"
	"golang.org/x/term"

	"github.com/johnforeland/proton-filter-cli/pkg/api"
	"github.com/johnforeland/proton-filter-cli/pkg/auth"
	"github.com/johnforeland/proton-filter-cli/pkg/credentials"
	"github.com/johnforeland/proton-filter-cli/pkg/sieve"
)

// apiBase is a variable only so tests can point it at a local server.
var apiBase = api.DefaultAPIBase

func main() {
	// One blank line before anything else, so output never sits against the
	// shell prompt. Nothing else adds space at the start.
	if interactive() {
		fmt.Fprintln(os.Stderr)
	}
	os.Exit(dispatch(os.Args[1:]))
}

var checkProfile = credentials.CheckProfile

// store returns where sessions are kept: the system keyring, or a file only
// when one was asked for.
func (c *commonFlags) store() credentials.Store {
	if c.file != "" {
		return credentials.File{Path: c.file}
	}
	return newKeyring()
}

// newKeyring is a variable so tests can use a fake store.
var newKeyring = func() credentials.Store { return credentials.Keyring{} }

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

// ---- check ----

func runCheck(args []string) int {
	fs, common := newFlagSet("lint")
	filtersDir := fs.String("filters-dir", "", "Read .sieve files from `dir` (default: the filters-path setting)")
	if exit, ok := common.parse(fs, args); !ok {
		return exit
	}
	dir, ok := resolveDir(*filtersDir, common.account())
	if !ok {
		return 1
	}
	local, ok := loadLocal(dir, false)
	if !ok {
		return 1
	}
	if len(local) == 0 {
		fmt.Fprintf(os.Stderr, "error: no .sieve files in %s\n", tilde(dir))
		return 1
	}
	if !checkScripts(dir, local) {
		return 1
	}
	fmt.Printf("%d %s OK\n", len(local), plural(len(local), "filter", "filters"))
	return 0
}

// checkScripts checks every script offline, in name order, and prints each
// problem as file:line:col. It reports whether all of them passed.
func checkScripts(dir string, local map[string]string) bool {
	ok := true
	partial := 0
	var exts []string
	for _, name := range slices.Sorted(maps.Keys(local)) {
		file := filepath.Join(dir, name+".sieve")
		result := sieve.Check(file, local[name])
		for _, p := range result.Problems {
			fmt.Fprintf(os.Stderr, "%s\n", p)
			ok = false
		}
		if len(result.Partial) > 0 {
			partial++
			for _, e := range result.Partial {
				if !slices.Contains(exts, e) {
					exts = append(exts, e)
				}
			}
		}
	}
	if partial > 0 {
		slices.Sort(exts)
		fmt.Fprintf(os.Stderr, "note: %d of %d %s use %s, which lint can't run; only syntax and extensions were checked for those\n",
			partial, len(local), plural(len(local), "filter", "filters"), strings.Join(exts, " or "))
	}
	return ok
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// ---- helpers ----

// buildClient returns an API client for the chosen session:
//
//   - PROTON_UID + PROTON_ACCESS_TOKEN, when set and --profile is not: the
//     access token is used as is. Nothing is refreshed or saved, and no
//     profile is read, so a test run can never fall back to a real account.
//   - Otherwise the profile's saved session. Its refresh token is used once
//     to get an access token, and the rotated token is saved before any other
//     request. If saving fails, the command stops: Proton has already spent
//     the old token.
//
// Sensitive values are never written to stdout or stderr.
func buildClient(common *commonFlags) (*api.Client, bool) {
	envUID, envAccess := os.Getenv("PROTON_UID"), os.Getenv("PROTON_ACCESS_TOKEN")
	if envAccess != "" {
		if common.set["profile"] || common.set["credentials-file"] {
			fmt.Fprintln(os.Stderr, "error: PROTON_ACCESS_TOKEN can't be combined with --profile or --credentials-file; unset it to use a profile")
			return nil, false
		}
		if envUID == "" {
			fmt.Fprintln(os.Stderr, "error: PROTON_ACCESS_TOKEN needs PROTON_UID")
			return nil, false
		}
		fmt.Fprintln(os.Stderr, "Using PROTON_ACCESS_TOKEN, not a saved profile.")
		return api.New(apiBase, envUID, envAccess, func() (string, error) {
			return "", errAccessTokenExpired
		}), true
	}

	store := common.store()
	stored, err := store.Load(common.profile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: loading the session: %v\n", err)
		return nil, false
	}
	if stored == nil {
		fmt.Fprintf(os.Stderr, "error: no session for profile %q in %s; run '%s login --profile %s'\n",
			common.profile, store.Describe(common.profile), prog(), common.profile)
		return nil, false
	}

	uid, current := stored.UID, stored.RefreshToken
	refresh := func() (string, error) {
		access, rotated, err := auth.RefreshTokens(apiBase, uid, current)
		if err != nil {
			return "", err
		}
		if err := store.Save(common.profile, &credentials.Credentials{UID: uid, RefreshToken: rotated}); err != nil {
			return "", fmt.Errorf("saving the rotated session failed, so it is lost; run 'login --profile %s' again: %w", common.profile, err)
		}
		current = rotated
		return access, nil
	}

	spin("Signing in…")
	access, err := refresh()
	stopSpinner()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: session for profile %q: %v\n", common.profile, err)
		fmt.Fprintf(os.Stderr, "If it has expired, run '%s login --profile %s'.\n", prog(), common.profile)
		return nil, false
	}
	return api.New(apiBase, uid, access, refresh), true
}

// errAccessTokenExpired is returned when Proton rejects PROTON_ACCESS_TOKEN,
// which has no refresh token to renew it.
var errAccessTokenExpired = errors.New("PROTON_ACCESS_TOKEN was rejected (expired or revoked); get a new one")
