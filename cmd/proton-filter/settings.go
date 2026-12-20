package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

// settings are kept in one JSON file, for every profile.
type settings struct {
	// BackupDir holds the backups made before each sync.
	BackupDir string `json:"backup_dir"`
	// BackupsKept is how many backups to keep per profile and side; 0 turns
	// backups off.
	BackupsKept int `json:"backups_kept"`
}

// appDir is where settings and, by default, backups live. A variable so
// tests can move it.
var appDir = func() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "proton-filter"), nil
}

func settingsFile() (string, error) {
	dir, err := appDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "settings.json"), nil
}

func defaultSettings() (settings, error) {
	dir, err := appDir()
	if err != nil {
		return settings{}, err
	}
	return settings{BackupDir: filepath.Join(dir, "backups"), BackupsKept: 10}, nil
}

func loadSettings() (settings, error) {
	s, err := defaultSettings()
	if err != nil {
		return s, err
	}
	file, err := settingsFile()
	if err != nil {
		return s, err
	}
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return s, fmt.Errorf("reading %s: %w", file, err)
	}
	if s.BackupDir == "" {
		d, _ := defaultSettings()
		s.BackupDir = d.BackupDir
	}
	return s, nil
}

func saveSettings(s settings) error {
	file, err := settingsFile()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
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
	case "backup-path":
		value = strings.TrimSpace(value)
		if value == "" {
			return errors.New("backup-path can't be empty")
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
		s.BackupDir = abs
	case "backups-kept":
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n < 0 {
			return fmt.Errorf("backups-kept must be a whole number, 0 or more (0 turns backups off); got %q", value)
		}
		s.BackupsKept = n
	default:
		return fmt.Errorf("unknown setting %q; settings are backup-path and backups-kept", key)
	}
	return nil
}

// readLine asks for a line of text on the terminal. A variable so tests can
// answer.
var readLine = func(prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt)
	return bufio.NewReader(os.Stdin).ReadString('\n')
}

func runSettings(args []string) int {
	fs, common := newFlagSet("settings")
	common.allowArgs = true
	if exit, ok := common.parse(fs, args); !ok {
		return exit
	}
	s, err := loadSettings()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	file, _ := settingsFile()

	switch rest := fs.Args(); {
	case len(rest) == 2:
		if err := setSetting(&s, rest[0], rest[1]); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
		if err := saveSettings(s); err != nil {
			fmt.Fprintf(os.Stderr, "error: saving settings: %v\n", err)
			return 1
		}
		printSettings(s, file)
		return 0
	case len(rest) != 0:
		fmt.Fprintf(os.Stderr, "error: use '%s settings <backup-path|backups-kept> <value>'\n", prog())
		return 1
	case !interactive():
		printSettings(s, file)
		return 0
	}

	for {
		header := []string{heading("Settings"), "\x1b[2m" + file + "\x1b[0m", ""}
		rows := []row{
			{text: fmt.Sprintf("backup-path    %s", s.BackupDir)},
			{text: fmt.Sprintf("backups-kept   %d", s.BackupsKept)},
			{},
			{text: "Back"},
		}
		i, _, ok := showScreen(header, rows)
		if !ok || i == 3 {
			skipPause = true
			return 0
		}
		key := []string{"backup-path", "backups-kept"}[i]
		value, err := readLine(key + " (empty keeps it): ")
		if err != nil || strings.TrimSpace(value) == "" {
			continue
		}
		if err := setSetting(&s, key, value); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n\n", err)
			continue
		}
		if err := saveSettings(s); err != nil {
			fmt.Fprintf(os.Stderr, "error: saving settings: %v\n\n", err)
			continue
		}
	}
}

func printSettings(s settings, file string) {
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintf(w, "backup-path\t%s\n", s.BackupDir)
	fmt.Fprintf(w, "backups-kept\t%d\n", s.BackupsKept)
	_ = w.Flush()
	fmt.Println(dim("\nSaved in " + file + ". Change one with 'settings <name> <value>'."))
}

// ---- backups ----

// now is a variable so tests can fix the time.
var now = time.Now

// backupDir is where a backup of side ("cloud" or "local") made now goes,
// or "" when backups are off.
func backupDir(s settings, profile, side string) string {
	if s.BackupsKept <= 0 {
		return ""
	}
	return filepath.Join(s.BackupDir, profile, side, now().Format("20060102-150405"))
}

// writeBackup saves scripts (name → script) to dir, then removes the oldest
// backups beyond the number kept.
func writeBackup(dir string, kept int, scripts map[string]string) error {
	if dir == "" {
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for name, script := range scripts {
		file, err := fileName(name)
		if err != nil {
			file = url.PathEscape(name) + ".sieve"
		}
		if err := os.WriteFile(filepath.Join(dir, file), []byte(script), 0o600); err != nil {
			return err
		}
	}
	entries, err := os.ReadDir(filepath.Dir(dir))
	if err != nil {
		return err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	for len(names) > kept {
		if err := os.RemoveAll(filepath.Join(filepath.Dir(dir), names[0])); err != nil {
			return err
		}
		names = names[1:]
	}
	return nil
}
