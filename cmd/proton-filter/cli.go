package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"golang.org/x/term"
)

// command is one command, or a group of them. The help, the menu and
// dispatch all come from the commands table, so they can't drift apart.
type command struct {
	name     string
	short    string   // one line, for the command list
	long     string   // shown at the top of the command's help
	env      []envVar // environment variables it reads
	examples []string // arguments after the program name
	run      func(args []string) int
	sub      []command // subcommands, such as "cloud" and "local" under "sync"
	path     string    // the full name, such as "sync cloud"; set by init
}

type envVar struct{ name, usage string }

var commands []command

// menu is what running the program with no arguments offers. An entry
// either opens a submenu or runs a command line, exactly as if it had been
// typed; the line is printed before it runs. A zero entry is a gap between
// groups.
var menu = []menuItem{
	{label: "login", sub: []menuItem{
		{label: "qr", args: []string{"login"}, short: "Scan a QR code with a signed-in Proton app"},
		{label: "password", args: []string{"login", "--password"}, short: "Type your username, password and 2FA code"},
	}},
	{},
	{label: "lint", args: []string{"lint"}},
	{label: "list", args: []string{"list"}},
	{label: "dry-run", args: []string{"sync", "cloud", "--dry-run"}, short: "Show what Sync to cloud would change, without changing anything"},
	{},
	{label: "fetch", args: []string{"fetch"}},
	{},
	{label: "Update cloud", args: []string{"update", "cloud"}},
	{label: "Update local", args: []string{"update", "local"}},
	{},
	{label: "Sync to cloud", args: []string{"sync", "cloud"}},
	{label: "Sync to local", args: []string{"sync", "local"}},
}

type menuItem struct {
	label string
	short string     // defaults to the command's short description
	args  []string   // the command line to run, or nil for a submenu
	sub   []menuItem // the submenu
}

func (m menuItem) gap() bool { return m.label == "" }

func (m menuItem) description() string {
	if m.short != "" {
		return m.short
	}
	if len(m.args) > 0 {
		return commandFor(m.args).short
	}
	return lookup(m.label).short
}

var accessTokenEnv = []envVar{
	{"PROTON_UID, PROTON_ACCESS_TOKEN", "Use a short-lived access token instead of a profile, for automated tests. Nothing is refreshed or saved, and it can't be combined with --profile"},
}

