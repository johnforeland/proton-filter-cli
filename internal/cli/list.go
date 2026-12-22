package cli

import (
	"fmt"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/diff"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/sieve"
	"maps"
	"slices"

	"github.com/johnforeland/proton-filter-cli/v2/pkg/api"

	"github.com/johnforeland/proton-filter-cli/v2/internal/safetext"
	"github.com/johnforeland/proton-filter-cli/v2/internal/ui"

	"github.com/johnforeland/proton-filter-cli/v2/internal/paths"
)

// both holds the filters on each side: local files and filters on Proton Mail.
type both struct {
	local  map[string]string
	remote map[string]api.Filter
	state  *sieve.State // the local filters.json, nil if there is none
}

func (b both) names() []string {
	names := slices.Sorted(maps.Keys(b.remote))
	for n := range b.local {
		if _, ok := b.remote[n]; !ok {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	return names
}

func (b both) inLocal(n string) bool  { _, ok := b.local[n]; return ok }
func (b both) inRemote(n string) bool { _, ok := b.remote[n]; return ok }

func (b both) differs(n string) bool {
	return b.inLocal(n) && b.inRemote(n) && (!same(b.local[n], b.remote[n].Sieve) || b.statusDiffers(n))
}

// openBoth reads the local files and the filters on Proton Mail.
func openBoth(common *commonFlags, dir string, missingOK bool) (both, *api.Client, bool) {
	local, ok := loadLocal(dir, missingOK)
	if !ok {
		return both{}, nil, false
	}
	state, ok := loadState(dir)
	if !ok {
		return both{}, nil, false
	}
	client, ok := buildClient(common)
	if !ok {
		return both{}, nil, false
	}
	remote, ok := listRemote(client)
	if !ok {
		return both{}, nil, false
	}
	return both{local, remote, state}, client, true
}

// sideBySide is a filter's two versions in two columns, Proton on the left.
func sideBySide(local, remote string) []string {
	var rows []ui.SideRow
	for _, p := range diff.SideBySide(local, remote) {
		rows = append(rows, ui.SideRow{Left: safetext.Visible(p.Old), Right: safetext.Visible(p.New), LeftOn: p.Removed, RightOn: p.Added})
	}
	return ui.SideBySide(style(), "Proton", "local", rows, termWidth())
}

// showDiff shows one filter's differences side by side and waits for Back.
func showDiff(b both, name string) {
	d.showScreen(append(sideBySide(b.local[name], b.remote[name].Sieve), ""), []ui.Row{{Text: "Back"}})
}

func runList(args []string) int {
	fs, common := newFlagSet("list")
	filtersDir := fs.String("filters-dir", "", "Compare with .sieve files in `dir` (default: the filters-path setting)")
	showDiffs := fs.Bool("diff", false, "Also print the differences, git style")
	exitCode := fs.Bool("exit-code", false, "Exit with 2 if the two sides differ, and print the table")
	if exit, ok := common.parse(fs, args); !ok {
		return exit
	}
	dir, ok := resolveDir(*filtersDir, common.account())
	if !ok {
		return 1
	}
	b, _, ok := openBoth(common, dir, true)
	if !ok {
		return 1
	}
	names := b.names()
	if len(names) == 0 {
		fmt.Println("No filters on Proton Mail or in " + paths.Tilde(dir) + ".")
		return 0
	}

	type line struct{ name, status, state, diff string }
	var lines []line
	var differs []string
	for _, n := range names {
		status := "-"
		if f, ok := b.remote[n]; ok {
			status = "enabled"
			if f.Status != api.StatusEnabled {
				status = "disabled"
			}
		}
		l := line{name: n, status: status}
		switch {
		case !b.inLocal(n):
			l.state, l.diff = yellow("only on Proton"), countText("", b.remote[n].Sieve)
		case !b.inRemote(n):
			l.state, l.diff = yellow("only local"), countText(b.local[n], "")
		case !b.differs(n):
			l.state = dim("same")
		case same(b.local[n], b.remote[n].Sieve):
			word := "enabled"
			if b.state.IsDisabled(n) {
				word = "disabled"
			}
			l.state, l.diff = red("differs"), word+" locally"
		default:
			l.state, l.diff = red("differs"), countText(b.local[n], b.remote[n].Sieve)
			differs = append(differs, n)
		}
		lines = append(lines, l)
	}
	order := ""
	if now := protonNames(b.remote); !slices.Equal(now, b.state.Sort(now)) {
		order = yellow("The order on Proton differs from " + sieve.StateFile + ".")
	}
	exit := 0
	changed := func(n string) bool { return !b.inLocal(n) || !b.inRemote(n) || b.differs(n) }
	if *exitCode && (order != "" || slices.ContainsFunc(names, changed)) {
		exit = 2
	}

	if !d.interactive() || *exitCode || *showDiffs {
		var rows [][]string
		for _, l := range lines {
			rows = append(rows, []string{l.name, l.status, l.state, l.diff})
		}
		fmt.Print(ui.Table([]string{"Name", "Status", "Local", "Diff"}, rows, true))
		if *showDiffs {
			for _, n := range differs {
				fmt.Println()
				for _, d := range unifiedDiff(n, b.local[n], b.remote[n].Sieve) {
					fmt.Println(d)
				}
			}
		} else if len(differs) > 0 {
			fmt.Println(dim("\n+ only local, - only on Proton Mail. --diff shows the lines."))
		}
		if order != "" {
			fmt.Println(order)
		}
		return exit
	}

	var rows [][]ui.Cell
	for _, l := range lines {
		rows = append(rows, []ui.Cell{
			{Text: l.name, Kind: ui.CellButton},
			{Text: l.status, Kind: ui.CellText},
			{Text: l.state, Kind: ui.CellText},
			{Text: l.diff, Kind: ui.CellText},
		})
	}
	header := []string{heading("Filters"), dim("+ only local, - only on Proton Mail")}
	if order != "" {
		header = append(header, order)
	}
	header = append(header, "")
	at := ui.GridPos{}
	for {
		ev, _, ok := d.showGrid(header, []string{"Name", "Status", "Local", "Diff"}, rows, []ui.Row{{Text: "Back"}}, at)
		at = ev.Pos
		if !ok || ev.Action == 0 {
			d.skipPause = true
			return 0
		}
		showDiff(b, lines[ev.Pos.R].name)
	}
}
