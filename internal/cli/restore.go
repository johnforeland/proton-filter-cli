package cli

import (
	"fmt"
	"os"

	"github.com/johnforeland/proton-filter-cli/internal/backup"
	"github.com/johnforeland/proton-filter-cli/internal/ui"
	"github.com/johnforeland/proton-filter-cli/pkg/api"
	"github.com/johnforeland/proton-filter-cli/pkg/syncer"
)

// when is a backup's time as shown to people.
func when(e backup.Entry) string { return e.At.Format("2006-01-02 15:04:05") + " UTC" }

// madeBy says what made a backup: "sync, 3 rules".
func madeBy(e backup.Entry) string {
	if e.Event.Event == "" {
		return ""
	}
	return fmt.Sprintf("%s, %s", e.Event.Event, rules(len(e.Event.Changes)))
}

// chooseBackup picks one of the entries: by the name given, or from a
// screen. The bool is false when nothing was chosen; ok says whether that
// was an error.
func chooseBackup(entries []backup.Entry, name string) (e backup.Entry, picked, ok bool) {
	if name != "" {
		var found []backup.Entry
		for _, en := range entries {
			if en.Name == name {
				found = append(found, en)
			}
		}
		switch len(found) {
		case 0:
			fmt.Fprintf(os.Stderr, "error: no backup named %q\n", name)
			return e, false, false
		case 1:
			return found[0], true, true
		}
		fmt.Fprintf(os.Stderr, "error: %q exists for both sides; pass --side\n", name)
		return e, false, false
	}
	if !d.interactive() {
		fmt.Fprintln(os.Stderr, "error: not in a terminal; name the backup to restore, such as 20261220T201100Z")
		return e, false, false
	}
	rows := make([]ui.Row, 0, len(entries)+1)
	for _, en := range entries {
		rows = append(rows, ui.Row{Text: fmt.Sprintf("%-6s  %s  %s", en.Side, when(en), dim(madeBy(en)))})
	}
	rows = append(rows, ui.Row{Text: "Back"})
	i, _, chosen := d.showScreen([]string{heading("Restore a backup"), ""}, rows)
	if !chosen || i >= len(entries) {
		return e, false, true
	}
	return entries[i], true, true
}

func runRestore(args []string) int {
	fs, common := newFlagSet("restore")
	common.allowArgs = true
	side := fs.String("side", "", "Only backups of `side`: local or proton")
	dryRun := fs.Bool("dry-run", false, "Show the changes without making them")
	filtersDir := fs.String("filters-dir", "", "Local .sieve files are in `dir` (default: the filters-path setting)")
	noConfirm := fs.Bool("no-confirm", false, "Don't ask; make every change")
	if exit, ok := common.parse(fs, args); !ok {
		return exit
	}
	if len(common.args) > 1 {
		fmt.Fprintf(os.Stderr, "error: restore takes one backup, not %d\n", len(common.args))
		return 1
	}
	sides := []string{sideLocal, sideProton}
	switch *side {
	case "":
	case sideLocal, sideProton:
		sides = []string{*side}
	default:
		fmt.Fprintf(os.Stderr, "error: %q is not a side; use local or proton\n", *side)
		return 1
	}
	name := ""
	if len(common.args) == 1 {
		name = common.args[0]
	}

	set, err := loadSettings(common.account())
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: settings: %v\n", err)
		return 1
	}
	entries, err := backup.List(set.BackupDir, sides...)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: reading backups: %v\n", err)
		return 1
	}
	if len(entries) == 0 {
		fmt.Println("No backups yet.")
		return 0
	}
	chosen, picked, ok := chooseBackup(entries, name)
	if !ok {
		return 1
	}
	if !picked {
		d.skipPause = true
		return 0
	}
	snapshot, err := backup.Load(chosen.Dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: reading the backup: %v\n", err)
		return 1
	}

	// What the side being restored holds now, and how to change it.
	toProton := chosen.Side == sideProton
	var (
		plan   *syncer.Plan
		before map[string]string
		client *api.Client
		dir    string
	)
	if toProton {
		if client, ok = buildClient(common); !ok {
			return 1
		}
		remote, ok := listRemote(client)
		if !ok {
			return 1
		}
		before = map[string]string{}
		for n, f := range remote {
			before[n] = f.Sieve
		}
		spin("Checking scripts with Proton Mail…")
		plan, err = syncer.PlanToProton(snapshot, client)
		stopSpinner()
	} else {
		if dir, ok = resolveDir(*filtersDir, common.account()); !ok {
			return 1
		}
		if before, ok = loadLocal(dir, true); !ok {
			return 1
		}
		old := make(map[string]api.Filter, len(snapshot))
		for n, s := range snapshot {
			old[n] = api.Filter{Name: n, Sieve: s}
		}
		plan, err = syncer.PlanToLocal(before, old)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: restore failed: %v\n", err)
		return 1
	}
	p := &syncPlan{Plan: plan, toProton: toProton, restore: when(chosen), wipe: len(snapshot) == 0}
	if p.Empty() {
		fmt.Printf("%s already matches the backup from %s.\n", chosen.Side, when(chosen))
		return 0
	}

	want := choices{create: true, update: true, delete: true}
	dest := p.dest()
	if *dryRun {
		fmt.Println(heading(p.title()) + dim("  (dry run, nothing changed)"))
		fmt.Print(p.details())
		if w := p.warning(); w != "" {
			fmt.Println(w)
		}
		fmt.Println(backupLine(dest, backupDir(set, dest)))
		return 0
	}
	target := backupDir(set, dest)
	if !*noConfirm {
		if !d.interactive() {
			fmt.Fprintln(os.Stderr, "error: not in a terminal, so nothing was changed; pass --no-confirm to go ahead without asking")
			return 1
		}
		var proceed bool
		if want, proceed = askSync(p, want, target); !proceed {
			d.skipPause = true
			return 0
		}
	} else {
		if w := p.warning(); w != "" {
			fmt.Fprintln(os.Stderr, w)
		}
		fmt.Fprintln(os.Stderr, backupLine(dest, target))
	}

	// Back up the side as it is now, and stop if that fails.
	ev := p.filtered(want).event(common.account(), dir)
	if err := writeBackup(target, set.BackupsKept, before, ev); err != nil {
		fmt.Fprintf(os.Stderr, "error: backing up the %s rules failed, so nothing was changed: %v\n", dest, err)
		return 1
	}
	var exit int
	if toProton {
		exit = applyToProton(snapshot, client, want)
	} else {
		exit = applyToLocal(p, dir, want)
	}
	backedUp(map[string]string{dest: target})
	return exit
}