func init() {
	commands = []command{
		{
			name:  "login",
			short: "Sign in and save the session",
			long: "Shows a QR code. Scan it with a Proton app that is signed in to the account\n" +
				"(Proton Mail on a phone: Settings, then Sign in on another device). The code\n" +
				"lasts 9 minutes. With --password, asks for username, password and, if the\n" +
				"account uses one, a two-factor code instead.\n\n" +
				"The session is saved to the profile, in the system keyring.",
			env: []envVar{
				{"PROTON_USERNAME, PROTON_PASSWORD", "With --password: skip the username and password prompts"},
			},
			examples: []string{"login", "login --profile test", "login --password"},
			run:      runLogin,
		},
		{
			name:  "lint",
			short: "Check local filters offline",
			long: "Checks every .sieve file without signing in or using the network: syntax,\n" +
				"Proton's extensions, and go-sieve's interpreter. Errors are printed as\n" +
				"file:line:col. Accepts --profile like every command, but doesn't use it.",
			examples: []string{"lint", "lint --filters-dir ./filters"},
			run:      runCheck,
		},
		{
			name:  "list",
			short: "Compare the filters on Proton Mail with local ones",
			long: "Shows every filter on Proton Mail and in --filters-dir, its status, and how\n" +
				"many lines differ: + only in the local file, - only on Proton Mail.\n" +
				"--diff also prints those lines.",
			env:      accessTokenEnv,
			examples: []string{"list", "list --diff"},
			run:      runList,
		},
		{
			name:  "fetch",
			short: "Copy chosen filters from Proton Mail to local files",
			long: "Writes the chosen filters to --filters-dir. In a terminal with no names,\n" +
				"pick them from a list; filters whose local file differs are shown in red.\n" +
				"Asks before overwriting a local file that differs; --no-confirm doesn't ask.",
			env:      accessTokenEnv,
			examples: []string{"fetch", "fetch Spam Newsletters", "fetch --all --no-confirm"},
			run:      runFetch,
		},
		{
			name:     "update",
			short:    "Update filters that exist both locally and on Proton Mail",
			long:     "Copies changes one way for filters that exist in both places. Nothing is\ncreated or deleted.",
			examples: []string{"update cloud", "update cloud --dry-run", "update local"},
			sub: []command{
				{
					name:  "cloud",
					short: "Update filters on Proton Mail from local files",
					long: "Updates each filter that exists both on Proton Mail and in --filters-dir to\n" +
						"match the local file. Every script is linted offline, then checked by\n" +
						"Proton, before anything changes.\n\n" +
						"Shows the changes and asks first; --no-confirm doesn't ask.",
					env:      accessTokenEnv,
					examples: []string{"update cloud", "update cloud --dry-run"},
					run:      runUpdate,
				},
				{
					name:  "local",
					short: "Update local files from Proton Mail",
					long: "Overwrites each local file that differs from its filter on Proton Mail.\n" +
						"Shows the files and asks first; --no-confirm doesn't ask.",
					env:      accessTokenEnv,
					examples: []string{"update local", "update local --dry-run"},
					run:      runUpdateLocal,
				},
			},
		},
		{
			name:     "sync",
			short:    "Make one side match the other exactly",
			long:     "Creates, updates and deletes until one side matches the other.",
			examples: []string{"sync cloud --dry-run", "sync cloud", "sync cloud --no-delete --no-confirm", "sync local"},
			sub: []command{
				{
					name:  "cloud",
					short: "Make Proton Mail match the local files",
					long: "Creates, updates and deletes filters on Proton Mail until they match the\n" +
						".sieve files in --filters-dir exactly. Filters made in Proton Mail itself\n" +
						"are deleted too, unless --no-delete is given. Every script is linted\n" +
						"offline, then checked by Proton, before anything changes. Refuses to run\n" +
						"on a folder with no .sieve files.\n\n" +
						"Shows what it would create, change and delete, and asks first; you can\n" +
						"also go ahead without the deletions. --no-confirm doesn't ask.",
					env:      accessTokenEnv,
					examples: []string{"sync cloud --dry-run", "sync cloud", "sync cloud --no-delete", "sync cloud --no-delete --no-confirm"},
					run:      runSync,
				},
				{
					name:  "local",
					short: "Make the local files match Proton Mail",
					long: "Writes every filter on Proton Mail to --filters-dir and deletes .sieve\n" +
						"files that have no filter there, unless --no-delete is given. Refuses to\n" +
						"run when Proton Mail has no filters. Shows the changes and asks first;\n" +
						"--no-confirm doesn't ask.",
					env:      accessTokenEnv,
					examples: []string{"sync local --dry-run", "sync local", "sync local --no-delete"},
					run:      runSyncLocal,
				},
			},
		},
	}
	var setPaths func(cs []command, prefix string)
	setPaths = func(cs []command, prefix string) {
		for i := range cs {
			cs[i].path = strings.TrimSpace(prefix + " " + cs[i].name)
			setPaths(cs[i].sub, cs[i].path)
		}
	}
	setPaths(commands, "")
}

// helpOut is where help goes; a variable so tests can read it.
var helpOut io.Writer = os.Stdout

func prog() string { return filepath.Base(os.Args[0]) }

// lookup finds a command by its full name, such as "sync local".
func lookup(path string) *command {
	cs := commands
	var found *command
	for _, name := range strings.Fields(path) {
		found = nil
		for i := range cs {
			if cs[i].name == name {
				found = &cs[i]
			}
		}
		if found == nil {
			return nil
		}
		cs = found.sub
	}
	return found
}

