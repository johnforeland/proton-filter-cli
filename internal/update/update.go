// Package update finds the newest release on GitHub and replaces the running
// binary with it.
package update

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Repo is where releases are published.
const Repo = "johnforeland/proton-filter-cli"

// DefaultAPIBase is GitHub's API address.
const DefaultAPIBase = "https://api.github.com"

// binary is the executable inside every archive.
const binary = "proton-filter"

// maxDownload caps what is read from the network.
const maxDownload = 200 << 20

// Release is a published version and where its files are.
type Release struct {
	Tag    string // such as v1.8.0
	assets map[string]string
}

// Version is the tag without its v.
func (r Release) Version() string { return strings.TrimPrefix(r.Tag, "v") }

func (r Release) archive(goos, goarch string) string {
	return fmt.Sprintf("proton-filter-cli_%s_%s_%s.tar.gz", r.Version(), goos, goarch)
}

func (r Release) checksums() string {
	return fmt.Sprintf("proton-filter-cli_%s_checksums.txt", r.Version())
}

// Latest asks GitHub for the newest release.
func Latest(c *http.Client, apiBase string) (Release, error) {
	req, err := http.NewRequest(http.MethodGet, apiBase+"/repos/"+Repo+"/releases/latest", nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := c.Do(req)
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	var body struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&body); err != nil {
		return Release{}, err
	}
	if body.Tag == "" {
		return Release{}, errors.New("no release found")
	}
	r := Release{Tag: body.Tag, assets: map[string]string{}}
	for _, a := range body.Assets {
		r.assets[a.Name] = a.URL
	}
	return r, nil
}

// parse reads v1.2.3 (or 1.2.3) as numbers.
func parse(v string) ([3]int, error) {
	var out [3]int
	parts := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if len(parts) != 3 {
		return out, fmt.Errorf("%q is not a release version", v)
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return out, fmt.Errorf("%q is not a release version", v)
		}
		out[i] = n
	}
	return out, nil
}

// Newer reports whether latest is a later release than current. A current
// that isn't a release version (a build from a checkout) is an error.
func Newer(current, latest string) (bool, error) {
	cur, err := parse(current)
	if err != nil {
		return false, err
	}
	lat, err := parse(latest)
	if err != nil {
		return false, err
	}
	for i := range cur {
		if lat[i] != cur[i] {
			return lat[i] > cur[i], nil
		}
	}
	return false, nil
}

// Manager says which tool installed the binary at exe when that tool should
// do the update: "brew", "go", or "" when the binary can replace itself.
func Manager(exe, gopath string) string {
	switch {
	case strings.Contains(exe, "/Cellar/") || strings.Contains(exe, "/Homebrew/"):
		return "brew"
	case gopath != "" && filepath.Dir(exe) == filepath.Join(gopath, "bin"):
		return "go"
	}
	return ""
}

func get(c *http.Client, url string) ([]byte, error) {
	resp, err := c.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %s", url, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDownload+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxDownload {
		return nil, errors.New("download is too large")
	}
	return data, nil
}

// Install downloads the release for goos and goarch, checks it against the
// release's checksums, and replaces the binary at exe with it.
func Install(c *http.Client, rel Release, goos, goarch, exe string) error {
	name := rel.archive(goos, goarch)
	archiveURL, ok := rel.assets[name]
	if !ok {
		return fmt.Errorf("%s has no build for %s/%s", rel.Tag, goos, goarch)
	}
	sumsURL, ok := rel.assets[rel.checksums()]
	if !ok {
		return fmt.Errorf("%s has no checksums", rel.Tag)
	}
	sums, err := get(c, sumsURL)
	if err != nil {
		return err
	}
	want := ""
	for _, line := range strings.Split(string(sums), "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[1] == name {
			want = f[0]
		}
	}
	if want == "" {
		return fmt.Errorf("no checksum for %s", name)
	}
	data, err := get(c, archiveURL)
	if err != nil {
		return err
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != want {
		return errors.New("the download doesn't match its checksum; nothing was changed")
	}
	return replace(exe, data)
}

// replace swaps the binary at exe for the one in the tar.gz archive, by
// writing it next to exe and renaming it over.
func replace(exe string, archive []byte) error {
	zr, err := gzip.NewReader(strings.NewReader(string(archive)))
	if err != nil {
		return err
	}
	tr := tar.NewReader(zr)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("no %s in the archive", binary)
		}
		if err != nil {
			return err
		}
		if filepath.Base(h.Name) != binary || h.Typeflag != tar.TypeReg {
			continue
		}
		tmp, err := os.CreateTemp(filepath.Dir(exe), ".proton-filter-update-*")
		if err != nil {
			return err
		}
		_, err = io.Copy(tmp, io.LimitReader(tr, maxDownload))
		if cerr := tmp.Close(); err == nil {
			err = cerr
		}
		if err == nil {
			err = os.Chmod(tmp.Name(), 0o755)
		}
		if err == nil {
			err = os.Rename(tmp.Name(), exe)
		}
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
		return err
	}
}
