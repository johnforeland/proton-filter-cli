package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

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
func bold(s string) string   { return paint("1", s) }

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

// unifiedDiff is a diff in git's style, from the Proton script to the local
// one, with three lines of context around each change.
func unifiedDiff(name, local, remote string) []string {
	ops := diffLines(local, remote)
	oldNo, newNo := make([]int, len(ops)+1), make([]int, len(ops)+1)
	o, n := 1, 1
	for i, l := range ops {
		oldNo[i], newNo[i] = o, n
		switch l[0] {
		case '-':
			o++
		case '+':
			n++
		default:
			o, n = o+1, n+1
		}
	}
	oldName, newName := "a/proton/"+name+".sieve", "b/local/"+name+".sieve"
	if strings.TrimSpace(remote) == "" {
		oldName = "/dev/null"
	}
	if strings.TrimSpace(local) == "" {
		newName = "/dev/null"
	}
	out := []string{
		bold("diff --git a/proton/" + name + ".sieve b/local/" + name + ".sieve"),
		bold("--- " + oldName),
		bold("+++ " + newName),
	}
	const context = 3
	for i := 0; i < len(ops); {
		if ops[i][0] == ' ' {
			i++
			continue
		}
		start, last := max(0, i-context), i
		for j := i; j < len(ops); j++ {
			if ops[j][0] != ' ' {
				last = j
			} else if j-last > 2*context {
				break
			}
		}
		end := min(len(ops), last+1+context)
		oldCount, newCount := 0, 0
		for _, l := range ops[start:end] {
			if l[0] != '+' {
				oldCount++
			}
			if l[0] != '-' {
				newCount++
			}
		}
		out = append(out, paint("36", fmt.Sprintf("@@ -%d,%d +%d,%d @@", oldNo[start], oldCount, newNo[start], newCount)))
		for _, l := range ops[start:end] {
			switch l[0] {
			case '+':
				out = append(out, green("+"+l[2:]))
			case '-':
				out = append(out, red("-"+l[2:]))
			default:
				out = append(out, " "+l[2:])
			}
		}
		i = end
	}
	if len(out) == 3 {
		out = append(out, dim("No differences."))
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

// fileName checks that a filter name from Proton Mail can be a file name in
// the folder, so a name can never write outside it.
func fileName(name string) (string, error) {
	switch {
	case name == "", strings.HasPrefix(name, "."), strings.ContainsAny(name, `/\`+"\x00"), name != strings.TrimSpace(name):
		return "", fmt.Errorf("filter name %q can't be used as a file name; rename it in Proton Mail", name)
	}
	return name + ".sieve", nil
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