// commandFor finds the command a command line runs, ignoring its flags.
func commandFor(args []string) *command {
	var words []string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			words = append(words, a)
		}
	}
	for n := len(words); n > 0; n-- {
		if c := lookup(strings.Join(words[:n], " ")); c != nil {
			return c
		}
	}
	return nil
}

func dispatch(args []string) int {
	if len(args) == 0 {
		if interactive() {
			return runMenu()
		}
		printHelp(helpOut)
		return 0
	}
	switch args[0] {
	case "-h", "--help":
		printHelp(helpOut)
		return 0
	case "help":
		if len(args) > 1 {
			return dispatch(append(append([]string{}, args[1:]...), "--help"))
		}
		printHelp(helpOut)
		return 0
	}
	if args[0] == "filter" && len(args) > 1 && !strings.HasPrefix(args[1], "-") {
		fmt.Fprintf(os.Stderr, "The filter commands are now top-level commands: run '%s %s'.\n", prog(), strings.Join(args[1:], " "))
		return 1
	}
	return run(commands, "", args)
}

// run runs the command args name from cs; group is the group's full name,
// or "" at the top.
func run(cs []command, group string, args []string) int {
	for i := range cs {
		c := &cs[i]
		if c.name != args[0] {
			continue
		}
		if len(args) > 1 {
			for j := range c.sub {
				if c.sub[j].name == args[1] {
					return run(c.sub, c.path, args[1:])
				}
			}
		}
		if c.run != nil {
			return c.run(args[1:])
		}
		if len(args) == 1 || args[1] == "-h" || args[1] == "--help" {
			printGroupHelp(helpOut, c)
			return 0
		}
		return run(c.sub, c.path, args[1:])
	}
	where := strings.TrimSpace(prog() + " " + group)
	fmt.Fprintf(os.Stderr, "unknown command %q for %q\n\nRun '%s --help' for a list of commands.\n", args[0], where, where)
	return 1
}

func printHelp(w io.Writer) {
	p := prog()
	fmt.Fprintf(w, "Sync local Sieve files to Proton Mail filters.\n\n")
	fmt.Fprintf(w, "USAGE\n  %s <command> [subcommand] [flags]\n\n", p)
	fmt.Fprintf(w, "COMMANDS\n")
	printCommands(w, commands)
	fmt.Fprintf(w, "\nFLAGS\n  -h, --help  Show help for command\n\n")
	fmt.Fprintf(w, "EXAMPLES\n")
	for _, e := range []string{"login", "list", "sync cloud --dry-run", "sync cloud", "sync local"} {
		fmt.Fprintf(w, "  $ %s %s\n", p, e)
	}
	fmt.Fprintf(w, "\nLEARN MORE\n")
	fmt.Fprintf(w, "  Use `%s <command> --help` for more information about a command.\n", p)
	fmt.Fprintf(w, "  Run `%s` with no arguments to pick a command from a menu.\n", p)
}

func printCommands(w io.Writer, cs []command) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, c := range cs {
		fmt.Fprintf(tw, "  %s:\t%s\n", c.name, c.short)
	}
	tw.Flush()
}

func printGroupHelp(w io.Writer, c *command) {
	p := prog()
	fmt.Fprintf(w, "%s.\n\n", c.short)
	if c.long != "" {
		fmt.Fprintf(w, "%s\n\n", c.long)
	}
	fmt.Fprintf(w, "USAGE\n  %s %s <command> [flags]\n\n", p, c.path)
	fmt.Fprintf(w, "AVAILABLE COMMANDS\n")
	printCommands(w, c.sub)
	fmt.Fprintf(w, "\nINHERITED FLAGS\n  -h, --help  Show help for command\n")
	if len(c.examples) > 0 {
		fmt.Fprintf(w, "\nEXAMPLES\n")
		for _, e := range c.examples {
			fmt.Fprintf(w, "  $ %s %s\n", p, e)
		}
	}
	fmt.Fprintf(w, "\nLEARN MORE\n  Use `%s %s <command> --help` for more information about a command.\n", p, c.path)
}

