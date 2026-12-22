package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/johnforeland/proton-filter-cli/v2/internal/ui"
)

// gridStep is one answer to a grid: boxes to tick, then what to press.
type gridStep struct {
	tick  [][2]string // {row name, column title}
	press string      // an action's text, "button <row name>", or "" for Esc
}

// gridAnswers makes showGrid answer for the person, and records what it showed.
func gridAnswers(t *testing.T, steps ...gridStep) *[][][]ui.Cell {
	t.Helper()
	var shown [][][]ui.Cell
	old := d.showGrid
	t.Cleanup(func() { d.showGrid = old })
	d.showGrid = func(header, cols []string, rows [][]ui.Cell, actions []ui.Row, at ui.GridPos) (ui.GridEvent, [][]ui.Cell, bool) {
		shown = append(shown, rows)
		if len(steps) == 0 {
			t.Errorf("unexpected grid %q", plain(strings.Join(header, " / ")))
			return ui.GridEvent{Action: -1}, rows, false
		}
		step := steps[0]
		steps = steps[1:]
		cp := make([][]ui.Cell, len(rows))
		for i, r := range rows {
			cp[i] = append([]ui.Cell(nil), r...)
		}
		rowOf := func(name string) int {
			for i, r := range cp {
				if r[0].Text == name {
					return i
				}
			}
			t.Fatalf("no row %q", name)
			return -1
		}
		for _, tk := range step.tick {
			r := rowOf(tk[0])
			c := slices.Index(cols, tk[1])
			if c < 0 || !cp[r][c].Active() {
				t.Errorf("can't tick %q in %q", tk[0], tk[1])
				continue
			}
			on := !cp[r][c].On
			for i := range cp[r] {
				if cp[r][i].Kind == ui.CellCheck {
					cp[r][i].On = false
				}
			}
			cp[r][c].On = on
		}
		if after, ok := strings.CutPrefix(step.press, "button "); ok {
			r := rowOf(after)
			for c, cl := range cp[r] {
				if cl.Kind == ui.CellButton {
					return ui.GridEvent{Pos: ui.GridPos{R: r, C: c}, Action: -1}, cp, true
				}
			}
			t.Fatalf("row %q has no button", after)
		}
		for i, a := range actions {
			if step.press != "" && strings.HasPrefix(a.Text, step.press) {
				return ui.GridEvent{Pos: ui.GridPos{R: len(cp) + i}, Action: i}, cp, true
			}
		}
		if step.press != "" {
			t.Fatalf("no action %q", step.press)
		}
		return ui.GridEvent{Action: -1}, cp, false
	}
	return &shown
}

func TestDirection(t *testing.T) {
	for _, tt := range []struct {
		to, src, dst string
		bad          bool
	}{
		{"proton", "local", "proton", false},
		{"local", "proton", "local", false},
		{"", "", "", false},
		{"mars", "", "", true},
		{"both", "", "", true},
	} {
		src, dst, err := direction(tt.to)
		if (err != nil) != tt.bad || src != tt.src || dst != tt.dst {
			t.Errorf("direction(%q) = %q, %q, %v", tt.to, src, dst, err)
		}
	}
}
