package diff

import (
	"slices"
	"strings"
	"testing"
)

func TestLines(t *testing.T) {
	got := Lines("a\nb\nc\n", "a\nx\nc")
	if want := []string{"  a", "- x", "+ b", "  c"}; !slices.Equal(got, want) {
		t.Errorf("diff = %q, want %q", got, want)
	}
	if p, m := Count("a\nb", "a\nb\n"); p != 0 || m != 0 {
		t.Errorf("same script: +%d -%d", p, m)
	}
	if p, m := Count("a\nb", ""); p != 2 || m != 0 {
		t.Errorf("only local: +%d -%d", p, m)
	}
}

func TestUnified(t *testing.T) {
	local := "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\nk\nl\nLOCAL\nm"
	remote := "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\nk\nl\nPROTON\nm"
	got := strings.Join(Unified("spam", local, remote), "\n")
	for _, want := range []string{
		"diff --git a/proton/spam.sieve b/local/spam.sieve",
		"--- a/proton/spam.sieve", "+++ b/local/spam.sieve",
		"@@ -10,5 +10,5 @@", "-PROTON", "+LOCAL", " k",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing from\n%s", want, got)
		}
	}
	if strings.Contains(got, "\n a\n") {
		t.Errorf("lines far from a change are shown:\n%s", got)
	}

	// Two far-apart changes make two hunks; a missing side is /dev/null.
	two := strings.Join(Unified("x", "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\nX", "A\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\nB"), "\n")
	if n := strings.Count(two, "@@ -"); n != 2 {
		t.Errorf("hunks = %d, want 2:\n%s", n, two)
	}
	if got := strings.Join(Unified("new", "keep;", ""), "\n"); !strings.Contains(got, "--- /dev/null") || !strings.Contains(got, "+keep;") {
		t.Errorf("new file:\n%s", got)
	}
	if got := strings.Join(Unified("same", "a", "a\n"), "\n"); !strings.Contains(got, NoDifferences) {
		t.Errorf("same:\n%s", got)
	}
}