// inherited are the flags every command has.
var inherited = map[string]bool{"profile": true, "credentials-file": true}

func printCommandHelp(w io.Writer, c *command, fs *flag.FlagSet) {
	p := prog()
	fmt.Fprintf(w, "%s.\n\n", c.short)
	if c.long != "" {
		fmt.Fprintf(w, "%s\n\n", c.long)
	}
	usage := "[flags]"
	if c.path == "fetch" {
		usage = "[name...] [flags]"
	}
	fmt.Fprintf(w, "USAGE\n  %s %s %s\n", p, c.path, usage)
	if len(c.sub) > 0 {
		fmt.Fprintf(w, "\nAVAILABLE COMMANDS\n")
		printCommands(w, c.sub)
	}

	var own, common []*flag.Flag
	fs.VisitAll(func(f *flag.Flag) {
		if inherited[f.Name] {
			common = append(common, f)
		} else {
			own = append(own, f)
		}
	})
	if len(own) > 0 {
		fmt.Fprintf(w, "\nFLAGS\n")
		printFlags(w, own, false)
	}
	fmt.Fprintf(w, "\nINHERITED FLAGS\n")
	printFlags(w, common, true)

	if len(c.env) > 0 {
		fmt.Fprintf(w, "\nENVIRONMENT\n")
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		for _, e := range c.env {
			fmt.Fprintf(tw, "  %s\t%s\n", e.name, e.usage)
		}
		tw.Flush()
	}
	if len(c.examples) > 0 {
		fmt.Fprintf(w, "\nEXAMPLES\n")
		for _, e := range c.examples {
			fmt.Fprintf(w, "  $ %s %s\n", p, e)
		}
	}
	fmt.Fprintf(w, "\nLEARN MORE\n  Use `%s <command> --help` for more information about a command.\n", p)
}

func printFlags(w io.Writer, flags []*flag.Flag, withHelp bool) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	if withHelp {
		fmt.Fprintf(tw, "  -h, --help\tShow help for command\n")
	}
	for _, f := range flags {
		name, usage := flag.UnquoteUsage(f)
		if name != "" {
			name = " <" + name + ">"
		}
		if f.DefValue != "" && f.DefValue != "false" {
			usage += fmt.Sprintf(" (default %q)", f.DefValue)
		}
		fmt.Fprintf(tw, "  --%s%s\t%s\n", f.Name, name, usage)
	}
	tw.Flush()
}

// ---- flags ----

// commonFlags adds --profile and --credentials-file to a command.
type commonFlags struct {
	name      string
	allowArgs bool // positional arguments, such as fetch's filter names
	profile   string
	file      string
	set       map[string]bool
}

func newFlagSet(name string) (*flag.FlagSet, *commonFlags) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	c := &commonFlags{name: name}
	fs.StringVar(&c.profile, "profile", "default", "Use the session saved under `name`")
	fs.StringVar(&c.file, "credentials-file", "", "Keep sessions in this JSON `file` instead of the system keyring (or PROTON_CREDENTIALS_FILE)")
	return fs, c
}

// parse parses args and checks the common flags. When it returns false, the
// command stops with the exit code: 0 after showing help, 1 after an error.
func (c *commonFlags) parse(fs *flag.FlagSet, args []string) (int, bool) {
	err := fs.Parse(args)
	switch {
	case errors.Is(err, flag.ErrHelp):
		printCommandHelp(helpOut, lookup(c.name), fs)
		return 0, false
	case err == nil && fs.NArg() > 0 && !c.allowArgs:
		err = fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if err == nil {
		c.set = map[string]bool{}
		fs.Visit(func(f *flag.Flag) { c.set[f.Name] = true })
		if c.file == "" {
			c.file = os.Getenv("PROTON_CREDENTIALS_FILE")
		}
		err = checkProfile(c.profile)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\nRun '%s %s --help' for usage.\n", err, prog(), c.name)
		return 1, false
	}
	return 0, true
}

// ---- menu ----

// interactive reports whether there is a person at a terminal to ask.
var interactive = func() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stderr.Fd()))
}

