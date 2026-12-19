//go:build live

// Live test against a real Proton account. CI runs it on pull requests with
// the test account's short-lived access token:
//
//	PROTON_UID=... PROTON_ACCESS_TOKEN=... go test -tags live -run Live ./pkg/syncer/
//
// The account must be one used only for tests: the test starts by deleting
// every filter on it, because Proton's free plan allows one active filter.
package syncer

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/johnforeland/proton-filter-cli/pkg/api"
)

func TestLive_FilterLifecycle(t *testing.T) {
	uid, access := os.Getenv("PROTON_UID"), os.Getenv("PROTON_ACCESS_TOKEN")
	if uid == "" || access == "" {
		t.Skip("PROTON_UID and PROTON_ACCESS_TOKEN are not set")
	}
	client := api.New(api.DefaultAPIBase, uid, access, nil)

	run := os.Getenv("GITHUB_RUN_ID")
	if run == "" {
		run = fmt.Sprint(time.Now().Unix())
	}
	name := "ci-" + run
	script := func(subject string) string {
		return fmt.Sprintf("require [\"imap4flags\"];\n\nif header :contains \"subject\" %q {\n    addflag \"\\\\Seen\";\n}\n", subject)
	}

	// 1. Start from an empty account, and leave it empty.
	deleteAll(t, client)
	t.Cleanup(func() { deleteAll(t, client) })

	sync := func(step string, local map[string]string, opts Options) *Result {
		t.Helper()
		result, err := Sync(local, client, opts)
		if err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		if len(result.Errors) > 0 {
			t.Fatalf("%s: %v", step, result.Errors)
		}
		return result
	}
	expect := func(step string, result *Result, want Action) {
		t.Helper()
		if len(result.Changes) != 1 || result.Changes[0].Name != name || result.Changes[0].Action != want {
			t.Fatalf("%s: changes = %+v, want one %s of %s", step, result.Changes, want, name)
		}
	}
	onServer := func(step, wantScript string) api.Filter {
		t.Helper()
		f := find(t, client, name)
		if f == nil {
			t.Fatalf("%s: %s is not on the server", step, name)
		}
		if f.Sieve != wantScript {
			t.Fatalf("%s: server script =\n%s\nwant\n%s", step, f.Sieve, wantScript)
		}
		if f.Status != api.StatusEnabled {
			t.Fatalf("%s: status = %d, want enabled", step, f.Status)
		}
		return *f
	}

	// 2. A dry run plans the create and changes nothing.
	expect("dry run", sync("dry run", map[string]string{name: script("one")}, Options{DryRun: true}), ActionCreate)
	if find(t, client, name) != nil {
		t.Fatal("dry run: created the filter")
	}

	// 3. Create.
	expect("create", sync("create", map[string]string{name: script("one")}, Options{}), ActionCreate)
	created := onServer("create", script("one"))

	// 4. Update keeps the same filter.
	expect("update", sync("update", map[string]string{name: script("two")}, Options{}), ActionUpdate)
	if updated := onServer("update", script("two")); updated.ID != created.ID {
		t.Fatalf("update: ID changed from %s to %s", created.ID, updated.ID)
	}

	// 5. Unchanged.
	expect("unchanged", sync("unchanged", map[string]string{name: script("two")}, Options{}), ActionSkip)

	// 6. Proton rejects a broken script before anything changes.
	if _, err := Sync(map[string]string{name: "if header :contains {"}, client, Options{}); err == nil {
		t.Fatal("invalid script: no error")
	}
	onServer("invalid script", script("two"))

	// 7. Without --delete, a filter with no local file is kept.
	expect("unmanaged", sync("unmanaged", map[string]string{}, Options{}), ActionUnmanaged)
	onServer("unmanaged", script("two"))

	// 8. Delete.
	if err := client.DeleteFilter(created.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if find(t, client, name) != nil {
		t.Fatal("delete: filter is still on the server")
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

func deleteAll(t *testing.T, client *api.Client) {
	t.Helper()
	filters, err := client.ListFilters()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, f := range filters {
		if err := client.DeleteFilter(f.ID); err != nil {
			t.Fatalf("delete %s: %v", f.Name, err)
		}
	}
}
