package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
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

func TestRun_RefreshesSavedSession(t *testing.T) {
	logins := fakeProton(t)
	secrets := captureSecrets(t)
	path := writeFile(t, "# test account\nPROTON_TEST_USERNAME=user\nPROTON_TEST_PASSWORD='p=w'\nPROTON_TEST_UID=uid\nPROTON_TEST_REFRESH_TOKEN=good\nOTHER=1\n")

	if err := run(path); err != nil {
		t.Fatal(err)
	}
	if *logins != 0 {
		t.Errorf("logged in %d times, want 0", *logins)
	}
	if secrets[secretUID] != "uid" || secrets[secretAccess] != "access" {
		t.Errorf("secrets = %v", secrets)
	}
	data, _ := os.ReadFile(path)
	want := "# test account\nPROTON_TEST_USERNAME=user\nPROTON_TEST_PASSWORD='p=w'\nPROTON_TEST_UID=uid\nPROTON_TEST_REFRESH_TOKEN=next\nOTHER=1\n"
	if string(data) != want {
		t.Errorf(".env =\n%s\nwant\n%s", data, want)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf(".env mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestRun_LogsInWhenSessionFails(t *testing.T) {
	logins := fakeProton(t)
	secrets := captureSecrets(t)
	path := writeFile(t, "PROTON_TEST_USERNAME=user\nPROTON_TEST_PASSWORD=pw\nPROTON_TEST_UID=uid\nPROTON_TEST_REFRESH_TOKEN=spent\n")

	err := run(path)
	if err == nil || !strings.Contains(err.Error(), "login") {
		t.Fatalf("err = %v, want a login error", err)
	}
	if *logins != 1 {
		t.Errorf("logged in %d times, want 1", *logins)
	}
	if len(secrets) != 0 {
		t.Errorf("secrets set after a failed login: %v", secrets)
	}
}

func TestRun_NeedsLoginDetails(t *testing.T) {
	fakeProton(t)
	captureSecrets(t)
	if err := run(writeFile(t, "")); err == nil || !strings.Contains(err.Error(), keyUsername) {
		t.Fatalf("err = %v, want it to name %s", err, keyUsername)
	}
}

func TestWriteEnv_AddsMissingKeys(t *testing.T) {
	path := writeFile(t, "PROTON_TEST_USERNAME=user")
	if err := writeEnv(path, map[string]string{keyUID: "u", keyRefresh: "r"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if want := "PROTON_TEST_USERNAME=user\nPROTON_TEST_UID=u\nPROTON_TEST_REFRESH_TOKEN=r\n"; string(data) != want {
		t.Errorf(".env = %q, want %q", data, want)
	}
}
