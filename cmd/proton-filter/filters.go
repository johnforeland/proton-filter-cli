package main

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"golang.org/x/term"

	"github.com/johnforeland/proton-filter-cli/pkg/api"
	"github.com/johnforeland/proton-filter-cli/pkg/sieve"
	"github.com/johnforeland/proton-filter-cli/pkg/syncer"
)

// Throughout, "+" lines are only in the local file and "-" lines only on
// Proton Mail, whichever way a command copies.

// ---- colour ----

// colour is on when stdout is a terminal; a variable so tests can turn it off.
var colour = term.IsTerminal(int(os.Stdout.Fd()))

func paint(code, s string) string {
	if !colour || s == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func red(s string) string    { return paint("31", s) }
func green(s string) string  { return paint("32", s) }
func yellow(s string) string { return paint("33", s) }
func dim(s string) string    { return paint("2", s) }

// ---- diff ----

func lines(script string) []string {
	s := strings.ReplaceAll(strings.TrimSpace(script), "\r\n", "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func same(local, remote string) bool {
	return strings.TrimSpace(local) == strings.TrimSpace(remote)
}

// diffLines compares local with remote line by line, longest common
// subsequence first. Each line starts with "+ ", "- " or "  ".
func diffLines(local, remote string) []string {
	a, b := lines(local), lines(remote)
	lcs := make([][]int, len(a)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	var out []string
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			out = append(out, "  "+a[i])
			i, j = i+1, j+1
		case j < len(b) && (i == len(a) || lcs[i][j+1] >= lcs[i+1][j]):
			out = append(out, "- "+b[j])
			j++
		default:
			out = append(out, "+ "+a[i])
			i++
		}
	}
	return out
}

// diffCount is how many lines are only local (plus) and only on Proton (minus).
func diffCount(local, remote string) (plus, minus int) {
	for _, l := range diffLines(local, remote) {
		switch l[0] {
		case '+':
			plus++
		case '-':
			minus++
		}
	}
	return plus, minus
}

func countText(local, remote string) string {
	plus, minus := diffCount(local, remote)
	return green(fmt.Sprintf("+%d", plus)) + " " + red(fmt.Sprintf("-%d", minus))
}

// printDiff prints the changed lines with two lines of context around them.
func printDiff(local, remote string) {
	d := diffLines(local, remote)
	show := make([]bool, len(d))
	for i, l := range d {
		if l[0] != ' ' {
			for k := max(0, i-2); k <= min(len(d)-1, i+2); k++ {
				show[k] = true
			}
		}
	}
	skipped := false
	for i, l := range d {
		if !show[i] {
			if !skipped {
				fmt.Println(dim("    …"))
			}
			skipped = true
			continue
		}
		skipped = false
		switch l[0] {
		case '+':
			fmt.Println("    " + green(l))
		case '-':
			fmt.Println("    " + red(l))
		default:
			fmt.Println("    " + dim(l))
		}
	}
}

// ---- shared steps ----

// loadLocal reads the .sieve files; a missing folder counts as empty when
// missingOK is set.
func loadLocal(dir string, missingOK bool) (map[string]string, bool) {
	local, err := sieve.LoadDir(dir)
	if err != nil {
		if missingOK && errors.Is(err, fs.ErrNotExist) {
			return map[string]string{}, true
		}
		fmt.Fprintf(os.Stderr, "error: loading filters from %q: %v\n", dir, err)
		return nil, false
	}
	return local, true
}

// listRemote fetches every filter, by name, and refuses duplicate names,
// which no local folder could hold.
func listRemote(client *api.Client) (map[string]api.Filter, bool) {
	spin("Loading filters…")
	filters, err := client.ListFilters()
	stopSpinner()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: listing filters: %v\n", err)
		return nil, false
	}
	byName := make(map[string]api.Filter, len(filters))
	for _, f := range filters {
		if _, dup := byName[f.Name]; dup {
			fmt.Fprintf(os.Stderr, "error: two filters on Proton Mail are named %q; rename or remove one there\n", f.Name)
			return nil, false
		}
		byName[f.Name] = f
	}
	return byName, true
}

