//go:build live

// Live test against a real Proton account. CI runs it on pull requests with
// the test account's short-lived access token:
//
//	PROTON_UID=... PROTON_ACCESS_TOKEN=... go test -tags live -run Live ./pkg/syncer/
//
// It only touches filters named with its own run prefix and deletes them at
// the end, so other filters on the account and concurrent runs are left alone.
package syncer

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/johnforeland/proton-filter-cli/pkg/api"
)

func TestLive_CreateUpdateDelete(t *testing.T) {
	uid, access := os.Getenv("PROTON_UID"), os.Getenv("PROTON_ACCESS_TOKEN")
	if uid == "" || access == "" {
		t.Skip("PROTON_UID and PROTON_ACCESS_TOKEN are not set")
	}
	client := api.New(api.DefaultAPIBase, uid, access, nil)

	run := os.Getenv("GITHUB_RUN_ID")
	if run == "" {
		run = fmt.Sprint(time.Now().Unix())
	}
	prefix := "ci-" + run + "-"
	name := prefix + "flag"
	t.Cleanup(func() { deletePrefixed(t, client, prefix) })

	script := func(subject string) string {
		return fmt.Sprintf("require [\"imap4flags\"];\n\nif header :contains \"subject\" %q {\n    addflag \"\\\\Seen\";\n}\n", subject)
	}

	// The account may hold other filters; only ours must change.
	step := func(label, subject string, want Action) {
		t.Helper()
		result, err := Sync(map[string]string{name: script(subject)}, client, Options{})
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		if len(result.Errors) > 0 {
			t.Fatalf("%s: %v", label, result.Errors)
		}
		for _, c := range result.Changes {
			if c.Name == name {
				if c.Action != want {
					t.Fatalf("%s: %s was %s, want %s", label, name, c.Action, want)
				}
			} else if c.Action != ActionUnmanaged {
				t.Fatalf("%s: touched another filter: %+v", label, c)
			}
		}
		server := find(t, client, name)
		if server == nil || server.Sieve != script(subject) {
			t.Fatalf("%s: server has %+v, want the new script", label, server)
		}
	}

	step("create", prefix+"one", ActionCreate)
	step("update", prefix+"two", ActionUpdate)
	step("unchanged", prefix+"two", ActionSkip)

	f := find(t, client, name)
	if err := client.DeleteFilter(f.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if find(t, client, name) != nil {
		t.Fatal("filter still exists after delete")
	}
}

func find(t *testing.T, client *api.Client, name string) *api.Filter {
	t.Helper()
	filters, err := client.ListFilters()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, f := range filters {
		if f.Name == name {
			return &f
		}
	}
	return nil
}

func deletePrefixed(t *testing.T, client *api.Client, prefix string) {
	filters, err := client.ListFilters()
	if err != nil {
		t.Errorf("cleanup: list: %v", err)
		return
	}
	for _, f := range filters {
		if strings.HasPrefix(f.Name, prefix) {
			if err := client.DeleteFilter(f.ID); err != nil {
				t.Errorf("cleanup: delete %s: %v", f.Name, err)
			}
		}
	}
}
