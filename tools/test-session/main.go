// Command test-session gives CI a fresh access token for the Proton test
// account. The pre-push hook runs it; it is not part of the release.
//
// It reads .env, refreshes the saved session (or logs in with the test
// password when that fails), saves the rotated refresh token back to .env,
// and stores the UID and the short-lived access token as GitHub secrets with
// 'gh secret set'. The refresh token never leaves this machine, and no token
// is printed.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/johnforeland/proton-filter-cli/pkg/api"
	"github.com/johnforeland/proton-filter-cli/pkg/auth"
)

const (
	keyUsername = "PROTON_TEST_USERNAME"
	keyPassword = "PROTON_TEST_PASSWORD"
	keyUID      = "PROTON_TEST_UID"
	keyRefresh  = "PROTON_TEST_REFRESH_TOKEN"

	secretUID    = "PROTON_TEST_UID"
	secretAccess = "PROTON_TEST_ACCESS_TOKEN"
)

// Variables so tests can replace them.
var (
	apiBase   = api.DefaultAPIBase
	setSecret = ghSecretSet
	verify    = waitForCAPTCHA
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

	uid, access, refresh, err := session(env)
	if err != nil {
		return err
	}
	// The old refresh token is spent: save the new one before anything else.
	if err := writeEnv(envPath, map[string]string{keyUID: uid, keyRefresh: refresh}); err != nil {
		return fmt.Errorf("saving the new session to %s: %w", envPath, err)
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
func session(env map[string]string) (uid, access, refresh string, err error) {
	if uid, refresh = env[keyUID], env[keyRefresh]; uid != "" && refresh != "" {
		access, newRefresh, err := auth.RefreshTokens(apiBase, uid, refresh)
		if err == nil {
			return uid, access, newRefresh, nil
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
	tty, err := os.Open("/dev/tty")
	if err != nil {
		return fmt.Errorf("Proton asks for a CAPTCHA and there is no terminal to ask in: %w", err)
	}
	defer tty.Close()
	fmt.Fprintf(os.Stderr, "test-session: Proton asks for a CAPTCHA. Open this link, solve it, then press Enter here:\n\n  %s\n\n", url)
	_, err = bufio.NewReader(tty).ReadString('\n')
	return err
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

// writeEnv sets keys in the file, keeping every other line, and replaces it
// in one step with owner-only permissions.
func writeEnv(path string, set map[string]string) error {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(data) == 0 {
		lines = nil
	}
	done := map[string]bool{}
	for i, line := range lines {
		if key, _, ok := parseLine(line); ok {
			if value, found := set[key]; found {
				lines[i] = key + "=" + value
				done[key] = true
			}
		}
	}
	for _, key := range []string{keyUID, keyRefresh} {
		if value, found := set[key]; found && !done[key] {
			lines = append(lines, key+"="+value)
		}
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".env.tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.WriteString(strings.Join(lines, "\n") + "\n"); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
