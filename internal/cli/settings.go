package cli

import (
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/johnforeland/proton-filter-cli/v2/internal/ui"

	"github.com/johnforeland/proton-filter-cli/v2/internal/paths"

	"github.com/johnforeland/proton-filter-cli/v2/internal/config"
)

func runSettings(args []string) int {
	fs, common := newFlagSet("settings")
	common.allowArgs = true
	if exit, ok := common.parse(fs, args); !ok {
		return exit
	}
	profile := common.account()
	s, err := loadSettings(profile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	file, _ := settingsFile(profile)

	switch rest := common.args; {
	case len(rest) == 2:
		if err := s.Set(rest[0], rest[1]); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
		if err := saveSettings(profile, s); err != nil {
			fmt.Fprintf(os.Stderr, "error: saving settings: %v\n", err)
			return 1
		}
		printSettings(profile, s, file)
		return 0
	case len(rest) != 0:
		fmt.Fprintf(os.Stderr, "error: use '%s settings <filters-path|backup-path|backups-kept> <value>'\n", prog())
		return 1
	case !d.interactive():
		printSettings(profile, s, file)
		return 0
	}

	keys := []string{"filters-path", "backup-path", "backups-kept"}
	const save, cancel = 4, 5
	focus := 0
	for {
		header := []string{heading("Settings for profile " + profile + " in " + paths.Tilde(file)), ""}
		rows := []ui.Row{
			{Text: fmt.Sprintf("filters-path    %s", paths.Tilde(s.FiltersDir))},
			{Text: fmt.Sprintf("backup-path     %s", paths.Tilde(s.BackupDir))},
			{Text: fmt.Sprintf("backups-kept    %d", s.BackupsKept)},
			{},
			{Text: "Save"},
			{Text: "Cancel"},
		}
		rows[focus].Focus = true
		i, _, ok := d.showScreen(header, rows)
		switch {
		case !ok || i == cancel:
			d.skipPause = true
			return 0
		case i == save:
			if err := saveSettings(profile, s); err != nil {
				fmt.Fprintf(os.Stderr, "error: saving settings: %v\n\n", err)
				continue
			}
			d.skipPause = true
			return 0
		}
		focus = i
		value, ok := d.readSetting(keys[i]+": ", i < 2)
		if !ok || strings.TrimSpace(value) == "" {
			continue
		}
		if err := s.Set(keys[i], value); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n\n", err)
		}
	}
}

func printSettings(profile string, s config.Settings, file string) {
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintf(w, "profile\t%s\n", profile)
	fmt.Fprintf(w, "filters-path\t%s\n", paths.Tilde(s.FiltersDir))
	fmt.Fprintf(w, "backup-path\t%s\n", paths.Tilde(s.BackupDir))
	fmt.Fprintf(w, "backups-kept\t%d\n", s.BackupsKept)
	_ = w.Flush()
	fmt.Println(dim("\nSaved in " + paths.Tilde(file) + ". Change one with 'settings <name> <value>'."))
}

// resolveDir is the folder of .sieve files: the --filters-dir flag if given,
// otherwise the filters-path setting, which is created if missing.
func resolveDir(flagValue, profile string) (string, bool) {
	if flagValue != "" {
		return flagValue, true
	}
	s, err := loadSettings(profile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: settings: %v\n", err)
		return "", false
	}
	// The folder in the settings is the app's own: make it if it's missing.
	if err := os.MkdirAll(s.FiltersDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "error: creating the filters folder: %v\n", err)
		return "", false
	}
	return s.FiltersDir, true
}

// account names the profile whose folder and settings a command uses.
func (c *commonFlags) account() string {
	if os.Getenv("PROTON_ACCESS_TOKEN") != "" {
		return "access-token"
	}
	return c.profile
}
