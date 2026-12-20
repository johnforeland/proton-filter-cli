package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	qrcode "github.com/skip2/go-qrcode"
	"golang.org/x/term"

	"github.com/johnforeland/proton-filter-cli/pkg/api"
	"github.com/johnforeland/proton-filter-cli/pkg/auth"
	"github.com/johnforeland/proton-filter-cli/pkg/credentials"
	"github.com/johnforeland/proton-filter-cli/pkg/sieve"
	"github.com/johnforeland/proton-filter-cli/pkg/syncer"
)

// apiBase is a variable only so tests can point it at a local server.
var apiBase = api.DefaultAPIBase

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	switch os.Args[1] {
	case "login":
		os.Exit(runLogin(os.Args[2:]))
	case "sync":
		os.Exit(runSync(os.Args[2:]))
	case "list":
		os.Exit(runList(os.Args[2:]))
	case "check":
		os.Exit(runCheck(os.Args[2:]))
	case "help", "-h", "--help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "error: unknown command %q\n\n", os.Args[1])
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Fprintln(os.Stderr, `proton-filter-cli — sync local sieve files to Proton Mail

Usage:
  proton-filter-cli login [flags]         Log in and save the session
  proton-filter-cli sync [flags]          Sync local filters to Proton Mail
  proton-filter-cli list [flags]          Print current server-side filters
  proton-filter-cli check [flags]         Check .sieve files offline, without logging in

Flags for every command:
  --profile <name>            Session to use (default: default). Each profile
                              is a separate keyring entry, so accounts can't
                              be mixed up
  --credentials-file <path>   Keep sessions in this JSON file instead of the
                              system keyring (also PROTON_CREDENTIALS_FILE)

Sync flags:
  --delete              Delete server filters that have no local file
  --dry-run             Show planned changes without applying them
  --filters-dir <path>  Directory containing .sieve files (default: ./filters)
  --skip-local-check    Skip the offline check, if it rejects a script that
                        Proton accepts. Proton still checks every script

Login flags:
  --qr                  Sign in by approving a QR code on a device that is
                        already signed in, instead of typing a password

Check flags:
  --filters-dir <path>  Directory containing .sieve files (default: ./filters)

'check' never logs in or uses the network. It accepts --profile like every
command, but doesn't use it.

'login' prompts for username, password and, if the account uses one, a
two-factor code; set PROTON_USERNAME and PROTON_PASSWORD to skip the first
two. With --qr it asks for nothing: scan the code with a signed-in Proton
app. It saves the session to the profile. 'sync' and 'list' use that
session and save each rotated token before going on.

PROTON_UID + PROTON_ACCESS_TOKEN use a short-lived access token instead of a
profile, for automated tests. Nothing is refreshed or saved, and it can't be
combined with --profile.`)
}

// commonFlags adds --profile and --credentials-file to a command.
type commonFlags struct {
	profile string
	file    string
	set     map[string]bool
}

func newFlagSet(name string) (*flag.FlagSet, *commonFlags) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	c := &commonFlags{}
	fs.StringVar(&c.profile, "profile", credentials.DefaultProfile, "session profile")
	fs.StringVar(&c.file, "credentials-file", "", "keep sessions in this JSON file instead of the system keyring")
	return fs, c
}

