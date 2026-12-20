package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// typed makes readLine return the given lines in turn.
func typed(t *testing.T, lines ...string) {
	t.Helper()
	old := readLine
	t.Cleanup(func() { readLine = old })
	readLine = func(string) (string, error) {
		if len(lines) == 0 {
			t.Error("unexpected question")
			return "", os.ErrClosed
		}
		l := lines[0]
		lines = lines[1:]
		return l, nil
	}
}

// writeAt makes the file, and its folders.
func writeAt(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

// twoProfiles puts data for "default" and "work" in the app folder.
func twoProfiles(t *testing.T) string {
	t.Helper()
	app, _ := appDir()
	writeAt(t, filepath.Join(app, "default", "filters", "a.sieve"), "keep;")
	writeAt(t, filepath.Join(app, "default", "backups", "proton", "x", "a.sieve"), "keep;")
	writeAt(t, filepath.Join(app, "default", "settings.json"), `{"backups_kept":5}`)
	writeAt(t, filepath.Join(app, "work", "filters", "b.sieve"), "stop;")
	return app
}

func TestFirstRun(t *testing.T) {
	setup(t, &fakeAPI{})
	app, _ := appDir()

	// Outside a terminal it never asks and saves nothing.
	firstRun()
	if _, exists, _ := loadConfig(); exists {
		t.Error("saved a config outside a terminal")
	}

	// In a terminal it asks; Esc keeps the app folder and is remembered.
	atTerminal(t)
	screenAnswers(t, screenStep{})
	stdout(t, func() { firstRun() })
	c, ok, _ := loadConfig()
	if !ok || c.Root != app || c.Layout != layoutFlat {
		t.Errorf("config = %+v, saved %v", c, ok)
	}
	// With a config it doesn't ask again: a screen would fail the test.
	firstRun()
}

func TestChooseProfile(t *testing.T) {
	setup(t, &fakeAPI{})
	colour = false
	twoProfiles(t)

	// Picking one remembers it.
	seen := screenAnswers(t, screenStep{choose: "work"})
	if got := chooseProfile("default"); got != "work" {
		t.Errorf("chose %q", got)
	}
	if c, _, _ := loadConfig(); c.Profile != "work" {
		t.Errorf("remembered %q", c.Profile)
	}
	if rows := (*seen)[0].rows; !rows[0].focus || rows[1].focus || rows[0].text != "default" || rows[1].text != "work" {
		t.Errorf("rows = %+v; want default selected, then work", rows)
	}

	// Esc keeps the current one.
	screenAnswers(t, screenStep{})
	if got := chooseProfile("default"); got != "default" {
		t.Errorf("esc: %q", got)
	}

	// A new profile: a bad name asks again.
	typed(t, "Bad Name", "side")
	screenAnswers(t, screenStep{choose: "New profile"}, screenStep{choose: "New profile"})
	if got := stdoutString(t, func() string { return chooseProfile("default") }); got != "side" {
		t.Errorf("new profile = %q", got)
	}
}

func stdoutString(t *testing.T, fn func() string) string {
	t.Helper()
	var out string
	stdout(t, func() { out = fn() })
	return out
}

func TestStartProfile(t *testing.T) {
	setup(t, &fakeAPI{})

	// Only "default": nothing to ask.
	if got := startProfile(); got != "default" {
		t.Errorf("start = %q", got)
	}

	// Two profiles: asks, with the last one selected.
	twoProfiles(t)
	c, _, _ := loadConfig()
	c.Profile = "work"
	if err := saveConfig(c); err != nil {
		t.Fatal(err)
	}
	seen := screenAnswers(t, screenStep{choose: "default"})
	if got := startProfile(); got != "default" {
		t.Errorf("start = %q", got)
	}
	var focused []string
	for _, r := range (*seen)[0].rows {
		if r.focus {
			focused = append(focused, r.text)
		}
	}
	if !slices.Equal(focused, []string{"work"}) {
		t.Errorf("selected %v, want the last used, work", focused)
	}
}

func TestMenu_ProfileEntry(t *testing.T) {
	colour = false
	activeProfile = "work"
	t.Cleanup(func() { activeProfile = "default" })
	var found bool
	for _, r := range menuRows(menu, "") {
		if strings.HasPrefix(plain(r.text), "profile") && strings.Contains(plain(r.text), "Switch profile (now: work)") {
			found = true
		}
	}
	if !found {
		t.Error("the menu doesn't show the active profile")
	}
	if got := withProfile([]string{"list"}); !slices.Equal(got, []string{"list", "--profile", "work"}) {
		t.Errorf("args = %v", got)
	}
	activeProfile = "default"
	if got := withProfile([]string{"list"}); !slices.Equal(got, []string{"list"}) {
		t.Errorf("default profile adds %v", got)
	}
}

// answerPath makes the folder prompt return the given answers in turn.
func answerPath(t *testing.T, answers ...string) {
	t.Helper()
	old := readPath
	t.Cleanup(func() { readPath = old })
	readPath = func(string) (string, error) {
		if len(answers) == 0 {
			t.Error("unexpected folder question")
			return "", os.ErrClosed
		}
		a := answers[0]
		answers = answers[1:]
		return a, nil
	}
}

func TestInit_Flags(t *testing.T) {
	setup(t, &fakeAPI{})
	colour = false
	root := t.TempDir()
	stdout(t, func() {
		for _, bad := range [][]string{
			{},                               // no terminal, nothing given
			{"--app", "--profiles-in", root}, // two at once
			{"--profiles-in", root, "--default-in", root},
		} {
			if exit := runInit(bad); exit != 1 {
				t.Errorf("%v: exit = %d, want 1", bad, exit)
			}
		}
	})
	if _, exists, _ := loadConfig(); exists {
		t.Error("an error saved a config")
	}

	out := stdout(t, func() {
		if exit := runInit([]string{"--profiles-in", root}); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	c, ok, _ := loadConfig()
	if !ok || c.Root != root || c.Layout != layoutFlat {
		t.Errorf("config = %+v", c)
	}
	if got, _ := profileFolder("work"); got != filepath.Join(root, "work") {
		t.Errorf("work folder = %q", got)
	}
	// It moves nothing, says where the old files are, and how to go back.
	app, _ := appDir()
	for _, want := range []string{"Nothing was moved", tilde(app), "init --app"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is missing from:\n%s", want, out)
		}
	}

	// Only the default profile in a folder: the way back names that folder.
	single := t.TempDir()
	out = stdout(t, func() { runInit([]string{"--default-in", single}) })
	if c, _, _ := loadConfig(); c.Root != single || c.Layout != layoutSingle {
		t.Errorf("config = %+v", c)
	}
	if want := "init --profiles-in " + shellQuote(tilde(root)); !strings.Contains(out, want) {
		t.Errorf("no way back (%s) in:\n%s", want, out)
	}
	// Setting the same place again says nothing about moving.
	out = stdout(t, func() { runInit([]string{"--default-in", single}) })
	if strings.Contains(out, "Nothing was moved") {
		t.Errorf("same place, still talks about moving:\n%s", out)
	}
}

func TestInit_NeverMovesFiles(t *testing.T) {
	setup(t, &fakeAPI{})
	app := twoProfiles(t)
	root := t.TempDir()
	stdout(t, func() { runInit([]string{"--profiles-in", root}) })
	if !exists(filepath.Join(app, "default", "filters", "a.sieve")) || !exists(filepath.Join(app, "work", "filters", "b.sieve")) {
		t.Error("files were moved")
	}
	if entries, _ := os.ReadDir(root); len(entries) != 0 {
		t.Errorf("the new folder was filled: %v", entries)
	}
}

func TestInit_Relative(t *testing.T) {
	setup(t, &fakeAPI{})
	cwd := t.TempDir()
	t.Chdir(cwd)
	real, _ := filepath.EvalSymlinks(cwd)
	stdout(t, func() { runInit([]string{"--default-in", "config/proton"}) })
	c, _, _ := loadConfig()
	if got, _ := filepath.EvalSymlinks(filepath.Dir(filepath.Dir(c.Root))); got != real || !strings.HasSuffix(c.Root, filepath.Join("config", "proton")) {
		t.Errorf("config = %+v", c)
	}
	// ~/ is the home folder.
	home := t.TempDir()
	t.Setenv("HOME", home)
	stdout(t, func() { runInit([]string{"--profiles-in", "~/filters"}) })
	if c, _, _ := loadConfig(); c.Root != filepath.Join(home, "filters") {
		t.Errorf("config = %+v", c)
	}
}

func TestInit_Wizard(t *testing.T) {
	setup(t, &fakeAPI{})
	colour = false
	cwd := t.TempDir()
	t.Chdir(cwd)
	real, _ := filepath.EvalSymlinks(cwd)
	atTerminal(t)
	app, _ := appDir()

	answerPath(t, "mine")
	seen := screenAnswers(t,
		screenStep{choose: "Custom folder"},
		screenStep{choose: "Multiple profiles"},
		screenStep{choose: "Apply"},
	)
	stdout(t, func() {
		if exit := runInit(nil); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	c, ok, _ := loadConfig()
	got, _ := filepath.EvalSymlinks(filepath.Dir(c.Root))
	if !ok || got != real || filepath.Base(c.Root) != "mine" || c.Layout != layoutFlat {
		t.Errorf("config = %+v", c)
	}
	// The first screen offers the app folder and a folder of your own, and
	// nothing else (no current-folder option, no profile-layout question).
	first := (*seen)[0]
	if h := plain(strings.Join(first.header, "\n")); !strings.Contains(h, "Stored in:") {
		t.Errorf("first screen:\n%s", h)
	}
	if !strings.Contains(plain(first.rows[0].text), tilde(app)) || !strings.HasPrefix(plain(first.rows[1].text), "Custom folder") || len(first.rows) != 4 {
		t.Errorf("rows = %+v", first.rows)
	}
	// The layout question names the folder and shows both choices briefly.
	second := (*seen)[1]
	if !strings.Contains(plain(second.rows[0].text), "<profile>/filters, backups") || !strings.HasPrefix(plain(second.rows[1].text), "Single profile") {
		t.Errorf("layout screen = %+v", second)
	}
}

func TestInit_WizardDefaultProfileFolder(t *testing.T) {
	setup(t, &fakeAPI{})
	atTerminal(t)
	dir := t.TempDir()
	answerPath(t, dir)
	screenAnswers(t,
		screenStep{choose: "Custom folder"},
		screenStep{choose: "Single profile"},
		screenStep{choose: "Apply"},
	)
	stdout(t, func() { runInit(nil) })
	if c, _, _ := loadConfig(); c.Root != dir || c.Layout != layoutSingle {
		t.Errorf("config = %+v", c)
	}
}

func TestInit_WizardAppFolderAsksNothingElse(t *testing.T) {
	setup(t, &fakeAPI{})
	atTerminal(t)
	if err := saveConfig(config{Root: t.TempDir(), Layout: layoutSingle}); err != nil {
		t.Fatal(err)
	}
	screenAnswers(t, screenStep{choose: "App folder"}, screenStep{choose: "Apply"})
	stdout(t, func() { runInit(nil) })
	app, _ := appDir()
	if c, _, _ := loadConfig(); c.Root != app || c.Layout != layoutFlat {
		t.Errorf("config = %+v", c)
	}
}

func TestInit_WizardCancelAndBack(t *testing.T) {
	setup(t, &fakeAPI{})
	atTerminal(t)
	dir := t.TempDir()
	var asked []string
	old := readPath
	t.Cleanup(func() { readPath = old })
	readPath = func(string) (string, error) {
		asked = append(asked, "folder")
		if len(asked) == 3 {
			return "", io.EOF // Esc in the folder prompt
		}
		return dir, nil
	}
	screenAnswers(t,
		screenStep{choose: "Custom folder"},
		screenStep{},               // Esc on the layout question: the folder prompt again
		screenStep{choose: "Back"}, // Back does the same
		// the third prompt is Esc: back to the first question
		screenStep{choose: "Cancel"},
	)
	skipPause = false
	stdout(t, func() {
		if exit := runInit(nil); exit != 0 {
			t.Errorf("exit = %d", exit)
		}
	})
	if len(asked) != 3 {
		t.Errorf("folder asked %d times, want 3", len(asked))
	}
	if _, exists, _ := loadConfig(); exists || !skipPause {
		t.Errorf("cancelling saved a config (%v) or paused (%v)", exists, !skipPause)
	}
}

// Enter on its own in the folder prompt means the current folder.
func TestInit_EmptyPathIsTheCurrentFolder(t *testing.T) {
	setup(t, &fakeAPI{})
	atTerminal(t)
	cwd := t.TempDir()
	t.Chdir(cwd)
	real, _ := filepath.EvalSymlinks(cwd)
	answerPath(t, "")
	screenAnswers(t,
		screenStep{choose: "Custom folder"},
		screenStep{choose: "Single profile"},
		screenStep{choose: "Apply"},
	)
	stdout(t, func() { runInit(nil) })
	c, ok, _ := loadConfig()
	got, _ := filepath.EvalSymlinks(c.Root)
	if !ok || got != real || c.Layout != layoutSingle {
		t.Errorf("config = %+v", c)
	}
}

func TestInitCommand_GoesBack(t *testing.T) {
	setup(t, &fakeAPI{})
	app, _ := appDir()
	for _, tt := range []struct {
		c    config
		want string
	}{
		{config{Root: app, Layout: layoutFlat}, prog() + " init --app"},
		{config{Root: "/data/it's here", Layout: layoutFlat}, prog() + " init --profiles-in '/data/it'\\''s here'"},
		{config{Root: "/data/x", Layout: layoutSingle}, prog() + " init --default-in '/data/x'"},
	} {
		if got := initCommand(tt.c); got != tt.want {
			t.Errorf("initCommand(%+v) = %s, want %s", tt.c, got, tt.want)
		}
	}
}

func TestTilde(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for in, want := range map[string]string{
		home:                          "~",
		filepath.Join(home, "a", "b"): "~/a/b",
		home + "x":                    home + "x",
		"/elsewhere/a":                "/elsewhere/a",
	} {
		if got := tilde(in); got != want {
			t.Errorf("tilde(%q) = %q, want %q", in, got, want)
		}
	}
	if got := expandHome("~/x"); got != filepath.Join(home, "x") {
		t.Errorf("expandHome = %q", got)
	}
	if got := expandHome("~other"); got != "~other" {
		t.Errorf("expandHome(~other) = %q", got)
	}
}

func TestCompletePath(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"alpha", "alps", "beta", ".hidden", "file"} {
		if d == "file" {
			writeAt(t, filepath.Join(root, d), "x")
			continue
		}
		if err := os.MkdirAll(filepath.Join(root, d, "inner"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", root)
	for line, want := range map[string][]string{
		root + "/al":  {root + "/alpha/", root + "/alps/"},
		root + "/":    {root + "/alpha/", root + "/alps/", root + "/beta/"},
		root + "/.":   {root + "/.hidden/"},
		root + "/fi":  nil, // a file, not a folder
		"~/be":        {"~/beta/"},
		"~/alpha/":    {"~/alpha/inner/"},
		"~":           {"~/"},
		"/does/not/x": nil,
	} {
		if got := completePath(line); !slices.Equal(got, want) {
			t.Errorf("completePath(%q) = %v, want %v", line, got, want)
		}
	}
}

func TestPathPrompt(t *testing.T) {
	folders := []string{"alpha/", "alps/", "beta/"}
	suggest := func(text string) []string {
		var out []string
		for _, f := range folders {
			if strings.HasPrefix(f, text) {
				out = append(out, f)
			}
		}
		return out
	}
	run := func(in ...string) (string, bool, string) {
		var out bytes.Buffer
		k := keys(in)
		text, ok := pathPrompt(&k, &out, "Folder: ", suggest)
		return text, ok, out.String()
	}

	// Typing lists the matching folders as you go.
	text, ok, out := run("a", "l", "\r")
	if !ok || text != "al" || !strings.Contains(out, "alpha/") || !strings.Contains(out, "alps/") {
		t.Errorf("typed: %q, %v\n%q", text, ok, out)
	}
	// Tab completes what the matches share, then the second Tab picks the first.
	if text, _, _ := run("a", "\t", "\r"); text != "alp" {
		t.Errorf("tab on a: %q, want alp", text)
	}
	if text, _, _ := run("a", "\t", "\t", "\t", "\r"); text != "alpha/" {
		t.Errorf("tab, tab, tab: %q, want alpha/", text)
	}
	// A single match is accepted by Tab.
	if text, _, _ := run("b", "\t", "\r"); text != "beta/" {
		t.Errorf("single match: %q", text)
	}
	// Down picks, Enter accepts the pick, a second Enter ends the line.
	if text, _, _ := run("a", "\x1b[B", "\x1b[B", "\r", "\r"); text != "alps/" {
		t.Errorf("down, down, enter, enter: %q, want alps/", text)
	}
	// Up from nothing picks the last; with nothing picked Enter just ends.
	if text, _, _ := run("a", "\x1b[A", "\r", "\r"); text != "alps/" {
		t.Errorf("up: %q", text)
	}
	if text, _, _ := run("zzz", "\r"); text != "zzz" {
		t.Errorf("no matches: %q", text)
	}
	// Backspace, Ctrl+U, Esc.
	if text, _, _ := run("a", "l", "\x7f", "\r"); text != "a" {
		t.Errorf("backspace: %q", text)
	}
	if text, _, _ := run("abc", "\x15", "b", "\r"); text != "b" {
		t.Errorf("ctrl-u: %q", text)
	}
	if _, ok, _ := run("a", "\x1b"); ok {
		t.Error("esc was accepted")
	}
	if _, ok, _ := run("a"); ok {
		t.Error("end of input was accepted")
	}
	// A long list is cut, and says so.
	many := func(string) []string {
		var out []string
		for i := 0; i < 12; i++ {
			out = append(out, fmt.Sprintf("d%02d/", i))
		}
		return out
	}
	var buf bytes.Buffer
	k := keys{"\r"}
	pathPrompt(&k, &buf, "Folder: ", many)
	if !strings.Contains(buf.String(), "d07/") || strings.Contains(buf.String(), "d08/") || !strings.Contains(plain(buf.String()), "… 4 more") {
		t.Errorf("long list:\n%q", buf.String())
	}
}

// Keys that arrive in one read, such as a pasted path with its newline, all
// count.
func TestPathPrompt_KeysTogether(t *testing.T) {
	suggest := func(string) []string { return nil }
	var out bytes.Buffer
	k := keys{"~/proton\r"}
	if text, ok := pathPrompt(&k, &out, "Folder: ", suggest); !ok || text != "~/proton" {
		t.Errorf("paste: %q, %v", text, ok)
	}
	folders := func(text string) []string {
		var r []string
		for _, f := range []string{"alpha/", "alps/"} {
			if strings.HasPrefix(f, text) {
				r = append(r, f)
			}
		}
		return r
	}
	k = keys{"a\x1b[B\r\r"}
	if text, ok := pathPrompt(&k, &out, "Folder: ", folders); !ok || text != "alpha/" {
		t.Errorf("typed, down, enter, enter in one go: %q, %v", text, ok)
	}
	if got := keyTokens("a\x1b[Bb\x1bOA\x1b"); !slices.Equal(got, []string{"a", "\x1b[B", "b", "\x1bOA", "\x1b"}) {
		t.Errorf("tokens = %q", got)
	}
}

// The folder prompt says where relative paths start from.
func TestInit_PromptShowsWhereYouAre(t *testing.T) {
	setup(t, &fakeAPI{})
	atTerminal(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	cwd := filepath.Join(home, "work")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(cwd)
	var prompt string
	old := readPath
	t.Cleanup(func() { readPath = old })
	readPath = func(p string) (string, error) { prompt = p; return "", io.EOF }
	screenAnswers(t, screenStep{choose: "Custom folder"}, screenStep{choose: "Cancel"})
	stdout(t, func() { runInit(nil) })
	if prompt != "Custom folder (from ~/work): " {
		t.Errorf("prompt = %q", prompt)
	}
}

// stderrOf returns what fn printed to stderr.
func stderrOf(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	fn()
	os.Stderr = old
	w.Close()
	return <-done
}

// The wizard is one block: a fixed title, the answers so far, then the
// question. Back drops the last answer.
func TestInit_WizardIsOneBlock(t *testing.T) {
	setup(t, &fakeAPI{})
	colour = false
	atTerminal(t)
	dir := t.TempDir()
	answerPath(t, dir)
	seen := screenAnswers(t,
		screenStep{choose: "Custom folder"},
		screenStep{choose: "Multiple profiles"},
		screenStep{choose: "Back"},
		screenStep{choose: "Single profile"},
		screenStep{choose: "Apply"},
	)
	var ok bool
	stderrOf(t, func() { _, ok = askInit(config{}, "First-time Init") })
	if !ok {
		t.Fatal("cancelled")
	}
	text := func(i int) string { return plain(strings.Join((*seen)[i].header, "\n")) }
	for i, sc := range *seen {
		if plain(sc.header[0]) != "First-time Init" {
			t.Errorf("screen %d title = %q", i, sc.header[0])
		}
	}
	if !strings.Contains(text(0), "Stored in:") || strings.Contains(text(0), "Stored in: Custom") {
		t.Errorf("first question:\n%s", text(0))
	}
	if !strings.Contains(text(1), "Stored in: Custom folder") || !strings.HasSuffix(strings.TrimSpace(text(1)), "Profiles:") {
		t.Errorf("profiles question:\n%s", text(1))
	}
	if !strings.Contains(text(2), "Profiles: Multiple profiles") {
		t.Errorf("confirmation:\n%s", text(2))
	}
	// After Back from the confirmation the profiles question has no old answer.
	if strings.Contains(text(3), "Profiles: Multiple") {
		t.Errorf("back kept the answer:\n%s", text(3))
	}
	if !strings.Contains(text(4), "Profiles: Single profile") {
		t.Errorf("second confirmation:\n%s", text(4))
	}
}
