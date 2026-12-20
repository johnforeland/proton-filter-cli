package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/johnforeland/proton-filter-cli/pkg/api"
	"github.com/johnforeland/proton-filter-cli/pkg/syncer"

	"github.com/johnforeland/proton-filter-cli/pkg/sieve"

	"github.com/johnforeland/proton-filter-cli/internal/ui"

	"github.com/johnforeland/proton-filter-cli/internal/paths"

	"github.com/johnforeland/proton-filter-cli/internal/config"
)

// ---- shared ----

// confirmChanges shows what is about to happen and where backups go, and asks
// to start. False goes back.
func confirmChanges(title string, lines []string, sides []string, dirs map[string]string, start string) bool {
	header := []string{heading(title), ""}
	header = append(header, lines...)
	for _, side := range sides {
		header = append(header, "")
		header = append(header, backupNote(side, dirs[side])...)
	}
	header = append(header, "")
	i, _, ok := d.showScreen(header, []ui.Row{{Text: start}, {Text: "Back"}})
	return ok && i == 0
}

// listOf is "name, name, name", shortened to the width of the terminal.
func listOf(prefix string, names []string) string {
	text := fmt.Sprintf("%s %s", prefix, rules(len(names)))
	list := " (" + strings.Join(names, ", ") + ")"
	return text + fit(list, max(10, termWidth()-visibleLen(text)-2))
}

// backups names where the backup of each side will go.
func backups(set config.Settings, sides []string) map[string]string {
	dirs := map[string]string{}
	for _, side := range sides {
		dirs[side] = backupDir(set, side)
	}
	return dirs
}

// ---- copy ----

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
	all := fs.Bool("all", false, "Copy every rule on the --from side")
	dryRun := fs.Bool("dry-run", false, "Show the changes without making them")
	filtersDir := fs.String("filters-dir", "", "Local .sieve files are in `dir` (default: the filters-path setting)")
	skipCheck := fs.Bool("skip-lint", false, "With --to proton: skip the offline lint; Proton still checks every script")
	noConfirm := fs.Bool("no-confirm", false, "Don't ask before copying")
	if exit, ok := common.parse(fs, args); !ok {
		return exit
	}
	src, dst, err := direction(*from, *to)
	wanted := common.args
	switch {
	case err != nil:
	case (len(wanted) > 0 || *all) && src == "":
		err = fmt.Errorf("choose a direction: --from local --to proton, or --from proton --to local")
	case len(wanted) == 0 && !*all && !d.interactive():
		err = fmt.Errorf("name the rules to copy, or pass --all")
	case *all && len(wanted) > 0:
		err = fmt.Errorf("give rule names or --all, not both")
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	set, err := loadSettings(common.account())
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: settings: %v\n", err)
		return 1
	}
	dir, ok := resolveDir(*filtersDir, common.account())
	if !ok {
		return 1
	}
	b, client, ok := openBoth(common, dir, true)
	if !ok {
		return 1
	}

	var plan copyPlan
	if len(wanted) > 0 || *all {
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
	// Rules that are the same on both sides need no copying.
	plan.toProton = slices.DeleteFunc(plan.toProton, func(n string) bool { return b.inRemote(n) && same(b.local[n], b.remote[n].Sieve) })
	plan.toLocal = slices.DeleteFunc(plan.toLocal, func(n string) bool { return b.inLocal(n) && same(b.local[n], b.remote[n].Sieve) })
	if plan.empty() {
		fmt.Println("Nothing to copy: the rules are the same on both sides.")
		return 0
	}

	lines := []string{}
	if len(plan.toProton) > 0 {
		lines = append(lines, createColour(listOf("Local → Proton:", plan.toProton)))
	}
	if len(plan.toLocal) > 0 {
		lines = append(lines, createColour(listOf("Proton → local:", plan.toLocal)))
	}
	dirs := backups(set, plan.sides())
	if *dryRun {
		fmt.Println(heading("Copy") + dim("  (dry run, nothing changed)"))
		for _, l := range lines {
			fmt.Println(l)
		}
		for _, side := range plan.sides() {
			fmt.Println(backupLine(side, dirs[side]))
		}
		return 0
	}
	if !*noConfirm {
		if !d.interactive() {
			fmt.Fprintln(os.Stderr, "error: not in a terminal, so nothing was changed; pass --no-confirm to go ahead without asking")
			return 1
		}
		if !confirmChanges("Confirm copy", lines, plan.sides(), dirs, "Start copy now") {
			d.skipPause = true
			return 0
		}
	} else {
		for _, side := range plan.sides() {
			fmt.Fprintln(os.Stderr, backupLine(side, dirs[side]))
		}
	}
	if !writeBackups(set, dirs, b, copyEvents(b, plan, common.account(), dir)) {
		return 1
	}

	exit := 0
	if len(plan.toProton) > 0 {
		exit = max(exit, copyToProton(b, client, dir, plan.toProton, *skipCheck))
	}
	if len(plan.toLocal) > 0 {
		exit = max(exit, copyToLocal(b, dir, plan.toLocal))
	}
	backedUp(dirs)
	return exit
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
			fmt.Fprintf(os.Stderr, "error: no rule named %q on the %s side\n", n, src)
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
	header := []string{heading("Copy rules"),
		dim("Tick Local to copy to Proton, Proton to copy to local."), ""}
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
			fmt.Fprintln(os.Stderr, "Tick at least one rule.")
			continue
		}
		return plan, true
	}
}

