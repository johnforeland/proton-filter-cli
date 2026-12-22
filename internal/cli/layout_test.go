package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/johnforeland/proton-filter-cli/v2/internal/config"
)

// useLayout saves a config with the given layout under a fresh root.
func useLayout(t *testing.T, layout string) string {
	t.Helper()
	root := t.TempDir()
	if err := saveConfig(config.Config{Root: root, Layout: layout}); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestConfig_Folders(t *testing.T) {
	root := "/r"
	for _, tt := range []struct {
		layout, profile, want string
		bad                   bool
	}{
		{config.LayoutFlat, "work", "/r/work", false},
		{config.LayoutSingle, "default", "/r", false},
		{config.LayoutSingle, "work", "", true},
	} {
		got, err := config.Config{Root: root, Layout: tt.layout}.Folder(tt.profile)
		if (err != nil) != tt.bad || got != tt.want {
			t.Errorf("%s/%s: %q, %v; want %q (bad %v)", tt.layout, tt.profile, got, err, tt.want, tt.bad)
		}
	}
}

func TestConfig_DefaultsToTheAppFolder(t *testing.T) {
	setup(t, &fakeAPI{})
	app, _ := d.appDir()
	c, exists, err := loadConfig()
	if err != nil || exists || c.Root != app || c.Layout != config.LayoutFlat {
		t.Errorf("config = %+v, exists %v, %v", c, exists, err)
	}
	if got, _ := profileFolder("default"); got != filepath.Join(app, "default") {
		t.Errorf("default folder = %q", got)
	}

	writeAt(t, filepath.Join(app, "config.json"), `{"root":"relative","layout":"flat"}`)
	if _, _, err := loadConfig(); err == nil {
		t.Error("a config with a relative root was accepted")
	}
}

func TestProfilesIn(t *testing.T) {
	setup(t, &fakeAPI{})
	root := useLayout(t, config.LayoutFlat)
	for _, d := range []string{"work/filters", "alpha/backups", "empty", "Bad Name/filters"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	c, _, _ := loadConfig()
	if got, want := c.Profiles(), []string{"default", "alpha", "work"}; !slices.Equal(got, want) {
		t.Errorf("profiles = %v, want %v", got, want)
	}
	c.Layout = config.LayoutSingle
	if got := c.Profiles(); !slices.Equal(got, []string{"default"}) {
		t.Errorf("single: %v", got)
	}
}

// Settings are stored next to the filters with relative folders, so the file
// can be committed; in memory they are absolute.
func TestSettings_RelativeOnDisk(t *testing.T) {
	setup(t, &fakeAPI{})
	root := useLayout(t, config.LayoutFlat)
	stdout(t, func() {
		if exit := runSettings([]string{"backups-kept", "3"}); exit != 0 {
			t.Fatalf("exit = %d", exit)
		}
		if exit := runSettings([]string{"filters-path", filepath.Join(root, "default", "mine")}); exit != 0 {
			t.Fatalf("exit = %d", exit)
		}
	})
	data, err := os.ReadFile(filepath.Join(root, "default", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"filters_dir": "mine"`) || !strings.Contains(string(data), `"backup_dir": "backups"`) || strings.Contains(string(data), root) {
		t.Errorf("settings.json:\n%s", data)
	}
	s, _ := loadSettings("default")
	if s.FiltersDir != filepath.Join(root, "default", "mine") || s.BackupDir != filepath.Join(root, "default", "backups") || s.BackupsKept != 3 {
		t.Errorf("settings = %+v", s)
	}
	// Moving the whole folder keeps the settings working.
	moved := t.TempDir()
	if err := os.Rename(filepath.Join(root, "default", "settings.json"), filepath.Join(moved, "settings.json")); err != nil {
		t.Fatal(err)
	}
	if err := saveConfig(config.Config{Root: moved, Layout: config.LayoutSingle}); err != nil {
		t.Fatal(err)
	}
	if s, _ := loadSettings("default"); s.FiltersDir != filepath.Join(moved, "mine") {
		t.Errorf("after moving: filters = %q", s.FiltersDir)
	}
}

func TestSettings_SingleLayoutHasOnlyDefault(t *testing.T) {
	setup(t, &fakeAPI{})
	root := useLayout(t, config.LayoutSingle)
	stdout(t, func() {
		if exit := runSettings([]string{"--profile", "work", "backups-kept", "3"}); exit != 1 {
			t.Errorf("work: exit = %d, want 1", exit)
		}
		if exit := runSettings([]string{"backups-kept", "3"}); exit != 0 {
			t.Errorf("default: exit = %d", exit)
		}
	})
	if _, err := os.Stat(filepath.Join(root, "settings.json")); err != nil {
		t.Errorf("no settings.json in the root: %v", err)
	}
}

// The single-profile error names the command to change it, as the program is
// called.
func TestSingleProfileError_NamesTheCommand(t *testing.T) {
	useLayout(t, config.LayoutSingle)
	_, err := loadSettings("work")
	if err == nil || !strings.Contains(err.Error(), "run '"+prog()+" init'") {
		t.Errorf("error = %v", err)
	}
}
