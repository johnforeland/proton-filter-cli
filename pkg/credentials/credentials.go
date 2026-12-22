// Package credentials stores Proton sessions per named profile, so rotated
// refresh tokens survive across CLI invocations and two accounts can never be
// mixed up.
//
// The default store is the operating system's credential store (macOS
// Keychain, Linux Secret Service, Windows Credential Manager). A JSON file is
// used only when asked for explicitly.
package credentials

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"

	"github.com/zalando/go-keyring"
)

// DefaultProfile is used when no profile is given.
const DefaultProfile = "default"

// keyringService is the service name of every keyring entry; the profile is
// the account name.
const keyringService = "proton-filter-cli"

// Credentials holds a Proton session.
type Credentials struct {
	UID          string `json:"uid"`
	RefreshToken string `json:"refresh_token"`
}

func (c *Credentials) valid() bool {
	return c != nil && c.UID != "" && c.RefreshToken != ""
}

// Store keeps one session per profile.
type Store interface {
	// Load returns the profile's session, or (nil, nil) if it has none.
	Load(profile string) (*Credentials, error)
	// Save replaces the profile's session.
	Save(profile string, c *Credentials) error
	// Delete removes the profile's session. Having none is not an error.
	Delete(profile string) error
	// Describe says where a profile's session is kept, for messages.
	Describe(profile string) string
}

var profileName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// CheckProfile rejects profile names that are empty or unusual.
func CheckProfile(profile string) error {
	if !profileName.MatchString(profile) {
		return fmt.Errorf("invalid profile %q: use lowercase letters, digits, '-' and '_'", profile)
	}
	return nil
}

// ---- keyring ----

// Keyring stores sessions in the operating system's credential store.
type Keyring struct{}

func (Keyring) Load(profile string) (*Credentials, error) {
	if err := CheckProfile(profile); err != nil {
		return nil, err
	}
	data, err := keyring.Get(keyringService, profile)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, keyringError("read", err)
	}
	var c Credentials
	if err := json.Unmarshal([]byte(data), &c); err != nil || !c.valid() {
		return nil, fmt.Errorf("the keyring entry for profile %q is damaged; run 'login --profile %s' again", profile, profile)
	}
	return &c, nil
}

func (Keyring) Save(profile string, c *Credentials) error {
	if err := CheckProfile(profile); err != nil {
		return err
	}
	if !c.valid() {
		return errors.New("refusing to save empty credentials")
	}
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if err := keyring.Set(keyringService, profile, string(data)); err != nil {
		return keyringError("write", err)
	}
	return nil
}

func (Keyring) Delete(profile string) error {
	if err := CheckProfile(profile); err != nil {
		return err
	}
	if err := keyring.Delete(keyringService, profile); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return keyringError("delete from", err)
	}
	return nil
}

func (Keyring) Describe(profile string) string {
	return fmt.Sprintf("the system keyring (service %q, account %q)", keyringService, profile)
}

func keyringError(op string, err error) error {
	return fmt.Errorf("%s the system keyring: %w (without one, use --credentials-file)", op, err)
}

// ---- file ----

// File stores sessions in a JSON file, one entry per profile, with 0600
// permissions. It is used only when asked for.
type File struct {
	Path string
}

type fileContents struct {
	Profiles map[string]*Credentials `json:"profiles"`
}

func (f File) read() (*fileContents, error) {
	if info, err := os.Stat(f.Path); err == nil && runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("credentials file %q is readable by others (mode %04o); run: chmod 600 %q",
			f.Path, info.Mode().Perm(), f.Path)
	}
	data, err := os.ReadFile(f.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return &fileContents{Profiles: map[string]*Credentials{}}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read credentials: %w", err)
	}
	// Refuse any other shape, so a save never overwrites a file this tool
	// didn't write.
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return nil, fmt.Errorf("parse credentials file %q: %w", f.Path, err)
	}
	if _, ok := top["profiles"]; !ok || len(top) != 1 {
		return nil, fmt.Errorf("credentials file %q is not a proton-filter credentials file; choose another path", f.Path)
	}
	var contents fileContents
	if err := json.Unmarshal(data, &contents); err != nil {
		return nil, fmt.Errorf("parse credentials file %q: %w", f.Path, err)
	}
	if contents.Profiles == nil {
		contents.Profiles = map[string]*Credentials{}
	}
	return &contents, nil
}

func (f File) Load(profile string) (*Credentials, error) {
	if err := CheckProfile(profile); err != nil {
		return nil, err
	}
	contents, err := f.read()
	if err != nil {
		return nil, err
	}
	c, ok := contents.Profiles[profile]
	if !ok {
		return nil, nil
	}
	if !c.valid() {
		return nil, fmt.Errorf("credentials file %q: profile %q is missing uid or refresh_token", f.Path, profile)
	}
	return c, nil
}

// Save writes the file, keeping the other profiles in it.
func (f File) Save(profile string, c *Credentials) error {
	if err := CheckProfile(profile); err != nil {
		return err
	}
	if !c.valid() {
		return errors.New("refusing to save empty credentials")
	}
	contents, err := f.read()
	if err != nil {
		return err
	}
	contents.Profiles[profile] = c
	return f.write(contents)
}

// Delete removes the profile from the file, keeping the other profiles.
func (f File) Delete(profile string) error {
	if err := CheckProfile(profile); err != nil {
		return err
	}
	contents, err := f.read()
	if err != nil {
		return err
	}
	if _, ok := contents.Profiles[profile]; !ok {
		return nil
	}
	delete(contents.Profiles, profile)
	return f.write(contents)
}

// write replaces the file atomically (temp file and rename).
func (f File) write(contents *fileContents) error {
	data, err := json.MarshalIndent(contents, "", "  ")
	if err != nil {
		return err
	}

	dir := filepath.Dir(f.Path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create credentials dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "credentials-*.json.tmp")
	if err != nil {
		return fmt.Errorf("create temp credentials file: %w", err)
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("chmod temp credentials file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write temp credentials file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp credentials file: %w", err)
	}
	if err := os.Rename(tmp.Name(), f.Path); err != nil {
		return fmt.Errorf("rename credentials file: %w", err)
	}
	return nil
}

func (f File) Describe(profile string) string {
	return fmt.Sprintf("%s (profile %q)", f.Path, profile)
}
