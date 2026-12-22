// Package account says where an account's files live: a folder named after
// the account, in the folder the program is started in.
//
//	<cwd>/<account>/filters/…
//	<cwd>/<account>/backups/{local,proton}/<time>/…
package account

import (
	"os"
	"path/filepath"

	"github.com/johnforeland/proton-filter-cli/v2/pkg/credentials"
)

// FiltersDir holds an account's .sieve files.
func FiltersDir(cwd, name string) string { return filepath.Join(cwd, name, "filters") }

// BackupDir holds the backups made before each change.
func BackupDir(cwd, name string) string { return filepath.Join(cwd, name, "backups") }

// Exists reports whether cwd has the account's folder: one with a filters
// folder inside, even an empty one. A link to a folder elsewhere doesn't count.
func Exists(cwd, name string) bool {
	if credentials.CheckAccount(name) != nil {
		return false
	}
	if fi, err := os.Lstat(filepath.Join(cwd, name)); err != nil || !fi.IsDir() {
		return false
	}
	fi, err := os.Stat(FiltersDir(cwd, name))
	return err == nil && fi.IsDir()
}

// List is the accounts in cwd, sorted by name.
func List(cwd string) ([]string, error) {
	entries, err := os.ReadDir(cwd)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && Exists(cwd, e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

// Create makes the account's folder, if it isn't there.
func Create(cwd, name string) error {
	if err := credentials.CheckAccount(name); err != nil {
		return err
	}
	return os.MkdirAll(FiltersDir(cwd, name), 0o755)
}
