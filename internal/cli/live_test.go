//go:build live

// Live tests against a real Proton account, run by CI's Integration job:
//
//	PROTON_UID=... PROTON_ACCESS_TOKEN=... go test -tags live -run Live ./internal/cli/
//
// They use the access token, or log in with PROTON_USERNAME and
// PROTON_PASSWORD once if it has expired.
//
// The account must be one used only for tests: every test starts and ends by
// deleting every filter on it, because Proton's free plan allows one active
// filter. Tests run one after another.
package cli

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/johnforeland/proton-filter-cli/v2/pkg/api"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/auth"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/sieve"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/syncer"
)

// ---- session ----

var (
	liveOnce              sync.Once
	liveUID, liveAccess   string
	liveSkip, liveFailure string
)

// liveSession returns a working UID and access token, logging in at most once
// for the whole run.
func liveSession(t *testing.T) (uid, access string) {
	t.Helper()
	liveOnce.Do(func() {
		uid, access := os.Getenv("PROTON_UID"), os.Getenv("PROTON_ACCESS_TOKEN")
		if uid != "" && access != "" {
			if _, err := api.New(api.DefaultAPIBase, uid, access, nil).ListFilters(); err == nil {
				liveUID, liveAccess = uid, access
				return
			} else {
				t.Logf("access token failed (%v), logging in", err)
			}
		}
		username, password := os.Getenv("PROTON_USERNAME"), os.Getenv("PROTON_PASSWORD")
		if username == "" || password == "" {
			liveSkip = "no working PROTON_ACCESS_TOKEN, and PROTON_USERNAME and PROTON_PASSWORD are not set"
			return
		}
		creds, err := auth.Login(api.DefaultAPIBase, username, []byte(password))
		if err != nil {
			liveFailure = fmt.Sprintf("login: %v", err)
			return
		}
		liveUID, liveAccess = creds.UID, creds.AccessToken
	})
	if liveSkip != "" {
		t.Skip(liveSkip)
	}
	if liveFailure != "" {
		t.Fatal(liveFailure)
	}
	return liveUID, liveAccess
}

// ---- write guard ----

// writeGuard sits in front of every HTTP request. While writes are blocked it
// refuses, before anything is sent, every request except login, listing
// filters and Proton's script check.
type writeGuard struct {
	next http.RoundTripper

	mu      sync.Mutex
	blocked bool
	refused []string
}

func (g *writeGuard) RoundTrip(req *http.Request) (*http.Response, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	call := req.Method + " " + strings.TrimPrefix(req.URL.Path, "/api")
	if g.blocked && !slices.Contains([]string{
		"GET /mail/v4/filters",
		"PUT /mail/v4/filters/check",
		"POST /auth/v4/info",
		"POST /auth/v4",
	}, call) {
		g.refused = append(g.refused, call)
		return nil, fmt.Errorf("write guard: %s is not allowed during a dry run", call)
	}
	return g.next.RoundTrip(req)
}

// readOnly blocks writes while fn runs, and fails the test if anything tried.
func (g *writeGuard) readOnly(t *testing.T, fn func()) {
	t.Helper()
	g.mu.Lock()
	g.blocked, g.refused = true, nil
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		g.blocked = false
		refused := g.refused
		g.mu.Unlock()
		if len(refused) > 0 {
			t.Errorf("dry run tried to write: %v", refused)
		}
	}()
	fn()
}

// installGuard routes every HTTP client in this program, which all use the
// default transport, through a writeGuard.
func installGuard(t *testing.T) *writeGuard {
	t.Helper()
	g := &writeGuard{next: http.DefaultTransport}
	http.DefaultTransport = g
	t.Cleanup(func() { http.DefaultTransport = g.next })
	return g
}

// ---- helpers ----

type live struct {
	t      *testing.T
	parent *testing.T
	client *api.Client
	guard  *writeGuard
	prefix string
}

func newLive(t *testing.T) *live {
	t.Helper()
	uid, access := liveSession(t)
	l := &live{t: t, parent: t, guard: installGuard(t), client: api.New(api.DefaultAPIBase, uid, access, nil)}

	// Backups go to a temporary folder.
	saved := d.cwd
	cwd := t.TempDir()
	d.cwd = func() (string, error) { return cwd, nil }
	t.Cleanup(func() { d.cwd = saved })

	// runSync uses only this access token: no session is read or saved.
	t.Setenv("PROTON_CREDENTIALS_FILE", "")
	t.Setenv("PROTON_UID", uid)
	t.Setenv("PROTON_ACCESS_TOKEN", access)

	run := os.Getenv("GITHUB_RUN_ID")
	if run == "" {
		run = fmt.Sprint(time.Now().Unix())
	}
	l.prefix = "ci-" + run + "-"

	l.deleteAll()
	t.Cleanup(func() {
		l.t = t
		l.deleteAll()
	})
	return l
}

