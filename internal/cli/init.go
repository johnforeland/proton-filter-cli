package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/johnforeland/proton-filter-cli/internal/ui"

	"github.com/johnforeland/proton-filter-cli/internal/paths"

	"github.com/johnforeland/proton-filter-cli/internal/config"
)

// init never moves anything. Changing the place only changes where the
// program looks; it says where the old files are and how to go back.

// describe says where a layout keeps things, in one line.
func describe(c config.Config) string {
	if c.Layout == config.LayoutSingle {
		return "Single profile: " + paths.Tilde(c.Root) + "/filters, backups"
	}
	return "Multiple profiles: " + paths.Tilde(c.Root) + "/<profile>/filters, backups"
}

// sameSetup reports whether two configs keep things in the same place.
func sameSetup(a, b config.Config) bool { return a.Root == b.Root && a.Layout == b.Layout }

// initCommand is the command line that sets c up again.
func initCommand(c config.Config) string {
	if app, err := d.appDir(); err == nil && c.Root == app && c.Layout == config.LayoutFlat {
		return prog() + " init --app"
	}
	flag := "--profiles-in"
	if c.Layout == config.LayoutSingle {
		flag = "--default-in"
	}
	return prog() + " init " + flag + " " + paths.ShellQuote(paths.Tilde(c.Root))
}

// afterChange says what init didn't do: it moved nothing. It names the old
// place and the command that goes back to it.
func afterChange(old, nw config.Config) {
	if sameSetup(old, nw) {
		return
	}
	fmt.Println()
	fmt.Println("Nothing was moved. Your filters and backups from before are still in:")
	fmt.Println("  " + paths.Tilde(old.Root))
	fmt.Println("Move or copy them into the new place if you want to keep using them.")
	fmt.Println()
	fmt.Println("To go back to the old place, run:")
	fmt.Println("  " + initCommand(old))
}

// ---- the wizard ----

// askInit asks where filters and backups go, in four steps: where, which
// folder, which profiles, confirm. The wizard is one block under a title
// that stays on screen: the answers so far, then the question being asked.
// Esc or Back goes one step back and drops the last answer; Esc on the first
// step, or Cancel, gives up. ok is false if the person cancelled.
func askInit(old config.Config, title string) (nw config.Config, ok bool) {
	app, _ := d.appDir()
	var answers []string
	custom := false

	// block is the header every step shows: the title, the answers so far,
	// and what is being asked (empty for the confirmation).
	block := func(question string) []string {
		lines := append([]string{heading(title), ""}, answers...)
		if question != "" {
			lines = append(lines, question)
		}
		return append(lines, "")
	}
	back := func() { answers = answers[:len(answers)-1] }

	step := 0
	for {
		switch step {
		case 0:
			rows := []ui.Row{
				{Text: "App folder         " + dim(paths.Tilde(app))},
				{Text: "Custom folder"},
				{},
				{Text: "Cancel"},
			}
			i, _, picked := d.showScreen(block("Stored in:"), rows)
			if !picked || i == 3 {
				return config.Config{}, false
			}
			nw = config.Config{Profile: old.Profile}
			if i == 0 {
				nw.Root, nw.Layout, custom = app, config.LayoutFlat, false
				answers = append(answers, "Stored in: App folder")
				step = 3
			} else {
				custom = true
				answers = append(answers, "Stored in: Custom folder")
				step = 1
			}
		case 1:
			prompt := "Custom folder: "
			if cwd, err := os.Getwd(); err == nil {
				prompt = "Custom folder (from " + paths.Tilde(cwd) + "): "
			}
			// The block is printed, the prompt goes under it, and both are
			// erased when it ends.
			head := block("")
			head = head[:len(head)-1] // no blank line before the prompt
			for _, l := range head {
				fmt.Fprintln(os.Stderr, l)
			}
			typedPath, err := d.readPath(prompt)
			fmt.Fprintf(os.Stderr, "\x1b[%dA\r\x1b[J", len(head))
			if err != nil {
				back()
				step = 0
				continue
			}
			typedPath = strings.TrimSpace(typedPath)
			shown := typedPath
			if typedPath == "" {
				typedPath, shown = ".", "." // Enter alone: the current folder
			}
			root, err := paths.Abs(typedPath)
			if err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				continue
			}
			if fi, err := os.Stat(root); err == nil && !fi.IsDir() {
				fmt.Fprintf(os.Stderr, "error: %s is a file, not a folder\n", paths.Tilde(root))
				continue
			}
			nw.Root = root
			answers = append(answers, prompt+shown)
			step = 2
		case 2:
			rows := []ui.Row{
				{Text: "Multiple profiles  " + dim(paths.Tilde(nw.Root)+"/<profile>/filters, backups")},
				{Text: "Single profile     " + dim(paths.Tilde(nw.Root)+"/filters, backups")},
				{},
				{Text: "Back"},
			}
			i, _, picked := d.showScreen(block("Profiles:"), rows)
			if !picked || i == 3 {
				back()
				step = 1
				continue
			}
			nw.Layout = config.LayoutFlat
			label := "Multiple profiles"
			if i == 1 {
				nw.Layout, label = config.LayoutSingle, "Single profile"
			}
			answers = append(answers, "Profiles: "+label)
			step = 3
		case 3:
			j, _, picked := d.showScreen(block(""), []ui.Row{{Text: "Apply"}, {Text: "Back"}, {Text: "Cancel"}})
			switch {
			case !picked || j == 2:
				return config.Config{}, false
			case j == 1:
				back()
				step = 0
				if custom {
					step = 2
				}
				continue
			}
			return nw, true
		}
	}
}

