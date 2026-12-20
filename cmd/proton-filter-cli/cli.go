package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"golang.org/x/term"
)

// command is one subcommand. The help, the menu and dispatch all come from
// the commands table, so they can't drift apart.
type command struct {
	name     string
	short    string   // one line, for the command list
	long     string   // shown at the top of the command's help
	env      []envVar // environment variables it reads
	examples []string // arguments after the program name
	run      func(args []string) int
}

type envVar struct{ name, usage string }

var commands []command

// menu lists what running the program with no arguments offers. Each entry
// is a command line, run exactly as if it had been typed.
var menu = []struct {
	args  []string
	short string
}{
	{[]string{"login"}, ""},
	{[]string{"sync", "--dry-run"}, "Show what sync would change, without changing anything"},
	{[]string{"sync"}, ""},
	{[]string{"list"}, ""},
	{[]string{"check"}, ""},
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
			name:  "sync",
			short: "Sync local filters to Proton Mail",
			long: "Creates and updates filters on Proton Mail to match the .sieve files in\n" +
				"--filters-dir; each file name is a filter name. Every script is checked\n" +
				"offline, then by Proton, before anything changes. Filters with no local\n" +
				"file are kept unless --delete is given.\n\n" +
				"Each rotated session token is saved before anything else happens.",
			env:      accessTokenEnv,
			examples: []string{"sync --dry-run", "sync", "sync --delete --dry-run"},
			run:      runSync,
		},
		{
			name:     "list",
			short:    "List the filters on Proton Mail",
			long:     "Prints every filter on the account, with its status and priority.",
			env:      accessTokenEnv,
			examples: []string{"list", "list --profile test"},
			run:      runList,
		},
		{
			name:  "check",
			short: "Check filters offline, without signing in",
			long: "Checks every .sieve file without signing in or using the network: syntax,\n" +
				"Proton's extensions, and go-sieve's interpreter. Errors are printed as\n" +
				"file:line:col. Accepts --profile like every command, but doesn't use it.",
			examples: []string{"check", "check --filters-dir ./filters"},
			run:      runCheck,
		},
	}
}

// helpOut is where help goes; a variable so tests can read it.
var helpOut io.Writer = os.Stdout

func prog() string { return filepath.Base(os.Args[0]) }

func lookup(name string) *command {
	for i := range commands {
		if commands[i].name == name {
			return &commands[i]
		}
	}
	return nil
}

func dispatch(args []string) int {
	if len(args) == 0 {
		if term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stderr.Fd())) {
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
			return dispatch([]string{args[1], "--help"})
		}
		printHelp(helpOut)
		return 0
	}
	if c := lookup(args[0]); c != nil {
		return c.run(args[1:])
	}
	fmt.Fprintf(os.Stderr, "unknown command %q for %q\n\nRun '%s --help' for a list of commands.\n", args[0], prog(), prog())
	return 1
}

func printHelp(w io.Writer) {
	p := prog()
	fmt.Fprintf(w, "Sync local Sieve files to Proton Mail filters.\n\n")
	fmt.Fprintf(w, "USAGE\n  %s <command> [flags]\n\n", p)
	fmt.Fprintf(w, "COMMANDS\n")
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, c := range commands {
		fmt.Fprintf(tw, "  %s:\t%s\n", c.name, c.short)
	}
	tw.Flush()
	fmt.Fprintf(w, "\nFLAGS\n  -h, --help  Show help for command\n\n")
	fmt.Fprintf(w, "EXAMPLES\n")
	for _, e := range []string{"login", "sync --dry-run", "sync"} {
		fmt.Fprintf(w, "  $ %s %s\n", p, e)
	}
	fmt.Fprintf(w, "\nLEARN MORE\n")
	fmt.Fprintf(w, "  Use `%s <command> --help` for more information about a command.\n", p)
	fmt.Fprintf(w, "  Run `%s` with no arguments to pick a command from a menu.\n", p)
}

// inherited are the flags every command has.
var inherited = map[string]bool{"profile": true, "credentials-file": true}

func printCommandHelp(w io.Writer, c *command, fs *flag.FlagSet) {
	p := prog()
	fmt.Fprintf(w, "%s.\n\n", c.short)
	if c.long != "" {
		fmt.Fprintf(w, "%s\n\n", c.long)
	}
	fmt.Fprintf(w, "USAGE\n  %s %s [flags]\n", p, c.name)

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
	name    string
	profile string
	file    string
	set     map[string]bool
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
	case err == nil && fs.NArg() > 0:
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

func runMenu() int {
	fd := int(os.Stdin.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		printHelp(helpOut)
		return 0
	}
	items := make([]string, len(menu))
	for i := range menu {
		items[i] = menuLabel(i)
	}
	choice, ok := pick(os.Stdin, os.Stderr, items)
	term.Restore(fd, state)
	if !ok {
		return 0
	}
	fmt.Fprintf(os.Stderr, "$ %s %s\n", prog(), strings.Join(menu[choice].args, " "))
	return dispatch(menu[choice].args)
}

func menuLabel(i int) string {
	m := menu[i]
	short := m.short
	if short == "" {
		short = lookup(m.args[0]).short
	}
	width := 0
	for _, o := range menu {
		width = max(width, len(strings.Join(o.args, " ")))
	}
	return fmt.Sprintf("%-*s  %s", width, strings.Join(m.args, " "), short)
}

// pick shows items and lets the person choose one with the arrow keys (or
// j/k) and Enter. Esc, q or Ctrl+C cancels. The terminal must be in raw mode.
func pick(in io.Reader, out io.Writer, items []string) (int, bool) {
	sel := 0
	draw := func(first bool) {
		if !first {
			fmt.Fprintf(out, "\x1b[%dA", len(items)+1)
		}
		fmt.Fprintf(out, "\r\x1b[J? What do you want to run?  \x1b[2m(↑/↓ to move, enter to run, esc to quit)\x1b[0m\r\n")
		for i, item := range items {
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
			sel = (sel - 1 + len(items)) % len(items)
		case "\x1b[B", "\x1bOB", "j":
			sel = (sel + 1) % len(items)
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
