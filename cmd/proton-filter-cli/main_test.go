package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/johnforeland/proton-filter-cli/pkg/credentials"
)

// fakeAPI accepts one refresh token, rotates it to "rotated", and serves one
// filter named "old". It records the refresh tokens and filter calls it saw.
type fakeAPI struct {
	validRefresh string
	refreshes    []string
	mutations    []string
	logins       int
	// rejectAccess is an access token the filter endpoints refuse with 401.
	rejectAccess string
}

func setup(t *testing.T, f *fakeAPI) (credsPath string) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/v4/refresh", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ RefreshToken string }
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.refreshes = append(f.refreshes, req.RefreshToken)
		if req.RefreshToken != f.validRefresh {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"Code":10013,"Error":"Invalid refresh token"}`))
			return
		}
		_, _ = w.Write([]byte(`{"Code":1000,"AccessToken":"access","RefreshToken":"rotated"}`))
	})
	mux.HandleFunc("POST /auth/v4/info", func(w http.ResponseWriter, _ *http.Request) {
		f.logins++
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"Code":8002,"Error":"refused"}`))
	})
	mux.HandleFunc("/mail/v4/filters", func(w http.ResponseWriter, r *http.Request) {
		if f.rejectAccess != "" && r.Header.Get("Authorization") == "Bearer "+f.rejectAccess {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"Code":401,"Error":"Invalid access token"}`))
			return
		}
		if r.Method != http.MethodGet {
			f.mutations = append(f.mutations, r.Method)
		}
		_, _ = w.Write([]byte(`{"Code":1000,"Filters":[{"ID":"1","Name":"old","Status":1,"Sieve":"keep;"}],"Filter":{"ID":"2"}}`))
	})
	mux.HandleFunc("PUT /mail/v4/filters/check", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"Code":1000,"Issues":[]}`))
	})
	mux.HandleFunc("DELETE /mail/v4/filters/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.mutations = append(f.mutations, r.Method)
		_, _ = w.Write([]byte(`{"Code":1000}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	previous := apiBase
	apiBase = srv.URL
	t.Cleanup(func() { apiBase = previous })

	credsPath = filepath.Join(t.TempDir(), "credentials.json")
	t.Setenv("PROTON_CREDENTIALS_FILE", credsPath)
	for _, name := range []string{"PROTON_UID", "PROTON_ACCESS_TOKEN", "PROTON_REFRESH_TOKEN", "PROTON_USERNAME", "PROTON_PASSWORD"} {
		t.Setenv(name, "")
	}
	return credsPath
}

func TestBuildClient_Cascade(t *testing.T) {
	tests := []struct {
		name          string
		valid         string
		cached        string
		env           string
		password      string
		wantOK        bool
		wantRefreshes []string
		wantLogins    int
	}{
		{name: "cache wins", valid: "cached", cached: "cached", env: "env", password: "pw", wantOK: true, wantRefreshes: []string{"cached"}},
		{name: "falls back to env tokens", valid: "env", cached: "stale", env: "env", password: "pw", wantOK: true, wantRefreshes: []string{"stale", "env"}},
		{name: "falls back to password", cached: "stale", env: "stale2", password: "pw", wantRefreshes: []string{"stale", "stale2"}, wantLogins: 1},
		{name: "nothing configured"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeAPI{validRefresh: tt.valid}
			path := setup(t, f)
			if tt.cached != "" {
				if err := credentials.Save(path, &credentials.Credentials{UID: "uid", RefreshToken: tt.cached}); err != nil {
					t.Fatal(err)
				}
			}
			if tt.env != "" {
				t.Setenv("PROTON_UID", "uid")
				t.Setenv("PROTON_REFRESH_TOKEN", tt.env)
			}
			if tt.password != "" {
				t.Setenv("PROTON_USERNAME", "user")
				t.Setenv("PROTON_PASSWORD", tt.password)
			}

			_, ok := buildClient()
			if ok != tt.wantOK {
				t.Errorf("ok = %v, want %v", ok, tt.wantOK)
			}
			if !slices.Equal(f.refreshes, tt.wantRefreshes) {
				t.Errorf("refreshes = %v, want %v", f.refreshes, tt.wantRefreshes)
			}
			if f.logins != tt.wantLogins {
				t.Errorf("logins = %d, want %d", f.logins, tt.wantLogins)
			}
			if tt.wantOK {
				saved, err := credentials.Load(path)
				if err != nil || saved == nil || saved.RefreshToken != "rotated" {
					t.Errorf("saved credentials = %+v, %v; want the rotated token", saved, err)
				}
			}
		})
	}
}

func TestBuildClient_AccessToken(t *testing.T) {
	f := &fakeAPI{validRefresh: "cached"}
	path := setup(t, f)
	if err := credentials.Save(path, &credentials.Credentials{UID: "uid", RefreshToken: "cached"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PROTON_UID", "uid")
	t.Setenv("PROTON_ACCESS_TOKEN", "access")
	t.Setenv("PROTON_USERNAME", "user")
	t.Setenv("PROTON_PASSWORD", "pw")

	client, ok := buildClient()
	if !ok {
		t.Fatal("buildClient failed")
	}
	if _, err := client.ListFilters(); err != nil {
		t.Fatal(err)
	}
	if len(f.refreshes) != 0 || f.logins != 0 {
		t.Errorf("refreshes = %v, logins = %d; want none", f.refreshes, f.logins)
	}
	saved, _ := credentials.Load(path)
	if saved == nil || saved.RefreshToken != "cached" {
		t.Errorf("saved credentials changed: %+v", saved)
	}

	t.Setenv("PROTON_UID", "")
	if _, ok := buildClient(); ok {
		t.Error("PROTON_ACCESS_TOKEN without PROTON_UID was accepted")
	}
}

func TestBuildClient_AccessTokenRejectedFallsBack(t *testing.T) {
	tests := []struct {
		name          string
		cached        string
		wantOK        bool
		wantRefreshes []string
		wantLogins    int
	}{
		{name: "to the cached session", cached: "cached", wantOK: true, wantRefreshes: []string{"cached"}},
		{name: "to the password", wantLogins: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeAPI{validRefresh: "cached", rejectAccess: "expired"}
			path := setup(t, f)
			if tt.cached != "" {
				if err := credentials.Save(path, &credentials.Credentials{UID: "uid", RefreshToken: tt.cached}); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("PROTON_UID", "uid")
			t.Setenv("PROTON_ACCESS_TOKEN", "expired")
			t.Setenv("PROTON_USERNAME", "user")
			t.Setenv("PROTON_PASSWORD", "pw")

			if _, ok := buildClient(); ok != tt.wantOK {
				t.Errorf("ok = %v, want %v", ok, tt.wantOK)
			}
			if !slices.Equal(f.refreshes, tt.wantRefreshes) || f.logins != tt.wantLogins {
				t.Errorf("refreshes = %v, logins = %d; want %v, %d", f.refreshes, f.logins, tt.wantRefreshes, tt.wantLogins)
			}
		})
	}
}

func TestRunSync(t *testing.T) {
	tests := []struct {
		name          string
		file          string
		args          []string
		wantExit      int
		wantMutations []string
		wantRefreshes int
	}{
		{name: "keeps server-only filters", file: "new.sieve", wantMutations: []string{"POST"}, wantRefreshes: 1},
		{name: "--delete removes them", file: "new.sieve", args: []string{"--delete"}, wantMutations: []string{"DELETE", "POST"}, wantRefreshes: 1},
		{name: "--dry-run changes nothing", file: "new.sieve", args: []string{"--delete", "--dry-run"}, wantRefreshes: 1},
		{name: "--delete on an empty folder uses no token", args: []string{"--delete"}, wantExit: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeAPI{validRefresh: "env"}
			setup(t, f)
			t.Setenv("PROTON_UID", "uid")
			t.Setenv("PROTON_REFRESH_TOKEN", "env")
			dir := t.TempDir()
			if tt.file != "" {
				if err := os.WriteFile(filepath.Join(dir, tt.file), []byte("stop;"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if exit := runSync(append(tt.args, "--filters-dir", dir)); exit != tt.wantExit {
				t.Errorf("exit = %d, want %d", exit, tt.wantExit)
			}
			if !slices.Equal(f.mutations, tt.wantMutations) {
				t.Errorf("mutations = %v, want %v", f.mutations, tt.wantMutations)
			}
			if len(f.refreshes) != tt.wantRefreshes {
				t.Errorf("refreshes = %d, want %d", len(f.refreshes), tt.wantRefreshes)
			}
		})
	}
}
