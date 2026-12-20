package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/johnforeland/proton-filter-cli/internal/ui"

	"github.com/johnforeland/proton-filter-cli/internal/paths"
)

// settings are kept in one JSON file per profile, next to its filters and
// backups (where depends on the layout, see layout.go). In the file the two
// folders are relative to the file, so it can be committed; in memory they
// are absolute.
type settings struct {
	// FiltersDir holds the .sieve files, unless --filters-dir says otherwise.
	FiltersDir string `json:"filters_dir"`
	// BackupDir holds the backups made before each change.
	BackupDir string `json:"backup_dir"`
	// BackupsKept is how many backups to keep per side, at least 1:
	// every change makes a backup.
	BackupsKept int `json:"backups_kept"`
}

// appDir is the app's folder; every profile has a folder in it. A variable so
// tests can move it.
var appDir = func() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "proton-filter"), nil
}

func settingsFile(profile string) (string, error) {
	dir, err := profileFolder(profile)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "settings.json"), nil
}

func defaultSettings(profile string) (settings, error) {
	dir, err := profileFolder(profile)
	if err != nil {
		return settings{}, err
	}
	return settings{FiltersDir: filepath.Join(dir, "filters"), BackupDir: filepath.Join(dir, "backups"), BackupsKept: 10}, nil
}

func loadSettings(profile string) (settings, error) {
	s, err := defaultSettings(profile)
	if err != nil {
		return s, err
	}
	file, err := settingsFile(profile)
	if err != nil {
		return s, err
	}
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		// Before profiles had their own settings, one file held how many
		// backups to keep.
		if app, aerr := appDir(); aerr == nil {
			if old, rerr := os.ReadFile(filepath.Join(app, "settings.json")); rerr == nil {
				var legacy settings
				if json.Unmarshal(old, &legacy) == nil && legacy.BackupsKept >= 1 {
					s.BackupsKept = legacy.BackupsKept
				}
			}
		}
		return s, nil
	}
	if err != nil {
		return s, err
	}
	d := s
	if err := json.Unmarshal(data, &s); err != nil {
		return s, fmt.Errorf("reading %s: %w", file, err)
	}
	if s.BackupsKept < 1 {
		s.BackupsKept = d.BackupsKept
	}
	// Relative folders are relative to the settings file.
	here := filepath.Dir(file)
	for _, f := range []struct{ got, def *string }{{&s.BackupDir, &d.BackupDir}, {&s.FiltersDir, &d.FiltersDir}} {
		switch {
		case *f.got == "":
			*f.got = *f.def
		case !filepath.IsAbs(*f.got):
			*f.got = filepath.Join(here, *f.got)
		}
	}
	return s, nil
}

func saveSettings(profile string, s settings) error {
	file, err := settingsFile(profile)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	// Folders are written relative to the file, so the file can be committed.
	here := filepath.Dir(file)
	for _, f := range []*string{&s.FiltersDir, &s.BackupDir} {
		if rel, err := filepath.Rel(here, *f); err == nil {
			*f = rel
		}
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(file, append(data, '\n'), 0o600)
}

// setSetting changes one setting by its command-line name.
func setSetting(s *settings, key, value string) error {
	switch key {
	case "filters-path", "backup-path":
		value = strings.TrimSpace(value)
		if value == "" {
			return fmt.Errorf("%s can't be empty", key)
		}
		if strings.HasPrefix(value, "~/") {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			value = filepath.Join(home, value[2:])
		}
		abs, err := filepath.Abs(value)
		if err != nil {
			return err
		}
		if key == "filters-path" {
			s.FiltersDir = abs
		} else {
			s.BackupDir = abs
		}
	case "backups-kept":
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n < 1 {
			return fmt.Errorf("backups-kept must be a whole number, 1 or more: every change makes a backup; got %q", value)
		}
		s.BackupsKept = n
	default:
		return fmt.Errorf("unknown setting %q; settings are filters-path, backup-path and backups-kept", key)
	}
	return nil
}

// readLine asks for a line of text on the terminal. A variable so tests can
// answer.
var readLine = ui.ReadLine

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
		if err := setSetting(&s, rest[0], rest[1]); err != nil {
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
	case !interactive():
		printSettings(profile, s, file)
		return 0
	}

	for {
		header := []string{heading("Settings for profile " + profile), dim(paths.Tilde(file)), ""}
		rows := []ui.Row{
			{Text: fmt.Sprintf("filters-path    %s", paths.Tilde(s.FiltersDir))},
			{Text: fmt.Sprintf("backup-path     %s", paths.Tilde(s.BackupDir))},
			{Text: fmt.Sprintf("backups-kept    %d", s.BackupsKept)},
			{},
			{Text: "Back"},
		}
		i, _, ok := showScreen(header, rows)
		if !ok || i == 4 {
			skipPause = true
			return 0
		}
		key := []string{"filters-path", "backup-path", "backups-kept"}[i]
		value, err := readLine(key + " (empty keeps it): ")
		if err != nil || strings.TrimSpace(value) == "" {
			continue
		}
		if err := setSetting(&s, key, value); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n\n", err)
			continue
		}
		if err := saveSettings(profile, s); err != nil {
			fmt.Fprintf(os.Stderr, "error: saving settings: %v\n\n", err)
			continue
		}
	}
}

func printSettings(profile string, s settings, file string) {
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
