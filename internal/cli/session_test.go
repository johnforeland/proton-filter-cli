package cli

import (
	"errors"
	"slices"
	"testing"

	"github.com/johnforeland/proton-filter-cli/v2/pkg/auth"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/credentials"
)

// Another run of the program may have rotated the token since it was read.
func TestRotate_UsesTheStoredToken(t *testing.T) {
	f := &fakeAPI{validRefresh: "newer"}
	setup(t, f)
	store := credentials.Keyring{}
	save(t, store, "default", "uid", "newer")
	if _, err := rotate(store, "default", "uid"); err != nil {
		t.Fatal(err)
	}
	if got := refreshToken(t, store, "default"); got != "rotated" {
		t.Errorf("stored %q", got)
	}
}

// A login or logout in between means the session isn't this one any more.
func TestRotate_StopsWhenTheSessionChanged(t *testing.T) {
	f := &fakeAPI{validRefresh: "token"}
	setup(t, f)
	store := credentials.Keyring{}
	if _, err := rotate(store, "default", "uid"); err == nil {
		t.Error("rotated with no session")
	}
	save(t, store, "default", "other", "token")
	if _, err := rotate(store, "default", "uid"); err == nil {
		t.Error("rotated another session")
	}
	if len(f.calls) != 0 || refreshToken(t, store, "default") != "token" {
		t.Errorf("calls = %q", f.calls)
	}
}

// qrSignsIn makes a QR login succeed at once.
func qrSignsIn(t *testing.T) {
	t.Helper()
	old := d.loginWithQR
	t.Cleanup(func() { d.loginWithQR = old })
	d.loginWithQR = func(string, auth.ShowCodeFunc) (*auth.Credentials, error) {
		return &auth.Credentials{UID: "new-uid", AccessToken: "new-access", RefreshToken: "new-refresh"}, nil
	}
}

func TestLogin_EndsTheSessionItReplaces(t *testing.T) {
	f := &fakeAPI{validRefresh: "token"}
	setup(t, f)
	qrSignsIn(t)
	store := credentials.Keyring{}
	save(t, store, "default", "uid", "token")
	if exit := runLogin(nil); exit != 0 {
		t.Fatalf("exit = %d", exit)
	}
	if want := []string{"refresh token", "revoke uid Bearer access"}; !slices.Equal(f.calls, want) {
		t.Errorf("calls = %q, want %q", f.calls, want)
	}
	if got := refreshToken(t, store, "default"); got != "new-refresh" {
		t.Errorf("stored %q", got)
	}
}

type readOnlyStore struct{ credentials.Keyring }

func (readOnlyStore) Save(string, *credentials.Credentials) error { return errors.New("read only") }

func TestLogin_EndsASessionItCannotSave(t *testing.T) {
	f := &fakeAPI{}
	setup(t, f)
	qrSignsIn(t)
	d.newKeyring = func() credentials.Store { return readOnlyStore{} }
	if exit := runLogin(nil); exit != 1 {
		t.Fatalf("exit = %d, want 1", exit)
	}
	if want := []string{"revoke new-uid Bearer new-access"}; !slices.Equal(f.calls, want) {
		t.Errorf("calls = %q, want %q", f.calls, want)
	}
}
