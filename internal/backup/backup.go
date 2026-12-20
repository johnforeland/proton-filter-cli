// Package backup writes the backup every sync, copy and delete makes of a
// side before changing it:
//
//	<backup folder>/<local|proton>/<utc time>/<name>.sieve …
//	<backup folder>/<local|proton>/<utc time>/event.json
//
// The folder holds that side's filters from before the change. event.json
// says what ran and what it changed, so a backup can be restored, or shown
// in a history, later.
package backup

import (
	"encoding/json"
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
	Name   string   `json:"name"`
	Action string   `json:"action"` // create, update or delete
	Diff   []string `json:"diff"`   // git style; + only in the local file, - only on Proton
}

// Event is what event.json holds.
type Event struct {
	Event      string   `json:"event"` // sync, copy or delete
	Time       string   `json:"time"`  // UTC, RFC 3339
	Profile    string   `json:"profile"`
	Side       string   `json:"side"`           // the side that changes: local or proton
	From       string   `json:"from,omitempty"` // sync and copy: where filters come from
	To         string   `json:"to,omitempty"`
	FiltersDir string   `json:"filters_dir"`
	Changes    []Change `json:"changes"`
}

// NewChange records one change; local and remote are the scripts on each
// side before it ("" when missing).
func NewChange(name, action, local, remote string) Change {
	return Change{Name: name, Action: action, Diff: diff.Unified(name, local, remote)}
}

// Dir is where a backup of side ("proton" or "local") made at the given time
// goes, under the backup folder.
func Dir(backupDir, side string, at time.Time) string {
	return filepath.Join(backupDir, side, at.UTC().Format("20060102T150405Z"))
}

// Write saves scripts (name → script) and the event to dir, stamped with at,
// then removes the oldest backups beyond the number kept.
func Write(dir string, kept int, scripts map[string]string, ev Event, at time.Time) error {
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
