// Package backup writes the backup every sync, copy and delete makes of a
// side before changing it:
//
//	<backup folder>/<local|proton>/<utc time>/<name>.sieve …
//	<backup folder>/<local|proton>/<utc time>/event.json
//	<backup folder>/<local|proton>/<utc time>/filters.json
//
// The folder holds that side's filters from before the change, with their
// status and order in filters.json, so copying a backup back keeps a disabled
// filter disabled. event.json
// says what ran and what it changed, so a backup can be restored, or shown
// in a history, later.
package backup

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/johnforeland/proton-filter-cli/pkg/diff"
	"github.com/johnforeland/proton-filter-cli/pkg/sieve"
)

// Change is one filter a command changed on the backed-up side.
type Change struct {
	Name      string   `json:"name"`
	Action    string   `json:"action"` // create, update, delete or rename
	RenamedTo string   `json:"renamed_to,omitempty"`
	Status    string   `json:"status,omitempty"` // enable or disable
	Diff      []string `json:"diff"`             // git style; + only in the local file, - only on Proton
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

// Write saves scripts (name → script), the state if there is one and the
// event to dir, stamped with at, then removes the oldest backups beyond the
// number kept.
func Write(dir string, kept int, scripts map[string]string, state *sieve.State, ev Event, at time.Time) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for name, script := range scripts {
		file, err := sieve.FileName(name)
		if err != nil {
			file = url.PathEscape(name) + ".sieve"
		}
		if err := os.WriteFile(filepath.Join(dir, file), []byte(script), 0o600); err != nil {
			return err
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

	entries, err := os.ReadDir(filepath.Dir(dir))
	if err != nil {
		return err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	for len(names) > max(kept, 1) {
		if err := os.RemoveAll(filepath.Join(filepath.Dir(dir), names[0])); err != nil {
			return err
		}
		names = names[1:]
	}
	return nil
}

// stamp is the layout of a backup folder's name.
const stamp = "20060102T150405Z"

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
			at, err := time.Parse(stamp, e.Name())
			if !e.IsDir() || err != nil {
				continue
			}
			ent := Entry{Side: side, Name: e.Name(), Dir: filepath.Join(backupDir, side, e.Name()), At: at}
			if data, err := os.ReadFile(filepath.Join(ent.Dir, "event.json")); err == nil {
				_ = json.Unmarshal(data, &ent.Event)
			}
			out = append(out, ent)
		}
	}
	slices.SortStableFunc(out, func(a, b Entry) int { return b.At.Compare(a.At) })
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
