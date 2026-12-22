package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/johnforeland/proton-filter-cli/v2/pkg/auth"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/credentials"

	"github.com/johnforeland/proton-filter-cli/v2/internal/account"
	"github.com/johnforeland/proton-filter-cli/v2/internal/ui"
)

// fakeAPI accepts one refresh token, rotates it to "rotated", and serves one
// filter named "old". It records what it saw, in order.
type fakeAPI struct {
	validRefresh string
	calls        []string // "refresh <token>", "list", "POST", "DELETE"
	// rejectAccess is an access token the filter endpoints refuse with 401.
	rejectAccess string
	// onList runs on each filter list, to inspect state mid-command.
	onList func()
	// empty serves no filters at all.
	empty bool
	// disabled serves the filter switched off.
	disabled bool
	// failRevoke makes signing out fail.
	failRevoke bool
	// changed serves another script for "old" after the first list.
	changed bool
	// reject makes Proton's script check find an issue.
	reject bool
	// failWrite is a method, such as "POST", that the filter endpoints refuse.
	failWrite string
	lists     int
}

func (f *fakeAPI) mutations() []string {
	var out []string
	for _, c := range f.calls {
		if c == "POST" || c == "PUT" || c == "DELETE" {
			out = append(out, c)
		}
	}
	return out
}

func (f *fakeAPI) refreshes() []string {
	var out []string
	for _, c := range f.calls {
		if token, ok := strings.CutPrefix(c, "refresh "); ok {
			out = append(out, token)
		}
	}
	return out
}

