package cli

import (
	"strings"
	"testing"
)

func TestDiffs_ShowHiddenCharacters(t *testing.T) {
	setup(t, &fakeAPI{})
	local := "keep;\r\ndiscard;\x1b[2K\rstop;\r\n# \u202eevil"
	for label, lines := range map[string][]string{
		"unified":      unifiedDiff("a", local, "keep;\n"),
		"side by side": sideBySide(local, "keep;\n"),
	} {
		out := plain(strings.Join(lines, "\n"))
		for _, bad := range []string{"\x1b", "\r", "\u202e"} {
			if strings.Contains(out, bad) {
				t.Errorf("%s: %q reaches the screen:\n%q", label, bad, out)
			}
		}
		if !strings.Contains(out, `discard;\x1b[2K\rstop;`) || !strings.Contains(out, `\u202eevil`) {
			t.Errorf("%s: not shown as escapes:\n%s", label, out)
		}
		if strings.Contains(out, `keep;\r`) {
			t.Errorf("%s: a CRLF line ending is shown:\n%s", label, out)
		}
	}
}
