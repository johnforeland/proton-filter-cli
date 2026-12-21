package cli

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/johnforeland/proton-filter-cli/internal/ui"
	"github.com/johnforeland/proton-filter-cli/pkg/syncer"
)

type copyPlan struct{ toProton, toLocal []string }

func (p copyPlan) empty() bool { return len(p.toProton)+len(p.toLocal) == 0 }

func (p copyPlan) sides() []string {
	var s []string
	if len(p.toLocal) > 0 {
		s = append(s, sideLocal)
	}
	if len(p.toProton) > 0 {
		s = append(s, sideProton)
	}
	return s
}

func runCopy(args []string) int {
	fs, common := newFlagSet("copy")
	common.allowArgs = true
	from := fs.String("from", "", "Copy from `side`: local or proton")
	to := fs.String("to", "", "Copy to `side`: local or proton")
	all := fs.Bool("all", false, "Copy every filter on the --from side")
	dryRun := fs.Bool("dry-run", false, "Show the changes without making them")
	filtersDir := fs.String("filters-dir", "", "Local .sieve files are in `dir` (default: the filters-path setting)")
	skipCheck := fs.Bool("skip-lint", false, "With --to proton: skip the offline lint; Proton still checks every script")
	noConfirm := fs.Bool("no-confirm", false, "Don't ask before copying")
	if exit, ok := common.parse(fs, args); !ok {
		return exit
	}
	src, dst, err := direction(*from, *to)
	wanted := unique(common.args)
	named := len(wanted) > 0 || *all
	switch {
	case err != nil:
	case named && src == "":
		err = fmt.Errorf("choose a direction: --from local --to proton, or --from proton --to local")
	case !named && !d.interactive():
		err = fmt.Errorf("name the filters to copy, or pass --all")
	case *all && len(wanted) > 0:
		err = fmt.Errorf("give filter names or --all, not both")
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	set, dir, ok := loadContext(common, *filtersDir)
	if !ok {
		return 1
	}
	local, ok := loadLocal(dir, true)
	if !ok {
		return 1
	}
	// Named files are checked before the session token is spent; the grid's
	// picks once they are made.
	if named && dst == sideProton && !*skipCheck {
		names := wanted
		if *all {
			names = slices.Collect(maps.Keys(local))
		}
		if !lintBeforeCopy(dir, local, names) {
			return 1
		}
	}
	b, client, ok := connect(common, local)
	if !ok {
		return 1
	}

	var plan copyPlan
	if named {
		plan, ok = namedCopy(b, src, dst, wanted, *all)
		if !ok {
			return 1
		}
	} else {
		plan, ok = pickCopy(b, src)
		if !ok {
			d.skipPause = true
			return 0
		}
	}
	// Filters that are the same on both sides need no copying.
	plan.toProton = slices.DeleteFunc(plan.toProton, func(n string) bool { return b.inRemote(n) && same(b.local[n], b.remote[n].Sieve) })
	plan.toLocal = slices.DeleteFunc(plan.toLocal, func(n string) bool { return b.inLocal(n) && same(b.local[n], b.remote[n].Sieve) })
	if plan.empty() {
		fmt.Println("Nothing to copy: the filters are the same on both sides.")
		return 0
	}

	// Proton checks what would be copied to it before anything is shown.
	var toProton *syncer.Plan
	if len(plan.toProton) > 0 {
		if !named && !*skipCheck && !lintBeforeCopy(dir, b.local, plan.toProton) {
			return 1
		}
		spin("Checking scripts with Proton Mail…")
		checked, err := syncer.PlanToProton(pick(b.local, plan.toProton), client)
		stopSpinner()
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: copy failed: %v\n", err)
			return 1
		}
		toProton = checked.Only(true, true, false)
	}

	var blocks, finished []block
	for _, c := range []struct {
		names    []string
		from, to string
	}{{plan.toProton, "local", "Proton"}, {plan.toLocal, "Proton", "local"}} {
		if len(c.names) > 0 {
			f := plural(len(c.names), "filter", "filters")
			blocks = append(blocks, block{"Copy the following " + f + " from " + c.from + " → " + c.to + ":", c.names})
			finished = append(finished, block{"Copied the following " + f + " to " + c.to + ":", c.names})
		}
	}
	dirs := backups(set, plan.sides())
	if *dryRun {
		fmt.Println(heading("Copy") + dim("  (dry run, nothing changed)"))
		fmt.Println()
		fmt.Println(strings.Join(blocksLines(blocks, createColour), "\n"))
		return 0
	}
	if !*noConfirm {
		if !canAsk("changed") {
			return 1
		}
		if !confirmChanges("Confirm copy", blocks, createColour, "Start copy now") {
			d.skipPause = true
			return 0
		}
	}
	if !unchanged(client, dir, b, plan.sides()) || !writeBackups(set, dirs, b, copyEvents(b, plan, common.account(), dir)) {
		return 1
	}

	var errs []error
	if toProton != nil {
		spin("Copying to Proton Mail…")
		errs = syncer.ApplyToProton(toProton, b.remote, client).Errors
		stopSpinner()
	}
	if len(plan.toLocal) > 0 {
		res, err := syncer.ApplyToLocal(dir, copiesToLocal(b, plan.toLocal))
		if err != nil {
			errs = append(errs, err)
		} else {
			errs = append(errs, res.Errors...)
		}
	}
	exit := reportErrors(errs)
	if exit == 0 {
		done(finished, createColour, dirs)
	} else {
		backedUp(dirs)
	}
	return exit
}

