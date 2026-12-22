package cli

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"time"

	"github.com/johnforeland/proton-filter-cli/v2/internal/backup"
	"github.com/johnforeland/proton-filter-cli/v2/internal/paths"
	"github.com/johnforeland/proton-filter-cli/v2/internal/ui"
)

// openInFileManager shows a folder in Finder, Explorer or the file manager.
func openInFileManager(dir string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", dir)
	case "windows":
		cmd = exec.Command("explorer", dir)
	default:
		cmd = exec.Command("xdg-open", dir)
	}
	return cmd.Start()
}

// ordinal is a day of the month, such as 2nd or 14th.
func ordinal(n int) string {
	suffix := "th"
	if n%100 < 11 || n%100 > 13 {
		switch n % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	return fmt.Sprintf("%d%s", n, suffix)
}

// when is a backup's time as people say it: today, yesterday, or the date.
func when(at, now time.Time) string {
	at, now = at.Local(), now.Local()
	day := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location()) }
	clock := at.Format("15:04:05")
	switch days := int(day(now).Sub(day(at)).Hours()/24 + 0.5); {
	case days == 0:
		return "today, " + clock
	case days == 1:
		return "yesterday, " + clock
	case at.Year() != now.Year():
		return fmt.Sprintf("%s %s %d, %s", ordinal(at.Day()), at.Month(), at.Year(), clock)
	}
	return fmt.Sprintf("%s %s, %s", ordinal(at.Day()), at.Month(), clock)
}

func runBackup(args []string) int {
	fs, common := newFlagSet("backup")
	backupRoot := fs.String("backup-dir", "", "Show the backups in `dir` (default: the account's backups folder)")
	if exit, ok := common.parse(fs, args); !ok {
		return exit
	}
	root, ok := backupFolder(common, *backupRoot)
	if !ok {
		return 1
	}
	entries, err := backup.List(root, sideProton, sideLocal)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: reading backups: %v\n", err)
		return 1
	}
	if len(entries) == 0 {
		fmt.Println("No backups yet.")
		return 0
	}
	if !d.interactive() {
		for _, e := range entries {
			fmt.Printf("%-6s  %s  %s\n", sideLabel(e.Side), when(e.At, d.now()), paths.Tilde(e.Dir))
		}
		return 0
	}

	var columns [2][]backup.Entry
	for _, e := range entries {
		if e.Side == sideProton {
			columns[0] = append(columns[0], e)
		} else {
			columns[1] = append(columns[1], e)
		}
	}
	var rows [][]ui.Cell
	for i := 0; i < max(len(columns[0]), len(columns[1])); i++ {
		row := make([]ui.Cell, 2)
		for c := range row {
			if i < len(columns[c]) {
				row[c] = ui.Cell{Kind: ui.CellButton, Text: when(columns[c][i].At, d.now())}
			}
		}
		rows = append(rows, row)
	}
	header := []string{heading("Backups"), ""}
	at := ui.GridPos{}
	for {
		ev, _, ok := d.showBox(header, []string{"Proton", "local"}, rows, []ui.Row{{Text: "Back"}}, at)
		at = ev.Pos
		if !ok || ev.Action == 0 {
			d.skipPause = true
			return 0
		}
		if i := ev.Pos.R; i < len(columns[ev.Pos.C]) {
			if err := d.openFolder(columns[ev.Pos.C][i].Dir); err != nil {
				fmt.Fprintf(os.Stderr, "error: opening the folder: %v\n", err)
			}
		}
	}
}