// runMenu shows the menu until the person quits. After a command finishes
// it comes back to the main menu.
func runMenu() int {
	for {
		args, ok := menuChoice(menu, "What do you want to run?")
		if !ok {
			return 0
		}
		fmt.Fprintf(os.Stderr, "$ %s %s\n\n", prog(), strings.Join(args, " "))
		dispatch(args)
		fmt.Fprintln(os.Stderr)
		waitForKey()
		fmt.Fprintln(os.Stderr)
	}
}

// waitForKey keeps a command's output on screen until the person presses a
// key, so the menu doesn't push it away. A variable so tests can skip it.
var waitForKey = func() {
	fmt.Fprint(os.Stderr, "\x1b[2mPress any key to continue…\x1b[0m")
	defer fmt.Fprint(os.Stderr, "\r\x1b[K")
	fd := int(os.Stdin.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return
	}
	defer term.Restore(fd, state)
	_, _ = os.Stdin.Read(make([]byte, 16))
}

// menuChoice walks the menu from items and returns the chosen command line.
// Esc in a submenu goes back up; at the top it quits.
func menuChoice(items []menuItem, title string) ([]string, bool) {
	for {
		labels := menuLabels(items)
		if title != "What do you want to run?" {
			labels = append(labels, "", "back")
		} else {
			labels = append(labels, "", "quit")
		}
		i, ok := choose(title, labels)
		if !ok || i >= len(items) {
			return nil, false
		}
		if items[i].sub == nil {
			return items[i].args, true
		}
		if args, ok := menuChoice(items[i].sub, items[i].label+":"); ok {
			return args, true
		}
	}
}

func menuLabels(items []menuItem) []string {
	width := 0
	for _, m := range items {
		width = max(width, len(m.label))
	}
	labels := make([]string, len(items))
	for i, m := range items {
		if !m.gap() {
			labels[i] = fmt.Sprintf("%-*s  \x1b[2m%s\x1b[0m", width, m.label, m.description())
		}
	}
	return labels
}

// choose asks the person to pick one of items. It is a variable so tests can
// answer for them.
var choose = func(title string, items []string) (int, bool) {
	fd := int(os.Stdin.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return 0, false
	}
	defer term.Restore(fd, state)
	return pick(os.Stdin, os.Stderr, title, items)
}

// pick shows items and lets the person choose one with the arrow keys (or
// j/k) and Enter. Esc, q or Ctrl+C cancels. An empty item is a gap that
// can't be chosen. The terminal must be in raw mode.
func pick(in io.Reader, out io.Writer, title string, items []string) (int, bool) {
	sel := 0
	move := func(step int) {
		for range items {
			sel = (sel + step + len(items)) % len(items)
			if items[sel] != "" {
				return
			}
		}
	}
	if items[0] == "" {
		move(1)
	}
	draw := func(first bool) {
		if !first {
			fmt.Fprintf(out, "\x1b[%dA", len(items)+1)
		}
		fmt.Fprintf(out, "\r\x1b[J\x1b[1m? %s\x1b[0m  \x1b[2m(↑/↓ to move, enter to choose, esc to go back)\x1b[0m\r\n", title)
		for i, item := range items {
			if item == "" {
				fmt.Fprint(out, "\r\n")
				continue
			}
			if i == sel {
				fmt.Fprintf(out, "\x1b[36m> %s\x1b[0m\r\n", item)
			} else {
				fmt.Fprintf(out, "  %s\r\n", item)
			}
		}
	}
	clear := func() { fmt.Fprintf(out, "\x1b[%dA\r\x1b[J", len(items)+1) }

	fmt.Fprint(out, "\x1b[?25l")
	defer fmt.Fprint(out, "\x1b[?25h")
	draw(true)
	buf := make([]byte, 16)
	for {
		n, err := in.Read(buf)
		if err != nil || n == 0 {
			clear()
			return 0, false
		}
		switch key := string(buf[:n]); key {
		case "\x1b[A", "\x1bOA", "k":
			move(-1)
		case "\x1b[B", "\x1bOB", "j":
			move(1)
		case "\r", "\n":
			clear()
			return sel, true
		case "\x1b", "q", "\x03":
			clear()
			return 0, false
		}
		draw(false)
	}
}

