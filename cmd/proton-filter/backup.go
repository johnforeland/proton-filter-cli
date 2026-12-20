package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Every sync, copy and delete first backs up each side it changes:
//
//	<app folder>/<profile>/backups/<local|proton>/<utc time>/<name>.sieve …
//	<app folder>/<profile>/backups/<local|proton>/<utc time>/event.json
//
// The folder holds that side's filters from before the change. event.json
// says what ran and what it changed, so a backup can be restored, or shown
// in a history, later.

// now is a variable so tests can fix the time.
var now = time.Now

// eventChange is one filter a command changed on the backed-up side.
type eventChange struct {
	Name   string   `json:"name"`
	Action string   `json:"action"` // create, update or delete
	Diff   []string `json:"diff"`   // git style; + only in the local file, - only on Proton
}

// event is what event.json holds.
type event struct {
	Event      string        `json:"event"` // sync, copy or delete
	Time       string        `json:"time"`  // UTC, RFC 3339
	Profile    string        `json:"profile"`
	Side       string        `json:"side"`           // the side that changes: local or proton
	From       string        `json:"from,omitempty"` // sync and copy: where filters come from
	To         string        `json:"to,omitempty"`
	FiltersDir string        `json:"filters_dir"`
	Changes    []eventChange `json:"changes"`
}

// newChange records one change; local and remote are the scripts on each
// side before it ("" when missing).
func newChange(name, action, local, remote string) eventChange {
	diff := unifiedDiff(name, local, remote)
	for i := range diff {
		diff[i] = plain(diff[i])
	}
	return eventChange{Name: name, Action: action, Diff: diff}
}

// backupDir is where a backup of side ("proton" or "local") made now goes.
func backupDir(s settings, side string) string {
	return filepath.Join(s.BackupDir, side, now().UTC().Format("20060102T150405Z"))
}

// writeBackup saves scripts (name → script) and the event to dir, then
// removes the oldest backups beyond the number kept.
func writeBackup(dir string, kept int, scripts map[string]string, ev event) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for name, script := range scripts {
		file, err := fileName(name)
		if err != nil {
			file = url.PathEscape(name) + ".sieve"
		}
		if err := os.WriteFile(filepath.Join(dir, file), []byte(script), 0o600); err != nil {
			return err
		}
	}
	ev.Time = now().UTC().Format(time.RFC3339)
	if ev.Changes == nil {
		ev.Changes = []eventChange{}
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

// backupNote tells, on a confirmation screen, that a backup is made first
// and where.
func backupNote(side, dir string) []string {
	return []string{
		"A backup of the existing " + side + " rules is made first, so this is easy to revert:",
		dir,
		dim("(event.json in it records what ran. Path and number kept: see 'settings'.)"),
	}
}

// backupLine is the same notice in one line, for output and dry runs.
func backupLine(side, dir string) string {
	return dim("A backup of the existing " + side + " rules is made first, so this is easy to revert: " + dir)
}

// backedUp reports, after the change, where each side's backup is.
func backedUp(dirs map[string]string) {
	for _, side := range []string{sideLocal, sideProton} {
		if dir := dirs[side]; dir != "" {
			fmt.Println(dim("Backed up the previous " + side + " rules to " + dir + "; copy them back to revert."))
		}
	}
}

// writeBackups backs up each side in dirs, whole, before anything changes.
// It says what went wrong and returns false if one can't be written.
func writeBackups(set settings, dirs map[string]string, b both, events map[string]event) bool {
	for side, dir := range dirs {
		scripts := b.local
		if side == sideProton {
			scripts = map[string]string{}
			for n, f := range b.remote {
				scripts[n] = f.Sieve
			}
		}
		if err := writeBackup(dir, set.BackupsKept, scripts, events[side]); err != nil {
			fmt.Fprintf(os.Stderr, "error: backing up the %s rules failed, so nothing was changed: %v\n", side, err)
			return false
		}
	}
	return true
}

// copyEvents are the events of a copy, by the side each changes.
func copyEvents(b both, plan copyPlan, profile, dir string) map[string]event {
	events := map[string]event{}
	if len(plan.toProton) > 0 {
		ev := event{Event: "copy", Profile: profile, Side: sideProton, From: sideLocal, To: sideProton, FiltersDir: dir}
		for _, n := range plan.toProton {
			action, old := "create", ""
			if b.inRemote(n) {
				action, old = "update", b.remote[n].Sieve
			}
			ev.Changes = append(ev.Changes, newChange(n, action, b.local[n], old))
		}
		events[sideProton] = ev
	}
	if len(plan.toLocal) > 0 {
		ev := event{Event: "copy", Profile: profile, Side: sideLocal, From: sideProton, To: sideLocal, FiltersDir: dir}
		for _, n := range plan.toLocal {
			action, old := "create", ""
			if b.inLocal(n) {
				action, old = "update", b.local[n]
			}
			ev.Changes = append(ev.Changes, newChange(n, action, old, b.remote[n].Sieve))
		}
		events[sideLocal] = ev
	}
	return events
}

// deleteEvents are the events of a delete, by the side each changes.
func deleteEvents(b both, plan deletePlan, profile, dir string) map[string]event {
	events := map[string]event{}
	if len(plan.local) > 0 {
		ev := event{Event: "delete", Profile: profile, Side: sideLocal, FiltersDir: dir}
		for _, n := range plan.local {
			ev.Changes = append(ev.Changes, newChange(n, "delete", b.local[n], ""))
		}
		events[sideLocal] = ev
	}
	if len(plan.proton) > 0 {
		ev := event{Event: "delete", Profile: profile, Side: sideProton, FiltersDir: dir}
		for _, n := range plan.proton {
			ev.Changes = append(ev.Changes, newChange(n, "delete", "", b.remote[n].Sieve))
		}
		events[sideProton] = ev
	}
	return events
}

// event is the sync event for the changes in p.
func (p *syncPlan) event(profile, dir string) event {
	from, to := sideProton, sideLocal
	if p.toProton {
		from, to = sideLocal, sideProton
	}
	ev := event{Event: "sync", Profile: profile, Side: to, From: from, To: to, FiltersDir: dir}
	// Diffs are always local against Proton, as everywhere else.
	scripts := func(it item) (local, remote string) {
		if p.toProton {
			return it.source, it.dest
		}
		return it.dest, it.source
	}
	for _, group := range []struct {
		action string
		items  []item
	}{{"create", p.creates}, {"update", p.updates}, {"delete", p.deletes}} {
		for _, it := range group.items {
			local, remote := scripts(it)
			ev.Changes = append(ev.Changes, newChange(it.name, group.action, local, remote))
		}
	}
	return ev
}

// warning says, in yellow, that a sync would delete everything on the side
// it changes, because the other side has nothing. "" when it wouldn't.
func (p *syncPlan) warning() string {
	if !p.wipe || len(p.deletes) == 0 {
		return ""
	}
	if p.toProton {
		return yellow(fmt.Sprintf("Warning: there are no local filters, so syncing will delete all %d filters on Proton.", len(p.deletes)))
	}
	return yellow(fmt.Sprintf("Warning: there are no filters on Proton, so syncing will delete all %d local filters.", len(p.deletes)))
}
