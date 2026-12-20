package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/johnforeland/proton-filter-cli/pkg/api"
	"github.com/johnforeland/proton-filter-cli/pkg/syncer"
)

// item is one filter a sync would change. source is the script being
// copied, dest the one it replaces.
type item struct {
	name, source, dest string
}

// syncPlan is what a sync in one direction would do.
type syncPlan struct {
	toCloud                   bool
	creates, updates, deletes []item
}

func (p *syncPlan) empty() bool {
	return len(p.creates)+len(p.updates)+len(p.deletes) == 0
}

// title is "Sync local → cloud" or "Sync cloud → local".
func (p *syncPlan) title() string {
	if p.toCloud {
		return "Sync local → cloud"
	}
	return "Sync cloud → local"
}

// dest names the side that changes, as "cloud" or "local".
func (p *syncPlan) dest() string {
	if p.toCloud {
		return "cloud"
	}
	return "local"
}

func rules(n int) string { return fmt.Sprintf("%d %s", n, plural(n, "rule", "rules")) }

func names(items []item) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.name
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
			lines[i] = it.name
			if counts {
				lines[i] += "  " + countText(it.source, it.dest)
			}
		}
		return strings.Join(lines, "\n")
	}
	return renderTable(
		[]string{createColour("Create"), updateColour("Update"), deleteColour("Delete")},
		[][]string{{cell(p.creates, false), cell(p.updates, true), cell(p.deletes, false)}},
		false)
}

// choices are which kinds of change to make.
type choices struct{ create, update, delete bool }

// ---- commands ----

func runSync(args []string) int      { return syncDirection(true, args) }
func runSyncLocal(args []string) int { return syncDirection(false, args) }

// syncDirection makes one side match the other: the cloud (Proton Mail)
// match the local files when toCloud, or the other way round.
func syncDirection(toCloud bool, args []string) int {
	name := "sync local"
	if toCloud {
		name = "sync cloud"
	}
	fs, common := newFlagSet(name)
	dryRun := fs.Bool("dry-run", false, "Show the changes without making them")
	filtersDir := fs.String("filters-dir", "./filters", "Local .sieve files are in `dir`")
	noCreate := fs.Bool("no-create", false, "Don't create rules that only exist on the other side")
	noUpdate := fs.Bool("no-update", false, "Don't update rules that differ")
	noDelete := fs.Bool("no-delete", false, "Don't delete rules that only exist on the side being changed")
	noConfirm := fs.Bool("no-confirm", false, "Don't ask; make the changes the flags allow")
	skipCheck := false
	if toCloud {
		fs.BoolVar(&skipCheck, "skip-lint", false, "Skip the offline lint, if it rejects a script Proton accepts; Proton still checks every script")
	}
	if exit, ok := common.parse(fs, args); !ok {
		return exit
	}
	set, err := loadSettings()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: settings: %v\n", err)
		return 1
	}

	// Everything local is checked before the session token is spent.
	local, ok := loadLocal(*filtersDir, !toCloud)
	if !ok {
		return 1
	}
	if toCloud && len(local) == 0 {
		fmt.Fprintf(os.Stderr, "error: %v in %q\n", syncer.ErrNothingToKeep, *filtersDir)
		return 1
	}
	if toCloud && !skipCheck && !checkScripts(*filtersDir, local) {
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
	if !toCloud && len(remote) == 0 {
		fmt.Fprintf(os.Stderr, "error: there are no filters on Proton Mail, so sync local would delete every file in %q\n", *filtersDir)
		return 1
	}

	var plan *syncPlan
	if toCloud {
		spin("Checking scripts with Proton Mail…")
		plan, err = planToCloud(local, client)
		stopSpinner()
	} else {
		plan, err = planToLocal(local, remote)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %s failed: %v\n", name, err)
		return 1
	}
	if plan.empty() {
		fmt.Println("Already in sync.")
		return 0
	}

	want := choices{create: !*noCreate, update: !*noUpdate, delete: !*noDelete}
	if *dryRun {
		fmt.Println(heading(plan.title()) + dim("  (dry run, nothing changed)"))
		fmt.Print(plan.details())
		return 0
	}
	profile := common.profile
	if os.Getenv("PROTON_ACCESS_TOKEN") != "" {
		profile = "access-token"
	}
	backup := backupDir(set, profile, plan.dest())

	if !*noConfirm {
		if !interactive() {
			fmt.Fprintln(os.Stderr, "error: not in a terminal, so nothing was changed; pass --no-confirm to go ahead without asking")
			return 1
		}
		var go_ bool
		want, go_ = askSync(plan, want, backup)
		if !go_ {
			skipPause = true
			return 0
		}
	}
	if !want.create && !want.update && !want.delete {
		fmt.Println("Nothing chosen, so nothing was changed.")
		return 0
	}

	// Back up the side that changes, and stop if that fails.
	before := local
	if toCloud {
		before = map[string]string{}
		for n, f := range remote {
			before[n] = f.Sieve
		}
	}
	if err := writeBackup(backup, set.BackupsKept, before); err != nil {
		fmt.Fprintf(os.Stderr, "error: backing up the %s rules failed, so nothing was changed: %v\n", plan.dest(), err)
		return 1
	}

	var exit int
	if toCloud {
		exit = applyToCloud(local, client, want)
	} else {
		exit = applyToLocal(plan, *filtersDir, want)
	}
	if backup != "" {
		fmt.Println(dim("Backup of the previous " + plan.dest() + " rules: " + backup))
	}
	return exit
}