func script(subject string) string {
	return fmt.Sprintf("require [\"imap4flags\"];\n\nif header :contains \"subject\" %q {\n    addflag \"\\\\Seen\";\n}\n", subject)
}

const brokenScript = "if header :contains {"

func (l *live) snapshot() []api.Filter {
	l.t.Helper()
	filters, err := l.client.ListFilters()
	if err != nil {
		l.t.Fatalf("list: %v", err)
	}
	slices.SortFunc(filters, func(a, b api.Filter) int { return strings.Compare(a.ID, b.ID) })
	return filters
}

func (l *live) find(name string) *api.Filter {
	l.t.Helper()
	for _, f := range l.snapshot() {
		if f.Name == name {
			return &f
		}
	}
	return nil
}

func (l *live) deleteAll() {
	l.t.Helper()
	for _, f := range l.snapshot() {
		if err := l.client.DeleteFilter(f.ID); err != nil {
			l.t.Fatalf("delete %s: %v", f.Name, err)
		}
	}
}

func (l *live) create(name, sieve string) api.Filter {
	l.t.Helper()
	f, err := l.client.CreateFilter(name, sieve)
	if err != nil {
		l.t.Fatalf("create %s: %v", name, err)
	}
	return *f
}

// writeDir writes one .sieve file per entry and returns the folder.
func (l *live) writeDir(files map[string]string) string {
	l.t.Helper()
	dir := l.t.TempDir()
	for name, sieve := range files {
		if err := os.WriteFile(filepath.Join(dir, name+".sieve"), []byte(sieve), 0o600); err != nil {
			l.t.Fatal(err)
		}
	}
	return dir
}

type planned struct {
	Action syncer.Action
	Name   string
}

// ---- tests ----

// TestLive_DryRunNeverWrites sets up each situation sync can meet, then checks
// that a dry run plans the right change, sends no write request, and leaves
// every filter on the account exactly as it was. Each situation is tried
// through the sync library and through the 'sync --dry-run' command.
func TestLive_DryRunNeverWrites(t *testing.T) {
	l := newLive(t)
	a, b := l.prefix+"a", l.prefix+"b"

	scenarios := []struct {
		name   string
		server map[string]string // filters on the account first
		local  map[string]string // .sieve files
		delete bool
		want   []planned // nil: the sync must fail
	}{
		{name: "create", local: map[string]string{a: script("one")},
			want: []planned{{syncer.ActionCreate, a}}},
		{name: "update", server: map[string]string{a: script("one")}, local: map[string]string{a: script("two")},
			want: []planned{{syncer.ActionUpdate, a}}},
		{name: "unchanged", server: map[string]string{a: script("one")}, local: map[string]string{a: script("one")},
			want: []planned{{syncer.ActionSkip, a}}},
		{name: "unmanaged is kept", server: map[string]string{a: script("one")}, local: map[string]string{b: script("one")},
			want: []planned{{syncer.ActionCreate, b}, {syncer.ActionUnmanaged, a}}},
		{name: "--delete", server: map[string]string{a: script("one")}, local: map[string]string{b: script("one")}, delete: true,
			want: []planned{{syncer.ActionCreate, b}, {syncer.ActionDelete, a}}},
		{name: "broken script", server: map[string]string{a: script("one")}, local: map[string]string{a: brokenScript}},
	}
	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			l.t = t
			defer func() { l.t = l.parent }()
			l.deleteAll()
			for name, sieve := range sc.server {
				l.create(name, sieve)
			}
			before := l.snapshot()

			l.guard.readOnly(t, func() {
				result, err := syncer.Sync(sc.local, l.client, syncer.Options{DryRun: true, Delete: sc.delete})
				switch {
				case sc.want == nil && err == nil:
					t.Error("library: the dry run accepted a broken script")
				case sc.want != nil && err != nil:
					t.Errorf("library: %v", err)
				case sc.want != nil:
					var got []planned
					for _, c := range result.Changes {
						got = append(got, planned{c.Action, c.Name})
					}
					if !slices.Equal(got, sc.want) {
						t.Errorf("library: planned %v, want %v", got, sc.want)
					}
				}

				// The command always deletes; a dry run must still write nothing.
				args := []string{"--to", "proton", "--dry-run", "--filters-dir", l.writeDir(sc.local)}
				if sc.want == nil {
					// The offline check would stop it before Proton sees it.
					args = append(args, "--skip-lint")
				}
				wantExit := 0
				if sc.want == nil {
					wantExit = 1
				}
				if exit := runSync(args); exit != wantExit {
					t.Errorf("command: sync %v exited %d, want %d", args, exit, wantExit)
				}
			})

			if after := l.snapshot(); !slices.Equal(before, after) {
				t.Errorf("the account changed during the dry run\nbefore: %+v\nafter:  %+v", before, after)
			}
		})
	}
}

