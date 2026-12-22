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
		return api.New(d.apiBase, envUID, envAccess, func() (string, error) {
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

	uid := stored.UID
	refresh := func() (string, error) { return rotate(store, common.profile, uid) }

	spin("Signing in…")
	access, err := refresh()
	stopSpinner()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: session for profile %q: %v\n", common.profile, err)
		fmt.Fprintf(os.Stderr, "If it has expired, run '%s login --profile %s'.\n", prog(), common.profile)
		return nil, false
	}
	return api.New(d.apiBase, uid, access, refresh), true
}

// rotate spends the profile's refresh token for an access token, and saves
// the new refresh token before anything else is done with it. The token is
// read again under the profile's lock: another run may have rotated it. uid
// is the session the caller has been working with.
func rotate(store credentials.Store, profile, uid string) (access string, err error) {
	release, err := lockProfile(profile)
	if err != nil {
		return "", err
	}
	defer release()
	stored, err := store.Load(profile)
	if err != nil {
		return "", err
	}
	if stored == nil || stored.UID != uid {
		return "", fmt.Errorf("the session of profile %q was replaced or ended by another command", profile)
	}
	access, rotated, err := auth.RefreshTokens(d.apiBase, uid, stored.RefreshToken)
	if err != nil {
		return "", err
	}
	if err := store.Save(profile, &credentials.Credentials{UID: uid, RefreshToken: rotated}); err != nil {
		return "", fmt.Errorf("saving the rotated session failed, so it is lost; run 'login --profile %s' again: %w", profile, err)
	}
	return access, nil
}

// lockProfile keeps other runs away from the profile's session.
func lockProfile(profile string) (release func(), err error) {
	app, err := d.appDir()
	if err == nil {
		release, err = lock.Profile(app, profile)
	}
	if err != nil {
		return nil, fmt.Errorf("locking the session: %w", err)
	}
	return release, nil
}

// errAccessTokenExpired is returned when Proton rejects PROTON_ACCESS_TOKEN,
// which has no refresh token to renew it.
var errAccessTokenExpired = errors.New("PROTON_ACCESS_TOKEN was rejected (expired or revoked); get a new one")
