// Package credentials stores Proton sessions per named account, so rotated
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

// keyringService is the service name of every keyring entry; the account is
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

// Store keeps one session per account.
type Store interface {
	// Load returns the account's session, or (nil, nil) if it has none.
	Load(account string) (*Credentials, error)
	// Save replaces the account's session.
	Save(account string, c *Credentials) error
	// Delete removes the account's session. Having none is not an error.
	Delete(account string) error
	// Describe says where a account's session is kept, for messages.
	Describe(account string) string
}

var accountName = regexp.MustCompile(`^[a-z0-9][a-z0-9._@+-]{0,127}$`)

// CheckAccount rejects account names that are empty or unusual. A name is
// also a folder name, so it can hold no path separator or start with a dot.
func CheckAccount(account string) error {
	if !accountName.MatchString(account) {
		return fmt.Errorf("invalid account %q: use lowercase letters, digits and . _ @ + -", account)
	}
	return nil
}

// ---- keyring ----

// Keyring stores sessions in the operating system's credential store.
type Keyring struct{}

func (Keyring) Load(account string) (*Credentials, error) {
	if err := CheckAccount(account); err != nil {
		return nil, err
	}
	data, err := keyring.Get(keyringService, account)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, keyringError("read", err)
	}
	var c Credentials
	if err := json.Unmarshal([]byte(data), &c); err != nil || !c.valid() {
		return nil, fmt.Errorf("the keyring entry for account %q is damaged; run 'login --account %s' again", account, account)
	}
	return &c, nil
}

func (Keyring) Save(account string, c *Credentials) error {
	if err := CheckAccount(account); err != nil {
		return err
	}
	if !c.valid() {
		return errors.New("refusing to save empty credentials")
	}
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if err := keyring.Set(keyringService, account, string(data)); err != nil {
		return keyringError("write", err)
	}
	return nil
}

func (Keyring) Delete(account string) error {
	if err := CheckAccount(account); err != nil {
		return err
	}
	if err := keyring.Delete(keyringService, account); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return keyringError("delete from", err)
	}
	return nil
}

func (Keyring) Describe(account string) string {
	return fmt.Sprintf("the system keyring (service %q, account %q)", keyringService, account)
}

func keyringError(op string, err error) error {
	return fmt.Errorf("%s the system keyring: %w (without one, use --credentials-file)", op, err)
}

// ---- file ----

// File stores sessions in a JSON file, one entry per account, with 0600
// permissions. It is used only when asked for.
type File struct {
	Path string
}

type fileContents struct {
	Accounts map[string]*Credentials `json:"accounts"`
}

func (f File) read() (*fileContents, error) {
	if info, err := os.Stat(f.Path); err == nil && runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("credentials file %q is readable by others (mode %04o); run: chmod 600 %q",
			f.Path, info.Mode().Perm(), f.Path)
	}
	data, err := os.ReadFile(f.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return &fileContents{Accounts: map[string]*Credentials{}}, nil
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
	if _, ok := top["accounts"]; !ok || len(top) != 1 {
		return nil, fmt.Errorf("credentials file %q is not a proton-filter credentials file; choose another path", f.Path)
	}
	var contents fileContents
	if err := json.Unmarshal(data, &contents); err != nil {
		return nil, fmt.Errorf("parse credentials file %q: %w", f.Path, err)
	}
	if contents.Accounts == nil {
		contents.Accounts = map[string]*Credentials{}
	}
	return &contents, nil
}

func (f File) Load(account string) (*Credentials, error) {
	if err := CheckAccount(account); err != nil {
		return nil, err
	}
	contents, err := f.read()
	if err != nil {
		return nil, err
	}
	c, ok := contents.Accounts[account]
	if !ok {
		return nil, nil
	}
	if !c.valid() {
		return nil, fmt.Errorf("credentials file %q: account %q is missing uid or refresh_token", f.Path, account)
	}
	return c, nil
}

// Save writes the file, keeping the other accounts in it.
func (f File) Save(account string, c *Credentials) error {
	if err := CheckAccount(account); err != nil {
		return err
	}
	if !c.valid() {
		return errors.New("refusing to save empty credentials")
	}
	contents, err := f.read()
	if err != nil {
		return err
	}
	contents.Accounts[account] = c
	return f.write(contents)
}

// Delete removes the account from the file, keeping the other accounts.
func (f File) Delete(account string) error {
	if err := CheckAccount(account); err != nil {
		return err
	}
	contents, err := f.read()
	if err != nil {
		return err
	}
	if _, ok := contents.Accounts[account]; !ok {
		return nil
	}
	delete(contents.Accounts, account)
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

func (f File) Describe(account string) string {
	return fmt.Sprintf("%s (account %q)", f.Path, account)
}
