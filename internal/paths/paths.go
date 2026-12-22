// Package paths shows folders the way people read them.
package paths

import (
	"os"
	"path/filepath"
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
