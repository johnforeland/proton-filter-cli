// Command test-session gives CI a fresh access token for the Proton test
// account. The pre-push hook runs it; it is not part of the release.
//
// It refreshes the session saved in the 'test' account of the system keyring
// (or logs in with the test login from .env when that fails), saves the
// rotated refresh token back to that account, and stores the UID and the
// short-lived access token as GitHub secrets with 'gh secret set'. It never
// touches the accounts you use. The refresh token never leaves this machine,
// and no token is printed.
//
// .env holds only PROTON_TEST_USERNAME and PROTON_TEST_PASSWORD.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/johnforeland/proton-filter-cli/v2/internal/lock"
	"github.com/johnforeland/proton-filter-cli/v2/internal/ui"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/api"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/auth"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/credentials"
)

const (
	keyUsername = "PROTON_TEST_USERNAME"
	keyPassword = "PROTON_TEST_PASSWORD"

	// account is the keyring account of the test account's session.
	account = "test"

	secretUID    = "PROTON_TEST_UID"
	secretAccess = "PROTON_TEST_ACCESS_TOKEN"
)

// Variables so tests can replace them.
var (
	apiBase                     = api.DefaultAPIBase
	setSecret                   = ghSecretSet
	verify                      = waitForCAPTCHA
	store     credentials.Store = credentials.Keyring{}
	lockDir                     = lock.Dir
)

func main() {
	envPath := ".env"
	if len(os.Args) > 1 {
		envPath = os.Args[1]
	}
	if err := run(envPath); err != nil {
		fmt.Fprintf(os.Stderr, "test-session: %v\n", err)
		os.Exit(1)
	}
}

func run(envPath string) error {
	env, err := readEnv(envPath)
	if err != nil {
		return err
	}

	dir, err := lockDir()
	if err != nil {
		return err
	}
	release, err := lock.Account(dir, account)
	if err != nil {
		return fmt.Errorf("locking the session: %w", err)
	}
	defer release()

	saved, err := store.Load(account)
	if err != nil {
		return err
	}
	uid, access, refresh, err := session(env, saved)
	if err != nil {
		return err
	}
	// The old refresh token is spent: save the new one before anything else.
	if err := store.Save(account, &credentials.Credentials{UID: uid, RefreshToken: refresh}); err != nil {
		return fmt.Errorf("saving the new session to %s: %w", store.Describe(account), err)
	}

	if err := setSecret(secretUID, uid); err != nil {
		return err
	}
	if err := setSecret(secretAccess, access); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "test-session: set %s and %s for CI\n", secretUID, secretAccess)
	return nil
}

// session refreshes the saved session, or logs in when there is none or it
// no longer works.
func session(env map[string]string, saved *credentials.Credentials) (uid, access, refresh string, err error) {
	if saved != nil {
		access, newRefresh, err := auth.RefreshTokens(apiBase, saved.UID, saved.RefreshToken)
		if err == nil {
			return saved.UID, access, newRefresh, nil
		}
		fmt.Fprintf(os.Stderr, "test-session: saved session failed (%v), logging in\n", err)
	}

	username, password := env[keyUsername], env[keyPassword]
	if username == "" || password == "" {
		return "", "", "", fmt.Errorf(".env needs %s and %s", keyUsername, keyPassword)
	}
	creds, err := auth.LoginWithVerification(apiBase, username, []byte(password), nil, verify)
	if err != nil {
		return "", "", "", fmt.Errorf("login: %w", err)
	}
	return creds.UID, creds.AccessToken, creds.RefreshToken, nil
}

// waitForCAPTCHA prints the CAPTCHA link and waits for Enter. git hooks get
// the pushed refs on stdin, so it reads the terminal directly.
func waitForCAPTCHA(url string) error {
	return ui.WaitForCAPTCHA("test-session: ", url)
}

// ghSecretSet stores a repository secret, passing the value on stdin so it
// never appears in a process list.
func ghSecretSet(name, value string) error {
	cmd := exec.Command("gh", "secret", "set", name)
	cmd.Stdin = strings.NewReader(value)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("gh secret set %s: %w", name, err)
	}
	return nil
}

// readEnv reads KEY=VALUE lines. Blank lines and # comments are skipped, and
// one pair of surrounding quotes is removed.
func readEnv(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	env := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		key, value, ok := parseLine(line)
		if ok {
			env[key] = value
		}
	}
	return env, nil
}

func parseLine(line string) (key, value string, ok bool) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", false
	}
	key, value, ok = strings.Cut(strings.TrimPrefix(line, "export "), "=")
	key, value = strings.TrimSpace(key), strings.TrimSpace(value)
	if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
		value = value[1 : len(value)-1]
	}
	return key, value, ok && key != ""
}
