package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/johnforeland/proton-filter-cli/internal/config"
)

// defaultAppDir is the app's folder; every profile has a folder in it.
func defaultAppDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "proton-filter"), nil
}

func configFile() (string, error) {
	app, err := d.appDir()
	if err != nil {
		return "", err
	}
	return config.File(app), nil
}

func defaultConfig() (config.Config, error) {
	app, err := d.appDir()
	if err != nil {
		return config.Config{}, err
	}
	return config.Default(app), nil
}

func loadConfig() (config.Config, bool, error) {
	app, err := d.appDir()
	if err != nil {
		return config.Config{}, false, err
	}
	return config.Load(app)
}

func saveConfig(c config.Config) error {
	app, err := d.appDir()
	if err != nil {
		return err
	}
	return config.Save(app, c)
}

// profileFolder is the folder of profile under the saved layout.
func profileFolder(profile string) (string, error) {
	c, _, err := loadConfig()
	if err != nil {
		return "", err
	}
	return folderOf(c, profile)
}

// folderOf is where one profile lives under c.
func folderOf(c config.Config, profile string) (string, error) {
	dir, err := c.Folder(profile)
	return dir, withHint(err)
}

// withHint names, in a single-profile error, the command that changes it.
func withHint(err error) error {
	var single *config.SingleProfileError
	if errors.As(err, &single) {
		return fmt.Errorf("this is a single-profile setup, so only the profile \"default\" exists (not %q); run '%s init' to change that", single.Profile, prog())
	}
	return err
}

// knownProfiles lists the profiles under the saved layout.
func knownProfiles() []string {
	c, _, err := loadConfig()
	if err != nil {
		return []string{"default"}
	}
	return c.Profiles()
}

func settingsFile(profile string) (string, error) {
	app, err := d.appDir()
	if err != nil {
		return "", err
	}
	file, err := config.SettingsFile(app, profile)
	return file, withHint(err)
}

func loadSettings(profile string) (config.Settings, error) {
	app, err := d.appDir()
	if err != nil {
		return config.Settings{}, err
	}
	set, err := config.LoadSettings(app, profile)
	return set, withHint(err)
}

func saveSettings(profile string, s config.Settings) error {
	app, err := d.appDir()
	if err != nil {
		return err
	}
	return withHint(config.SaveSettings(app, profile, s))
}
