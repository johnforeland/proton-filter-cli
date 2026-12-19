package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"os"
	"text/tabwriter"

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
		os.Exit(runList())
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
  proton-filter-cli list                  Print current server-side filters

Login flags:
  --print-secrets       Print 'gh secret set' commands for a new CI session
                        instead of saving it on this machine

Sync flags:
  --delete              Delete server filters that have no local file
  --dry-run             Show planned changes without applying them
  --filters-dir <path>  Directory containing .sieve files (default: ./filters)

The login command prompts for username, password and, if the account uses
one, a two-factor code. Password input is hidden. Set PROTON_USERNAME and/or PROTON_PASSWORD
environment variables to skip the prompts (e.g. for scripted use).

Environment variables:
  For login (optional — prompted interactively if unset):
    PROTON_USERNAME      Proton account username or email
    PROTON_PASSWORD      Proton account password

  For sync / list (cascade — each source is tried in order; failures
  fall through to the next):
    0. PROTON_UID + PROTON_ACCESS_TOKEN   — a short-lived access token,
                                            used as is: no refresh, nothing
                                            saved
    1. Credentials cache file             — written by 'login' or by any
                                            successful auth; auto-updated
                                            on every token refresh
    2. PROTON_UID + PROTON_REFRESH_TOKEN  — from env; on success the
                                            rotated token is saved to the
                                            cache for future runs
    3. PROTON_USERNAME + PROTON_PASSWORD  — SRP login; session is saved
                                            to the cache automatically; not
                                            possible for accounts with 2FA

  PROTON_CREDENTIALS_FILE  Override credentials file path
                           (default: proton-filter-cli/credentials.json in
                           ~/Library/Application Support on macOS, or in
                           $XDG_CONFIG_HOME or ~/.config on Linux)

Proton rotates the refresh token on every use. Rotated tokens are always
persisted to the credentials cache file, regardless of the original auth
source, so subsequent runs work without intervention.