// applyInit saves the config and says what changed.
func applyInit(old, nw config.Config) int {
	if err := saveConfig(nw); err != nil {
		fmt.Fprintf(os.Stderr, "error: saving the setup: %v\n", err)
		return 1
	}
	fmt.Println(describe(nw))
	if file, err := configFile(); err == nil {
		fmt.Println(dim("Remembered in " + paths.Tilde(file)))
	}
	afterChange(old, nw)
	return 0
}

// firstRun asks once, in a terminal, before the menu, if there is no setup
// yet. Cancelling keeps the default (the app folder) and doesn't ask again.
func firstRun() {
	if !d.interactive() {
		return
	}
	old, exists, err := loadConfig()
	if err != nil || exists {
		return
	}
	nw, ok := askInit(old, "First-time Init")
	if !ok {
		_ = saveConfig(old)
		fmt.Fprintln(os.Stderr, dim("Keeping filters and backups in the app folder. Run 'init' to change that."))
		return
	}
	applyInit(old, nw)
	fmt.Fprintln(os.Stderr)
}

// ---- the command ----

func runInit(args []string) int {
	fs, common := newFlagSet("init")
	useApp := fs.Bool("app", false, "Keep filters and backups in the app folder")
	profilesIn := fs.String("profiles-in", "", "Keep one folder per profile in `dir`")
	defaultIn := fs.String("default-in", "", "Keep the default profile's filters and backups in `dir`")
	noConfirm := fs.Bool("no-confirm", false, "Don't ask; do what the flags say")
	if exit, ok := common.parse(fs, args); !ok {
		return exit
	}
	old, _, err := loadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}

	given := 0
	for _, set := range []bool{*useApp, *profilesIn != "", *defaultIn != ""} {
		if set {
			given++
		}
	}
	switch {
	case given > 1:
		err = fmt.Errorf("choose one of --app, --profiles-in and --default-in")
	case given == 0 && !d.interactive():
		err = fmt.Errorf("not in a terminal: pass --app, --profiles-in <dir> or --default-in <dir>")
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}

	if given == 0 {
		nw, ok := askInit(old, "Init")
		if !ok {
			d.skipPause = true
			return 0
		}
		return applyInit(old, nw)
	}

	nw := config.Config{Profile: old.Profile}
	switch {
	case *useApp:
		app, _ := d.appDir()
		nw.Root, nw.Layout = app, config.LayoutFlat
	default:
		dir, layout := *profilesIn, config.LayoutFlat
		if *defaultIn != "" {
			dir, layout = *defaultIn, config.LayoutSingle
		}
		root, err := paths.Abs(dir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
		nw.Root, nw.Layout = root, layout
	}
	if !*noConfirm && d.interactive() {
		if j, _, ok := d.showScreen([]string{heading("Confirm"), "", describe(nw), ""}, []ui.Row{{Text: "Apply"}, {Text: "Cancel"}}); !ok || j == 1 {
			d.skipPause = true
			return 0
		}
	}
	return applyInit(old, nw)
}
