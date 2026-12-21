package cli

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/johnforeland/proton-filter-cli/internal/ui"
	"github.com/johnforeland/proton-filter-cli/pkg/api"
)

// allFilters is the first row of the picker: it ticks every enabled filter.
const allFilters = "All filters"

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

	list := block{"", chosen}.lines(func(s string) string { return s })[2:]
	if *dryRun {
		fmt.Println(heading("Run") + dim("  (dry run, nothing changed)"))
		fmt.Println(runNotice())
		fmt.Println()
		fmt.Println(strings.Join(list, "\n"))
		return 0
	}
	if !*noConfirm {
		if !d.interactive() {
			fmt.Fprintln(os.Stderr, "error: not in a terminal, so nothing was run; pass --no-confirm to go ahead without asking")
			return 1
		}
		header := append([]string{heading("Confirm run"), runNotice(), ""}, list...)
		header = append(header, "")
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
	fmt.Printf("Started %s on Proton Mail.\n", filters(len(chosen)))
	fmt.Println(dim("Proton runs them in the background. It can take a while with many emails, so grab a coffee ☕"))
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

// pickRun shows the enabled filters on Proton, to tick the ones to run.
func pickRun(b both) (chosen []string, everything, ok bool) {
	names := enabledOnProton(b)
	rows := []ui.Row{{Text: allFilters, Toggle: true, All: true}}
	for _, n := range names {
		rows = append(rows, ui.Row{Text: n, Toggle: true})
	}
	rows = append(rows, ui.Row{}, ui.Row{Text: "Go to confirmation"}, ui.Row{Text: "Cancel"})
	header := []string{heading("Run filters"), "Choose filters to apply on all existing emails (in all existing folders)", ""}
	for {
		i, after, shown := d.showScreen(header, rows)
		rows = after
		if !shown || i == len(rows)-1 {
			return nil, false, false
		}
		chosen = nil
		for j, n := range names {
			if rows[0].On || rows[j+1].On {
				chosen = append(chosen, n)
			}
		}
		if len(chosen) == 0 {
			fmt.Fprintln(os.Stderr, "Tick at least one filter.")
			continue
		}
		return chosen, rows[0].On, true
	}
}
