package cli

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/johnforeland/proton-filter-cli/v2/internal/account"
	"github.com/johnforeland/proton-filter-cli/v2/internal/ui"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/auth"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/credentials"
)

// addAccount makes another account folder beside "default".
func addAccount(t *testing.T, name string) string {
	t.Helper()
	cwd, _ := d.cwd()
	if err := account.Create(cwd, name); err != nil {
		t.Fatal(err)
	}
	return cwd
}

func noAccounts(t *testing.T) string {
	t.Helper()
	cwd, _ := d.cwd()
	if err := os.RemoveAll(filepath.Join(cwd, "default")); err != nil {
		t.Fatal(err)
	}
	return cwd
}

func terminal(t *testing.T, on bool) {
	t.Helper()
	old := d.interactive
	d.interactive = func() bool { return on }
	t.Cleanup(func() { d.interactive = old })
}

// chooser answers "Choose Account" with name, or Esc when it is "", and counts
// how often it was asked.
func chooser(t *testing.T, name string) *int {
	t.Helper()
	asked := new(int)
	old := d.showScreen
	t.Cleanup(func() { d.showScreen = old })
	d.showScreen = func(_ []string, rows []ui.Row) (int, []ui.Row, bool) {
		*asked++
		for i, r := range rows {
			if name != "" && r.Text == name {
				return i, rows, true
			}
		}
		return -1, rows, false
	}
	return asked
}

func TestPickAccount(t *testing.T) {
	for _, tt := range []struct {
		name     string
		accounts []string
		terminal bool
		choose   string
		args     []string
		want     string // "" when it fails
		asked    int
	}{
		{name: "the only one", want: "default"},
		{name: "none"},
		{name: "several, no terminal", accounts: []string{"work"}},
		{name: "several, chosen", accounts: []string{"work"}, terminal: true, choose: "work", want: "work", asked: 1},
		{name: "several, esc", accounts: []string{"work"}, terminal: true, asked: 1},
		{name: "--account", accounts: []string{"work"}, args: []string{"--account", "work"}, want: "work"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setup(t, &fakeAPI{})
			if tt.name == "none" {
				noAccounts(t)
			}
			for _, n := range tt.accounts {
				addAccount(t, n)
			}
			terminal(t, tt.terminal)
			asked := chooser(t, tt.choose)
			fs, common := newFlagSet("list")
			if _, ok := common.parse(fs, tt.args); !ok {
				t.Fatal("flags")
			}
			ok := common.pickAccount()
			if ok {
				common.pickAccount() // a command picks once
			}
			if ok != (tt.want != "") || common.account != tt.want || *asked != tt.asked {
				t.Errorf("account = %q, %v, asked %d; want %q, asked %d", common.account, ok, *asked, tt.want, tt.asked)
			}
		})
	}
}

// Without the account's folder, the path flags say where the files are.
func TestFolderFlags(t *testing.T) {
	setup(t, &fakeAPI{})
	cwd := noAccounts(t)
	_, common := newFlagSet("sync")
	common.account, common.set = "work", map[string]bool{"account": true}
	if _, ok := filtersFolder(common, ""); ok {
		t.Error("an account with no folder was used")
	}
	if dir, ok := filtersFolder(common, "mine"); !ok || dir != "mine" {
		t.Errorf("--filters-dir = %q, %v", dir, ok)
	}
	if dir, ok := backupFolder(common, "old"); !ok || dir != "old" {
		t.Errorf("--backup-dir = %q, %v", dir, ok)
	}
	if entries, _ := os.ReadDir(cwd); len(entries) != 0 {
		t.Errorf("made %v", entries)
	}
}

