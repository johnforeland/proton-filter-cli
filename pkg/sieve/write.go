package sieve

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// WriteFile writes a filter's script to dir as <name>.sieve. It doesn't write
// through a symbolic link, so a linked file in a shared folder can't point a
// write at a file elsewhere.
func WriteFile(dir, name, script string) error {
	file, err := FileName(name)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, file)
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%s is a link, so it wasn't written", path)
	}
	return os.WriteFile(path, []byte(strings.TrimRight(script, "\n")+"\n"), 0o644)
}
