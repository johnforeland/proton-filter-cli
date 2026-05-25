// Package credentials handles persistence of Proton session tokens to a local
// file, so that rotated refresh tokens survive across CLI invocations.
package credentials

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Credentials holds a Proton session.
type Credentials struct {
	UID          string `json:"uid"`
	RefreshToken string `json:"refresh_token"`
}

// DefaultPath returns the default credentials file location:
//   $XDG_CONFIG_HOME/proton-filter-cli/credentials.json, or
//   $HOME/.config/proton-filter-cli/credentials.json as a fallback.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("locate config dir: %w", err)
	}
	return filepath.Join(dir, "proton-filter-cli", "credentials.json"), nil
}

// Load reads credentials from path. Returns (nil, nil) if the file does not
// exist, so callers can fall back to other auth sources without error handling.
func Load(path string) (*Credentials, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read credentials: %w", err)
	}
	var c Credentials
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("parse credentials: %w", err)
	}
	if c.UID == "" || c.RefreshToken == "" {
		return nil, fmt.Errorf("credentials file %q is missing uid or refresh_token", path)
	}
	return &c, nil
}

// Save writes credentials to path with 0600 permissions, creating parent
// directories as needed. The write is atomic (write to temp + rename).
func Save(path string, c *Credentials) error {
	if c == nil || c.UID == "" || c.RefreshToken == "" {
		return fmt.Errorf("refusing to save empty credentials")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create credentials dir: %w", err)
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("encode credentials: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "credentials-*.json.tmp")
	if err != nil {
		return fmt.Errorf("create temp credentials file: %w", err)
	}
	tmpPath := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("chmod temp credentials file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write temp credentials file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close temp credentials file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("rename credentials file: %w", err)
	}
	return nil
}