// TestLive_FilterLifecycle creates, updates and deletes a filter for real.
func TestLive_FilterLifecycle(t *testing.T) {
	l := newLive(t)
	name := l.prefix + "lifecycle"

	apply := func(step string, local map[string]string, opts syncer.Options) *syncer.Result {
		t.Helper()
		result, err := syncer.Sync(local, l.client, opts)
		if err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		if len(result.Errors) > 0 {
			t.Fatalf("%s: %v", step, result.Errors)
		}
		return result
	}
	expect := func(step string, result *syncer.Result, want syncer.Action) {
		t.Helper()
		if len(result.Changes) != 1 || result.Changes[0].Name != name || result.Changes[0].Action != want {
			t.Fatalf("%s: changes = %+v, want one %s of %s", step, result.Changes, want, name)
		}
	}
	onServer := func(step, wantScript string) api.Filter {
		t.Helper()
		f := l.find(name)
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

	expect("create", apply("create", map[string]string{name: script("one")}, syncer.Options{}), syncer.ActionCreate)
	created := onServer("create", script("one"))

	expect("update", apply("update", map[string]string{name: script("two")}, syncer.Options{}), syncer.ActionUpdate)
	if updated := onServer("update", script("two")); updated.ID != created.ID {
		t.Fatalf("update: ID changed from %s to %s", created.ID, updated.ID)
	}

	expect("unchanged", apply("unchanged", map[string]string{name: script("two")}, syncer.Options{}), syncer.ActionSkip)

	if _, err := syncer.Sync(map[string]string{name: brokenScript}, l.client, syncer.Options{}); err == nil {
		t.Fatal("broken script: no error")
	}
	onServer("broken script", script("two"))

	expect("unmanaged", apply("unmanaged", map[string]string{}, syncer.Options{}), syncer.ActionUnmanaged)
	onServer("unmanaged", script("two"))

	// Status and order from filters.json.
	scripts := map[string]string{name: script("two")}
	apply("disable", scripts, syncer.Options{State: &sieve.State{Disabled: []string{name}}})
	if f := l.find(name); f == nil || f.Status != api.StatusDisabled {
		t.Fatalf("disable: %+v", f)
	}
	second := l.prefix + "second"
	both := map[string]string{name: script("two"), second: script("one")}
	// Both stay disabled, so this works on a plan with one active filter.
	apply("order", both, syncer.Options{State: &sieve.State{Order: []string{second, name}, Disabled: []string{name, second}}})
	filters := syncer.InOrder(l.snapshot())
	if len(filters) != 2 || filters[0].Name != second || filters[1].Name != name {
		t.Fatalf("order: %+v", filters)
	}
	for _, f := range filters {
		if f.Status != api.StatusDisabled {
			t.Fatalf("created or ordered, %s is enabled", f.Name)
		}
	}

	// An update leaves a disabled filter disabled.
	both[second] = script("three")
	apply("update disabled", both, syncer.Options{})
	if f := l.find(second); f == nil || f.Status != api.StatusDisabled || f.Sieve != script("three") {
		t.Fatalf("update disabled: %+v", f)
	}

	// A rename keeps the filter's ID and status.
	renamed := l.prefix + "renamed"
	if exit := runRename([]string{second, renamed, "--no-confirm", "--filters-dir", l.writeDir(nil)}); exit != 0 {
		t.Fatalf("rename exited %d", exit)
	}
	if f := l.find(renamed); f == nil || f.ID != filters[0].ID || f.Status != api.StatusDisabled {
		t.Fatalf("rename: %+v", f)
	}

	// The sync command removes a filter that has no local file. This is a
	// rename on a free plan: the delete must free the only slot before the
	// create.
	other := l.prefix + "other"
	if exit := runSync([]string{"--to", "proton", "--no-confirm", "--filters-dir", l.writeDir(map[string]string{other: script("one")})}); exit != 0 {
		t.Fatalf("sync cloud --no-confirm exited %d", exit)
	}
	if l.find(name) != nil {
		t.Fatal("sync: the filter with no local file is still on the server")
	}
	if l.find(other) == nil {
		t.Fatal("sync: the local filter was not created")
	}
}
