package ui

import "strings"

// Table draws a table with borders. Cells may hold several lines and
// colour codes. With rowLines, a line separates every row.
func Table(headers []string, rows [][]string, rowLines bool) string {
	widths := make([]int, len(headers))
	measure := func(cells []string) {
		for i, c := range cells {
			for _, l := range strings.Split(c, "\n") {
				widths[i] = max(widths[i], VisibleLen(l))
			}
		}
	}
	measure(headers)
	for _, r := range rows {
		measure(r)
	}
	var b strings.Builder
	rule := func(left, mid, right string) {
		b.WriteString(left)
		for i, w := range widths {
			if i > 0 {
				b.WriteString(mid)
			}
			b.WriteString(strings.Repeat("─", w+2))
		}
		b.WriteString(right + "\n")
	}
	line := func(cells []string) {
		split := make([][]string, len(cells))
		height := 1
		for i, c := range cells {
			split[i] = strings.Split(c, "\n")
			height = max(height, len(split[i]))
		}
		for h := 0; h < height; h++ {
			b.WriteString("│")
			for i, w := range widths {
				text := ""
				if h < len(split[i]) {
					text = split[i][h]
				}
				b.WriteString(" " + text + strings.Repeat(" ", w-VisibleLen(text)) + " │")
			}
			b.WriteString("\n")
		}
	}
	rule("┌", "┬", "┐")
	line(headers)
	rule("├", "┼", "┤")
	for i, r := range rows {
		if i > 0 && rowLines {
			rule("├", "┼", "┤")
		}
		line(r)
	}
	rule("└", "┴", "┘")
	return b.String()
}
