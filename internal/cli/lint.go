package cli

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/johnforeland/proton-filter-cli/v2/pkg/sieve"

	"github.com/johnforeland/proton-filter-cli/v2/internal/paths"
	"github.com/johnforeland/proton-filter-cli/v2/internal/safetext"
)

// ---- check ----

func runCheck(args []string) int {
	fs, common := newFlagSet("lint")
	filtersDir := fs.String("filters-dir", "", "Read .sieve files from `dir` (default: the account's filters folder)")
	if exit, ok := common.parse(fs, args); !ok {
		return exit
	}
	dir, ok := *filtersDir, true
	if dir == "" {
		dir, ok = filtersFolder(common, "")
	}
	if !ok {
		return 1
	}
	local, ok := loadLocal(dir, false)
	if !ok {
		return 1
	}
	if len(local) == 0 {
		fmt.Fprintf(os.Stderr, "error: no .sieve files in %s\n", paths.Tilde(dir))
		return 1
	}
	state, ok := loadState(dir)
	if !ok || !checkScripts(dir, local) {
		return 1
	}
	if unknown := state.Unknown(local); len(unknown) > 0 {
		fmt.Fprintf(os.Stderr, "note: %s names filters with no .sieve file: %s\n", sieve.StateFile, safetext.Visible(strings.Join(unknown, ", ")))
	}
	fmt.Printf("%d %s OK\n", len(local), plural(len(local), "filter", "filters"))
	return 0
}

// checkScripts checks every script offline, in name order, and prints each
// problem as file:line:col. It reports whether all of them passed.
func checkScripts(dir string, local map[string]string) bool {
	ok := true
	partial := 0
	var exts []string
	for _, name := range slices.Sorted(maps.Keys(local)) {
		file := filepath.Join(dir, name+".sieve")
		result := sieve.Check(file, local[name])
		for _, p := range result.Problems {
			fmt.Fprintln(os.Stderr, safetext.Visible(p.String()))
			ok = false
		}
		if len(result.Partial) > 0 {
			partial++
			for _, e := range result.Partial {
				if !slices.Contains(exts, e) {
					exts = append(exts, e)
				}
			}
		}
	}
	if partial > 0 {
		slices.Sort(exts)
		fmt.Fprintf(os.Stderr, "note: %d of %d %s use %s, which lint can't run; only syntax and extensions were checked for those\n",
			partial, len(local), plural(len(local), "filter", "filters"), strings.Join(exts, " or "))
	}
	return ok
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
