package cli

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/johnforeland/proton-filter-cli/v2/internal/update"
)

// githubServer answers for GitHub's latest-release endpoint with no files.
func githubServer(t *testing.T, tag string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/"+update.Repo+"/releases/latest", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"tag_name":%q,"assets":[]}`, tag)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	d.githubBase = srv.URL
	d.httpClient = srv.Client()
	return srv
}

func TestVersion(t *testing.T) {
	setup(t, &fakeAPI{})
	d.version = "1.7.0"
	var exit int
	out := stdout(t, func() { exit = dispatch([]string{"--version"}) })
	if exit != 0 || strings.TrimSpace(out) != "1.7.0" {
		t.Errorf("--version: exit %d, printed %q", exit, out)
	}
}

func TestUpdate_DevBuildRefuses(t *testing.T) {
	setup(t, &fakeAPI{})
	d.version = "dev"
	githubServer(t, "v1.8.0")
	if exit := dispatch([]string{"update", "--check"}); exit != 1 {
		t.Errorf("exit = %d, want 1", exit)
	}
}

func TestUpdate_Check(t *testing.T) {
	setup(t, &fakeAPI{})
	githubServer(t, "v1.8.0")
	for version, want := range map[string]string{"1.7.0": "1.7.0 → v1.8.0", "1.8.0": "1.8.0 is up to date"} {
		d.version = version
		var exit int
		out := stdout(t, func() { exit = dispatch([]string{"update", "--check"}) })
		if exit != 0 || !strings.Contains(out, want) {
			t.Errorf("version %s: exit %d, printed %q, want %q", version, exit, out, want)
		}
	}
}

func TestUpdate_ManagedInstallsPrintTheirCommand(t *testing.T) {
	setup(t, &fakeAPI{})
	d.version = "1.7.0"
	githubServer(t, "v1.8.0")
	d.exePath = func() (string, error) { return "/opt/homebrew/Cellar/proton-filter/1.7.0/bin/proton-filter", nil }
	var exit int
	out := stdout(t, func() { exit = dispatch([]string{"update", "--no-confirm"}) })
	if exit != 0 || !strings.Contains(out, "brew upgrade proton-filter") {
		t.Errorf("exit %d, printed %q", exit, out)
	}
}

func TestUpdate_NeedsNoConfirmOutsideTerminal(t *testing.T) {
	setup(t, &fakeAPI{})
	d.version = "1.7.0"
	d.interactive = func() bool { return false }
	d.exePath = func() (string, error) { return "/home/me/.local/bin/proton-filter", nil }
	githubServer(t, "v1.8.0")
	if exit := dispatch([]string{"update"}); exit != 1 {
		t.Errorf("exit = %d, want 1", exit)
	}
}
