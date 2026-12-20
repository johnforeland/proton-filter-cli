package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/johnforeland/proton-filter-cli/pkg/syncer"

	"github.com/johnforeland/proton-filter-cli/internal/ui"
)

// item is one filter a sync would change.
type item = syncer.Item

// syncPlan is what a sync in one direction would do.
type syncPlan struct {
	*syncer.Plan
	toProton bool
	wipe     bool   // the source side has nothing, so everything on the other goes
	restore  string // a restore from the backup with this label; "" for a sync
}

// title is "Sync local → Proton" or "Sync Proton → local".
func (p *syncPlan) title() string {
	if p.restore != "" {
		return "Restore " + p.dest() + " from " + p.restore
	}
	if p.toProton {
		return "Sync local → Proton"
	}
	return "Sync Proton → local"
}

// verb is what the plan is called on the confirmation screen.
func (p *syncPlan) verb() string {
	if p.restore != "" {
		return "restore"
	}
	return "sync"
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
	return &syncPlan{Plan: p.Only(want.create, want.update, want.delete), toProton: p.toProton, wipe: p.wipe, restore: p.restore}
}

func rules(n int) string { return fmt.Sprintf("%d %s", n, plural(n, "rule", "rules")) }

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
	noCreate := fs.Bool("no-create", false, "Don't create rules that only exist on the source side")
	noUpdate := fs.Bool("no-update", false, "Don't update rules that differ")
	noDelete := fs.Bool("no-delete", false, "Don't delete rules that only exist on the side being changed")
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
	if toProton {
		spin("Checking scripts with Proton Mail…")
		base, err = syncer.PlanToProton(local, client)
		stopSpinner()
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
		fmt.Print(plan.filtered(want).details())
		if w := plan.filtered(want).warning(); w != "" {
			fmt.Println(w)
		}
		fmt.Println(backupLine(plan.dest(), backupDir(set, plan.dest())))
		return 0
	}
	backup := backupDir(set, plan.dest())

	if !*noConfirm {
		if !d.interactive() {
			fmt.Fprintln(os.Stderr, "error: not in a terminal, so nothing was changed; pass --no-confirm to go ahead without asking")
			return 1
		}
		var go_ bool
		want, go_ = askSync(plan, want, backup)
		if !go_ {
			d.skipPause = true
			return 0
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
		fmt.Fprintln(os.Stderr, backupLine(plan.dest(), backup))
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
		fmt.Fprintf(os.Stderr, "error: backing up the %s rules failed, so nothing was changed: %v\n", plan.dest(), err)
		return 1
	}

	var exit int
	if toProton {
		exit = applyToProton(local, client, want)
	} else {
		exit = applyToLocal(plan, dir, want)
	}
	backedUp(map[string]string{plan.dest(): backup})
	return exit
}

func applyToProton(local map[string]string, client syncer.FilterClient, want choices) int {
	spin("Changing filters on Proton Mail…")
	result, err := syncer.Sync(local, client, syncer.Options{Delete: want.delete, NoCreate: !want.create, NoUpdate: !want.update, AllowEmpty: true})
	stopSpinner()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: sync failed: %v\n", err)
		return 1
	}
	counts := map[syncer.Action]int{}
	for _, c := range result.Changes {
		if c.Err == nil {
			counts[c.Action]++
		}
	}
	fmt.Printf("Created %s, updated %s, deleted %s on Proton Mail.\n",
		rules(counts[syncer.ActionCreate]), rules(counts[syncer.ActionUpdate]), rules(counts[syncer.ActionDelete]))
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
	fmt.Printf("Created %s, updated %s, deleted %s in %s.\n", rules(res.Created), rules(res.Updated), rules(res.Deleted), dir)
	return exit
}

// ---- the questions ----

// askSync shows the choice screen, then the confirmation. It returns the
// changes to make, and false if the person cancelled.
func askSync(p *syncPlan, want choices, backup string) (choices, bool) {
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
		{p.Creates, &want.create, "Create " + rules(len(p.Creates)), createColour},
		{p.Updates, &want.update, "Update " + rules(len(p.Updates)), updateColour},
		{p.Deletes, &want.delete, "Delete " + rules(len(p.Deletes)) + " that only exist " + where, deleteColour},
	}
	const (
		goOn, dryRun, details, cancel = 4, 5, 7, 8
	)
	for {
		var rows []ui.Row
		for _, k := range kinds {
			r := ui.Row{Text: k.text, Toggle: true, On: *k.on && len(k.items) > 0, Disabled: len(k.items) == 0}
			if !r.Disabled {
				r.Text = k.colour(r.Text)
			}
			rows = append(rows, r)
		}
		rows = append(rows, ui.Row{}, ui.Row{Text: "Go to confirmation"}, ui.Row{Text: "Verify with a dry-run"}, ui.Row{}, ui.Row{Text: "View details"}, ui.Row{Text: "Cancel"})

		header := []string{heading(p.title()), ""}
		if w := p.filtered(want).warning(); w != "" {
			header = append(header, w, "")
		}
		header = append(header, backupNote(p.dest(), backup)...)
		header = append(header, "")
		i, after, ok := d.showScreen(header, rows)
		for j, k := range kinds {
			*k.on = after[j].On
		}
		switch {
		case !ok || i == cancel:
			return want, false
		case i == details:
			fmt.Fprint(os.Stderr, p.details()+"\n")
			continue
		case i == dryRun:
			fmt.Fprintln(os.Stderr, heading(p.title())+dim("  (dry run, nothing changed)"))
			fmt.Fprint(os.Stderr, p.filtered(want).details())
			if w := p.filtered(want).warning(); w != "" {
				fmt.Fprintln(os.Stderr, w)
			}
			fmt.Fprintln(os.Stderr, backupLine(p.dest(), backup))
			fmt.Fprintln(os.Stderr)
			d.waitForKey()
			fmt.Fprintln(os.Stderr)
			continue
		case i != goOn:
			continue
		}
		if !want.create && !want.update && !want.delete {
			fmt.Fprintln(os.Stderr, "Tick at least one kind of change.")
			continue
		}
		if confirmSync(p, want, backup) {
			return want, true
		}
	}
}

// confirmSync shows a short summary and asks to start. False goes back.
func confirmSync(p *syncPlan, want choices, backup string) bool {
	width := termWidth()
	line := func(mark, verb string, items []item, colour func(string) string) string {
		text := fmt.Sprintf("%-3s %s %s", mark, verb, rules(len(items)))
		list := " (" + strings.Join(names(items), ", ") + ")"
		return colour(text + fit(list, max(10, width-len(text)-2)))
	}
	header := []string{heading("Confirm " + p.verb()), ""}
	if want.create && len(p.Creates) > 0 {
		header = append(header, line("+", "Create", p.Creates, createColour))
	}
	if want.update && len(p.Updates) > 0 {
		header = append(header, line("+/-", "Update", p.Updates, updateColour))
	}
	if want.delete && len(p.Deletes) > 0 {
		header = append(header, line("-", "Delete", p.Deletes, deleteColour))
	}
	header = append(header, "")
	if w := p.filtered(want).warning(); w != "" {
		header = append(header, w, "")
	}
	header = append(header, backupNote(p.dest(), backup)...)
	header = append(header, "")
	i, _, ok := d.showScreen(header, []ui.Row{{Text: "Start " + p.verb() + " now"}, {Text: "Back"}})
	return ok && i == 0
}