func copyToProton(b both, client *api.Client, dir string, names []string, skipCheck bool) int {
	subset := map[string]string{}
	for _, n := range names {
		subset[n] = b.local[n]
	}
	if !skipCheck && !checkScripts(dir, subset) {
		fmt.Fprintln(os.Stderr, "Nothing was sent to Proton. If Proton accepts a script that lint rejects, pass --skip-lint.")
		return 1
	}
	spin("Copying to Proton Mail…")
	result, err := syncer.Sync(subset, client, syncer.Options{})
	stopSpinner()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: copy failed: %v\n", err)
		return 1
	}
	counts := map[syncer.Action]int{}
	for _, c := range result.Changes {
		if c.Err == nil && slices.Contains(names, c.Name) {
			counts[c.Action]++
		}
	}
	fmt.Printf("Copied to Proton Mail: %s created, %s updated.\n", rules(counts[syncer.ActionCreate]), rules(counts[syncer.ActionUpdate]))
	return reportErrors(result)
}

func copyToLocal(b both, dir string, names []string) int {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	exit, done := 0, 0
	for _, n := range names {
		file, err := sieve.FileName(n)
		if err == nil {
			err = os.WriteFile(filepath.Join(dir, file), []byte(strings.TrimRight(b.remote[n].Sieve, "\n")+"\n"), 0o644)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			exit = 1
			continue
		}
		done++
	}
	fmt.Printf("Copied %s to %s.\n", rules(done), paths.Tilde(dir))
	return exit
}

// ---- delete ----

type deletePlan struct{ local, proton []string }

func (p deletePlan) empty() bool { return len(p.local)+len(p.proton) == 0 }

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

func runDelete(args []string) int {
	fs, common := newFlagSet("delete")
	common.allowArgs = true
	from := fs.String("from", "", "Delete from `side`: local, proton or both")
	dryRun := fs.Bool("dry-run", false, "Show the changes without making them")
	filtersDir := fs.String("filters-dir", "", "Local .sieve files are in `dir` (default: the filters-path setting)")
	noConfirm := fs.Bool("no-confirm", false, "Don't ask before deleting")
	if exit, ok := common.parse(fs, args); !ok {
		return exit
	}
	wanted := common.args
	var err error
	switch {
	case *from != "" && !slices.Contains([]string{sideLocal, sideProton, "both"}, *from):
		err = fmt.Errorf("%q is not a side; use local, proton or both", *from)
	case len(wanted) > 0 && *from == "":
		err = fmt.Errorf("choose where to delete from: --from local, --from proton or --from both")
	case len(wanted) == 0 && !d.interactive():
		err = fmt.Errorf("name the rules to delete")
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	set, err := loadSettings(common.account())
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: settings: %v\n", err)
		return 1
	}
	dir, ok := resolveDir(*filtersDir, common.account())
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
				fmt.Fprintf(os.Stderr, "error: no rule named %q on the side to delete from (%s)\n", n, *from)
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

	var lines []string
	if len(plan.local) > 0 {
		lines = append(lines, deleteColour(listOf("Delete locally:", plan.local)))
	}
	if len(plan.proton) > 0 {
		lines = append(lines, deleteColour(listOf("Delete from Proton:", plan.proton)))
	}
	dirs := backups(set, plan.sides())
	if *dryRun {
		fmt.Println(heading("Delete") + dim("  (dry run, nothing changed)"))
		for _, l := range lines {
			fmt.Println(l)
		}
		for _, side := range plan.sides() {
			fmt.Println(backupLine(side, dirs[side]))
		}
		return 0
	}
	if !*noConfirm {
		if !d.interactive() {
			fmt.Fprintln(os.Stderr, "error: not in a terminal, so nothing was changed; pass --no-confirm to go ahead without asking")
			return 1
		}
		if !confirmChanges("Confirm delete", lines, plan.sides(), dirs, "Delete now") {
			d.skipPause = true
			return 0
		}
	} else {
		for _, side := range plan.sides() {
			fmt.Fprintln(os.Stderr, backupLine(side, dirs[side]))
		}
	}
	if !writeBackups(set, dirs, b, deleteEvents(b, plan, common.account(), dir)) {
		return 1
	}

	exit := 0
	for _, n := range plan.local {
		if err := os.Remove(filepath.Join(dir, n+".sieve")); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			exit = 1
		}
	}
	for _, n := range plan.proton {
		if err := client.DeleteFilter(b.remote[n].ID); err != nil {
			fmt.Fprintf(os.Stderr, "error: deleting %q from Proton Mail: %v\n", n, err)
			exit = 1
		}
	}
	fmt.Printf("Deleted %s locally and %s from Proton Mail.\n", rules(len(plan.local)), rules(len(plan.proton)))
	backedUp(dirs)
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
	header := []string{heading("Delete rules"),
		dim("Tick where to delete each rule."), ""}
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
			fmt.Fprintln(os.Stderr, "Tick at least one rule.")
			continue
		}
		return plan, true
	}
}
