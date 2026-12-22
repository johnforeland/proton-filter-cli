package cli

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/johnforeland/proton-filter-cli/v2/pkg/sieve"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/syncer"

	"github.com/johnforeland/proton-filter-cli/v2/internal/ui"
)

// item is one filter a sync would change.
type item = syncer.Item

// syncPlan is what a sync in one direction would do.
type syncPlan struct {
	*syncer.Plan
	toProton bool
	wipe     bool // the source side has nothing, so everything on the other goes
	// with plans again with only the changes wanted: leaving out creates or
	// deletes changes what the order would be.
	with func(want choices) *syncer.Plan
}

// title is "Sync local → Proton" or "Sync Proton → local".
func (p *syncPlan) title() string {
	if p.toProton {
		return "Sync local → Proton"
	}
	return "Sync Proton → local"
}

// dest names the side that changes, as "proton" or "local".
func (p *syncPlan) dest() string {
	if p.toProton {
		return "proton"
	}
	return "local"
}

// filtered is the plan with the kinds of change that aren't wanted left out.
func (p *syncPlan) filtered(want choices) *syncPlan {
	return &syncPlan{Plan: p.with(want), toProton: p.toProton, wipe: p.wipe, with: p.with}
}

// sides are a change's local and Proton scripts, "" where there is none.
func (p *syncPlan) sides(it item) (local, remote string) {
	if p.toProton {
		return it.Source, it.Dest
	}
	return it.Dest, it.Source
}

// planChange is one change of the plan, with its kind: create, update or delete.
type planChange struct {
	item
	kind   string
	colour func(string) string
}

// changes is every filter the plan changes.
func (p *syncPlan) changes() []planChange {
	var out []planChange
	for _, g := range []struct {
		kind   string
		items  []item
		colour func(string) string
	}{{"create", p.Creates, createColour}, {"update", p.Updates, updateColour}, {"delete", p.Deletes, deleteColour}} {
		for _, it := range g.items {
			out = append(out, planChange{it, g.kind, g.colour})
		}
	}
	return out
}

func filters(n int) string { return fmt.Sprintf("%d %s", n, plural(n, "filter", "filters")) }

// details is a table with a column each for Create, Update and Delete, and
// the filters under them; updates show how many lines differ.
func (p *syncPlan) details() string {
	cell := func(items []item, counts bool) string {
		if len(items) == 0 {
			return dim("none")
		}
		lines := make([]string, len(items))
		for i, it := range items {
			lines[i] = it.Name
			if counts && !same(it.Source, it.Dest) {
				lines[i] += "  " + countText(it.Source, it.Dest)
			}
			if it.Status != "" {
				lines[i] += "  " + it.Status
			}
		}
		return strings.Join(lines, "\n")
	}
	table := ui.Table(
		[]string{createColour("Create"), updateColour("Update"), deleteColour("Delete")},
		[][]string{{cell(p.Creates, false), cell(p.Updates, true), cell(p.Deletes, false)}},
		false)
	if p.Order != nil {
		table += "Order: " + strings.Join(p.Order, ", ") + "\n"
	}
	return table
}

// choices are which kinds of change to make.
type choices struct{ create, update, delete, order bool }

// ---- directions ----

// sideNames are the two places filters live.
const (
	sideLocal  = "local"
	sideProton = "proton"
)

// direction reads --from and --to. Giving one is enough; the other is the
// remaining side. Neither given returns "", "".
func direction(from, to string) (src, dst string, err error) {
	for _, v := range []string{from, to} {
		if v != "" && v != sideLocal && v != sideProton {
			return "", "", fmt.Errorf("%q is not a side; use local or proton", v)
		}
	}
	other := func(s string) string {
		if s == sideLocal {
			return sideProton
		}
		return sideLocal
	}
	switch {
	case from == "" && to == "":
		return "", "", nil
	case from == "":
		from = other(to)
	case to == "":
		to = other(from)
	}
	if from == to {
		return "", "", fmt.Errorf("--from and --to are both %s; they must be different sides", from)
	}
	return from, to, nil
}

// ---- command ----

