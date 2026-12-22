// Package lock keeps two runs of the program from spending the same
// single-use refresh token.
package lock

import (
	"os"
	"path/filepath"
)

// Dir is where the locks are kept: the user's cache folder, so every folder
// the program is started in shares them. They are empty files.
func Dir() (string, error) {
	dir, err := os.UserCacheDir()
	return filepath.Join(dir, "proton-filter"), err
}

// Account takes the account's lock, kept in dir, waiting while another
// process holds it. Call release when the session has been saved.
func Account(dir, account string) (release func(), err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, account+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := hold(f); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil // closing gives the lock up
}