// fileName checks that a filter name from Proton Mail can be a file name in
// the folder, so a name can never write outside it.
func fileName(name string) (string, error) {
	switch {
	case name == "", strings.HasPrefix(name, "."), strings.ContainsAny(name, `/\`+"\x00"), name != strings.TrimSpace(name):
		return "", fmt.Errorf("filter name %q can't be used as a file name; rename it in Proton Mail", name)
	}
	return name + ".sieve", nil
}

// confirm asks whether to go on, unless noConfirm is set. "View details"
// calls details and asks again. When it returns false, the command ends
// with exit: 0 if the person stopped it, 1 if there was no terminal to ask in.
func confirm(question, action string, noConfirm bool, details func()) (ok bool, exit int) {
	if noConfirm {
		return true, 0
	}
	if !interactive() {
		fmt.Fprintln(os.Stderr, "error: not in a terminal, so nothing was changed; pass --no-confirm to go ahead without asking")
		return false, 1
	}
	for {
		i, ok := choose(question, []string{action, "View details", "Stop"})
		switch {
		case !ok || i == 2:
			fmt.Fprintln(os.Stderr, "Stopped. Nothing was changed.")
			skipPause = true
			return false, 0
		case i == 0:
			return true, 0
		}
		details()
		fmt.Println()
	}
}

// ---- list ----

func runList(args []string) int {
	fs, common := newFlagSet("list")
	filtersDir := fs.String("filters-dir", "./filters", "Compare with .sieve files in `dir`")
	showDiff := fs.Bool("diff", false, "Also print the lines that differ")
	if exit, ok := common.parse(fs, args); !ok {
		return exit
	}
	local, ok := loadLocal(*filtersDir, true)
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
	if len(remote) == 0 && len(local) == 0 {
		fmt.Println("No filters on Proton Mail or in " + *filtersDir + ".")
		return 0
	}

	names := slices.Sorted(maps.Keys(remote))
	for _, n := range slices.Sorted(maps.Keys(local)) {
		if _, ok := remote[n]; !ok {
			names = append(names, n)
		}
	}
	slices.Sort(names)

	var rows [][]string
	var differs []string
	for _, n := range names {
		f, onProton := remote[n]
		script, isLocal := local[n]
		status := "-"
		if onProton {
			status = "enabled"
			if f.Status != api.StatusEnabled {
				status = "disabled"
			}
		}
		var state, diff string
		switch {
		case !isLocal:
			state, diff = yellow("only on Proton"), countText("", f.Sieve)
		case !onProton:
			state, diff = yellow("only local"), countText(script, "")
		case same(script, f.Sieve):
			state, diff = dim("same"), ""
		default:
			state, diff = red("differs"), countText(script, f.Sieve)
			differs = append(differs, n)
		}
		rows = append(rows, []string{n, status, state, diff})
	}
	fmt.Print(renderTable([]string{"Name", "Status", "Local", "Diff"}, rows, true))

	if *showDiff {
		for _, n := range differs {
			fmt.Printf("\n%s\n", n)
			printDiff(local[n], remote[n].Sieve)
		}
	} else if len(differs) > 0 {
		fmt.Println(dim("\n+ only in the local file, - only on Proton Mail. --diff shows the lines."))
	}
	return 0
}

func reportErrors(result *syncer.Result) int {
	if len(result.Errors) > 0 {
		fmt.Fprintln(os.Stderr, "\nErrors:")
		for _, e := range result.Errors {
			fmt.Fprintf(os.Stderr, "  - %v\n", e)
		}
		return 1
	}
	return 0
}

// ---- fetch ----

type localAction string

const (
	writeNew  localAction = "new"
	overwrite localAction = "change"
)

type localChange struct {
	action        localAction
	name, file    string
	local, remote string
}

// runFetch copies chosen filters from Proton Mail into local files.
func runFetch(args []string) int {
	fs, common := newFlagSet("fetch")
	common.allowArgs = true
	dryRun := fs.Bool("dry-run", false, "Show the changes without making them")
	filtersDir := fs.String("filters-dir", "./filters", "Write .sieve files to `dir`")
	noConfirm := fs.Bool("no-confirm", false, "Don't ask before overwriting local files")
	all := fs.Bool("all", false, "Fetch every filter")
	if exit, ok := common.parse(fs, args); !ok {
		return exit
	}
	wanted := fs.Args()
	if len(wanted) == 0 && !*all && !interactive() {
		fmt.Fprintln(os.Stderr, "error: name the filters to fetch, or pass --all")
		return 1
	}

	local, ok := loadLocal(*filtersDir, true)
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

	var names []string
	switch {
	case len(wanted) > 0:
		for _, n := range wanted {
			if _, ok := remote[n]; !ok {
				fmt.Fprintf(os.Stderr, "error: no filter named %q on Proton Mail\n", n)
				return 1
			}
		}
		names = wanted
	case !*all:
		if len(remote) == 0 {
			fmt.Println("No filters on Proton Mail.")
			return 0
		}
		names = pickFilters(remote, local)
		if names == nil {
			fmt.Fprintln(os.Stderr, "Stopped. Nothing was changed.")
			skipPause = true
			return 0
		}
	default:
		names = slices.Sorted(maps.Keys(remote))
	}
	var changes []localChange
	for _, n := range names {
		f := remote[n]
		script, exists := local[n]
		if exists && same(script, f.Sieve) {
			continue
		}
		file, err := fileName(n)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
		action := writeNew
		if exists {
			action = overwrite
		}
		changes = append(changes, localChange{action, n, filepath.Join(*filtersDir, file), script, f.Sieve})
	}
	if len(changes) == 0 {
		fmt.Println("The local files are up to date.")
		return 0
	}
	if *dryRun {
		printLocalPlan(changes, true)
		return 0
	}
	counts := map[localAction]int{}
	for _, c := range changes {
		counts[c.action]++
	}
	// Writing new files loses nothing, so only overwrites ask.
	if counts[overwrite] > 0 {
		question := fmt.Sprintf("Local files: %d new, %d overwritten. Go ahead?", counts[writeNew], counts[overwrite])
		if ok, exit := confirm(question, "Write files", *noConfirm, func() { printLocalPlan(changes, true) }); !ok {
			return exit
		}
	}

	if err := os.MkdirAll(*filtersDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	exit := 0
	for _, c := range changes {
		if err := os.WriteFile(c.file, []byte(strings.TrimRight(c.remote, "\n")+"\n"), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			exit = 1
		}
	}
	printLocalPlan(changes, false)
	return exit
}

// pickFilters lets the person tick the filters to fetch. Filters whose
// local file differs are red. It returns nil if they stop.
func pickFilters(remote map[string]api.Filter, local map[string]string) []string {
	names := slices.Sorted(maps.Keys(remote))
	width := 0
	for _, n := range names {
		width = max(width, len(n))
	}
	items := make([]string, len(names))
	for i, n := range names {
		script, exists := local[n]
		switch {
		case !exists:
			items[i] = fmt.Sprintf("%-*s  \x1b[2mnew\x1b[0m", width, n)
		case same(script, remote[n].Sieve):
			items[i] = fmt.Sprintf("%-*s  \x1b[2msame as local\x1b[0m", width, n)
		default:
			plus, minus := diffCount(script, remote[n].Sieve)
			items[i] = fmt.Sprintf("\x1b[31m%-*s  differs locally (+%d -%d)\x1b[0m", width, n, plus, minus)
		}
	}
	chosen, ok := chooseMany("Which filters do you want to fetch?", items)
	if !ok || len(chosen) == 0 {
		return nil
	}
	out := make([]string, len(chosen))
	for i, c := range chosen {
		out[i] = names[c]
	}
	return out
}

func printLocalPlan(changes []localChange, planned bool) {
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	counts := map[localAction]int{}
	for _, c := range changes {
		counts[c.action]++
		label := green("new")
		if c.action == overwrite {
			label = yellow("change")
		}
		fmt.Fprintf(w, "  %s\t%s\t%s\n", label, c.file, countText(c.local, c.remote))
	}
	_ = w.Flush()
	if planned {
		for _, c := range changes {
			if c.action == overwrite {
				fmt.Printf("\n%s\n", c.file)
				printDiff(c.local, c.remote)
			}
		}
	}
	verb := ""
	if planned {
		verb = "would be "
	}
	fmt.Printf("\nlocal files %s%d new, %d changed\n", verb, counts[writeNew], counts[overwrite])
}
