// Package backup writes the backup every sync, copy and delete makes of a
// side before changing it:
//
//	<backup folder>/<local|proton>/<utc time>/<name>.sieve …
//	<backup folder>/<local|proton>/<utc time>/event.json
//	<backup folder>/<local|proton>/<utc time>/filters.json
//
// A second backup made within the same second gets "-02" after the time, and
// so on. Other folders there are left alone.
//
// The folder holds that side's filters from before the change, with their
// status and order in filters.json, so copying a backup back keeps a disabled
// filter disabled. event.json
// says what ran and what it changed, so a backup can be restored, or shown
// in a history, later.
package backup

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/johnforeland/proton-filter-cli/pkg/diff"
	"github.com/johnforeland/proton-filter-cli/pkg/sieve"
)

// Change is one filter a command changed on the backed-up side.
type Change struct {
	Name   string   `json:"name"`
	Action string   `json:"action"`           // create, update or delete
	Status string   `json:"status,omitempty"` // enable or disable
	Diff   []string `json:"diff"`             // git style; + only in the local file, - only on Proton
}

// Event is what event.json holds.
type Event struct {
	Event      string   `json:"event"` // sync, copy, delete or restore
	Time       string   `json:"time"`  // UTC, RFC 3339
	Profile    string   `json:"profile"`
	Side       string   `json:"side"`           // the side that changes: local or proton
	From       string   `json:"from,omitempty"` // sync and copy: where filters come from
	To         string   `json:"to,omitempty"`
	FiltersDir string   `json:"filters_dir"`
	Changes    []Change `json:"changes"`
	Order      []string `json:"order,omitempty"` // the new order, if it changes
	// Files maps a .sieve file of the backup to its filter's name, where they
	// differ because another filter already had the file name.
	Files map[string]string `json:"files,omitempty"`
}

// NewChange records one change; local and remote are the scripts on each
// side before it ("" when missing).
func NewChange(name, action, local, remote string) Change {
	return Change{Name: name, Action: action, Diff: diff.Unified(name, local, remote)}
}

// Dir is where a backup of side ("proton" or "local") made at the given time
// goes, under the backup folder.
func Dir(backupDir, side string, at time.Time) string {
	return filepath.Join(backupDir, side, at.UTC().Format(stamp))
}

// Write saves scripts (name → script), the state if there is one and the event
// in a new folder at dir, or beside it when dir already holds a backup,
// stamped with at. It then
// removes the oldest backups beyond the number kept, and returns the folder
// written.
func Write(dir string, kept int, scripts map[string]string, state *sieve.State, ev Event, at time.Time) (string, error) {
	dir, err := create(dir)
	if err != nil {
		return "", err
	}
	if err := fill(dir, scripts, state, ev, at); err != nil {
		return "", err
	}
	return dir, prune(filepath.Dir(dir), kept)
}

// create makes a folder that didn't exist before: dir, or else numbered after
// the last backup of the same second (dir-02, dir-03…). A number freed by
// pruning isn't used again, so names stay in the order they were made.
func create(dir string) (string, error) {
	parent, base := filepath.Dir(dir), filepath.Base(dir)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return "", err
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		return "", err
	}
	last := 0
	for _, e := range entries {
		if _, ok := stampTime(e.Name()); !ok {
			continue
		}
		name, suffix, numbered := strings.Cut(e.Name(), "-")
		switch {
		case name != base:
		case !numbered:
			last = max(last, 1)
		default:
			n, _ := strconv.Atoi(suffix)
			last = max(last, n)
		}
	}
	if last >= 99 {
		return "", fmt.Errorf("too many backups in one second in %s", parent)
	}
	if last > 0 {
		dir = fmt.Sprintf("%s-%02d", dir, last+1)
	}
	return dir, os.Mkdir(dir, 0o700)
}

