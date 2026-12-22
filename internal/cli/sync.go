package cli

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/johnforeland/proton-filter-cli/pkg/sieve"
	"github.com/johnforeland/proton-filter-cli/pkg/syncer"

	"github.com/johnforeland/proton-filter-cli/internal/ui"
)

// item is one filter a sync would change.
type item = syncer.Item

// syncPlan is what a sync in one direction would do.
type syncPlan struct {
	*syncer.Plan
	toProton bool
	wipe     bool // the source side has nothing, so everything on the other goes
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
	return &syncPlan{Plan: p.Only(want.create, want.update, want.delete), toProton: p.toProton, wipe: p.wipe}
}

func filters(n int) string { return fmt.Sprintf("%d %s", n, plural(n, "filter", "filters")) }

func names(items []item) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Name
	}
	return out
}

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
			if counts {
				lines[i] += "  " + countText(it.Source, it.Dest)
			}
		}
		return strings.Join(lines, "\n")
	}
	return ui.Table(
		[]string{createColour("Create"), updateColour("Update"), deleteColour("Delete")},
		[][]string{{cell(p.Creates, false), cell(p.Updates, true), cell(p.Deletes, false)}},
		false)
}

// choices are which kinds of change to make.
type choices struct{ create, update, delete bool }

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
	if exit, ok := common.parse(fs, args); !ok {
		return exit
	}
	src, dst, err := direction(*from, *to)
	if err == nil && src == "" {
		err = fmt.Errorf("choose a direction: --from local --to proton, or --from proton --to local")
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	_ = src
	toProton := dst == sideProton

	set, err := loadSettings(common.account())
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: settings: %v\n", err)
		return 1
	}
	dir, ok := resolveDir(*filtersDir, common.account())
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
	client, ok := buildClient(common)
	if !ok {
		return 1
	}
	remote, ok := listRemote(client)
	if !ok {
		return 1
	}

	var base *syncer.Plan
	var prepared *syncer.Result // the changes to Proton, as they will be made
	if toProton {
		spin("Checking scripts with Proton Mail…")
		prepared, err = syncer.Prepare(local, filterList(remote), client, syncer.Options{Delete: true, AllowEmpty: true})
		stopSpinner()
		if err == nil {
			base = prepared.Plan()
		}
	} else {
		base, err = syncer.PlanToLocal(local, remote)
	}
	plan := &syncPlan{Plan: base, toProton: toProton}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: sync failed: %v\n", err)
		return 1
	}
	if plan.Empty() {
		fmt.Println("Already in sync.")
		return 0
	}
	plan.wipe = len(local) == 0 && toProton || len(remote) == 0 && !toProton

	want := choices{create: !*noCreate, update: !*noUpdate, delete: !*noDelete}
	if *dryRun {
		fmt.Println(heading(plan.title()) + dim("  (dry run, nothing changed)"))
		if w := plan.filtered(want).warning(); w != "" {
			fmt.Println(w)
		}
		fmt.Println()
		fmt.Print(plan.filtered(want).details())
		return 0
	}
	backup := backupDir(set, plan.dest())

	if !*noConfirm {
		if !d.interactive() {
			fmt.Fprintln(os.Stderr, "error: not in a terminal, so nothing was changed; pass --no-confirm to go ahead without asking")
			return 1
		}
		var go_ bool
		want, go_ = askSync(plan, want)
		if !go_ {
			d.skipPause = true
			return 0
		}
		if !unchanged(client, remote) {
			return 1
		}
	}
	if !want.create && !want.update && !want.delete {
		fmt.Println("Nothing chosen, so nothing was changed.")
		return 0
	}
	if *noConfirm {
		if w := plan.filtered(want).warning(); w != "" {
			fmt.Fprintln(os.Stderr, w)
		}
	}

	// Back up the side that changes, and stop if that fails.
	before := local
	if toProton {
		before = map[string]string{}
		for n, f := range remote {
			before[n] = f.Sieve
		}
	}
	if err := writeBackup(backup, set.BackupsKept, before, plan.filtered(want).event(common.account(), dir)); err != nil {
		fmt.Fprintf(os.Stderr, "error: backing up the %s filters failed, so nothing was changed: %v\n", plan.dest(), err)
		return 1
	}

	var exit int
	if toProton {
		exit = applyToProton(prepared.Only(want.create, want.update, want.delete), client)
	} else {
		exit = applyToLocal(plan, dir, want)
	}
	backedUp(map[string]string{plan.dest(): backup})
	return exit
}

