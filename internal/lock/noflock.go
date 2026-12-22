//go:build !(darwin || linux || freebsd || netbsd || openbsd)

package lock

import "os"

// There are no releases for these systems, so nothing is locked.
func hold(*os.File) error { return nil }
