package main

import (
	"net/http/httptest"
	"testing"

	"github.com/johnforeland/proton-filter-cli/v2/pkg/api"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/auth"
)

// The mock has to keep answering what pkg/api sends, or the demo breaks.
func TestMockServesTheAPIClient(t *testing.T) {
	s := &store{}
	s.add("seeded", "require [\"fileinto\"];\n", 1)
	srv := httptest.NewServer(s.handler())
	defer srv.Close()
	c := api.New(srv.URL, "demo-uid", "demo-access-1", nil)

	if err := c.ValidateSieve("require [];"); err != nil {
		t.Fatal(err)
	}
	made, err := c.CreateFilter("one", "x")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.UpdateFilter(made.ID, "one", "y", api.StatusEnabled); err != nil {
		t.Fatal(err)
	}
	list, err := c.ListFilters()
	if err != nil || len(list) != 2 || list[1].Sieve != "y" {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if err := c.ApplyFilters([]string{made.ID}, true); err != nil {
		t.Fatal(err)
	}
	if err := c.ApplyFilters([]string{"nope"}, false); err == nil {
		t.Fatal("an unknown filter was applied")
	}
	if err := c.SetFilterEnabled(made.ID, false); err != nil {
		t.Fatal(err)
	}
	off, err := c.CreateFilterWithStatus("off", "x", api.StatusDisabled)
	if err != nil || off.Status != api.StatusDisabled {
		t.Fatalf("created disabled: %+v, %v", off, err)
	}
	if err := c.SetFilterOrder([]string{off.ID, made.ID, list[0].ID}); err != nil {
		t.Fatal(err)
	}
	list, err = c.ListFilters()
	if err != nil || list[0].Name != "off" || list[1].Status != api.StatusDisabled {
		t.Fatalf("after disable and order: %+v, %v", list, err)
	}
	if err := c.DeleteFilter(off.ID); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteFilter(made.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ = c.ListFilters(); len(list) != 1 {
		t.Fatalf("after delete: %+v", list)
	}
	if _, err := api.New(srv.URL, "demo-uid", "bad", nil).ListFilters(); err == nil {
		t.Fatal("a bad token was accepted")
	}
}

// And what pkg/auth sends for a QR login.
func TestMockApprovesAQRLogin(t *testing.T) {
	srv := httptest.NewServer((&store{}).handler())
	defer srv.Close()

	shown := ""
	creds, err := auth.LoginWithQR(srv.URL, func(code string) error { shown = code; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if shown == "" || creds.UID != "demo-uid" || creds.RefreshToken == "" {
		t.Fatalf("shown %q, credentials %+v", shown, creds)
	}
	if name, err := auth.Username(srv.URL, creds.UID, creds.AccessToken); err != nil || name != "demo" {
		t.Fatalf("user name = %q, %v", name, err)
	}
}

// And what pkg/auth sends to sign out.
func TestMockRevokesASession(t *testing.T) {
	srv := httptest.NewServer((&store{}).handler())
	defer srv.Close()

	if err := auth.Revoke(srv.URL, "demo-uid", "demo-access-1"); err != nil {
		t.Fatal(err)
	}
}