The 'login' command is intended for interactive (human) use only.
In CI, set PROTON_UID + PROTON_REFRESH_TOKEN (or PROTON_USERNAME +
PROTON_PASSWORD as a fallback) — the tool will authenticate and cache
tokens automatically.`)
}

// ---- login ----

func runLogin(args []string) int {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	printSecrets := fs.Bool("print-secrets", false, "print 'gh secret set' commands for a new CI session instead of saving it")
	if err := fs.Parse(args); err != nil {
		return 1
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

	if *printSecrets {
		// Refresh tokens are single-use, so a session shared by this machine
		// and CI would break whichever of them refreshes second.
		fmt.Fprintln(os.Stderr, "Login successful. This session is for CI only and was not saved on this machine.")
		fmt.Fprintln(os.Stderr, "Run these in the repository that syncs your filters. They contain secrets:")
		fmt.Fprintln(os.Stderr, "")
		fmt.Printf("gh secret set PROTON_UID --body %q\ngh secret set PROTON_REFRESH_TOKEN --body %q\n", creds.UID, creds.RefreshToken)
		return 0
	}

	credsPath, err := credentialsPath()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	if err := credentials.Save(credsPath, &credentials.Credentials{
		UID:          creds.UID,
		RefreshToken: creds.RefreshToken,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "error: saving credentials: %v\n", err)
		return 1
	}

	fmt.Fprintln(os.Stderr, "Login successful.")
	fmt.Fprintf(os.Stderr, "Credentials saved to %s\n", credsPath)
	fmt.Fprintln(os.Stderr, "Subsequent sync / list calls will use this file automatically.")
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
	fs := flag.NewFlagSet("sync", flag.ContinueOnError)
	dryRun := fs.Bool("dry-run", false, "print planned changes without applying them")
	del := fs.Bool("delete", false, "delete server filters that have no local file")
	filtersDir := fs.String("filters-dir", "./filters", "directory containing .sieve files")
	if err := fs.Parse(args); err != nil {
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

	client, ok := buildClient()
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

// ---- list ----

func runList() int {
	client, ok := buildClient()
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

// buildClient returns a configured API client.
//
// Authentication is attempted as a cascade — each source is tried in order,
// and failures at one level fall through to the next:
//
//  0. PROTON_UID + PROTON_ACCESS_TOKEN env vars, used as is. Nothing is
//     refreshed or saved; if Proton rejects it, the next source is tried.
//  1. Credentials cache file (written by previous runs or by 'login').
//  2. PROTON_UID + PROTON_REFRESH_TOKEN env vars.
//  3. PROTON_USERNAME + PROTON_PASSWORD env vars (SRP login).
//
// Rotated tokens are always persisted to the credentials cache file so that
// subsequent runs work automatically, regardless of which source was used.
//
// Sensitive values are never written to stdout or stderr.
func buildClient() (*api.Client, bool) {
	envUID := os.Getenv("PROTON_UID")
	if envAccess := os.Getenv("PROTON_ACCESS_TOKEN"); envAccess != "" {
		if envUID == "" {
			fmt.Fprintln(os.Stderr, "error: PROTON_ACCESS_TOKEN needs PROTON_UID")
			return nil, false
		}
		client := api.New(apiBase, envUID, envAccess, func() (string, error) {
			return "", errAccessTokenExpired
		})
		// Check it now, so an expired token can fall back to the sources below.
		_, err := client.ListFilters()
		if !errors.Is(err, errAccessTokenExpired) {
			return client, true
		}
		fmt.Fprintln(os.Stderr, "warning: PROTON_ACCESS_TOKEN was rejected, trying next auth source")
	}
	envRefresh := os.Getenv("PROTON_REFRESH_TOKEN")
	username := os.Getenv("PROTON_USERNAME")
	password := os.Getenv("PROTON_PASSWORD")

	credsPath, pathErr := credentialsPath()

	var (
		uid            string
		accessToken    string
		currentRefresh string
		authenticated  bool
	)

	// --- Source 1: credentials cache file ---
	if pathErr == nil && fileExists(credsPath) {
		stored, err := credentials.Load(credsPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: loading cached credentials: %v\n", err)
		}
		if stored != nil {
			access, refresh, err := auth.RefreshTokens(apiBase, stored.UID, stored.RefreshToken)
			if err != nil {
				fmt.Fprintf(os.Stderr, "warning: cached token refresh failed, trying next auth source: %v\n", err)
			} else {
				uid = stored.UID
				accessToken = access
				currentRefresh = refresh
				authenticated = true
				// Persist the rotated token immediately so a later crash
				// doesn't leave us with an invalidated token on disk.
				if saveErr := credentials.Save(credsPath, &credentials.Credentials{UID: uid, RefreshToken: currentRefresh}); saveErr != nil {
					fmt.Fprintf(os.Stderr, "warning: saving rotated credentials: %v\n", saveErr)
				}
			}
		}
	}

	// --- Source 2: PROTON_UID + PROTON_REFRESH_TOKEN env vars ---
	if !authenticated && envUID != "" && envRefresh != "" {
		access, refresh, err := auth.RefreshTokens(apiBase, envUID, envRefresh)
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: env-var token refresh failed, trying next auth source: %v\n", err)
		} else {
			uid = envUID
			accessToken = access
			currentRefresh = refresh
			authenticated = true
			// Persist to cache so future runs don't need the env vars.
			if pathErr == nil {
				if saveErr := credentials.Save(credsPath, &credentials.Credentials{UID: uid, RefreshToken: currentRefresh}); saveErr != nil {
					fmt.Fprintf(os.Stderr, "warning: saving credentials from env tokens: %v\n", saveErr)
				}
			}
		}
	}

	// --- Source 3: PROTON_USERNAME + PROTON_PASSWORD (SRP login) ---
	if !authenticated && username != "" && password != "" {
		creds, err := auth.Login(apiBase, username, []byte(password))
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: login failed: %v\n", err)
			return nil, false
		}
		uid = creds.UID
		accessToken = creds.AccessToken
		currentRefresh = creds.RefreshToken
		authenticated = true
		// Persist session so the next run can use the cache.
		if pathErr == nil {
			if saveErr := credentials.Save(credsPath, &credentials.Credentials{UID: uid, RefreshToken: currentRefresh}); saveErr != nil {
				fmt.Fprintf(os.Stderr, "warning: saving credentials from login: %v\n", saveErr)
			}
		}
	}

	if !authenticated {
		fmt.Fprintln(os.Stderr, `error: not authenticated

Supply credentials using one of these methods:

  • Set PROTON_UID and PROTON_REFRESH_TOKEN environment variables
    (recommended for CI — rotate after each use).

  • Set PROTON_USERNAME and PROTON_PASSWORD environment variables
    (SRP login will run automatically; not for accounts with 2FA).

  • Run 'proton-filter-cli login' interactively to create a
    cached session (for local development only).`)
		return nil, false
	}

	client := api.New(apiBase, uid, accessToken, func() (string, error) {
		newAccess, rotatedRefresh, err := auth.RefreshTokens(apiBase, uid, currentRefresh)
		if err != nil {
			return "", err
		}
		currentRefresh = rotatedRefresh
		// Always persist the rotated token to the cache file.
		if pathErr == nil {
			if saveErr := credentials.Save(credsPath, &credentials.Credentials{UID: uid, RefreshToken: currentRefresh}); saveErr != nil {
				fmt.Fprintf(os.Stderr, "warning: failed to persist rotated credentials: %v\n", saveErr)
			}
		}
		return newAccess, nil
	})
	return client, true
}

// errAccessTokenExpired is returned when Proton rejects PROTON_ACCESS_TOKEN,
// which has no refresh token to renew it.
var errAccessTokenExpired = errors.New("PROTON_ACCESS_TOKEN was rejected (expired or revoked); get a new one")

// credentialsPath returns the configured credentials file path, honoring the
// PROTON_CREDENTIALS_FILE override.
func credentialsPath() (string, error) {
	if p := os.Getenv("PROTON_CREDENTIALS_FILE"); p != "" {
		return p, nil
	}
	return credentials.DefaultPath()
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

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
