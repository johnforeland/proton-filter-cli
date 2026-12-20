// Package paths has the small helpers for folders people type and read:
// ~ expansion, absolute paths, shell quoting and completion.
package paths

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Tilde shows a path under the home folder as ~/…, for people to read.
func Tilde(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" || home == string(filepath.Separator) {
		return path
	}
	switch {
	case path == home:
		return "~"
	case strings.HasPrefix(path, home+string(filepath.Separator)):
		return "~" + path[len(home):]
	}
	return path
}

// ExpandHome turns a leading ~ or ~/ into the home folder.
func ExpandHome(path string) string {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	return filepath.Join(home, path[1:])
}

// Abs makes a typed folder absolute: ~ is the home folder, and a
// relative path is relative to the current folder.
func Abs(path string) (string, error) {
	abs, err := filepath.Abs(ExpandHome(strings.TrimSpace(path)))
	return filepath.Clean(abs), err
}

// ShellQuote quotes a path so it can be pasted into a shell. A leading ~ is
// kept outside the quotes only when it can be: the program expands '~/x'
// itself, so the quotes are safe to keep.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Complete suggests folders for what has been typed so far, as full
// replacement lines, the way a shell completes a path. Only folders are
// offered, each ending in "/".
func Complete(line string) []string {
	dir, base := "", line
	if i := strings.LastIndex(line, "/"); i >= 0 {
		dir, base = line[:i+1], line[i+1:]
	}
	look := dir
	if look == "" {
		look = "."
	}
	if line == "~" {
		return []string{"~/"}
	}
	entries, err := os.ReadDir(ExpandHome(look))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, base) || (strings.HasPrefix(name, ".") && !strings.HasPrefix(base, ".")) {
			continue
		}
		// Follow links, so a link to a folder is offered too.
		if fi, err := os.Stat(filepath.Join(ExpandHome(look), name)); err != nil || !fi.IsDir() {
			continue
		}
		out = append(out, dir+name+"/")
	}
	slices.Sort(out)
	return out
}
