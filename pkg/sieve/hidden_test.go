package sieve

import (
	"runtime"
	"strings"
	"testing"
)

func TestLoadDir_RefusesHiddenCharactersInNames(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("such names can't be made")
	}
	for _, name := range []string{"a\x1b[2Kb.sieve", "a\u202eb.sieve"} {
		dir := t.TempDir()
		writeFile(t, dir, name, "keep;")
		_, err := LoadDir(dir)
		if err == nil || strings.ContainsAny(err.Error(), "\x1b\u202e") {
			t.Errorf("LoadDir with %q: %v", name, err)
		}
	}
}