// parse parses args and checks the common flags.
func (c *commonFlags) parse(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	c.set = map[string]bool{}
	fs.Visit(func(f *flag.Flag) { c.set[f.Name] = true })
	if c.file == "" {
		c.file = os.Getenv("PROTON_CREDENTIALS_FILE")
	}
	return credentials.CheckProfile(c.profile)
}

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
	qr := fs.Bool("qr", false, "sign in by approving a QR code on a device that is already signed in")
	if err := common.parse(fs, args); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	if *qr {
		creds, err := loginWithQR(apiBase, showQR)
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

	var password []byte
	if pw := os.Getenv("PROTON_PASSWORD"); pw != "" {
		password = []byte(pw)
	} else {
		fmt.Fprint(os.Stderr, "Proton password: ")
		var err error
		password, err = term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr) // newline after hidden input
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: reading password: %v\n", err)
			return 1
		}
	}
	if len(password) == 0 {
		fmt.Fprintln(os.Stderr, "error: password is required")
		return 1
	}

	fmt.Fprintln(os.Stderr, "Connecting to Proton Mail and performing SRP authentication…")

	creds, err := auth.LoginWithVerification(apiBase, username, password, promptTOTP, waitForCAPTCHA)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: login failed: %v\n", err)
		return 1
	}
	return saveLogin(common, creds)
}

// loginWithQR is a var so tests can replace the QR flow.
var loginWithQR = auth.LoginWithQR

// showQR draws the code to scan, on stderr so stdout stays clean.
func showQR(code string) error {
	qr, err := qrcode.New(code, qrcode.Low)
	if err != nil {
		return fmt.Errorf("draw the QR code: %w", err)
	}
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
	fmt.Fprintln(os.Stderr, "Waiting for approval (the code lasts 9 minutes). Ctrl+C stops.")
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
	fmt.Fprintf(os.Stderr, "Proton asks for a CAPTCHA. Open this link, solve it, then press Enter here:\n\n  %s\n\n", url)
	_, err = bufio.NewReader(tty).ReadString('\n')
	return err
}

// promptTOTP asks for a two-factor code on the terminal.
func promptTOTP() (string, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return "", auth.ErrTwoFactorRequired
	}
	fmt.Fprint(os.Stderr, "Two-factor code: ")
	return bufio.NewReader(os.Stdin).ReadString('\n')
}

// ---- sync ----

func runSync(args []string) int {
	fs, common := newFlagSet("sync")
	dryRun := fs.Bool("dry-run", false, "print planned changes without applying them")
	del := fs.Bool("delete", false, "delete server filters that have no local file")
	filtersDir := fs.String("filters-dir", "./filters", "directory containing .sieve files")
	skipCheck := fs.Bool("skip-local-check", false, "skip the offline check; Proton still checks every script")
	if err := common.parse(fs, args); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}

	// Validate local preconditions before authenticating — token refresh is
	// irreversible, so we must not consume a refresh token for a command
	// that will fail due to a local issue (e.g. missing filters directory).
	local, err := sieve.LoadDir(*filtersDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: loading filters from %q: %v\n", *filtersDir, err)
		return 1
	}

	if *del && len(local) == 0 {
		fmt.Fprintf(os.Stderr, "error: %v in %q\n", syncer.ErrNothingToKeep, *filtersDir)
		return 1
	}

	// Check offline first, then Proton checks again before anything changes.
	if !*skipCheck && !checkScripts(*filtersDir, local) {
		fmt.Fprintln(os.Stderr, "Nothing was sent to Proton. If Proton accepts a script that this check rejects, pass --skip-local-check.")
		return 1
	}

	client, ok := buildClient(common)
	if !ok {
		return 1
	}

	if *dryRun {
		fmt.Fprintln(os.Stderr, "Dry run — no changes will be applied.")
		fmt.Fprintln(os.Stderr, "")
	}

	result, err := syncer.Sync(local, client, syncer.Options{DryRun: *dryRun, Delete: *del})
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: sync failed: %v\n", err)
		return 1
	}

	printChanges(result, *dryRun)

	if len(result.Errors) > 0 {
		fmt.Fprintln(os.Stderr, "\nErrors encountered during sync:")
		for _, e := range result.Errors {
			fmt.Fprintf(os.Stderr, "  - %v\n", e)
		}
		return 1
	}
	return 0
}

// ---- check ----

