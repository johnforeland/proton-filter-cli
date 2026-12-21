package ui

import "strings"

// SideRow is one row of a side-by-side comparison. LeftOn and RightOn paint
// that side; nothing else is coloured.
type SideRow struct {
	Left, Right     string
	LeftOn, RightOn bool
}

// SideBySide lays rows out in two columns that share width, under titles. A
// line too long for its column is cut with an ellipsis.
func SideBySide(st Styler, leftTitle, rightTitle string, rows []SideRow, width int) []string {
	col := max(10, (width-3)/2)
	cell := func(text string, on bool, paint func(string) string) string {
		text = strings.ReplaceAll(text, "\t", "    ")
		text = Fit(text, col)
		pad := strings.Repeat(" ", max(0, col-VisibleLen(text)))
		if on {
			text = paint(text)
		}
		return text + pad
	}
	none := func(s string) string { return s }
	out := []string{cell(leftTitle, false, none) + " │ " + cell(rightTitle, false, none)}
	out = append(out, strings.Repeat("─", col)+"─┼─"+strings.Repeat("─", col))
	for _, r := range rows {
		out = append(out, cell(r.Left, r.LeftOn, st.Red)+" │ "+cell(r.Right, r.RightOn, st.Green))
	}
	return out
}
