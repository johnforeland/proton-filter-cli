package config

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestFolder(t *testing.T) {
	flat := Config{Root: "/r", Layout: LayoutFlat}
	if got, err := flat.Folder("work"); err != nil || got != "/r/work" {
		t.Errorf("flat = %q, %v", got, err)
	}
	single := Config{Root: "/r", Layout: LayoutSingle}
	if got, err := single.Folder("default"); err != nil || got != "/r" {
		t.Errorf("single default = %q, %v", got, err)
	}
	var e *SingleProfileError
	if _, err := single.Folder("work"); !errors.As(err, &e) || e.Profile != "work" {
		t.Errorf("single work: %v", err)
	}
}

func TestLoadSaveAndProfiles(t *testing.T) {
	app := t.TempDir()
	c, exists, err := Load(app)
	if err != nil || exists || c.Root != app || c.Layout != LayoutFlat {
		t.Fatalf("default = %+v, %v, %v", c, exists, err)
	}
	c.Profile = "work"
	if err := Save(app, c); err != nil {
		t.Fatal(err)
	}
	if got, exists, err := Load(app); err != nil || !exists || got != c {
		t.Errorf("loaded = %+v, %v, %v", got, exists, err)
	}
	for _, p := range []string{"work", "alpha"} {
		if err := os.MkdirAll(filepath.Join(app, p, "filters"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(app, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, want := c.Profiles(), []string{"default", "alpha", "work"}; !slices.Equal(got, want) {
		t.Errorf("profiles = %v, want %v", got, want)
	}
	if err := os.WriteFile(File(app), []byte(`{"root":"relative","layout":"flat"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(app); err == nil {
		t.Error("a relative root was accepted")
	}
}

func TestSettings(t *testing.T) {
	app := t.TempDir()
	s, err := LoadSettings(app, "work")
	if err != nil || s.BackupsKept != 10 || s.FiltersDir != filepath.Join(app, "work", "filters") {
		t.Fatalf("defaults = %+v, %v", s, err)
	}
	if err := s.Set("filters-path", "mine"); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("backups-kept", "0"); err == nil {
		t.Error("backups-kept 0 was accepted")
	}
	if err := s.Set("nope", "1"); err == nil {
		t.Error("an unknown setting was accepted")
	}
	if err := SaveSettings(app, "work", s); err != nil {
		t.Fatal(err)
	}
	file, _ := SettingsFile(app, "work")
	if data, _ := os.ReadFile(file); !strings.Contains(string(data), `"filters_dir": "`) || strings.Contains(string(data), app) {
		t.Errorf("folders aren't relative to the file:\n%s", data)
	}
	if got, err := LoadSettings(app, "work"); err != nil || got.FiltersDir != s.FiltersDir {
		t.Errorf("reloaded = %+v, %v", got, err)
	}
}

func TestLegacySettingsKeepBackupCount(t *testing.T) {
	app := t.TempDir()
	if err := os.WriteFile(filepath.Join(app, "settings.json"), []byte(`{"backups_kept": 3}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if s, err := LoadSettings(app, "default"); err != nil || s.BackupsKept != 3 {
		t.Errorf("settings = %+v, %v", s, err)
	}
}
