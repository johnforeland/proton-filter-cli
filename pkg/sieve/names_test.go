package sieve

import "testing"

func TestFileName(t *testing.T) {
	for _, bad := range []string{"", ".hidden", "../up", "a/b", `a\b`, " padded"} {
		if _, err := FileName(bad); err == nil {
			t.Errorf("FileName(%q) accepted", bad)
		}
	}
	if got, err := FileName("Social Media"); err != nil || got != "Social Media.sieve" {
		t.Errorf("FileName = %q, %v", got, err)
	}
}

func TestSame(t *testing.T) {
	if !Same("keep;\n", "  keep;") || Same("keep;", "stop;") {
		t.Error("Same ignores only the space around a script")
	}
}