func runSync(args []string) int {
	fs, common := newFlagSet("sync")
	from := fs.String("from", "", "Copy from `side`: local or proton")
	to := fs.String("to", "", "Change `side`: local or proton")
	dryRun := fs.Bool("dry-run", false, "Show the changes without making them")
	filtersDir := fs.String("filters-dir", "", "Local .sieve files are in `dir` (default: the filters-path setting)")
	noCreate := fs.Bool("no-create", false, "Don't create filters that only exist on the source side")
	noUpdate := fs.Bool("no-update", false, "Don't update filters that differ")
	noDelete := fs.Bool("no-delete", false, "Don't delete filters that only exist on the side being changed")
	noConfirm := fs.Bool("no-confirm", false, "Don't ask; make the changes the flags allow")
	skipCheck := fs.Bool("skip-lint", false, "With --to proton: skip the offline lint, if it rejects a script Proton accepts; Proton still checks every script")
	noOrder := fs.Bool("no-order", false, "Don't change the order of the filters")
	showDiffs := fs.Bool("diff", false, "With --dry-run: also print the differences, git style")
	exitCode := fs.Bool("exit-code", false, "With --dry-run: exit with 2 if there is something to change")
	allowEmpty := fs.Bool("allow-empty", false, "With --no-confirm: delete every filter on Proton when there are no local ones")
	if exit, ok := common.parse(fs, args); !ok {
		return exit
	}
	src, dst, err := direction(*from, *to)
	if err == nil && src == "" {
		err = fmt.Errorf("choose a direction: --from local --to proton, or --from proton --to local")
	}
	if err == nil && !*dryRun && (*showDiffs || *exitCode) {
		err = fmt.Errorf("--diff and --exit-code need --dry-run")
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	toProton := dst == sideProton

	set, dir, ok := loadContext(common, *filtersDir)
	if !ok {
		return 1
	}

	// Everything local is checked before the session token is spent.
	local, ok := loadLocal(dir, !toProton)
	if !ok {
		return 1
	}
	if toProton && !*skipCheck && !checkScripts(dir, local) {
		fmt.Fprintln(os.Stderr, "Nothing was sent to Proton. If Proton accepts a script that lint rejects, pass --skip-lint.")
		return 1
	}
	state, ok := loadState(dir)
	if !ok {
		return 1
	}
	client, ok := buildClient(common)
	if !ok {
		return 1
	}
	remote, ok := listRemote(client)
	if !ok {
		return 1
	}

	var prepared *syncer.Result // the changes to Proton, as they will be made
	var with func(choices) *syncer.Plan
	// The filters.json a sync to local would save.
	localState := func(w choices) (*syncer.Plan, *sieve.State, error) {
		return syncer.PlanToLocalState(local, remote, state, w.create, w.update, w.delete, w.order)
	}
	if toProton {
		spin("Checking scripts with Proton Mail…")
		prepared, err = syncer.Prepare(local, filterList(remote), client, syncer.Options{Delete: true, AllowEmpty: true, State: state})
		stopSpinner()
		with = func(w choices) *syncer.Plan { return protonChanges(prepared, w).Plan() }
	} else {
		_, _, err = localState(choices{})
		with = func(w choices) *syncer.Plan {
			p, _, _ := localState(w) // it has just worked
			return p
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: sync failed: %v\n", err)
		return 1
	}
	plan := &syncPlan{Plan: with(choices{true, true, true, true}), toProton: toProton, with: with}
	if plan.Empty() {
		fmt.Println("Already in sync.")
		return 0
	}
	plan.wipe = len(local) == 0 && toProton || len(remote) == 0 && !toProton

	want := choices{create: !*noCreate, update: !*noUpdate, delete: !*noDelete, order: !*noOrder}
	if *dryRun {
		fmt.Println(heading(plan.title()) + dim("  (dry run, nothing changed)"))
		if w := plan.filtered(want).warning(); w != "" {
			fmt.Println(w)
		}
		fmt.Println()
		f := plan.filtered(want)
		fmt.Print(f.details())
		if *showDiffs {
			for _, c := range f.changes() {
				if l, r := f.sides(c.item); !same(l, r) {
					fmt.Println()
					fmt.Println(strings.Join(unifiedDiff(c.Name, l, r), "\n"))
				}
			}
		}
		if *exitCode && !f.Empty() {
			return 2
		}
		return 0
	}
	backup := backupDir(set, plan.dest())

	if !*noConfirm {
		if !canAsk("changed") {
			return 1
		}
		var go_ bool
		want, go_ = askSync(plan, want)
		if !go_ {
			d.skipPause = true
			return 0
		}
		if !unchanged(client, dir, both{local, remote, state}, []string{plan.dest()}) {
			return 1
		}
	}
	chosen := plan.filtered(want)
	if chosen.Empty() {
		fmt.Println("Nothing chosen, so nothing was changed.")
		return 0
	}
	if *noConfirm {
		// An empty folder is more often a mistake than a wish, and here nobody
		// is asked.
		if toProton && len(local) == 0 && len(chosen.Deletes) > 0 && !*allowEmpty {
			fmt.Fprintf(os.Stderr, "error: there are no local filters, so this would delete all %d filters on Proton; pass --allow-empty to do that\n", len(chosen.Deletes))
			return 1
		}
		if w := plan.filtered(want).warning(); w != "" {
			fmt.Fprintln(os.Stderr, w)
		}
	}

	// Back up the side that changes, and stop if that fails.
	before, beforeState := local, state
	if toProton {
		before = map[string]string{}
		for n, f := range remote {
			before[n] = f.Sieve
		}
		beforeState = protonState(remote)
	}
	backup, err = writeBackup(backup, set.BackupsKept, before, beforeState, chosen.event(common.account(), dir))
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: backing up the %s filters failed, so nothing was changed: %v\n", plan.dest(), err)
		return 1
	}

	var exit int
	if toProton {
		exit = applyToProton(protonChanges(prepared, want), client)
	} else {
		_, next, _ := localState(want)
		var failed []string
		exit, failed = applyToLocal(chosen, dir)
		keepFailed(next, state, failed)
		if saved, err := saveState(dir, state, next); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			exit = 1
		} else if saved {
			fmt.Printf("Updated %s.\n", sieve.StateFile)
		}
	}
	backedUp(map[string]string{plan.dest(): backup})
	return exit
}

