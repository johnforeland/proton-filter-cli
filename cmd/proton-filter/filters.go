package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/johnforeland/proton-filter-cli/pkg/api"
	"github.com/johnforeland/proton-filter-cli/pkg/diff"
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
func bold(s string) string   { return paint("1", s) }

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
			fmt.Fprintf(os.Stderr, "error: the filters folder doesn't exist: %s\nPoint to yours with '%s settings filters-path <dir>', or pass --filters-dir <dir>.\n", tilde(dir), prog())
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
