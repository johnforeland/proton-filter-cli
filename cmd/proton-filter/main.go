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

// ---- sync ----

func runSync(args []string) int {
	fs, common := newFlagSet("filter sync")
	dryRun := fs.Bool("dry-run", false, "Show planned changes without applying them")
	del := fs.Bool("delete", false, "Delete filters on Proton Mail that have no local file")
	filtersDir := fs.String("filters-dir", "./filters", "Read .sieve files from `dir`")
	skipCheck := fs.Bool("skip-lint", false, "Skip the offline lint, if it rejects a script Proton accepts; Proton still checks every script")
	yes := fs.Bool("yes", false, "Apply the changes without asking first")
	if exit, ok := common.parse(fs, args); !ok {
		return exit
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
		fmt.Fprintln(os.Stderr, "Nothing was sent to Proton. If Proton accepts a script that lint rejects, pass --skip-lint.")
		return 1
	}

	client, ok := buildClient(common)
	if !ok {
		return 1
	}

	opts := syncer.Options{DryRun: *dryRun, Delete: *del}

	// At a terminal, show what will change and ask first, unless --yes.
	if !*dryRun && !*yes && interactive() {
		spin("Comparing with Proton Mail…")
		plan, err := syncer.Sync(local, client, syncer.Options{DryRun: true, Delete: *del})
		stopSpinner()
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: sync failed: %v\n", err)
			return 1
		}
		if len(plan.Errors) > 0 {
			printChanges(plan, true)
			return reportErrors(plan)
		}
		if !confirmSync(plan) {
			fmt.Fprintln(os.Stderr, "Stopped. Nothing was changed.")
			return 0
		}
	}

	if *dryRun {
		fmt.Fprintln(os.Stderr, "Dry run — no changes will be applied.")
		fmt.Fprintln(os.Stderr, "")
		spin("Comparing with Proton Mail…")
	} else {
		spin("Syncing…")
	}
	result, err := syncer.Sync(local, client, opts)
	stopSpinner()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: sync failed: %v\n", err)
		return 1
	}

	printChanges(result, *dryRun)
	return reportErrors(result)
}

// confirmSync shows how many filters a sync would create, update and delete,
// and asks whether to go on. "View details" lists them and asks again.
func confirmSync(plan *syncer.Result) bool {
	counts := map[syncer.Action]int{}
	for _, c := range plan.Changes {
		counts[c.Action]++
	}
	if counts[syncer.ActionCreate]+counts[syncer.ActionUpdate]+counts[syncer.ActionDelete] == 0 {
		printChanges(plan, true)
		return false
	}
	summary := fmt.Sprintf("%d new, %d changed, %d removed", counts[syncer.ActionCreate], counts[syncer.ActionUpdate], counts[syncer.ActionDelete])
	if n := counts[syncer.ActionUnmanaged]; n > 0 {
		summary += fmt.Sprintf(" (%d on Proton with no local file %s kept)", n, plural(n, "is", "are"))
	}
	for {
		i, ok := choose("Sync: "+summary+". Go ahead?", []string{"Start sync", "View details", "Stop"})
		switch {
		case !ok || i == 2:
			return false
		case i == 0:
			return true
		}
		printChanges(plan, true)
		fmt.Fprintln(os.Stderr)
	}
}

func reportErrors(result *syncer.Result) int {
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
	fs, common := newFlagSet("filter lint")
	filtersDir := fs.String("filters-dir", "./filters", "Read .sieve files from `dir`")
	if exit, ok := common.parse(fs, args); !ok {
		return exit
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

// ---- list ----

func runList(args []string) int {
	fs, common := newFlagSet("filter current")
	if exit, ok := common.parse(fs, args); !ok {
		return exit
	}
	client, ok := buildClient(common)
	if !ok {
		return 1
	}

	spin("Loading filters…")
	filters, err := client.ListFilters()
	stopSpinner()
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