// protonChanges are the prepared changes that are wanted.
func protonChanges(prepared *syncer.Result, want choices) *syncer.Result {
	r := prepared.Only(want.create, want.update, want.delete)
	r.KeepOrder = !want.order
	return r
}

func applyToProton(result *syncer.Result, client syncer.FilterClient) int {
	reorder := result.Order() != nil
	spin("Changing filters on Proton Mail…")
	syncer.Apply(result, client)
	stopSpinner()
	counts := map[syncer.Action]int{}
	for _, c := range result.Changes {
		if c.Err == nil {
			counts[c.Action]++
		}
	}
	fmt.Printf("Created %s, updated %s, deleted %s on Proton Mail.\n",
		filters(counts[syncer.ActionCreate]), filters(counts[syncer.ActionUpdate]), filters(counts[syncer.ActionDelete]))
	if reorder && len(result.Errors) == 0 {
		fmt.Println("Reordered the filters.")
	}
	return reportErrors(result)
}

// applyToLocal makes the plan's changes and returns the exit code and the
// names of the filters that failed.
func applyToLocal(p *syncPlan, dir string) (int, []string) {
	res, err := syncer.ApplyToLocal(dir, p.Plan)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		var all []string
		for _, c := range p.changes() {
			all = append(all, c.Name)
		}
		return 1, all
	}
	exit := 0
	for _, e := range res.Errors {
		fmt.Fprintf(os.Stderr, "error: %v\n", e)
		exit = 1
	}
	fmt.Printf("Created %s, updated %s, deleted %s in %s.\n", filters(res.Created), filters(res.Updated), filters(res.Deleted), dir)
	return exit, res.Failed
}

// ---- the questions ----

// The actions of the choice screen.
const (
	actionSync   = "Sync filters"
	actionDryRun = "Verify with a dry-run"
	actionView   = "View changes"
	actionCancel = "Cancel"
)

