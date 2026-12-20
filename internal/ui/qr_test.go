package ui

import (
	"slices"
	"testing"
)

func TestHalfBlocks(t *testing.T) {
	got := HalfBlocks([][]bool{{true, true, false, false}, {true, false, true, false}, {true, false, false, false}})
	want := []string{"█▀▄ ", "▀   "}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
