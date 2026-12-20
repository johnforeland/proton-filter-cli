package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/johnforeland/proton-filter-cli/internal/config"
)

// appDir is the app's folder; every profile has a folder in it. A variable so
// tests can move it.
var appDir = func() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "proton-filter"), nil
}

func configFile() (string, error) {
	app, err := appDir()
	if err != nil {
		return "", err
	}
	return config.File(app), nil
}

func defaultConfig() (config.Config, error) {
	app, err := appDir()
	if err != nil {
		return config.Config{}, err
	}
	return config.Default(app), nil
}

func loadConfig() (config.Config, bool, error) {
	app, err := appDir()
	if err != nil {
		return config.Config{}, false, err
	}
	return config.Load(app)
}

func saveConfig(c config.Config) error {
	app, err := appDir()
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

// folderOf is where one profile lives under c. For a single-profile setup it
// names the command that changes that.
func folderOf(c config.Config, profile string) (string, error) {
	dir, err := c.Folder(profile)
	var single *config.SingleProfileError
	if errors.As(err, &single) {
		return "", fmt.Errorf("this is a single-profile setup, so only the profile \"default\" exists (not %q); run '%s init' to change that", profile, prog())
	}
	return dir, err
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
	app, err := appDir()
	if err != nil {
		return "", err
	}
	return config.SettingsFile(app, profile)
}

func loadSettings(profile string) (config.Settings, error) {
	app, err := appDir()
	if err != nil {
		return config.Settings{}, err
	}
	return config.LoadSettings(app, profile)
}

func saveSettings(profile string, s config.Settings) error {
	app, err := appDir()
	if err != nil {
		return err
	}
	return config.SaveSettings(app, profile, s)
}
