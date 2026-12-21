package cli

import (
	"slices"
	"strings"
	"testing"
)

func applies(f *fakeAPI) []string {
	var out []string
	for _, c := range f.calls {
		if strings.HasPrefix(c, "APPLY") {
			out = append(out, c)
		}
	}
	return out
}

func TestRun_Named(t *testing.T) {
	f := signedIn(t)
	dir := dirWith(t, map[string]string{"mine": "stop;"})

	for _, args := range [][]string{
		{"nope", "--no-confirm"},
		{"mine", "--no-confirm"}, // only exists locally
		{"old", "--all"},
		{"old"}, // no terminal, no --no-confirm
		{},      // nothing named, no terminal
		{"old", "--dry-run"},
	} {
		want := 1
		if slices.Contains(args, "--dry-run") {
			want = 0
		}
		out := stdout(t, func() {
			if exit := runCmd(append(args, "--filters-dir", dir)); exit != want {
				t.Errorf("%v: exit = %d, want %d", args, exit, want)
			}
		})
		if want == 0 && !strings.Contains(out, "every email in every existing folder") {
			t.Errorf("dry run lacks the notice:\n%s", out)
		}
	}
	if a := applies(f); len(a) != 0 {
		t.Errorf("errors or a dry run applied: %v", a)
	}

	stdout(t, func() {
		if exit := runCmd([]string{"old", "--no-confirm", "--filters-dir", dir}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if a := applies(f); !slices.Equal(a, []string{"APPLY 1"}) {
		t.Errorf("applies = %v", a)
	}
	stdout(t, func() {
		if exit := runCmd([]string{"--all", "--no-confirm", "--filters-dir", dir}); exit != 0 {
			t.Errorf("--all: exit = %d", exit)
		}
	})
	if a := applies(f); !slices.Equal(a, []string{"APPLY 1", "APPLY 1 all"}) {
		t.Errorf("applies = %v", a)
	}
}

func TestRun_AllSkipsDisabled(t *testing.T) {
	f := signedIn(t)
	f.disabled = true
	dir := dirWith(t, nil)
	out := stdout(t, func() {
		if exit := runCmd([]string{"--all", "--no-confirm", "--filters-dir", dir}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if len(applies(f)) != 0 || !strings.Contains(out, "Nothing to run") {
		t.Errorf("applies %v, output %q", applies(f), out)
	}
	stdout(t, func() {
		if exit := runCmd([]string{"old", "--no-confirm", "--filters-dir", dir}); exit != 1 {
			t.Errorf("disabled and named: exit = %d, want 1", exit)
		}
	})
}

func TestRun_Screen(t *testing.T) {
	f := signedIn(t)
	atTerminal(t)
	dir := dirWith(t, map[string]string{"old": "stop;", "mine": "stop;"})

	// Cancel runs nothing.
	screenAnswers(t, screenStep{choose: "Cancel"})
	stdout(t, func() { runCmd([]string{"--filters-dir", dir}) })
	if len(applies(f)) != 0 {
		t.Errorf("cancel applied: %v", applies(f))
	}

	seen := screenAnswers(t,
		screenStep{toggle: []string{"old"}, choose: "Go to confirmation"},
		screenStep{choose: "Run now"},
	)
	out := stdout(t, func() {
		if exit := runCmd([]string{"--filters-dir", dir}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if a := applies(f); !slices.Equal(a, []string{"APPLY 1"}) {
		t.Errorf("applies = %v", a)
	}
	var texts []string
	for _, r := range (*seen)[0].rows {
		texts = append(texts, plain(r.Text))
	}
	if want := []string{"All filters", "old", "", "Go to confirmation", "Cancel"}; !slices.Equal(texts, want) {
		t.Errorf("rows = %q, want %q", texts, want)
	}
	confirm := plain(strings.Join((*seen)[1].header, "\n"))
	for _, want := range []string{"Confirm run", "every email in every existing folder", "- old"} {
		if !strings.Contains(confirm, want) {
			t.Errorf("%q is missing from the confirmation:\n%s", want, confirm)
		}
	}
	if !strings.Contains(out, "Started 1 filter on Proton Mail.") || !strings.Contains(out, "grab a coffee") {
		t.Errorf("result:\n%s", out)
	}

	// All filters runs every enabled filter.
	screenAnswers(t, screenStep{toggle: []string{"All filters"}, choose: "Go to confirmation"}, screenStep{choose: "Run now"})
	stdout(t, func() { runCmd([]string{"--filters-dir", dir}) })
	if a := applies(f); !slices.Equal(a, []string{"APPLY 1", "APPLY 1 all"}) {
		t.Errorf("applies = %v", a)
	}

	// Back from the confirmation runs nothing more.
	screenAnswers(t, screenStep{toggle: []string{"old"}, choose: "Go to confirmation"}, screenStep{choose: "Back"})
	stdout(t, func() { runCmd([]string{"--filters-dir", dir}) })
	if len(applies(f)) != 2 {
		t.Errorf("back applied: %v", applies(f))
	}
}
