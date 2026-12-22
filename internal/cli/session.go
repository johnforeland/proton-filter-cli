package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/johnforeland/proton-filter-cli/v2/internal/lock"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/api"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/auth"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/credentials"
)

// Run runs the program with its arguments (without the program name) and
// returns its exit code.
func Run(args []string) int {
	// One blank line before anything else, so output never sits against the
	// shell prompt. Nothing else adds space at the start.
	if d.interactive() {
		fmt.Fprintln(os.Stderr)
	}
	return dispatch(args)
}

// store returns where sessions are kept: the system keyring, or a file only
// when one was asked for.
func (c *commonFlags) store() credentials.Store {
	if c.file != "" {
		return credentials.File{Path: c.file}
	}
	return d.newKeyring()
}

// ---- helpers ----

// buildClient returns an API client for the chosen session:
//
//   - PROTON_UID + PROTON_ACCESS_TOKEN, when set: the access token is used as
//     is. Nothing is refreshed or saved, and no saved session is read, so a
//     test run can never fall back to a real account.
//   - Otherwise the account's saved session. Its refresh token is used once
//     to get an access token, and the rotated token is saved before any other
//     request. If saving fails, the command stops: Proton has already spent
//     the old token.
//
// Sensitive values are never written to stdout or stderr.
func buildClient(common *commonFlags) (*api.Client, bool) {
	envUID, envAccess := os.Getenv("PROTON_UID"), os.Getenv("PROTON_ACCESS_TOKEN")
	if envAccess != "" {
		if common.set["credentials-file"] {
			fmt.Fprintln(os.Stderr, "error: PROTON_ACCESS_TOKEN can't be combined with --credentials-file; unset it to use a saved session")
			return nil, false
		}
		if envUID == "" {
			fmt.Fprintln(os.Stderr, "error: PROTON_ACCESS_TOKEN needs PROTON_UID")
			return nil, false
		}
		fmt.Fprintln(os.Stderr, "Using PROTON_ACCESS_TOKEN, not a saved session.")
		return api.New(d.apiBase, envUID, envAccess, func() (string, error) {
			return "", errAccessTokenExpired
		}), true
	}

	if !common.pickAccount() {
		return nil, false
	}
	store := common.store()
	stored, err := store.Load(common.account)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: loading the session: %v\n", err)
		return nil, false
	}
	if stored == nil {
		fmt.Fprintf(os.Stderr, "error: no session for account %q in %s; run '%s login --account %s'\n",
			common.account, store.Describe(common.account), prog(), common.account)
		return nil, false
	}

	uid := stored.UID
	refresh := func() (string, error) { return rotate(store, common.account, uid) }

	spin("Signing in…")
	access, err := refresh()
	stopSpinner()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: session for account %q: %v\n", common.account, err)
		fmt.Fprintf(os.Stderr, "If it has expired, run '%s login --account %s'.\n", prog(), common.account)
		return nil, false
	}
	return api.New(d.apiBase, uid, access, refresh), true
}

// rotate spends the account's refresh token for an access token, and saves
// the new refresh token before anything else is done with it. The token is
// read again under the account's lock: another run may have rotated it. uid
// is the session the caller has been working with.
func rotate(store credentials.Store, account, uid string) (access string, err error) {
	release, err := lockAccount(account)
	if err != nil {
		return "", err
	}
	defer release()
	stored, err := store.Load(account)
	if err != nil {
		return "", err
	}
	if stored == nil || stored.UID != uid {
		return "", fmt.Errorf("the session of account %q was replaced or ended by another command", account)
	}
	access, rotated, err := auth.RefreshTokens(d.apiBase, uid, stored.RefreshToken)
	if err != nil {
		return "", err
	}
	if err := store.Save(account, &credentials.Credentials{UID: uid, RefreshToken: rotated}); err != nil {
		return "", fmt.Errorf("saving the rotated session failed, so it is lost; run 'login --account %s' again: %w", account, err)
	}
	return access, nil
}

// lockAccount keeps other runs away from the account's session.
func lockAccount(account string) (release func(), err error) {
	dir, err := d.lockDir()
	if err == nil {
		release, err = lock.Account(dir, account)
	}
	if err != nil {
		return nil, fmt.Errorf("locking the session: %w", err)
	}
	return release, nil
}

// errAccessTokenExpired is returned when Proton rejects PROTON_ACCESS_TOKEN,
// which has no refresh token to renew it.
var errAccessTokenExpired = errors.New("PROTON_ACCESS_TOKEN was rejected (expired or revoked); get a new one")
