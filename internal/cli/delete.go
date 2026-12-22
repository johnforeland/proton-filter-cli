package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/johnforeland/proton-filter-cli/v2/internal/ui"
)

type deletePlan struct{ local, proton []string }

func (p deletePlan) empty() bool { return len(p.local)+len(p.proton) == 0 }

// groups splits the plan by where each filter goes: only local, only
// Proton, or both.
func (p deletePlan) groups() []struct {
	where string
	names []string
} {
	var local, proton, both []string
	for _, n := range p.local {
		if slices.Contains(p.proton, n) {
			both = append(both, n)
		} else {
			local = append(local, n)
		}
	}
	for _, n := range p.proton {
		if !slices.Contains(p.local, n) {
			proton = append(proton, n)
		}
	}
	var out []struct {
		where string
		names []string
	}
	for _, g := range []struct {
		where string
		names []string
	}{{"locally only", local}, {"on Proton only", proton}, {"locally and on Proton", both}} {
		if len(g.names) > 0 {
			out = append(out, g)
		}
	}
	return out
}

func (p deletePlan) sides() []string {
	var s []string
	if len(p.local) > 0 {
		s = append(s, sideLocal)
	}
	if len(p.proton) > 0 {
		s = append(s, sideProton)
	}
	return s
}

// blocks describes the plan, one block per group; verb is "Delete" or
// "Deleted".
func (p deletePlan) blocks(verb string) []block {
	var out []block
	for _, g := range p.groups() {
		f := plural(len(g.names), "filter", "filters")
		out = append(out, block{verb + " the following " + f + " " + g.where + ":", g.names})
	}
	return out
}

func runDelete(args []string) int {
	fs, common := newFlagSet("delete")
	common.allowArgs = true
	from := fs.String("from", "", "Delete from `side`: local, proton or both")
	dryRun := fs.Bool("dry-run", false, "Show the changes without making them")
	filtersDir := fs.String("filters-dir", "", "Local .sieve files are in `dir` (default: the account's filters folder)")
	backupRoot := fs.String("backup-dir", "", "Keep backups in `dir` (default: the account's backups folder)")
	noConfirm := fs.Bool("no-confirm", false, "Don't ask before deleting")
	if exit, ok := common.parse(fs, args); !ok {
		return exit
	}
	wanted := unique(common.args)
	var err error
	switch {
	case *from != "" && !slices.Contains([]string{sideLocal, sideProton, "both"}, *from):
		err = fmt.Errorf("%q is not a side; use local, proton or both", *from)
	case len(wanted) > 0 && *from == "":
		err = fmt.Errorf("choose where to delete from: --from local, --from proton or --from both")
	case len(wanted) == 0 && !d.interactive():
		err = fmt.Errorf("name the filters to delete")
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	root, dir, ok := loadContext(common, *filtersDir, *backupRoot)
	if !ok {
		return 1
	}
	b, client, ok := openBoth(common, dir, true)
	if !ok {
		return 1
	}

	var plan deletePlan
	if len(wanted) > 0 {
		for _, n := range wanted {
			inLocal, inProton := b.inLocal(n), b.inRemote(n)
			if !(inLocal && *from != sideProton || inProton && *from != sideLocal) {
				fmt.Fprintf(os.Stderr, "error: no filter named %q on the side to delete from (%s)\n", n, *from)
				return 1
			}
			if inLocal && *from != sideProton {
				plan.local = append(plan.local, n)
			}
			if inProton && *from != sideLocal {
				plan.proton = append(plan.proton, n)
			}
		}
	} else if plan, ok = pickDelete(b, *from); !ok {
		d.skipPause = true
		return 0
	}

	blocks := plan.blocks("Delete")
	dirs := backups(root, plan.sides())
	if *dryRun {
		fmt.Println(heading("Delete") + dim("  (dry run, nothing changed)"))
		fmt.Println()
		fmt.Println(strings.Join(blocksLines(blocks, deleteColour), "\n"))
		return 0
	}
	if !*noConfirm {
		if !canAsk("changed") {
			return 1
		}
		if !confirmChanges("Confirm delete", blocks, deleteColour, "Delete now") {
			d.skipPause = true
			return 0
		}
		if !unchanged(client, dir, b, plan.sides()) {
			return 1
		}
	}
	if !writeBackups(dirs, b, deleteEvents(b, plan, common.account, dir)) {
		return 1
	}

	var deleted deletePlan
	for _, n := range plan.local {
		if err := os.Remove(filepath.Join(dir, n+".sieve")); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			continue
		}
		deleted.local = append(deleted.local, n)
	}
	exit := 0
	if b.state != nil {
		next := b.state.Clone()
		for _, n := range deleted.local {
			next.Remove(n)
		}
		if _, err := saveState(dir, b.state, next); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			exit = 1
		}
	}
	for _, n := range plan.proton {
		if err := client.DeleteFilter(b.remote[n].ID); err != nil {
			fmt.Fprintf(os.Stderr, "error: deleting %q from Proton Mail: %v\n", n, err)
			continue
		}
		deleted.proton = append(deleted.proton, n)
	}
	done(deleted.blocks("Deleted"), deleteColour, dirs)
	if len(deleted.local) < len(plan.local) || len(deleted.proton) < len(plan.proton) {
		return 1
	}
	return exit
}

// pickDelete shows the Local / Proton / Both grid. only limits the choice to
// one column ("local", "proton" or "both").
func pickDelete(b both, only string) (deletePlan, bool) {
	names := b.names()
	var rows [][]ui.Cell
	for _, n := range names {
		local, proton, bothCell := ui.Cell{Text: dim("—")}, ui.Cell{Text: dim("—")}, ui.Cell{Text: dim("—")}
		if b.inLocal(n) {
			local = ui.Cell{Kind: ui.CellCheck, Disabled: only != "" && only != sideLocal}
		}
		if b.inRemote(n) {
			proton = ui.Cell{Kind: ui.CellCheck, Disabled: only != "" && only != sideProton}
		}
		if b.inLocal(n) && b.inRemote(n) {
			bothCell = ui.Cell{Kind: ui.CellCheck, Disabled: only != "" && only != "both"}
		}
		rows = append(rows, []ui.Cell{{Text: n}, local, proton, bothCell})
	}
	header := []string{heading("Delete filters"), ""}
	actions := []ui.Row{{Text: "Go to confirmation"}, {Text: "Cancel"}}
	at := ui.GridPos{}
	for {
		ev, after, ok := d.showGrid(header, []string{"Name", "Local", "Proton", "Both"}, rows, actions, at)
		rows, at = after, ev.Pos
		if !ok || ev.Action == 1 {
			return deletePlan{}, false
		}
		var plan deletePlan
		for i, n := range names {
			if rows[i][1].On || rows[i][3].On {
				plan.local = append(plan.local, n)
			}
			if rows[i][2].On || rows[i][3].On {
				plan.proton = append(plan.proton, n)
			}
		}
		if plan.empty() {
			fmt.Fprintln(os.Stderr, "Tick at least one filter.")
			continue
		}
		return plan, true
	}
}
