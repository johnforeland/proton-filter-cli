package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/johnforeland/proton-filter-cli/v2/pkg/credentials"
)

// fakeProton accepts the refresh token "good" and rotates it to "next". Any
// login attempt is refused.
func fakeProton(t *testing.T) (logins *int) {
	t.Helper()
	logins = new(int)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/v4/refresh", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ RefreshToken string }
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.RefreshToken != "good" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"Code":10013,"Error":"Invalid refresh token"}`))
			return
		}
		_, _ = w.Write([]byte(`{"Code":1000,"AccessToken":"access","RefreshToken":"next"}`))
	})
	mux.HandleFunc("POST /auth/v4/info", func(w http.ResponseWriter, _ *http.Request) {
		*logins++
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"Code":8002,"Error":"refused"}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	previous := apiBase
	apiBase = srv.URL
	t.Cleanup(func() { apiBase = previous })
	return logins
}

func captureSecrets(t *testing.T) map[string]string {
	t.Helper()
	got := map[string]string{}
	previous := setSecret
	setSecret = func(name, value string) error { got[name] = value; return nil }
	previousVerify := verify
	verify = func(string) error { t.Error("asked for a CAPTCHA"); return nil }
	t.Cleanup(func() { setSecret, verify = previous, previousVerify })
	return got
}

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// useStore gives run an in-memory store holding the given test session, with
// a real session in the default account that must never be touched.
func useStore(t *testing.T, testRefresh string) credentials.Store {
	t.Helper()
	keyring.MockInit()
	// Locks go to a temporary folder, never the real one.
	previousDir, dir := lockDir, t.TempDir()
	lockDir = func() (string, error) { return dir, nil }
	t.Cleanup(func() { lockDir = previousDir })
	mem := credentials.Keyring{}
	if err := mem.Save("default", &credentials.Credentials{UID: "real", RefreshToken: "real"}); err != nil {
		t.Fatal(err)
	}
	if testRefresh != "" {
		if err := mem.Save(account, &credentials.Credentials{UID: "uid", RefreshToken: testRefresh}); err != nil {
			t.Fatal(err)
		}
	}
	previous := store
	store = mem
	t.Cleanup(func() {
		store = previous
		if c, _ := mem.Load("default"); c == nil || c.RefreshToken != "real" {
			t.Errorf("the default account changed: %+v", c)
		}
	})
	return mem
}

func TestRun_RefreshesSavedSession(t *testing.T) {
	logins := fakeProton(t)
	secrets := captureSecrets(t)
	mem := useStore(t, "good")
	path := writeFile(t, "# test account\nPROTON_TEST_USERNAME=user\nPROTON_TEST_PASSWORD='p=w'\n")

	if err := run(path); err != nil {
		t.Fatal(err)
	}
	if *logins != 0 {
		t.Errorf("logged in %d times, want 0", *logins)
	}
	if secrets[secretUID] != "uid" || secrets[secretAccess] != "access" {
		t.Errorf("secrets = %v", secrets)
	}
	if c, _ := mem.Load(account); c == nil || c.RefreshToken != "next" {
		t.Errorf("test account = %+v, want the rotated token", c)
	}
}

func TestRun_LogsInWhenSessionFails(t *testing.T) {
	for _, saved := range []string{"spent", ""} {
		logins := fakeProton(t)
		secrets := captureSecrets(t)
		useStore(t, saved)
		path := writeFile(t, "PROTON_TEST_USERNAME=user\nPROTON_TEST_PASSWORD=pw\n")

		err := run(path)
		if err == nil || !strings.Contains(err.Error(), "login") {
			t.Fatalf("saved=%q: err = %v, want a login error", saved, err)
		}
		if *logins != 1 {
			t.Errorf("saved=%q: logged in %d times, want 1", saved, *logins)
		}
		if len(secrets) != 0 {
			t.Errorf("saved=%q: secrets set after a failed login: %v", saved, secrets)
		}
	}
}

func TestRun_NeedsLoginDetails(t *testing.T) {
	fakeProton(t)
	captureSecrets(t)
	useStore(t, "")
	if err := run(writeFile(t, "")); err == nil || !strings.Contains(err.Error(), keyUsername) {
		t.Fatalf("err = %v, want it to name %s", err, keyUsername)
	}
}
