package sieve

import (
	"errors"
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
	return writeUnlinked(filepath.Join(dir, file), []byte(strings.TrimRight(script, "\n")+"\n"))
}

// CreateFile is WriteFile for a filter that has no file yet: it never
// replaces one, such as one whose name differs only in capitals.
func CreateFile(dir, name, script string) error {
	file, err := FileName(name)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, file), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString(strings.TrimRight(script, "\n") + "\n")
	return errors.Join(err, f.Close())
}

// writeUnlinked writes a file unless it is a symbolic link. It writes beside
// the file and renames over it, so the file is never left half written. A file
// that exists keeps its permissions.
func writeUnlinked(path string, data []byte) error {
	fi, statErr := os.Lstat(path)
	if statErr == nil && fi.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%s is a link, so it wasn't written", path)
	}
	tmp := filepath.Join(filepath.Dir(path), fmt.Sprintf(".%s.%d.tmp", filepath.Base(path), os.Getpid()))
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	defer os.Remove(tmp) // gone already once renamed
	_, err = f.Write(data)
	if err == nil && statErr == nil {
		err = f.Chmod(fi.Mode().Perm())
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
