package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/johnforeland/proton-filter-cli/v2/internal/paths"
)

// Settings are kept in one JSON file per profile, next to its filters and
// backups (where depends on the layout, see layout.go). In the file the two
// folders are relative to the file, so it can be committed; in memory they
// are absolute.
type Settings struct {
	// FiltersDir holds the .sieve files, unless --filters-dir says otherwise.
	FiltersDir string `json:"filters_dir"`
	// BackupDir holds the backups made before each change.
	BackupDir string `json:"backup_dir"`
	// BackupsKept is how many backups to keep per side, at least 1:
	// every change makes a backup.
	BackupsKept int `json:"backups_kept"`
}

// SettingsFile is where a profile's settings.json is.
func SettingsFile(app, profile string) (string, error) {
	dir, err := ProfileFolder(app, profile)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "settings.json"), nil
}

// DefaultSettings keeps filters and backups in the profile's folder.
func DefaultSettings(app, profile string) (Settings, error) {
	dir, err := ProfileFolder(app, profile)
	if err != nil {
		return Settings{}, err
	}
	return Settings{FiltersDir: filepath.Join(dir, "filters"), BackupDir: filepath.Join(dir, "backups"), BackupsKept: 10}, nil
}

// LoadSettings reads a profile's settings, with defaults for what is missing.
func LoadSettings(app, profile string) (Settings, error) {
	s, err := DefaultSettings(app, profile)
	if err != nil {
		return s, err
	}
	file, err := SettingsFile(app, profile)
	if err != nil {
		return s, err
	}
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		// Before profiles had their own settings, one file held how many
		// backups to keep.
		if old, rerr := os.ReadFile(filepath.Join(app, "settings.json")); rerr == nil {
			var legacy Settings
			if json.Unmarshal(old, &legacy) == nil && legacy.BackupsKept >= 1 {
				s.BackupsKept = legacy.BackupsKept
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

// SaveSettings writes a profile's settings, folders relative to the file.
func SaveSettings(app, profile string, s Settings) error {
	file, err := SettingsFile(app, profile)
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

// Set changes one setting by its command-line name.
func (s *Settings) Set(key, value string) error {
	switch key {
	case "filters-path", "backup-path":
		value = strings.TrimSpace(value)
		if value == "" {
			return fmt.Errorf("%s can't be empty", key)
		}
		abs, err := paths.Abs(value)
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
