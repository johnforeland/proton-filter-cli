package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/johnforeland/proton-filter-cli/pkg/api"
	"github.com/johnforeland/proton-filter-cli/pkg/diff"
	"github.com/johnforeland/proton-filter-cli/pkg/sieve"
	"github.com/johnforeland/proton-filter-cli/pkg/syncer"

	"github.com/johnforeland/proton-filter-cli/internal/ui"

	"github.com/johnforeland/proton-filter-cli/internal/paths"
	"github.com/johnforeland/proton-filter-cli/internal/safetext"
)

// Throughout, "+" lines are only in the local file and "-" lines only on
// Proton Mail, whichever way a command copies.

// ---- colour ----

func style() ui.Styler { return ui.Styler{On: d.colour} }

func paint(code, s string) string { return style().Paint(code, s) }

func red(s string) string    { return style().Red(s) }
func green(s string) string  { return style().Green(s) }
func yellow(s string) string { return style().Yellow(s) }
func dim(s string) string    { return style().Dim(s) }
func bold(s string) string   { return style().Bold(s) }

func heading(s string) string      { return style().Heading(s) }
func createColour(s string) string { return style().Create(s) }
func updateColour(s string) string { return style().Update(s) }
func deleteColour(s string) string { return style().Delete(s) }

func plain(s string) string      { return ui.Plain(s) }
func visibleLen(s string) int    { return ui.VisibleLen(s) }
func termWidth() int             { return ui.TermWidth() }
func fit(s string, n int) string { return ui.Fit(s, n) }

// defaultShowGrid shows a grid on the terminal.
func defaultShowGrid(header, cols []string, rows [][]ui.Cell, actions []ui.Row, at ui.GridPos) (ui.GridEvent, [][]ui.Cell, bool) {
	return ui.ShowGrid(style(), header, cols, rows, actions, at)
}

// defaultShowBox shows a grid drawn as a bordered table.
func defaultShowBox(header, cols []string, rows [][]ui.Cell, actions []ui.Row, at ui.GridPos) (ui.GridEvent, [][]ui.Cell, bool) {
	return ui.ShowBoxGrid(style(), header, cols, rows, actions, at)
}

// ---- diff ----

func same(local, remote string) bool { return sieve.Same(local, remote) }

// diffCount is how many lines are only local (plus) and only on Proton (minus).
func diffCount(local, remote string) (plus, minus int) { return diff.Count(local, remote) }

func countText(local, remote string) string {
	plus, minus := diffCount(local, remote)
	return green(fmt.Sprintf("+%d", plus)) + " " + red(fmt.Sprintf("-%d", minus))
}

// unifiedDiff is a diff in git's style, from the Proton script to the local
// one, coloured when colour is on.
func unifiedDiff(name, local, remote string) []string {
	out := diff.Unified(name, local, remote)
	for i, l := range out {
		l = safetext.Visible(l)
		out[i] = l
		switch {
		case i < 3:
			out[i] = bold(l)
		case l == diff.NoDifferences:
			out[i] = dim(l)
		case strings.HasPrefix(l, "@@"):
			out[i] = paint("36", l)
		case l[0] == '+':
			out[i] = green(l)
		case l[0] == '-':
			out[i] = red(l)
		}
	}
	return out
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
		if errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintf(os.Stderr, "error: the filters folder doesn't exist: %s\nPoint to yours with '%s settings filters-path <dir>', or pass --filters-dir <dir>.\n", paths.Tilde(dir), prog())
			return nil, false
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

// filterList is the filters of a listing, without their names as keys.
func filterList(byName map[string]api.Filter) []api.Filter {
	return slices.Collect(maps.Values(byName))
}

// unchanged lists Proton again, after the person has had time to read a
// screen, and reports whether it is still what they were shown. When it isn't,
// it says so and the command changes nothing.
func unchanged(client *api.Client, shown map[string]api.Filter) bool {
	now, ok := listRemote(client)
	if !ok {
		return false
	}
	same := maps.EqualFunc(shown, now, func(a, b api.Filter) bool {
		return a.ID == b.ID && a.Status == b.Status && a.Priority == b.Priority && a.Sieve == b.Sieve
	})
	if !same {
		fmt.Fprintln(os.Stderr, "error: filters changed on Proton, so nothing was changed")
	}
	return same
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
