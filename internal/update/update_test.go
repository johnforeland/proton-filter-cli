package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		cur, lat string
		want     bool
	}{
		{"1.7.0", "v1.8.0", true},
		{"v1.7.0", "v1.7.0", false},
		{"v1.7.1", "v1.7.0", false},
		{"v1.9.0", "v1.10.0", true},
		{"v2.0.0", "v1.99.0", false},
	} {
		got, err := Newer(c.cur, c.lat)
		if err != nil || got != c.want {
			t.Errorf("Newer(%q, %q) = %v, %v; want %v", c.cur, c.lat, got, err, c.want)
		}
	}
	if _, err := Newer("dev", "v1.0.0"); err == nil {
		t.Error("a dev build should not compare")
	}
}

func TestManager(t *testing.T) {
	for exe, want := range map[string]string{
		"/opt/homebrew/Cellar/proton-filter/1.7.0/bin/proton-filter": "brew",
		"/home/me/go/bin/proton-filter":                              "go",
		"/home/me/.local/bin/proton-filter":                          "",
	} {
		if got := Manager(exe, "/home/me/go"); got != want {
			t.Errorf("Manager(%q) = %q, want %q", exe, got, want)
		}
	}
}

func archiveOf(t *testing.T, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for _, f := range []struct{ name, body string }{{"LICENSE", "mit"}, {"proton-filter", content}} {
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0o755, Size: int64(len(f.body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte(f.body))
	}
	_ = tw.Close()
	_ = zw.Close()
	return buf.Bytes()
}

// releaseServer serves one release; sum overrides the archive's checksum.
func releaseServer(t *testing.T, goos, goarch string, archive []byte, sum string) *httptest.Server {
	t.Helper()
	if sum == "" {
		s := sha256.Sum256(archive)
		sum = hex.EncodeToString(s[:])
	}
	name := fmt.Sprintf("proton-filter-cli_1.8.0_%s_%s.tar.gz", goos, goarch)
	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/repos/"+Repo+"/releases/latest", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"tag_name":"v1.8.0","assets":[{"name":%q,"browser_download_url":%q},{"name":"proton-filter-cli_1.8.0_checksums.txt","browser_download_url":%q}]}`,
			name, srv.URL+"/a", srv.URL+"/sums")
	})
	mux.HandleFunc("/a", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(archive) })
	mux.HandleFunc("/sums", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "%s  %s\n%s  other.tar.gz\n", sum, name, "00")
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestInstall(t *testing.T) {
	srv := releaseServer(t, "linux", "arm64", archiveOf(t, "new binary"), "")
	rel, err := Latest(srv.Client(), srv.URL)
	if err != nil || rel.Tag != "v1.8.0" {
		t.Fatalf("Latest = %+v, %v", rel, err)
	}
	exe := filepath.Join(t.TempDir(), "proton-filter")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Install(srv.Client(), rel, "linux", "arm64", exe); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(exe); string(got) != "new binary" {
		t.Errorf("binary = %q", got)
	}
	if err := Install(srv.Client(), rel, "darwin", "amd64", exe); err == nil {
		t.Error("a missing build should fail")
	}
}

func TestInstall_ChecksumMismatchChangesNothing(t *testing.T) {
	srv := releaseServer(t, "linux", "amd64", archiveOf(t, "new binary"), "deadbeef")
	rel, err := Latest(srv.Client(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "proton-filter")
	_ = os.WriteFile(exe, []byte("old"), 0o755)
	if err := Install(srv.Client(), rel, "linux", "amd64", exe); err == nil {
		t.Fatal("a wrong checksum should fail")
	}
	if got, _ := os.ReadFile(exe); string(got) != "old" {
		t.Errorf("binary changed to %q", got)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("leftover files: %v", entries)
	}
}
