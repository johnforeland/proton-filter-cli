package cli

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/johnforeland/proton-filter-cli/v2/internal/ui"

	"github.com/johnforeland/proton-filter-cli/v2/pkg/credentials"
)

// chooseProfile lets the person pick a profile, or make a new one, and
// returns it. Esc keeps current. The choice is remembered in config.json, so
// the next menu starts with it selected.
func chooseProfile(current string) string {
	cfg, _, err := loadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return current
	}
	for {
		names := cfg.Profiles()
		rows := make([]ui.Row, 0, len(names)+2)
		for _, n := range names {
			rows = append(rows, ui.Row{Text: n, Focus: n == current})
		}
		rows = append(rows, ui.Row{}, ui.Row{Text: "New profile…"})
		i, _, ok := d.showScreen([]string{heading("Choose a profile"), ""}, rows)
		if !ok {
			return current
		}
		chosen := ""
		if i < len(names) {
			chosen = names[i]
		} else {
			name, err := d.readLine("Name of the new profile: ")
			name = strings.TrimSpace(name)
			if err != nil || name == "" {
				continue
			}
			if err := credentials.CheckProfile(name); err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n\n", err)
				continue
			}
			if _, err := folderOf(cfg, name); err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n\n", err)
				continue
			}
			chosen = name
		}
		cfg.Profile = chosen
		if err := saveConfig(cfg); err != nil {
			fmt.Fprintf(os.Stderr, "error: remembering the profile: %v\n", err)
		}
		return chosen
	}
}

// startProfile picks the profile the menu starts with: it asks when there is
// more than one, with the one used last selected.
func startProfile() string {
	cfg, _, err := loadConfig()
	if err != nil {
		return "default"
	}
	names := cfg.Profiles()
	previous := cfg.Profile
	if !slices.Contains(names, previous) {
		previous = "default"
	}
	if len(names) < 2 {
		return previous
	}
	return chooseProfile(previous)
}

// withProfile adds --profile to a menu entry's command line when the active
// profile isn't the default, so the line shown is the line that runs.
func withProfile(args []string) []string {
	if d.activeProfile == "default" {
		return args
	}
	return append(slices.Clone(args), "--profile", d.activeProfile)
}
