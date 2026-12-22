package cli

import (
	"slices"
	"testing"

	"github.com/johnforeland/proton-filter-cli/v2/pkg/credentials"
)

func TestLogout(t *testing.T) {
	f := &fakeAPI{validRefresh: "token"}
	setup(t, f)
	store := credentials.Keyring{}
	save(t, store, "default", "uid", "token")
	save(t, store, "test", "test", "test-token")

	stdout(t, func() {
		if exit := runLogout(nil); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if want := []string{"refresh token", "revoke uid Bearer access"}; !slices.Equal(f.calls, want) {
		t.Errorf("calls = %q, want %q", f.calls, want)
	}
	if c, err := store.Load("default"); c != nil || err != nil {
		t.Errorf("default = %+v, %v; want it gone", c, err)
	}
	if got := refreshToken(t, store, "test"); got != "test-token" {
		t.Errorf("the other account holds %q", got)
	}

	// Again: there is nothing to do, and nothing is sent.
	f.calls = nil
	if exit := runLogout(nil); exit != 0 || len(f.calls) != 0 {
		t.Errorf("exit = %d, calls = %q", exit, f.calls)
	}
}

func TestLogout_ExpiredSessionIsDeleted(t *testing.T) {
	f := &fakeAPI{validRefresh: "another"}
	setup(t, f)
	store := credentials.Keyring{}
	save(t, store, "default", "uid", "token")

	stdout(t, func() {
		if exit := runLogout(nil); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if c, err := store.Load("default"); c != nil || err != nil {
		t.Errorf("default = %+v, %v; want it gone", c, err)
	}
}

func TestLogout_KeepsTheSessionWhenProtonFails(t *testing.T) {
	store := credentials.Keyring{}
	for name, c := range map[string]struct {
		break_ func(*fakeAPI)
		token  string // what the account holds afterwards
	}{
		"unreachable":  {func(*fakeAPI) { d.apiBase = "http://127.0.0.1:1" }, "token"},
		"revoke fails": {func(f *fakeAPI) { f.failRevoke = true }, "rotated"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeAPI{validRefresh: "token"}
			setup(t, f)
			save(t, store, "default", "uid", "token")
			c.break_(f)
			if exit := runLogout(nil); exit != 1 {
				t.Errorf("exit = %d, want 1", exit)
			}
			if got := refreshToken(t, store, "default"); got != c.token {
				t.Errorf("the account holds %q, want %q", got, c.token)
			}
		})
	}
}

func TestLogout_RefusesAnAccessToken(t *testing.T) {
	f := &fakeAPI{validRefresh: "token"}
	setup(t, f)
	save(t, credentials.Keyring{}, "default", "uid", "token")
	t.Setenv("PROTON_ACCESS_TOKEN", "x")
	if exit := runLogout(nil); exit != 1 || len(f.calls) != 0 {
		t.Errorf("exit = %d, calls = %q", exit, f.calls)
	}
}
