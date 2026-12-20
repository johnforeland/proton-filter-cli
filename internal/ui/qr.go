package ui

import "strings"

// HalfBlocks draws two rows of modules per line, since a terminal cell is
// about twice as tall as it is wide. Dark modules are drawn as blocks.
func HalfBlocks(modules [][]bool) []string {
	var lines []string
	for y := 0; y < len(modules); y += 2 {
		var b strings.Builder
		for x := range modules[y] {
			upper := modules[y][x]
			lower := y+1 < len(modules) && modules[y+1][x]
			switch {
			case upper && lower:
				b.WriteString("█")
			case upper:
				b.WriteString("▀")
			case lower:
				b.WriteString("▄")
			default:
				b.WriteString(" ")
			}
		}
		lines = append(lines, b.String())
	}
	return lines
}
