package cli

import (
	"fmt"
	"os"

	"github.com/johnforeland/proton-filter-cli/v2/internal/paths"

	"github.com/johnforeland/proton-filter-cli/v2/internal/config"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/sieve"

	"github.com/johnforeland/proton-filter-cli/v2/internal/backup"
)

type event = backup.Event

func newChange(name, action, local, remote string) backup.Change {
	return backup.NewChange(name, action, local, remote)
}

// backupDir is where a backup of side ("proton" or "local") made now goes.
func backupDir(s config.Settings, side string) string {
	return backup.Dir(s.BackupDir, side, d.now())
}

// sideLabel is how a side is named in output.
func sideLabel(side string) string {
	if side == sideProton {
		return "Proton"
	}
	return side
}

// backupLine says where the old filters of a side went.
func backupLine(side, dir string) string {
	return dim("Old " + sideLabel(side) + " filters are backed up in " + paths.Tilde(dir))
}

// backedUp reports, after the change, where each side's backup is.
func backedUp(dirs map[string]string) {
	for _, side := range []string{sideLocal, sideProton} {
		if dir := dirs[side]; dir != "" {
			fmt.Println(backupLine(side, dir))
		}
	}
}

// writeBackups backs up each side in dirs, whole, before anything changes,
// and sets each side's folder in dirs to the one written.
// It says what went wrong and returns false if one can't be written.
func writeBackups(set config.Settings, dirs map[string]string, b both, events map[string]event) bool {
	for side, dir := range dirs {
		scripts := b.local
		if side == sideProton {
			scripts = map[string]string{}
			for n, f := range b.remote {
				scripts[n] = f.Sieve
			}
		}
		state := b.state
		if side == sideProton {
			state = protonState(b.remote)
		}
		written, err := writeBackup(dir, set.BackupsKept, scripts, state, events[side])
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: backing up the %s filters failed, so nothing was changed: %v\n", side, err)
			return false
		}
		dirs[side] = written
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
			ev.Changes = append(ev.Changes, b.withStatus(newChange(n, action, b.local[n], old), sideProton))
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
			ev.Changes = append(ev.Changes, b.withStatus(newChange(n, action, old, b.remote[n].Sieve), sideLocal))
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
	ev := event{Event: "sync", Profile: profile, Side: to, From: from, To: to, FiltersDir: dir, Order: p.Order}
	// Diffs are always local against Proton, as everywhere else.
	for _, group := range []struct {
		action string
		items  []item
	}{{"create", p.Creates}, {"update", p.Updates}, {"delete", p.Deletes}} {
		for _, it := range group.items {
			local, remote := p.sides(it)
			c := newChange(it.Name, group.action, local, remote)
			c.Status = it.Status
			ev.Changes = append(ev.Changes, c)
		}
	}
	return ev
}

// warning says, in yellow, that a sync would delete everything on the side
// it changes, because the other side has nothing. "" when it wouldn't.
func (p *syncPlan) warning() string {
	if !p.wipe || len(p.Deletes) == 0 {
		return ""
	}
	if p.toProton {
		return yellow(fmt.Sprintf("Warning: there are no local filters, so syncing will delete all %d filters on Proton.", len(p.Deletes)))
	}
	return yellow(fmt.Sprintf("Warning: there are no filters on Proton, so syncing will delete all %d local filters.", len(p.Deletes)))
}

// writeBackup saves a backup made now; see backup.Write.
func writeBackup(dir string, kept int, scripts map[string]string, state *sieve.State, ev event) (string, error) {
	return backup.Write(dir, kept, scripts, state, ev, d.now())
}
