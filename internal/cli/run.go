package cli

import (
	"fmt"
	"os"
	"slices"

	"github.com/johnforeland/proton-filter-cli/internal/ui"
	"github.com/johnforeland/proton-filter-cli/pkg/api"
)

// allRules is the first row of the picker: it ticks every enabled filter.
const allRules = "All rules"

func runNotice() string {
	return yellow("Runs on every email in every existing folder.")
}

func runCmd(args []string) int {
	fs, common := newFlagSet("run")
	common.allowArgs = true
	all := fs.Bool("all", false, "Run every enabled filter on Proton")
	dryRun := fs.Bool("dry-run", false, "Show what would run without running it")
	filtersDir := fs.String("filters-dir", "", "Local .sieve files are in `dir` (default: the filters-path setting)")
	noConfirm := fs.Bool("no-confirm", false, "Don't ask before running")
	if exit, ok := common.parse(fs, args); !ok {
		return exit
	}
	wanted := common.args
	var err error
	switch {
	case *all && len(wanted) > 0:
		err = fmt.Errorf("give filter names or --all, not both")
	case len(wanted) == 0 && !*all && !d.interactive():
		err = fmt.Errorf("name the filters to run, or pass --all")
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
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

	var chosen []string
	everything := *all
	if len(wanted) > 0 || *all {
		if chosen, ok = namedRun(b, wanted); !ok {
			return 1
		}
	} else if chosen, everything, ok = pickRun(b); !ok {
		d.skipPause = true
		return 0
	}
	if len(chosen) == 0 {
		fmt.Println("Nothing to run: no enabled filters on Proton.")
		return 0
	}

	line := listOf("Run:", chosen)
	if *dryRun {
		fmt.Println(heading("Run") + dim("  (dry run, nothing changed)"))
		fmt.Println(line)
		fmt.Println(runNotice())
		return 0
	}
	if !*noConfirm {
		if !d.interactive() {
			fmt.Fprintln(os.Stderr, "error: not in a terminal, so nothing was run; pass --no-confirm to go ahead without asking")
			return 1
		}
		header := []string{heading("Confirm run"), "", line, "", runNotice(), ""}
		if i, _, ok := d.showScreen(header, []ui.Row{{Text: "Run now"}, {Text: "Back"}}); !ok || i != 0 {
			d.skipPause = true
			return 0
		}
	} else {
		fmt.Fprintln(os.Stderr, runNotice())
	}

	ids := make([]string, len(chosen))
	for i, n := range chosen {
		ids[i] = b.remote[n].ID
	}
	if err := client.ApplyFilters(ids, everything); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	fmt.Printf("Started %s on Proton Mail.\n", rules(len(chosen)))
	fmt.Println(dim("Proton runs them in the background; with many emails it can take a while."))
	return 0
}

// enabledOnProton lists the enabled filters on Proton, by name.
func enabledOnProton(b both) []string {
	var out []string
	for _, n := range b.names() {
		if f, ok := b.remote[n]; ok && f.Status == api.StatusEnabled {
			out = append(out, n)
		}
	}
	return out
}

// namedRun resolves the names given, or every enabled filter when none are.
func namedRun(b both, wanted []string) ([]string, bool) {
	if len(wanted) == 0 {
		return enabledOnProton(b), true
	}
	for _, n := range wanted {
		f, ok := b.remote[n]
		switch {
		case !ok:
			fmt.Fprintf(os.Stderr, "error: no filter named %q on Proton\n", n)
			return nil, false
		case f.Status != api.StatusEnabled:
			fmt.Fprintf(os.Stderr, "error: filter %q is disabled on Proton\n", n)
			return nil, false
		}
	}
	return slices.DeleteFunc(enabledOnProton(b), func(n string) bool { return !slices.Contains(wanted, n) }), true
}

// pickRun shows the filters on Proton, to tick the ones to run.
func pickRun(b both) (chosen []string, everything, ok bool) {
	names := []string{allRules}
	rows := [][]ui.Cell{{{Text: allRules}, {Kind: ui.CellCheck}, {Text: dim("—")}}}
	for _, n := range b.names() {
		f, ok := b.remote[n]
		if !ok {
			continue
		}
		names = append(names, n)
		box, note := ui.Cell{Kind: ui.CellCheck}, ui.Cell{Text: dim("—")}
		switch {
		case f.Status != api.StatusEnabled:
			box, note = ui.Cell{Text: dim("—")}, ui.Cell{Text: dim("disabled")}
		case b.differs(n):
			note = ui.Cell{Text: dim("differs from local")}
		}
		rows = append(rows, []ui.Cell{{Text: n}, box, note})
	}
	header := []string{heading("Run filters"), dim("Tick the filters to run on existing mail."), ""}
	actions := []ui.Row{{Text: "Go to confirmation"}, {Text: "Cancel"}}
	at := ui.GridPos{}
	for {
		ev, after, shown := d.showGrid(header, []string{"Name", "Run", ""}, rows, actions, at)
		rows, at = after, ev.Pos
		if !shown || ev.Action == 1 {
			return nil, false, false
		}
		chosen, everything = nil, false
		if rows[0][1].On {
			chosen, everything = enabledOnProton(b), true
		} else {
			for i, n := range names[1:] {
				if rows[i+1][1].On {
					chosen = append(chosen, n)
				}
			}
		}
		if len(chosen) == 0 {
			fmt.Fprintln(os.Stderr, "Tick at least one filter.")
			continue
		}
		return chosen, everything, true
	}
}