func TestSync_BackupDir(t *testing.T) {
	signedIn(t)
	dir, backups := writeFilters(t, "new"), t.TempDir()
	stdout(t, func() {
		if exit := runSync([]string{"--to", "proton", "--no-confirm", "--filters-dir", dir, "--backup-dir", backups}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if _, err := os.Stat(filepath.Join(backups, "proton")); err != nil {
		t.Errorf("no backup in --backup-dir: %v", err)
	}
	cwd, _ := d.cwd()
	if _, err := os.Stat(account.BackupDir(cwd, "default")); err == nil {
		t.Error("the account's backup folder was used too")
	}
}

func TestLogin_NamesTheAccountAfterTheUser(t *testing.T) {
	for _, tt := range []struct {
		name, username string
		err            error
		want           string // the account, "" when login fails
	}{
		{name: "lowercased", username: "Jane.Doe", want: "jane.doe"},
		{name: "an address", username: "jane@example.com", want: "jane@example.com"},
		{name: "unusable", username: "Jane Doe"},
		{name: "no answer", err: errors.New("offline")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeAPI{}
			setup(t, f)
			cwd := noAccounts(t)
			d.loginWithQR = func(string, auth.ShowCodeFunc) (*auth.Credentials, error) {
				return &auth.Credentials{UID: "uid", AccessToken: "a", RefreshToken: "r"}, nil
			}
			d.username = func(string, string, string) (string, error) { return tt.username, tt.err }
			exit := runLogin(nil)
			names, _ := account.List(cwd)
			if tt.want == "" {
				if exit != 1 || len(names) != 0 || !slices.Equal(f.calls, []string{"revoke uid Bearer a"}) {
					t.Errorf("exit = %d, accounts %v, calls %v; want the session revoked", exit, names, f.calls)
				}
				return
			}
			c, err := credentials.Keyring{}.Load(tt.want)
			if exit != 0 || err != nil || c == nil || !slices.Equal(names, []string{tt.want}) || d.activeAccount != tt.want {
				t.Errorf("exit = %d, accounts %v, active %q, session %+v, %v", exit, names, d.activeAccount, c, err)
			}
		})
	}
}

func TestMenu_MissingSession(t *testing.T) {
	setup(t, &fakeAPI{})
	d.colour = true
	login := func() string {
		for _, r := range menuRows(menu, "") {
			if strings.HasPrefix(r.Text, "login") {
				return r.Text
			}
		}
		t.Fatal("no login entry")
		return ""
	}
	if got := login(); got != "login           "+yellow("(no account here, please login)") {
		t.Errorf("no account: %q", got)
	}
	d.activeAccount = "default"
	if got := login(); got != "login           "+yellow("(missing token for current account, please login)") {
		t.Errorf("no session: %q", got)
	}
	save(t, credentials.Keyring{}, "default", "uid", "token")
	if got := plain(login()); !strings.HasSuffix(got, "Sign in and save the session") {
		t.Errorf("signed in: %q", got)
	}
	// A store that can't be read isn't the same as having no session.
	keyring.MockInitWithError(errors.New("locked"))
	if got := login(); strings.Contains(got, "missing token") {
		t.Errorf("unreadable keyring: %q", got)
	}
}

func TestMenu_AccountFlag(t *testing.T) {
	setup(t, &fakeAPI{})
	d.activeAccount = "default"
	if got := withAccount([]string{"list"}); !slices.Equal(got, []string{"list"}) {
		t.Errorf("one account: %v", got)
	}
	addAccount(t, "work")
	d.activeAccount = "work"
	if got := withAccount([]string{"list"}); !slices.Equal(got, []string{"list", "--account", "work"}) {
		t.Errorf("two accounts: %v", got)
	}
	for _, cmd := range []string{"login", "update"} {
		if got := withAccount([]string{cmd}); !slices.Equal(got, []string{cmd}) {
			t.Errorf("%s: %v", cmd, got)
		}
	}
}

// With several accounts the menu asks first, and Esc leaves.
func TestMenu_StartAccount(t *testing.T) {
	setup(t, &fakeAPI{})
	if got, ok := startAccount(); !ok || got != "default" {
		t.Errorf("one account: %q, %v", got, ok)
	}
	addAccount(t, "work")
	chooser(t, "work")
	if got, ok := startAccount(); !ok || got != "work" {
		t.Errorf("chosen: %q, %v", got, ok)
	}
	chooser(t, "")
	if _, ok := startAccount(); ok {
		t.Error("esc started the menu")
	}
}
