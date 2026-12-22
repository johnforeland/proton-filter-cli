package safetext

import "testing"

func TestVisible(t *testing.T) {
	for in, want := range map[string]string{
		"plain\ttext":           "plain\ttext",
		"a\x1b[2Kb":             `a\x1b[2Kb`,
		"keep;\rdiscard;":       `keep;\rdiscard;`,
		"a\u202eb\u2066c":       `a\u202eb\u2066c`,
		"c1\u009bx":             `c1\x9bx`,
		"👨\u200d👩 שלום \u200f.": "👨\u200d👩 שלום \u200f.",
	} {
		if got := Visible(in); got != want {
			t.Errorf("Visible(%q) = %q, want %q", in, got, want)
		}
	}
}