func runCheck(args []string) int {
	fs, common := newFlagSet("check")
	filtersDir := fs.String("filters-dir", "./filters", "directory containing .sieve files")
	if err := common.parse(fs, args); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	local, err := sieve.LoadDir(*filtersDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: loading filters from %q: %v\n", *filtersDir, err)
		return 1
	}
	if len(local) == 0 {
		fmt.Fprintf(os.Stderr, "error: no .sieve files in %q\n", *filtersDir)
		return 1
	}
	if !checkScripts(*filtersDir, local) {
		return 1
	}
	fmt.Printf("%d %s OK\n", len(local), plural(len(local), "filter", "filters"))
	return 0
}

// checkScripts checks every script offline, in name order, and prints each
// problem as file:line:col. It reports whether all of them passed.
func checkScripts(dir string, local map[string]string) bool {
	ok := true
	for _, name := range slices.Sorted(maps.Keys(local)) {
		file := filepath.Join(dir, name+".sieve")
		result := sieve.Check(file, local[name])
		for _, p := range result.Problems {
			fmt.Fprintf(os.Stderr, "%s\n", p)
			ok = false
		}
		if len(result.Partial) > 0 {
			fmt.Fprintf(os.Stderr, "%s: note: uses %s, which this check can't run; only syntax and extensions were checked\n",
				file, strings.Join(result.Partial, ", "))
		}
	}
	return ok
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// ---- list ----

func runList(args []string) int {
	fs, common := newFlagSet("list")
	if err := common.parse(fs, args); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	client, ok := buildClient(common)
	if !ok {
		return 1
	}

	filters, err := client.ListFilters()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: listing filters: %v\n", err)
		return 1
	}

	if len(filters) == 0 {
		fmt.Println("No filters found.")
		return 0
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tID\tSTATUS\tSIEVE VERSION")
	fmt.Fprintln(w, "----\t--\t------\t-------------")
	for _, f := range filters {
		status := "enabled"
		if f.Status != 1 {
			status = "disabled"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\tv%d\n", f.Name, f.ID, status, f.Version)
	}
	_ = w.Flush()
	return 0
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
		fmt.Fprintf(os.Stderr, "error: no session for profile %q in %s; run 'proton-filter-cli login --profile %s'\n",
			common.profile, store.Describe(common.profile), common.profile)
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

	access, err := refresh()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: session for profile %q: %v\n", common.profile, err)
		fmt.Fprintf(os.Stderr, "If it has expired, run 'proton-filter-cli login --profile %s'.\n", common.profile)
		return nil, false
	}
	return api.New(apiBase, uid, access, refresh), true
}

// errAccessTokenExpired is returned when Proton rejects PROTON_ACCESS_TOKEN,
// which has no refresh token to renew it.
var errAccessTokenExpired = errors.New("PROTON_ACCESS_TOKEN was rejected (expired or revoked); get a new one")

func printChanges(result *syncer.Result, dryRun bool) {
	if len(result.Changes) == 0 {
		fmt.Println("Everything is up to date.")
		return
	}

	prefix := ""
	if dryRun {
		prefix = "[dry-run] "
	}

	counts := map[syncer.Action]int{}
	failed := 0
	for _, c := range result.Changes {
		if c.Err != nil {
			failed++
			fmt.Printf("FAILED  %s  %s\n", c.Action, c.Name)
			continue
		}
		counts[c.Action]++
		switch c.Action {
		case syncer.ActionSkip:
			// Skips are noisy; omit them from normal output.
		case syncer.ActionUnmanaged:
			fmt.Printf("%skeep    %s (no local file; use --delete to remove it)\n", prefix, c.Name)
		default:
			fmt.Printf("%s%s  %s\n", prefix, c.Action, c.Name)
		}
	}

	fmt.Printf("\n%d create, %d update, %d delete, %d unchanged, %d unmanaged, %d failed\n",
		counts[syncer.ActionCreate],
		counts[syncer.ActionUpdate],
		counts[syncer.ActionDelete],
		counts[syncer.ActionSkip],
		counts[syncer.ActionUnmanaged],
		failed,
	)
}