// chooseMany asks the person to tick any of items. It is a variable so tests
// can answer for them.
var chooseMany = func(title string, items []string) ([]int, bool) {
	fd := int(os.Stdin.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return nil, false
	}
	defer term.Restore(fd, state)
	return pickMany(os.Stdin, os.Stderr, title, items)
}

// pickMany lets the person tick items with Space (a ticks or clears all),
// and confirm with Enter. Esc, q or Ctrl+C cancels.
func pickMany(in io.Reader, out io.Writer, title string, items []string) ([]int, bool) {
	sel := 0
	ticked := make([]bool, len(items))
	draw := func(first bool) {
		if !first {
			fmt.Fprintf(out, "\x1b[%dA", len(items)+1)
		}
		fmt.Fprintf(out, "\r\x1b[J\x1b[1m? %s\x1b[0m  \x1b[2m(space to tick, a for all, enter to go on, esc to stop)\x1b[0m\r\n", title)
		for i, item := range items {
			box := "[ ]"
			if ticked[i] {
				box = "[x]"
			}
			if i == sel {
				fmt.Fprintf(out, "\x1b[36m> %s\x1b[0m %s\r\n", box, item)
			} else {
				fmt.Fprintf(out, "  %s %s\r\n", box, item)
			}
		}
	}
	clear := func() { fmt.Fprintf(out, "\x1b[%dA\r\x1b[J", len(items)+1) }

	fmt.Fprint(out, "\x1b[?25l")
	defer fmt.Fprint(out, "\x1b[?25h")
	draw(true)
	buf := make([]byte, 16)
	for {
		n, err := in.Read(buf)
		if err != nil || n == 0 {
			clear()
			return nil, false
		}
		switch key := string(buf[:n]); key {
		case "\x1b[A", "\x1bOA", "k":
			sel = (sel - 1 + len(items)) % len(items)
		case "\x1b[B", "\x1bOB", "j":
			sel = (sel + 1) % len(items)
		case " ", "x":
			ticked[sel] = !ticked[sel]
		case "a":
			all := !slices.Contains(ticked, false)
			for i := range ticked {
				ticked[i] = !all
			}
		case "\r", "\n":
			clear()
			var out []int
			for i, t := range ticked {
				if t {
					out = append(out, i)
				}
			}
			return out, true
		case "\x1b", "q", "\x03":
			clear()
			return nil, false
		}
		draw(false)
	}
}

// ---- spinner ----

var spinMu sync.Mutex
var spinStop func()

// spin shows msg with a spinner on stderr until stopSpinner is called, or
// the next spin replaces it. Nothing is shown when stderr isn't a terminal.
func spin(msg string) {
	stopSpinner()
	if !term.IsTerminal(int(os.Stderr.Fd())) {
		return
	}
	done, finished := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(finished)
		frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
		t := time.NewTicker(80 * time.Millisecond)
		defer t.Stop()
		for i := 0; ; i++ {
			fmt.Fprintf(os.Stderr, "\r\x1b[K\x1b[36m%s\x1b[0m %s", frames[i%len(frames)], msg)
			select {
			case <-done:
				fmt.Fprint(os.Stderr, "\r\x1b[K")
				return
			case <-t.C:
			}
		}
	}()
	spinMu.Lock()
	spinStop = func() { close(done); <-finished }
	spinMu.Unlock()
}

// stopSpinner clears the spinner, if one is showing.
func stopSpinner() {
	spinMu.Lock()
	stop := spinStop
	spinStop = nil
	spinMu.Unlock()
	if stop != nil {
		stop()
	}
}