// askSync shows the choice screen, with the table of changes above the
// boxes. It returns the changes to make, and false if the person cancelled.
func askSync(p *syncPlan, want choices) (choices, bool) {
	where := "in Proton"
	if !p.toProton {
		where = "locally"
	}
	type kind struct {
		has    bool // whether there is anything of this kind to tick
		on     *bool
		text   string
		colour func(string) string
	}
	kinds := []kind{
		{len(p.Creates) > 0, &want.create, "Create " + filters(len(p.Creates)), createColour},
		{len(p.Updates) > 0, &want.update, "Update " + filters(len(p.Updates)), updateColour},
		{len(p.Deletes) > 0, &want.delete, "Delete " + filters(len(p.Deletes)) + " that only exist " + where, deleteColour},
	}
	if p.Order != nil {
		kinds = append(kinds, kind{true, &want.order, "Update the order", updateColour})
	}
	// chosen is what the boxes say right now; with no box for the order, that
	// stays as asked for.
	chosen := func(rows []ui.Row) choices {
		c := choices{create: rows[0].On, update: rows[1].On, delete: rows[2].On, order: want.order}
		if p.Order != nil {
			c.order = rows[3].On
		}
		return c
	}
	header := func(c choices, extra ...string) []string {
		f := p.filtered(c)
		out := []string{heading(p.title()), ""}
		if w := f.warning(); w != "" {
			out = append(out, w, "")
		}
		out = append(out, strings.TrimRight(f.details(), "\n"), "")
		return append(out, extra...)
	}
	for {
		var rows []ui.Row
		for _, k := range kinds {
			r := ui.Row{Text: k.text, Toggle: true, On: *k.on && k.has, Disabled: !k.has}
			if !r.Disabled {
				r.Text = k.colour(r.Text)
			}
			rows = append(rows, r)
		}
		rows = append(rows, ui.Row{}, ui.Row{Text: actionSync}, ui.Row{Text: actionDryRun}, ui.Row{Text: actionView}, ui.Row{Text: actionCancel})

		i, after, ok := d.showLive(func(rows []ui.Row) []string { return header(chosen(rows)) }, rows)
		for j, k := range kinds {
			*k.on = after[j].On
		}
		if !ok {
			return want, false
		}
		switch after[i].Text {
		case actionCancel:
			return want, false
		case actionView:
			viewChanges(p.filtered(want))
			continue
		case actionDryRun:
			checks := append(p.checks(), "")
			j, _, ok := d.showScreen(header(want, checks...), []ui.Row{{Text: actionSync}, {Text: actionCancel}})
			switch {
			case !ok:
				continue
			case j == 1:
				return want, false
			}
		}
		if p.filtered(want).Empty() {
			fmt.Fprintln(os.Stderr, "Tick at least one kind of change.")
			continue
		}
		return want, true
	}
}

// viewChanges lists the filters the plan changes; choosing one shows its two
// versions side by side.
func viewChanges(p *syncPlan) {
	changes := p.changes()
	var rows [][]ui.Cell
	for _, c := range changes {
		kind := c.kind
		if c.Status != "" {
			kind += ", " + c.Status
		}
		diff := ""
		if l, r := p.sides(c.item); !same(l, r) {
			diff = countText(l, r)
		}
		rows = append(rows, []ui.Cell{
			{Text: c.Name, Kind: ui.CellButton},
			{Text: c.colour(kind), Kind: ui.CellText},
			{Text: diff, Kind: ui.CellText},
		})
	}
	header := []string{heading(p.title()), ""}
	at := ui.GridPos{}
	for {
		ev, _, ok := d.showGrid(header, []string{"Name", "Change", "Diff"}, rows, []ui.Row{{Text: "Back"}}, at)
		at = ev.Pos
		if !ok || ev.Action == 0 {
			return
		}
		local, remote := p.sides(changes[ev.Pos.R].item)
		d.showScreen(append(sideBySide(local, remote), ""), []ui.Row{{Text: "Back"}})
	}
}

// checks are the lines of a dry run that say what was verified.
func (p *syncPlan) checks() []string {
	var bad []string
	for _, it := range append(slices.Clone(p.Creates), p.Updates...) {
		if r := sieve.Check(it.Name+".sieve", it.Source); len(r.Problems) > 0 {
			bad = append(bad, it.Name)
		}
	}
	lines := []string{"✅ Sieve filters are valid"}
	if len(bad) > 0 {
		lines = []string{red("❌ Sieve filters are not valid: " + strings.Join(bad, ", "))}
	}
	if p.toProton {
		lines = append(lines, "✅ Proton dry-run succeeded")
	}
	return lines
}
