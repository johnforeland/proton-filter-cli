package diff

import (
	"slices"
	"testing"
)

func TestSideBySide(t *testing.T) {
	got := SideBySide("a\nnew1\nnew2\nz", "a\nold\nz")
	want := []Pair{
		{Old: "a", New: "a"},
		{Old: "old", New: "new1", Removed: true, Added: true},
		{New: "new2", Added: true},
		{Old: "z", New: "z"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("SideBySide = %+v, want %+v", got, want)
	}
	if got := SideBySide("x", "x"); len(got) != 1 || got[0].Removed || got[0].Added {
		t.Errorf("same scripts: %+v", got)
	}
}
