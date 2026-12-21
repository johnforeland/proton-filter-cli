package cli

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/johnforeland/proton-filter-cli/internal/config"
	"github.com/johnforeland/proton-filter-cli/internal/ui"
	"github.com/johnforeland/proton-filter-cli/pkg/api"
)

// What sync, copy and delete share.

// loadContext reads the profile's settings and finds the filters folder.
func loadContext(common *commonFlags, filtersDir string) (config.Settings, string, bool) {
	set, err := loadSettings(common.account())
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: settings: %v\n", err)
		return set, "", false
	}
	dir, ok := resolveDir(filtersDir, common.account())
	return set, dir, ok
}

// canAsk reports whether there is a person to ask, and says how to go on
// without one. done is what didn't happen, such as "changed".
func canAsk(done string) bool {
	if d.interactive() {
		return true
	}
	fmt.Fprintf(os.Stderr, "error: not in a terminal, so nothing was %s; pass --no-confirm to go ahead without asking\n", done)
	return false
}

// unchanged reads the sides about to change again, and reports whether they
// are still as they were listed, so that what was approved is what happens
// and the backup holds what is replaced.
func unchanged(client *api.Client, dir string, was both, sides []string) bool {
	for _, side := range sides {
		name, same := "local", false
		if side == sideProton {
			now, ok := listRemote(client)
			if !ok {
				return false
			}
			name, same = "Proton", maps.EqualFunc(was.remote, now, func(a, b api.Filter) bool {
				return a.ID == b.ID && a.Status == b.Status && a.Sieve == b.Sieve
			})
		} else {
			now, ok := loadLocal(dir, true)
			if !ok {
				return false
			}
			same = maps.Equal(was.local, now)
		}
		if !same {
			fmt.Fprintf(os.Stderr, "error: the %s filters changed since they were listed, so nothing was changed; run the command again\n", name)
			return false
		}
	}
	return true
}

// unique drops repeated names, keeping the order.
func unique(names []string) []string {
	var out []string
	for _, n := range names {
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// block is a sentence ending in a colon, then the filters under it.
type block struct {
	text  string
	names []string
}

// lines is the block as a sentence, a blank line and one "- name" per filter.
func (b block) lines(colour func(string) string) []string {
	out := []string{b.text, ""}
	for _, n := range b.names {
		out = append(out, colour("- "+n))
	}
	return out
}

// blocksLines joins blocks with a blank line between them.
func blocksLines(blocks []block, colour func(string) string) []string {
	var out []string
	for i, b := range blocks {
		if i > 0 {
			out = append(out, "")
		}
		out = append(out, b.lines(colour)...)
	}
	return out
}

// confirmChanges shows what is about to happen, and asks to start. False goes
// back.
func confirmChanges(title string, blocks []block, colour func(string) string, start string) bool {
	header := append([]string{heading(title), ""}, blocksLines(blocks, colour)...)
	header = append(header, "")
	i, _, ok := d.showScreen(header, []ui.Row{{Text: start}, {Text: "Back"}})
	return ok && i == 0
}

// done prints the blocks of what was done, then where each side's old
// filters went.
func done(blocks []block, colour func(string) string, dirs map[string]string) {
	fmt.Println(strings.Join(blocksLines(blocks, colour), "\n"))
	fmt.Println()
	backedUp(dirs)
}

// backups names where the backup of each side will go.
func backups(set config.Settings, sides []string) map[string]string {
	dirs := map[string]string{}
	for _, side := range sides {
		dirs[side] = backupDir(set, side)
	}
	return dirs
}