// setup starts the fake API and an in-memory keyring, and clears every
// environment variable the CLI reads.
func setup(t *testing.T, f *fakeAPI) {
	t.Helper()
	saved := d
	t.Cleanup(func() { d = saved })
	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/v4/refresh", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ RefreshToken string }
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.calls = append(f.calls, "refresh "+req.RefreshToken)
		if req.RefreshToken != f.validRefresh {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"Code":10013,"Error":"Invalid refresh token"}`))
			return
		}
		_, _ = w.Write([]byte(`{"Code":1000,"AccessToken":"access","RefreshToken":"rotated"}`))
	})
	mux.HandleFunc("POST /auth/v4/info", func(w http.ResponseWriter, _ *http.Request) {
		t.Error("the command tried to log in")
		w.WriteHeader(http.StatusUnprocessableEntity)
	})
	mux.HandleFunc("DELETE /auth/v4", func(w http.ResponseWriter, r *http.Request) {
		f.calls = append(f.calls, "revoke "+r.Header.Get("x-pm-uid")+" "+r.Header.Get("Authorization"))
		if f.failRevoke {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"Code":1000}`))
	})
	mux.HandleFunc("/mail/v4/filters", func(w http.ResponseWriter, r *http.Request) {
		if f.rejectAccess != "" && r.Header.Get("Authorization") == "Bearer "+f.rejectAccess {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"Code":401,"Error":"Invalid access token"}`))
			return
		}
		if r.Method == http.MethodGet {
			f.calls = append(f.calls, "list")
			if f.onList != nil {
				f.onList()
			}
		} else {
			f.calls = append(f.calls, r.Method)
		}
		if f.failWrite == r.Method {
			refuse(w)
			return
		}
		if f.empty {
			_, _ = w.Write([]byte(`{"Code":1000,"Filters":[],"Filter":{"ID":"2"}}`))
			return
		}
		status := 1
		if f.disabled {
			status = 0
		}
		script := "keep;"
		if r.Method == http.MethodGet {
			f.lists++
			if f.changed && f.lists > 1 {
				script = "discard;"
			}
		}
		_, _ = fmt.Fprintf(w, `{"Code":1000,"Filters":[{"ID":"1","Name":"old","Status":%d,"Sieve":%q}],"Filter":{"ID":"2"}}`, status, script)
	})
	mux.HandleFunc("POST /mail/v4/messages/apply-filters", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			FilterIDs  []string
			AllFilters int
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		call := "APPLY " + strings.Join(req.FilterIDs, ",")
		if req.AllFilters == 1 {
			call += " all"
		}
		f.calls = append(f.calls, call)
		_, _ = w.Write([]byte(`{"Code":1000}`))
	})
	mux.HandleFunc("PUT /mail/v4/filters/check", func(w http.ResponseWriter, _ *http.Request) {
		if f.reject {
			_, _ = w.Write([]byte(`{"Code":1000,"Issues":[{"LineNumber":1,"Message":"no"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"Code":1000,"Issues":[]}`))
	})
	mux.HandleFunc("PUT /mail/v4/filters/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.calls = append(f.calls, r.Method)
		if f.failWrite == r.Method {
			refuse(w)
			return
		}
		// As Proton does, an update turns the filter on.
		_, _ = w.Write([]byte(`{"Code":1000,"Filter":{"ID":"1","Status":1}}`))
	})
	mux.HandleFunc("PUT /mail/v4/filters/{id}/{action}", func(w http.ResponseWriter, r *http.Request) {
		f.calls = append(f.calls, r.PathValue("action"))
		_, _ = w.Write([]byte(`{"Code":1000}`))
	})
	mux.HandleFunc("DELETE /mail/v4/filters/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.calls = append(f.calls, r.Method)
		if f.failWrite == r.Method {
			refuse(w)
			return
		}
		_, _ = w.Write([]byte(`{"Code":1000}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	previous := d.apiBase
	d.apiBase = srv.URL
	t.Cleanup(func() { d.apiBase = previous })

	// Accounts, backups and locks go to temporary folders, never real ones.
	// There is one account, "default".
	cwd, locks := t.TempDir(), t.TempDir()
	d.cwd = func() (string, error) { return cwd, nil }
	d.lockDir = func() (string, error) { return locks, nil }
	d.username = func(string, string, string) (string, error) { return "default", nil }
	d.activeAccount = ""
	if err := account.Create(cwd, "default"); err != nil {
		t.Fatal(err)
	}

	// Nothing waits for a key press in tests.
	previousWait := d.waitForKey
	d.waitForKey = func() {}
	t.Cleanup(func() { d.waitForKey = previousWait })

	keyring.MockInit()
	for _, name := range []string{"PROTON_UID", "PROTON_ACCESS_TOKEN", "PROTON_USERNAME", "PROTON_PASSWORD", "PROTON_CREDENTIALS_FILE"} {
		t.Setenv(name, "")
	}
}

// refuse answers a write with an error.
func refuse(w http.ResponseWriter) {
	w.WriteHeader(http.StatusUnprocessableEntity)
	_, _ = w.Write([]byte(`{"Code":2000,"Error":"refused"}`))
}

func save(t *testing.T, store credentials.Store, account, uid, token string) {
	t.Helper()
	if err := store.Save(account, &credentials.Credentials{UID: uid, RefreshToken: token}); err != nil {
		t.Fatal(err)
	}
}

func refreshToken(t *testing.T, store credentials.Store, name string) string {
	t.Helper()
	c, err := store.Load(name)
	if err != nil || c == nil {
		t.Fatalf("load %s: %+v, %v", name, c, err)
	}
	return c.RefreshToken
}

func TestList_UsesTheChosenAccount(t *testing.T) {
	tests := []struct {
		name        string
		args        []string
		wantAccount string
	}{
		{name: "default", wantAccount: "default"},
		{name: "--account test", args: []string{"--account", "test"}, wantAccount: "test"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeAPI{validRefresh: tt.wantAccount + "-token"}
			setup(t, f)
			if tt.args != nil {
				addAccount(t, "test")
			}
			store := credentials.Keyring{}
			save(t, store, "default", "real", "default-token")
			save(t, store, "test", "test", "test-token")

			if exit := runList(tt.args); exit != 0 {
				t.Fatalf("exit = %d", exit)
			}
			if got := f.refreshes(); !slices.Equal(got, []string{tt.wantAccount + "-token"}) {
				t.Errorf("refreshed %v, want only the %s account's token", got, tt.wantAccount)
			}
			for _, name := range []string{"default", "test"} {
				want := name + "-token"
				if name == tt.wantAccount {
					want = "rotated"
				}
				if got := refreshToken(t, store, name); got != want {
					t.Errorf("account %s holds %q, want %q", name, got, want)
				}
			}
		})
	}
}

// The rotated token must be saved before any filter request.
func TestSync_SavesRotatedTokenFirst(t *testing.T) {
	f := &fakeAPI{validRefresh: "token"}
	setup(t, f)
	store := credentials.Keyring{}
	save(t, store, "default", "uid", "token")
	f.onList = func() {
		if got := refreshToken(t, store, "default"); got != "rotated" {
			t.Errorf("listing filters while the account still holds %q", got)
		}
	}
	if exit := runSync([]string{"--to", "proton", "--dry-run", "--filters-dir", writeFilters(t, "new")}); exit != 0 {
		t.Fatalf("exit = %d", exit)
	}
}

type failingStore struct{ credentials.Store }

func (failingStore) Save(string, *credentials.Credentials) error { return errors.New("keyring locked") }

// If the rotated token can't be saved, nothing else happens.
func TestSync_StopsWhenSavingFails(t *testing.T) {
	f := &fakeAPI{validRefresh: "token"}
	setup(t, f)
	save(t, credentials.Keyring{}, "default", "uid", "token")
	previous := d.newKeyring
	d.newKeyring = func() credentials.Store { return failingStore{credentials.Keyring{}} }
	t.Cleanup(func() { d.newKeyring = previous })

	if exit := runSync([]string{"--to", "proton", "--filters-dir", writeFilters(t, "new")}); exit != 1 {
		t.Errorf("exit = %d, want 1", exit)
	}
	if !slices.Equal(f.calls, []string{"refresh token"}) {
		t.Errorf("calls = %v, want only the refresh", f.calls)
	}
}

func TestSync_NoSessionForAccount(t *testing.T) {
	f := &fakeAPI{}
	setup(t, f)
	save(t, credentials.Keyring{}, "default", "real", "token")
	if exit := runSync([]string{"--to", "proton", "--account", "test", "--filters-dir", writeFilters(t, "new")}); exit != 1 {
		t.Errorf("exit = %d, want 1", exit)
	}
	if len(f.calls) != 0 {
		t.Errorf("calls = %v, want none: the default account must not be used instead", f.calls)
	}
}

func TestCredentialsFile(t *testing.T) {
	for _, viaEnv := range []bool{false, true} {
		f := &fakeAPI{validRefresh: "file-token"}
		setup(t, f)
		save(t, credentials.Keyring{}, "default", "real", "keyring-token")
		file := credentials.File{Path: filepath.Join(t.TempDir(), "creds.json")}
		save(t, file, "default", "uid", "file-token")

		args := []string{"--credentials-file", file.Path}
		if viaEnv {
			args = nil
			t.Setenv("PROTON_CREDENTIALS_FILE", file.Path)
		}
		if exit := runList(args); exit != 0 {
			t.Fatalf("viaEnv=%v: exit = %d", viaEnv, exit)
		}
		if got := refreshToken(t, file, "default"); got != "rotated" {
			t.Errorf("viaEnv=%v: file holds %q, want the rotated token", viaEnv, got)
		}
		if got := refreshToken(t, credentials.Keyring{}, "default"); got != "keyring-token" {
			t.Errorf("viaEnv=%v: keyring changed to %q", viaEnv, got)
		}
	}
}

func TestAccessToken(t *testing.T) {
	tests := []struct {
		name      string
		args      []string
		uid       string
		reject    bool
		wantExit  int
		wantCalls []string
	}{
		{name: "used as is", uid: "uid", wantCalls: []string{"list"}},
		{name: "rejected: no fallback to a session", uid: "uid", reject: true, wantExit: 1},
		{name: "with an account that has no folder", args: []string{"--account", "test"}, uid: "uid", wantExit: 1},
		{name: "with --account", args: []string{"--account", "default"}, uid: "uid", wantCalls: []string{"list"}},
		{name: "with --credentials-file", args: []string{"--credentials-file", "x.json"}, uid: "uid", wantExit: 1},
		{name: "without PROTON_UID", wantExit: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeAPI{validRefresh: "token"}
			if tt.reject {
				f.rejectAccess = "access-env"
			}
			setup(t, f)
			save(t, credentials.Keyring{}, "default", "real", "token")
			t.Setenv("PROTON_UID", tt.uid)
			t.Setenv("PROTON_ACCESS_TOKEN", "access-env")

			if exit := runList(tt.args); exit != tt.wantExit {
				t.Errorf("exit = %d, want %d", exit, tt.wantExit)
			}
			if !slices.Equal(f.calls, tt.wantCalls) {
				t.Errorf("calls = %v, want %v", f.calls, tt.wantCalls)
			}
			if got := refreshToken(t, credentials.Keyring{}, "default"); got != "token" {
				t.Errorf("the default account was used: it holds %q", got)
			}
		})
	}
}

func TestFlags(t *testing.T) {
	setup(t, &fakeAPI{})
	for _, args := range [][]string{
		{"--account", "Bad Name"},
		{"--account", ""},
		{"extra"},
		{"--unknown"},
	} {
		if exit := runCheck(args); exit != 1 {
			t.Errorf("check %v: exit = %d, want 1", args, exit)
		}
		if exit := runList(args); exit != 1 {
			t.Errorf("list %v: exit = %d, want 1", args, exit)
		}
		if exit := runLogin(args); exit != 1 {
			t.Errorf("login %v: exit = %d, want 1", args, exit)
		}
		if exit := runSync(args); exit != 1 {
			t.Errorf("sync %v: exit = %d, want 1", args, exit)
		}
	}
}

func TestRunSync(t *testing.T) {
	tests := []struct {
		name          string
		files         []string
		args          []string
		wantExit      int
		wantMutations []string
		wantRefreshes int
	}{
		{name: "no terminal and no --no-confirm changes nothing", files: []string{"new"}, wantExit: 1, wantRefreshes: 1},
		{name: "--no-confirm deletes first, then creates", files: []string{"new"}, args: []string{"--no-confirm"}, wantMutations: []string{"DELETE", "POST"}, wantRefreshes: 1},
		{name: "--dry-run changes nothing", files: []string{"new"}, args: []string{"--dry-run"}, wantRefreshes: 1},
		{name: "an empty folder is refused without --allow-empty", args: []string{"--no-confirm"}, wantExit: 1, wantRefreshes: 1},
		{name: "--allow-empty warns and deletes everything, after a backup", args: []string{"--no-confirm", "--allow-empty"}, wantMutations: []string{"DELETE"}, wantRefreshes: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeAPI{validRefresh: "token"}
			setup(t, f)
			save(t, credentials.Keyring{}, "default", "uid", "token")
			if exit := runSync(append(append([]string{"--to", "proton"}, tt.args...), "--filters-dir", writeFilters(t, tt.files...))); exit != tt.wantExit {
				t.Errorf("exit = %d, want %d", exit, tt.wantExit)
			}
			if got := f.mutations(); !slices.Equal(got, tt.wantMutations) {
				t.Errorf("mutations = %v, want %v", got, tt.wantMutations)
			}
			if got := len(f.refreshes()); got != tt.wantRefreshes {
				t.Errorf("refreshes = %d, want %d", got, tt.wantRefreshes)
			}
		})
	}
}

