package sieve

import (
	"fmt"
	"strings"
)

// FileName checks that a filter name can be a file name in a folder, so a
// name from Proton Mail can never write outside it, and returns that name
// with its .sieve extension.
func FileName(name string) (string, error) {
	switch {
	case name == "", strings.HasPrefix(name, "."), strings.ContainsAny(name, `/\`+"\x00"), name != strings.TrimSpace(name):
		return "", fmt.Errorf("filter name %q can't be used as a file name; rename it in Proton Mail", name)
	}
	return name + ".sieve", nil
}

// Same reports whether two scripts are the same, ignoring space around them
// and whether lines end in LF or CRLF.
func Same(a, b string) bool {
	norm := func(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")) }
	return norm(a) == norm(b)
}