// fill writes the filters and event.json into the folder of one backup.
func fill(dir string, scripts map[string]string, state *sieve.State, ev Event, at time.Time) error {
	// Names that differ only in case are one file on some systems, and a
	// backup may be copied to one, so no two files differ only in case.
	taken := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(scripts)) {
		file, err := writeNew(dir, name, scripts[name], taken)
		if err != nil {
			return err
		}
		if plain, err := sieve.FileName(name); err == nil && file != plain {
			if ev.Files == nil {
				ev.Files = map[string]string{}
			}
			ev.Files[file] = name
		}
	}
	if state != nil {
		if err := state.Save(dir); err != nil {
			return err
		}
	}
	ev.Time = at.UTC().Format(time.RFC3339)
	if ev.Changes == nil {
		ev.Changes = []Change{}
	}
	data, err := json.MarshalIndent(ev, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "event.json"), append(data, '\n'), 0o600); err != nil {
		return err
	}

	return nil
}

// writeNew writes one filter's script to a file of its own in dir, numbered
// "~2" and on when the name is taken, and returns the file's name.
func writeNew(dir, name, script string, taken map[string]bool) (string, error) {
	base := name
	if _, err := sieve.FileName(name); err != nil {
		base = url.PathEscape(name)
	}
	for n := 1; ; n++ {
		file := base + ".sieve"
		if n > 1 {
			file = fmt.Sprintf("%s~%d.sieve", base, n)
		}
		if taken[strings.ToLower(file)] {
			continue
		}
		taken[strings.ToLower(file)] = true
		f, err := os.OpenFile(filepath.Join(dir, file), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.WriteString(script)
		return file, errors.Join(err, f.Close())
	}
}

// prune removes the oldest backups in a side's folder, keeping at least one.
func prune(sideDir string, kept int) error {
	entries, err := os.ReadDir(sideDir)
	if err != nil {
		return err
	}
	var names []string
	for _, e := range entries {
		if _, ok := stampTime(e.Name()); ok && e.IsDir() {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	for len(names) > max(kept, 1) {
		if err := os.RemoveAll(filepath.Join(sideDir, names[0])); err != nil {
			return err
		}
		names = names[1:]
	}
	return nil
}

// stamp is the layout of a backup folder's name.
const stamp = "20060102T150405Z"

// stampTime reads the time from a backup folder's name; ok is false for any
// other folder.
func stampTime(name string) (at time.Time, ok bool) {
	base, n, numbered := strings.Cut(name, "-")
	if _, err := strconv.Atoi(n); numbered && (len(n) != 2 || err != nil) {
		return time.Time{}, false
	}
	at, err := time.Parse(stamp, base)
	return at, err == nil
}

// Entry is one backup found on disk.
type Entry struct {
	Side  string    // local or proton
	Name  string    // the folder's name, such as 20261220T201100Z
	Dir   string    // the folder
	At    time.Time // from Name, in UTC
	Event Event     // from event.json; zero when it is missing
}

// List finds the backups of the given sides under backupDir, newest first.
// A side with no backups, or no folder at all, adds nothing.
func List(backupDir string, sides ...string) ([]Entry, error) {
	var out []Entry
	for _, side := range sides {
		entries, err := os.ReadDir(filepath.Join(backupDir, side))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			at, ok := stampTime(e.Name())
			if !e.IsDir() || !ok {
				continue
			}
			ent := Entry{Side: side, Name: e.Name(), Dir: filepath.Join(backupDir, side, e.Name()), At: at}
			if data, err := os.ReadFile(filepath.Join(ent.Dir, "event.json")); err == nil {
				_ = json.Unmarshal(data, &ent.Event)
			}
			out = append(out, ent)
		}
	}
	slices.SortStableFunc(out, func(a, b Entry) int {
		return cmp.Or(b.At.Compare(a.At), cmp.Compare(b.Name, a.Name))
	})
	return out, nil
}

// Load reads the filters a backup holds, by name. Write escaped the names
// that can't be file names; those come back as they were.
func Load(dir string) (map[string]string, error) {
	files, err := sieve.LoadDir(dir)
	if err != nil {
		return nil, err
	}
	scripts := make(map[string]string, len(files))
	for name, script := range files {
		if orig, err := url.PathUnescape(name); err == nil && orig != name {
			if _, bad := sieve.FileName(orig); bad != nil {
				name = orig
			}
		}
		scripts[name] = script
	}
	return scripts, nil
}