func applyToProton(result *syncer.Result, client syncer.FilterClient) int {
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
	return reportErrors(result)
}

func applyToLocal(p *syncPlan, dir string, want choices) int {
	res, err := syncer.ApplyToLocal(dir, p.filtered(want).Plan)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	exit := 0
	for _, e := range res.Errors {
		fmt.Fprintf(os.Stderr, "error: %v\n", e)
		exit = 1
	}
	fmt.Printf("Created %s, updated %s, deleted %s in %s.\n", filters(res.Created), filters(res.Updated), filters(res.Deleted), dir)
	return exit
}

// ---- the questions ----

// askSync shows the choice screen, with the table of changes above the
// boxes. It returns the changes to make, and false if the person cancelled.
func askSync(p *syncPlan, want choices) (choices, bool) {
	where := "in Proton"
	if !p.toProton {
		where = "locally"
	}
	kinds := []struct {
		items  []item
		on     *bool
		text   string
		colour func(string) string
	}{
		{p.Creates, &want.create, "Create " + filters(len(p.Creates)), createColour},
		{p.Updates, &want.update, "Update " + filters(len(p.Updates)), updateColour},
		{p.Deletes, &want.delete, "Delete " + filters(len(p.Deletes)) + " that only exist " + where, deleteColour},
	}
	const (
		goOn, dryRun, cancel = 4, 5, 6
	)
	// chosen is what the boxes say right now.
	chosen := func(rows []ui.Row) choices {
		return choices{rows[0].On, rows[1].On, rows[2].On}
	}
	for {
		var rows []ui.Row
		for _, k := range kinds {
			r := ui.Row{Text: k.text, Toggle: true, On: *k.on && len(k.items) > 0, Disabled: len(k.items) == 0}
			if !r.Disabled {
				r.Text = k.colour(r.Text)
			}
			rows = append(rows, r)
		}
		rows = append(rows, ui.Row{}, ui.Row{Text: "Sync filters"}, ui.Row{Text: "Verify with a dry-run"}, ui.Row{Text: "Cancel"})

		i, after, ok := d.showLive(func(rows []ui.Row) []string {
			f := p.filtered(chosen(rows))
			header := []string{heading(p.title()), ""}
			if w := f.warning(); w != "" {
				header = append(header, w, "")
			}
			return append(header, strings.TrimRight(f.details(), "\n"), "")
		}, rows)
		for j, k := range kinds {
			*k.on = after[j].On
		}
		switch {
		case !ok || i == cancel:
			return want, false
		case i == dryRun:
			f := p.filtered(want)
			header := []string{heading(p.title()), ""}
			if w := f.warning(); w != "" {
				header = append(header, w, "")
			}
			header = append(header, strings.TrimRight(f.details(), "\n"), "")
			header = append(header, p.checks()...)
			header = append(header, "")
			j, _, ok := d.showScreen(header, []ui.Row{{Text: "Sync filters"}, {Text: "Cancel"}})
			switch {
			case !ok:
				continue
			case j == 1:
				return want, false
			}
		case i != goOn:
			continue
		}
		if !want.create && !want.update && !want.delete {
			fmt.Fprintln(os.Stderr, "Tick at least one kind of change.")
			continue
		}
		return want, true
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
