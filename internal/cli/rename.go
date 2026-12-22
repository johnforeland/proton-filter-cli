package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/johnforeland/proton-filter-cli/internal/safetext"
	"github.com/johnforeland/proton-filter-cli/internal/ui"
	"github.com/johnforeland/proton-filter-cli/pkg/api"
	"github.com/johnforeland/proton-filter-cli/pkg/sieve"
)

func runRename(args []string) int {
	fs, common := newFlagSet("rename")
	common.allowArgs = true
	dryRun := fs.Bool("dry-run", false, "Show the change without making it")
	filtersDir := fs.String("filters-dir", "", "Local .sieve files are in `dir` (default: the filters-path setting)")
	noConfirm := fs.Bool("no-confirm", false, "Don't ask before renaming")
	if exit, ok := common.parse(fs, args); !ok {
		return exit
	}
	wanted := common.args
	var err error
	switch {
	case len(wanted) != 0 && len(wanted) != 2:
		err = fmt.Errorf("give the filter's name and its new one")
	case len(wanted) == 0 && !d.interactive():
		err = fmt.Errorf("name the filter and its new name")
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

	var old, name string
	if len(wanted) == 2 {
		old, name = wanted[0], wanted[1]
	} else if old, name, ok = pickRename(b); !ok {
		d.skipPause = true
		return 0
	}
	if err := checkRename(b, dir, old, name); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}

	local, proton := b.inLocal(old), b.inRemote(old)
	where := "locally and on Proton"
	switch {
	case !local:
		where = "on Proton only"
	case !proton:
		where = "locally only"
	}
	change := []string{old + " → " + name}
	blocks := []block{{"Rename the following filter " + where + ":", change}}
	if *dryRun {
		fmt.Println(heading("Rename") + dim("  (dry run, nothing changed)"))
		fmt.Println()
		printBlocks(blocks, updateColour)
		return 0
	}
	if !*noConfirm {
		if !d.interactive() {
			fmt.Fprintln(os.Stderr, "error: not in a terminal, so nothing was changed; pass --no-confirm to go ahead without asking")
			return 1
		}
		if !confirmChanges("Confirm rename", blocks, updateColour, "Rename now") {
			d.skipPause = true
			return 0
		}
		if !unchanged(client, b.remote) {
			return 1
		}
	}
	exit := 0
	// Proton goes first, keeping the filter's ID and so its place; the file
	// follows only if that worked.
	if proton {
		f := b.remote[old]
		spin("Renaming on Proton Mail…")
		renamed, err := client.UpdateFilter(f.ID, name, f.Sieve, f.Status)
		// Proton turns a disabled filter on when it is updated.
		var off error
		if err == nil && f.Status == api.StatusDisabled && renamed.Status != f.Status {
			off = client.SetFilterEnabled(f.ID, false)
		}
		stopSpinner()
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: renaming %q on Proton Mail: %v\n", old, err)
			return 1
		}
		if off != nil {
			fmt.Fprintf(os.Stderr, "error: %q is renamed but now enabled on Proton Mail: %v\n", name, off)
			exit = 1
		}
	}
	if local {
		if err := os.Rename(filepath.Join(dir, old+".sieve"), filepath.Join(dir, name+".sieve")); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			if proton {
				printBlocks([]block{{"Renamed the following filter on Proton only:", change}}, updateColour)
			}
			return 1
		}
	}
	if b.state != nil {
		next := b.state.Clone()
		next.Rename(old, name)
		if _, err := saveState(dir, b.state, next); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			exit = 1
		}
	}
	printBlocks([]block{{"Renamed the following filter " + where + ":", change}}, updateColour)
	return exit
}

func printBlocks(blocks []block, colour func(string) string) {
	fmt.Println(strings.Join(blocksLines(blocks, colour), "\n"))
}

// checkRename refuses a rename that would fail or replace another filter.
func checkRename(b both, dir, old, name string) error {
	if !b.inLocal(old) && !b.inRemote(old) {
		return fmt.Errorf("no filter named %q", old)
	}
	file, err := sieve.FileName(name)
	if err != nil {
		return err
	}
	// LoadDir refuses such a file name.
	if strings.ContainsFunc(name, safetext.Hidden) {
		return fmt.Errorf("a filter name can't hold hidden characters")
	}
	if b.inLocal(name) || b.inRemote(name) {
		return fmt.Errorf("there is already a filter named %q", name)
	}
	// Where case doesn't count, "Spam" is "spam"'s file, but no other's.
	if target, err := os.Stat(filepath.Join(dir, file)); err == nil {
		source, err := os.Stat(filepath.Join(dir, old+".sieve"))
		if err != nil || !os.SameFile(source, target) {
			return fmt.Errorf("%s already exists in the filters folder", file)
		}
	}
	return nil
}

// pickRename asks which filter to rename, and to what. False means the person
// cancelled.
func pickRename(b both) (old, name string, ok bool) {
	names := b.names()
	var rows []ui.Row
	for _, n := range names {
		rows = append(rows, ui.Row{Text: n})
	}
	rows = append(rows, ui.Row{}, ui.Row{Text: "Cancel"})
	i, _, shown := d.showScreen([]string{heading("Rename a filter"), ""}, rows)
	if !shown || i >= len(names) {
		return "", "", false
	}
	name, err := d.readLine("New name: ")
	name = strings.TrimSpace(name)
	if err != nil || name == "" {
		return "", "", false
	}
	return names[i], name, true
}