// planToCloud plans with the syncer, which also has Proton check every new
// or changed script.
func planToCloud(local map[string]string, client syncer.FilterClient) (*syncPlan, error) {
	result, err := syncer.Sync(local, client, syncer.Options{DryRun: true, Delete: true})
	if err != nil {
		return nil, err
	}
	p := &syncPlan{toCloud: true}
	for _, c := range result.Changes {
		it := item{c.Name, c.Local, c.Remote}
		switch c.Action {
		case syncer.ActionCreate:
			p.creates = append(p.creates, it)
		case syncer.ActionUpdate:
			p.updates = append(p.updates, it)
		case syncer.ActionDelete:
			p.deletes = append(p.deletes, it)
		}
	}
	return p, nil
}

func planToLocal(local map[string]string, remote map[string]api.Filter) (*syncPlan, error) {
	p := &syncPlan{}
	for _, n := range slices.Sorted(maps.Keys(remote)) {
		if _, err := fileName(n); err != nil {
			return nil, err
		}
		script, exists := local[n]
		switch {
		case !exists:
			p.creates = append(p.creates, item{n, remote[n].Sieve, ""})
		case !same(script, remote[n].Sieve):
			p.updates = append(p.updates, item{n, remote[n].Sieve, script})
		}
	}
	for _, n := range slices.Sorted(maps.Keys(local)) {
		if _, ok := remote[n]; !ok {
			p.deletes = append(p.deletes, item{n, "", local[n]})
		}
	}
	return p, nil
}

func applyToCloud(local map[string]string, client syncer.FilterClient, want choices) int {
	spin("Changing filters on Proton Mail…")
	result, err := syncer.Sync(local, client, syncer.Options{Delete: want.delete, NoCreate: !want.create, NoUpdate: !want.update})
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
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	exit := 0
	done := [3]int{}
	write := func(it item) error {
		file, err := fileName(it.name)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, file), []byte(strings.TrimRight(it.source, "\n")+"\n"), 0o644)
	}
	for k, group := range [][]item{p.creates, p.updates, p.deletes} {
		if !(k == 0 && want.create || k == 1 && want.update || k == 2 && want.delete) {
			continue
		}
		for _, it := range group {
			var err error
			if k == 2 {
				err = os.Remove(filepath.Join(dir, it.name+".sieve"))
			} else {
				err = write(it)
			}
			if err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				exit = 1
				continue
			}
			done[k]++
		}
	}
	fmt.Printf("Created %s, updated %s, deleted %s in %s.\n", rules(done[0]), rules(done[1]), rules(done[2]), dir)
	return exit
}

// ---- the questions ----

// askSync shows the choice screen, then the confirmation. It returns the
// changes to make, and false if the person cancelled.
func askSync(p *syncPlan, want choices, backup string) (choices, bool) {
	where := "in cloud"
	if !p.toCloud {
		where = "locally"
	}
	kinds := []struct {
		items  []item
		on     *bool
		text   string
		colour func(string) string
	}{
		{p.creates, &want.create, "Create " + rules(len(p.creates)), createColour},
		{p.updates, &want.update, "Update " + rules(len(p.updates)), updateColour},
		{p.deletes, &want.delete, "Delete " + rules(len(p.deletes)) + " that only exist " + where, deleteColour},
	}
	for {
		var rows []row
		for _, k := range kinds {
			r := row{text: k.text, toggle: true, on: *k.on && len(k.items) > 0, disabled: len(k.items) == 0}
			if !r.disabled {
				r.text = k.colour(r.text)
			}
			rows = append(rows, r)
		}
		rows = append(rows, row{}, row{text: "Go to confirmation"}, row{text: "View details"}, row{text: "Cancel"})

		i, after, ok := showScreen([]string{heading(p.title()), ""}, rows)
		for j, k := range kinds {
			*k.on = after[j].on
		}
		switch {
		case !ok || i == 6:
			return want, false
		case i == 5:
			fmt.Fprint(os.Stderr, p.details()+"\n")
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
	header := []string{heading("Confirm sync"), ""}
	if want.create && len(p.creates) > 0 {
		header = append(header, line("+", "Create", p.creates, createColour))
	}
	if want.update && len(p.updates) > 0 {
		header = append(header, line("+/-", "Update", p.updates, updateColour))
	}
	if want.delete && len(p.deletes) > 0 {
		header = append(header, line("-", "Delete", p.deletes, deleteColour))
	}
	header = append(header, "")
	if backup == "" {
		header = append(header, dim("No backup will be made: backups are off in settings."))
	} else {
		header = append(header, "A backup of the existing "+p.dest()+" rules will be stored at", backup,
			dim("(path and number of backups kept can be changed in settings)"))
	}
	header = append(header, "")
	i, _, ok := showScreen(header, []row{{text: "Start sync now"}, {text: "Back"}})
	return ok && i == 0
}
