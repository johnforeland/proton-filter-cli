// Package config says where each profile's settings, filters and backups
// live on disk, and holds the per-profile settings. Every function takes the
// app folder, so nothing here depends on global state.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/johnforeland/proton-filter-cli/pkg/credentials"
)

// SingleProfileError is returned for any profile but "default" when the
// layout keeps only one.
type SingleProfileError struct{ Profile string }

func (e *SingleProfileError) Error() string {
	return fmt.Sprintf("this is a single-profile setup, so only the profile \"default\" exists (not %q); run 'init' to change that", e.Profile)
}

// Where a profile's settings, filters and backups live depends on the layout
// chosen with 'init'. The choice is remembered in config.json, which always
// stays in the app folder:
//
//	flat    <root>/<profile>/{settings.json,filters,backups}   (the default; root is the app folder)
//	single  <root>/{settings.json,filters,backups}             (only the profile "default")
const (
	LayoutFlat   = "flat"
	LayoutSingle = "single"
)

// Config is what config.json holds.
type Config struct {
	Root    string `json:"root"`              // absolute folder the layout starts in
	Layout  string `json:"layout"`            // flat or single
	Profile string `json:"profile,omitempty"` // the profile last chosen in the menu
}

// File is where config.json is, in the app folder.
func File(app string) string { return filepath.Join(app, "config.json") }

// Default keeps everything in the app folder: <app>/<profile>/…
func Default(app string) Config { return Config{Root: app, Layout: LayoutFlat} }

// Load reads config.json. exists is false when there is none, and the
// default config is returned.
func Load(app string) (c Config, exists bool, err error) {
	c = Default(app)
	file := File(app)
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return c, false, nil
	}
	if err != nil {
		return c, false, err
	}
	var saved Config
	if err := json.Unmarshal(data, &saved); err != nil {
		return c, false, fmt.Errorf("reading %s: %w", file, err)
	}
	if !slices.Contains([]string{LayoutFlat, LayoutSingle}, saved.Layout) || !filepath.IsAbs(saved.Root) {
		return c, false, fmt.Errorf("%s is not valid: run 'init' to set it up again", file)
	}
	return saved, true, nil
}

// Save writes config.json.
func Save(app string, c Config) error {
	file := File(app)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(file, append(data, '\n'), 0o600)
}

// Folder is where one profile's settings, filters and backups live.
func (c Config) Folder(profile string) (string, error) {
	switch c.Layout {
	case LayoutSingle:
		if profile != "default" {
			return "", &SingleProfileError{Profile: profile}
		}
		return c.Root, nil
	default:
		return filepath.Join(c.Root, profile), nil
	}
}

// ProfileFolder is the folder of profile under the saved layout.
func ProfileFolder(app, profile string) (string, error) {
	c, _, err := Load(app)
	if err != nil {
		return "", err
	}
	return c.Folder(profile)
}

// HasData reports whether a folder looks like a profile's: it holds settings,
// filters or backups.
func HasData(dir string) bool {
	for _, name := range []string{"settings.json", "filters", "backups"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}

// Profiles lists the profiles that have data under c, sorted. "default" is
// always listed, since it is what runs without --profile.
func (c Config) Profiles() []string {
	found := []string{"default"}
	if c.Layout == LayoutSingle {
		return found
	}
	entries, err := os.ReadDir(c.Root)
	if err != nil {
		return found
	}
	for _, e := range entries {
		if !e.IsDir() || e.Name() == "default" || credentials.CheckProfile(e.Name()) != nil {
			continue
		}
		if HasData(filepath.Join(c.Root, e.Name())) {
			found = append(found, e.Name())
		}
	}
	slices.Sort(found[1:])
	return found
}

// Known lists the profiles under the saved layout.
func Known(app string) []string {
	c, _, err := Load(app)
	if err != nil {
		return []string{"default"}
	}
	return c.Profiles()
}
