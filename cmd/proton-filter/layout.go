package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// Where a profile's settings, filters and backups live depends on the layout
// chosen with 'init'. The choice is remembered in config.json, which always
// stays in the app folder:
//
//	flat    <root>/<profile>/{settings.json,filters,backups}   (the default; root is the app folder)
//	single  <root>/{settings.json,filters,backups}             (only the profile "default")
const (
	layoutFlat   = "flat"
	layoutSingle = "single"
)

// config is what config.json holds.
type config struct {
	Root    string `json:"root"`              // absolute folder the layout starts in
	Layout  string `json:"layout"`            // flat or single
	Profile string `json:"profile,omitempty"` // the profile last chosen in the menu
}

func configFile() (string, error) {
	dir, err := appDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// defaultConfig keeps everything in the app folder: <app>/<profile>/…
func defaultConfig() (config, error) {
	dir, err := appDir()
	if err != nil {
		return config{}, err
	}
	return config{Root: dir, Layout: layoutFlat}, nil
}

// loadConfig reads config.json. exists is false when there is none, and the
// default config is returned.
func loadConfig() (c config, exists bool, err error) {
	c, err = defaultConfig()
	if err != nil {
		return c, false, err
	}
	file, err := configFile()
	if err != nil {
		return c, false, err
	}
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return c, false, nil
	}
	if err != nil {
		return c, false, err
	}
	var saved config
	if err := json.Unmarshal(data, &saved); err != nil {
		return c, false, fmt.Errorf("reading %s: %w", file, err)
	}
	if !slices.Contains([]string{layoutFlat, layoutSingle}, saved.Layout) || !filepath.IsAbs(saved.Root) {
		return c, false, fmt.Errorf("%s is not valid: run 'init' to set it up again", file)
	}
	return saved, true, nil
}

func saveConfig(c config) error {
	file, err := configFile()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(file, append(data, '\n'), 0o600)
}

// folder is where one profile's settings, filters and backups live.
func (c config) folder(profile string) (string, error) {
	switch c.Layout {
	case layoutSingle:
		if profile != "default" {
			return "", fmt.Errorf("this is a single-profile setup, so only the profile \"default\" exists (not %q); run '%s init' to change that", profile, prog())
		}
		return c.Root, nil
	default:
		return filepath.Join(c.Root, profile), nil
	}
}

// profileFolder is the folder of profile under the saved layout.
func profileFolder(profile string) (string, error) {
	c, _, err := loadConfig()
	if err != nil {
		return "", err
	}
	return c.folder(profile)
}

// hasData reports whether a folder looks like a profile's: it holds settings,
// filters or backups.
func hasData(dir string) bool {
	for _, name := range []string{"settings.json", "filters", "backups"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}

// profilesIn lists the profiles that have data under c, sorted. "default" is
// always listed, since it is what runs without --profile.
func profilesIn(c config) []string {
	found := []string{"default"}
	if c.Layout == layoutSingle {
		return found
	}
	entries, err := os.ReadDir(c.Root)
	if err != nil {
		return found
	}
	for _, e := range entries {
		if !e.IsDir() || e.Name() == "default" || checkProfile(e.Name()) != nil {
			continue
		}
		if hasData(filepath.Join(c.Root, e.Name())) {
			found = append(found, e.Name())
		}
	}
	slices.Sort(found[1:])
	return found
}

// knownProfiles lists the profiles under the saved layout.
func knownProfiles() []string {
	c, _, err := loadConfig()
	if err != nil {
		return []string{"default"}
	}
	return profilesIn(c)
}