// writeFilters writes one trivial .sieve file per name and returns the folder.
func writeFilters(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name+".sieve"), []byte("stop;"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestCheck_Command(t *testing.T) {
	setup(t, &fakeAPI{})
	good := writeFilters(t, "a", "b")
	bad := t.TempDir()
	if err := os.WriteFile(filepath.Join(bad, "x.sieve"), []byte("require \"envelope\";\nkeep;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		args []string
		want int
	}{
		{[]string{"--filters-dir", good}, 0},
		{[]string{"--filters-dir", good, "--account", "test"}, 0},
		{[]string{"--filters-dir", bad}, 1},
		{[]string{"--filters-dir", t.TempDir()}, 1},
		{[]string{"--filters-dir", filepath.Join(good, "missing")}, 1},
	} {
		if exit := runCheck(tt.args); exit != tt.want {
			t.Errorf("check %v: exit = %d, want %d", tt.args, exit, tt.want)
		}
	}
}

// Proton's generated spam guard is checked in full, so there is nothing to note.
func TestCheck_SpamGuard(t *testing.T) {
	setup(t, &fakeAPI{})
	dir := dirWith(t, map[string]string{"guard": `require ["include", "environment", "variables", "relational", "comparator-i;ascii-numeric", "spamtest"];
if allof (environment :matches "vnd.proton.spam-threshold" "*", spamtest :value "ge" :comparator "i;ascii-numeric" "${1}") {
    return;
}
`})
	out := stdout(t, func() {
		if exit := runCheck([]string{"--filters-dir", dir}); exit != 0 {
			t.Errorf("exit = %d, want 0", exit)
		}
	})
	if out != "1 filter OK\n" {
		t.Errorf("output = %q", out)
	}
}

// sync checks offline before it logs in, so a bad script spends no token.
func TestSync_ChecksBeforeLoggingIn(t *testing.T) {
	f := &fakeAPI{validRefresh: "token"}
	setup(t, f)
	save(t, credentials.Keyring{}, "default", "uid", "token")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.sieve"), []byte("frobnicate;\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if exit := runSync([]string{"--to", "proton", "--dry-run", "--filters-dir", dir}); exit != 1 {
		t.Errorf("exit = %d, want 1", exit)
	}
	if len(f.calls) != 0 {
		t.Errorf("calls = %v, want none", f.calls)
	}

	if exit := runSync([]string{"--to", "proton", "--dry-run", "--skip-lint", "--filters-dir", dir}); exit != 0 {
		t.Errorf("--skip-lint: exit = %d, want 0", exit)
	}
	if len(f.refreshes()) != 1 {
		t.Errorf("--skip-lint: refreshes = %v, want one", f.refreshes())
	}
}

func TestLogin_QR(t *testing.T) {
	f := &fakeAPI{}
	setup(t, f)
	t.Setenv("PROTON_USERNAME", "must-not-be-used")
	old := d.loginWithQR
	t.Cleanup(func() { d.loginWithQR = old })
	var shown string
	d.loginWithQR = func(base string, show auth.ShowCodeFunc) (*auth.Credentials, error) {
		if err := show("0:CODE:a2V5:web-mail"); err != nil {
			return nil, err
		}
		shown = "0:CODE:a2V5:web-mail"
		return &auth.Credentials{UID: "qr-uid", AccessToken: "a", RefreshToken: "qr-refresh"}, nil
	}

	if exit := runLogin([]string{"--account", "test"}); exit != 0 {
		t.Fatalf("exit = %d, want 0", exit)
	}
	if shown == "" {
		t.Error("the code wasn't shown")
	}
	got, err := credentials.Keyring{}.Load("test")
	if err != nil || got == nil || got.UID != "qr-uid" || got.RefreshToken != "qr-refresh" {
		t.Errorf("test account = %+v, %v; want the QR session", got, err)
	}
	if def, _ := (credentials.Keyring{}).Load("default"); def != nil {
		t.Errorf("default account = %+v, want untouched", def)
	}

	d.loginWithQR = func(string, auth.ShowCodeFunc) (*auth.Credentials, error) {
		return nil, auth.ErrQRCodeExpired
	}
	if exit := runLogin([]string{"--account", "other"}); exit != 1 {
		t.Errorf("expired: exit = %d, want 1", exit)
	}
	if got, _ := (credentials.Keyring{}).Load("other"); got != nil {
		t.Errorf("expired: saved %+v", got)
	}
}

func TestTypedCode(t *testing.T) {
	for qr, want := range map[string]string{
		"0:ABCD1234:a2V5:web-mail": "ABCD1234",
		"0::a2V5:web-mail":         "",
		"not a code":               "",
		"0:A:B":                    "",
	} {
		if got := typedCode(qr); got != want {
			t.Errorf("typedCode(%q) = %q, want %q", qr, got, want)
		}
	}
}

func TestHalfBlocks(t *testing.T) {
	got := ui.HalfBlocks([][]bool{{true, true, false, false}, {true, false, true, false}, {true, false, false, false}})
	want := []string{"█▀▄ ", "▀   "}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if err := showQR("0:CODE:a2V5:web-mail"); err != nil {
		t.Error(err)
	}
}
