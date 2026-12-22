package cli

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/johnforeland/proton-filter-cli/v2/pkg/api"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/syncer"

	"github.com/johnforeland/proton-filter-cli/v2/pkg/sieve"

	"github.com/johnforeland/proton-filter-cli/v2/internal/ui"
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

// blocks describes the plan, one block per direction. line is a format for
// its sentence, given "filter(s)", the side from and the side to.
func (p copyPlan) blocks(line func(f, from, to string) string) []block {
	var out []block
	for _, c := range []struct {
		names    []string
		from, to string
	}{{p.toProton, "local", "Proton"}, {p.toLocal, "Proton", "local"}} {
		if len(c.names) > 0 {
			out = append(out, block{line(plural(len(c.names), "filter", "filters"), c.from, c.to), c.names})
		}
	}
	return out
}

// lintCopy checks the scripts of the named local filters offline, so a
// broken one stops the copy before anything is sent or backed up.
func lintCopy(dir string, local map[string]string, names []string) bool {
	subset := map[string]string{}
	for _, n := range names {
		if s, ok := local[n]; ok {
			subset[n] = s
		}
	}
	if !checkScripts(dir, subset) {
		fmt.Fprintln(os.Stderr, "Nothing was sent to Proton. If Proton accepts a script that lint rejects, pass --skip-lint.")
		return false
	}
	return true
}

func runCopy(args []string) int {
	fs, common := newFlagSet("copy")
	common.allowArgs = true
	to := fs.String("to", "", "Copy to `side`: local or proton")
	all := fs.Bool("all", false, "Copy every filter of the other side")
	dryRun := fs.Bool("dry-run", false, "Show the changes without making them")
	filtersDir := fs.String("filters-dir", "", "Local .sieve files are in `dir` (default: the account's filters folder)")
	backupRoot := fs.String("backup-dir", "", "Keep backups in `dir` (default: the account's backups folder)")
	skipCheck := fs.Bool("skip-lint", false, "With --to proton: skip the offline lint; Proton still checks every script")
	noConfirm := fs.Bool("no-confirm", false, "Don't ask before copying")
	if exit, ok := common.parse(fs, args); !ok {
		return exit
	}
	src, dst, err := direction(*to)
	wanted := unique(common.args)
	switch {
	case err != nil:
	case (len(wanted) > 0 || *all) && src == "":
		err = fmt.Errorf("choose where to copy to: --to proton or --to local")
	case len(wanted) == 0 && !*all && !d.interactive():
		err = fmt.Errorf("name the filters to copy, or pass --all")
	case *all && len(wanted) > 0:
		err = fmt.Errorf("give filter names or --all, not both")
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	root, dir, ok := loadContext(common, *filtersDir, *backupRoot)
	if !ok {
		return 1
	}
	// Named filters are linted before the session token is spent.
	named := len(wanted) > 0 || *all
	if named && dst == sideProton && !*skipCheck {
		local, ok := loadLocal(dir, true)
		if !ok {
			return 1
		}
		names := wanted
		if *all {
			names = slices.Collect(maps.Keys(local))
		}
		if !lintCopy(dir, local, names) {
			return 1
		}
	}
	b, client, ok := openBoth(common, dir, true)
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
	plan.toProton = slices.DeleteFunc(plan.toProton, func(n string) bool { return b.inRemote(n) && !b.differs(n) })
	plan.toLocal = slices.DeleteFunc(plan.toLocal, func(n string) bool { return b.inLocal(n) && !b.differs(n) })
	if plan.empty() {
		fmt.Println("Nothing to copy: the filters are the same on both sides.")
		return 0
	}

	// Picked filters are linted here; Proton then checks every script to be
	// sent, before anything is asked, backed up or changed.
	var prepared *syncer.Result
	if len(plan.toProton) > 0 {
		if !named && !*skipCheck && !lintCopy(dir, b.local, plan.toProton) {
			return 1
		}
		subset := map[string]string{}
		for _, n := range plan.toProton {
			subset[n] = b.local[n]
		}
		// A copy carries the filters' status, never the order.
		var opts syncer.Options
		if b.state != nil {
			opts.State = &sieve.State{Disabled: b.state.Disabled}
		}
		spin("Checking scripts with Proton Mail…")
		prepared, err = syncer.Prepare(subset, filterList(b.remote), client, opts)
		stopSpinner()
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: copy failed: %v\n", err)
			return 1
		}
	}

	blocks := plan.blocks(func(f, from, to string) string {
		return "Copy the following " + f + " from " + from + " → " + to + ":"
	})
	dirs := backups(root, plan.sides())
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
		if !unchanged(client, dir, b, plan.sides()) {
			return 1
		}
	}
	if !writeBackups(dirs, b, copyEvents(b, plan, common.account, dir)) {
		return 1
	}

	// What worked, which after a failure is less than the plan.
	var copied copyPlan
	if prepared != nil {
		copied.toProton = copyToProton(prepared, client)
	}
	if len(plan.toLocal) > 0 {
		copied.toLocal = copyToLocal(b, dir, plan.toLocal)
	}
	done(copied.blocks(func(f, _, to string) string { return "Copied the following " + f + " to " + to + ":" }), createColour, dirs)
	if len(copied.toProton) < len(plan.toProton) || len(copied.toLocal) < len(plan.toLocal) {
		return 1
	}
	return 0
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
		case b.differs(n) && same(b.local[n], b.remote[n].Sieve):
			word := "enabled"
			if b.remote[n].Status == api.StatusDisabled {
				word = "disabled"
			}
			diff = ui.Cell{Text: word + " on Proton"}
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

// copyToProton makes the prepared changes and returns the names that worked.
func copyToProton(prepared *syncer.Result, client syncer.FilterClient) []string {
	spin("Copying to Proton Mail…")
	syncer.Apply(prepared, client)
	stopSpinner()
	reportErrors(prepared)
	var copied []string
	for _, c := range prepared.Changes {
		if c.Err == nil && (c.Action == syncer.ActionCreate || c.Action == syncer.ActionUpdate) {
			copied = append(copied, c.Name)
		}
	}
	return copied
}

// copyToLocal writes the files and returns the names that worked.
func copyToLocal(b both, dir string, names []string) []string {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return nil
	}
	var copied []string
	for _, n := range names {
		// A filter that isn't local never replaces a file, such as one whose
		// name differs only in capitals.
		write := sieve.WriteFile
		if !b.inLocal(n) {
			write = sieve.CreateFile
		}
		if err := write(dir, n, b.remote[n].Sieve); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			continue
		}
		copied = append(copied, n)
	}
	// The status goes into filters.json, if the folder has one.
	if b.state != nil {
		next := b.state.Clone()
		for _, n := range copied {
			next.SetDisabled(n, b.remote[n].Status == api.StatusDisabled)
		}
		if _, err := saveState(dir, b.state, next); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return nil
		}
	}
	return copied
}