// pick is the named scripts; a name with no script is left out.
func pick(scripts map[string]string, names []string) map[string]string {
	out := map[string]string{}
	for _, n := range names {
		if s, ok := scripts[n]; ok {
			out[n] = s
		}
	}
	return out
}

// lintBeforeCopy lints the files that would go to Proton.
func lintBeforeCopy(dir string, local map[string]string, names []string) bool {
	if checkScripts(dir, pick(local, names)) {
		return true
	}
	fmt.Fprintln(os.Stderr, "Nothing was sent to Proton. If Proton accepts a script that lint rejects, pass --skip-lint.")
	return false
}

// copiesToLocal is the plan that writes the named Proton filters as files.
func copiesToLocal(b both, names []string) *syncer.Plan {
	p := &syncer.Plan{}
	for _, n := range names {
		it := syncer.Item{Name: n, Source: b.remote[n].Sieve, Dest: b.local[n]}
		if b.inLocal(n) {
			p.Updates = append(p.Updates, it)
		} else {
			p.Creates = append(p.Creates, it)
		}
	}
	return p
}

// namedCopy picks the rules the command line names (or all of them) on the
// source side.
func namedCopy(b both, src, dst string, wanted []string, all bool) (copyPlan, bool) {
	has := b.inLocal
	if src == sideProton {
		has = b.inRemote
	}
	names := wanted
	if all {
		names = nil
		for _, n := range b.names() {
			if has(n) {
				names = append(names, n)
			}
		}
	}
	for _, n := range names {
		if !has(n) {
			fmt.Fprintf(os.Stderr, "error: no filter named %q on the %s side\n", n, src)
			return copyPlan{}, false
		}
	}
	if dst == sideProton {
		return copyPlan{toProton: names}, true
	}
	return copyPlan{toLocal: names}, true
}

// pickCopy shows the Local / Proton grid and returns what was ticked, or
// false if the person cancelled. only limits it to one direction.
func pickCopy(b both, only string) (copyPlan, bool) {
	names := b.names()
	var rows [][]ui.Cell
	for _, n := range names {
		local := ui.Cell{Text: dim("—")}
		if b.inLocal(n) {
			local = ui.Cell{Kind: ui.CellCheck, Disabled: only == sideProton}
		}
		proton := ui.Cell{Text: dim("—")}
		if b.inRemote(n) {
			proton = ui.Cell{Kind: ui.CellCheck, Disabled: only == sideLocal}
		}
		diff := ui.Cell{}
		switch {
		case b.differs(n):
			diff = ui.Cell{Kind: ui.CellButton, Text: "differs " + plain(countText(b.local[n], b.remote[n].Sieve)) + "  view"}
		case b.inLocal(n) && b.inRemote(n):
			diff = ui.Cell{Text: dim("same")}
		}
		rows = append(rows, []ui.Cell{{Text: n}, local, proton, diff})
	}
	header := []string{heading("Copy filters"), ""}
	actions := []ui.Row{{Text: "Go to confirmation"}, {Text: "Cancel"}}
	at := ui.GridPos{}
	for {
		ev, after, ok := d.showGrid(header, []string{"Name", "Local", "Proton", "Diff"}, rows, actions, at)
		rows, at = after, ev.Pos
		switch {
		case !ok || ev.Action == 1:
			return copyPlan{}, false
		case ev.Action < 0:
			showDiff(b, names[ev.Pos.R])
			continue
		}
		var plan copyPlan
		for i, n := range names {
			switch {
			case rows[i][1].On:
				plan.toProton = append(plan.toProton, n)
			case rows[i][2].On:
				plan.toLocal = append(plan.toLocal, n)
			}
		}
		if plan.empty() {
			fmt.Fprintln(os.Stderr, "Tick at least one filter.")
			continue
		}
		return plan, true
	}
}
