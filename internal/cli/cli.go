package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/johnforeland/proton-filter-cli/internal/ui"

	"github.com/johnforeland/proton-filter-cli/pkg/credentials"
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
	sub      []command // subcommands, if a command has any
	path     string    // the full name; set by init
}

type envVar struct{ name, usage string }

var commands []command

// menu is what running the program with no arguments offers: groups of
// entries, each a command line that runs exactly as typed. The line is
// printed before it runs.
var menu = []menuItem{
	{group: "sync"},
	{label: "sync to proton", args: []string{"sync", "--from", "local", "--to", "proton"}, short: "Make Proton match local filters"},
	{label: "sync local", args: []string{"sync", "--from", "proton", "--to", "local"}, short: "Make local filters match Proton"},
	{},
	{group: "manage"},
	{label: "copy", args: []string{"copy"}, short: "Copy filters"},
	{label: "delete", args: []string{"delete"}, short: "Delete filters"},
	{label: "rename", args: []string{"rename"}, short: "Rename a filter"},
	{label: "run", args: []string{"run"}, short: "Run filters on existing mail"},
	{label: "backup", args: []string{"backup"}, short: "Show backups"},
	{},
	{group: "verify"},
	{label: "lint", args: []string{"lint"}},
	{label: "list", args: []string{"list"}},
	{},
	{group: "general"},
	{label: "login", args: []string{"login"}},
	{label: "logout", args: []string{"logout"}},
	{label: "settings", args: []string{"settings"}},
	{label: "init", args: []string{"init"}},
	{label: "update", args: []string{"update"}},
	{label: "profile", act: "profile"},
	{},
	{label: "quit"},
}

type menuItem struct {
	label string
	group string   // a group title, such as "sync"
	short string   // defaults to the command's short description
	args  []string // the command line to run
	act   string   // "profile" for an entry that isn't a command line
}

func (m menuItem) gap() bool { return m.label == "" && m.group == "" }

func (m menuItem) description() string {
	if m.short != "" {
		return m.short
	}
	if len(m.args) > 0 {
		return commandFor(m.args).short
	}
	return ""
}

// menuRows lays the menu out as screen rows; the entry named focus starts
// selected.
func menuRows(items []menuItem, focus string) []ui.Row {
	width := 0
	for _, m := range items {
		width = max(width, len(m.label))
	}
	var rows []ui.Row
	for _, m := range items {
		switch {
		case m.gap():
			rows = append(rows, ui.Row{})
		case m.group != "":
			rows = append(rows, ui.Row{Text: dim("[" + m.group + "]"), Title: true})
		case m.act == "profile":
			rows = append(rows, ui.Row{Text: fmt.Sprintf("%-*s  %s", width, m.label, dim("Switch profile (now: "+d.activeProfile+")")), Focus: m.label == focus})
		case len(m.args) == 0:
			rows = append(rows, ui.Row{Text: m.label, Focus: m.label == focus})
		default:
			rows = append(rows, ui.Row{Text: fmt.Sprintf("%-*s  %s", width, m.label, dim(m.description())), Focus: m.label == focus})
		}
	}
	return rows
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
			name:  "logout",
			short: "Sign out and delete the saved session",
			long: "Ends the profile's session on Proton, then deletes it from the system keyring.\n" +
				"If Proton can't be reached, the session is kept.",
			examples: []string{"logout", "logout --profile test"},
			run:      runLogout,
		},
		{
			name:  "lint",
			short: "Check local filters offline",
			long: "Checks every .sieve file without signing in or using the network: syntax,\n" +
				"Proton's extensions, and go-sieve's interpreter. Errors are printed as\n" +
				"file:line:col. Also reads filters.json, if there is one. Accepts --profile\n" +
				"like every command, but doesn't use it.",
			examples: []string{"lint", "lint --filters-dir ./filters"},
			run:      runCheck,
		},
		{
			name:  "list",
			short: "Compare the filters on Proton Mail with local ones",
			long: "Shows every filter on Proton Mail and in the filters folder, its status, and\n" +
				"how many lines differ: + only in the local file, - only on Proton Mail.\n" +
				"In a terminal, choose a filter to see its differences, git style.\n" +
				"--diff prints the differences of every filter that differs. Status and order\n" +
				"are compared only with a filters.json. --exit-code exits with 2 if the two\n" +
				"sides differ, 1 on an error.",
			env:      accessTokenEnv,
			examples: []string{"list", "list --diff", "list --exit-code"},
			run:      runList,
		},
		{
			name:  "copy",
			short: "Copy filters between local files and Proton Mail",
			long: "In a terminal with no names, shows a table of every filter on both sides.\n" +
				"Tick Local to copy a filter to Proton, or Proton to copy it to local; the\n" +
				"Diff column opens the differences. A filter on both sides is replaced.\n\n" +
				"With names or --all, copies those filters in the direction given by\n" +
				"--from and --to. A backup of each side that changes is saved first (see\n" +
				"'settings').",
			env:      accessTokenEnv,
			examples: []string{"copy", "copy --from proton --to local Spam Travel", "copy --from local --to proton --all --no-confirm"},
			run:      runCopy,
		},
		{
			name:  "delete",
			short: "Delete filters locally, from Proton Mail, or both",
			long: "In a terminal with no names, shows a table of every filter on both sides.\n" +
				"Tick where to delete each one: Local, Proton or Both.\n\n" +
				"With names, deletes them from the side given by --from. A backup of each\n" +
				"side that changes is saved first (see 'settings').",
			env:      accessTokenEnv,
			examples: []string{"delete", "delete --from proton Old", "delete --from both Old Older --no-confirm"},
			run:      runDelete,
		},
		{
			name:  "rename",
			short: "Rename a filter locally and on Proton Mail",
			long: "Renames a filter wherever it exists. On Proton it keeps its place and\n" +
				"status. In a terminal with no names, asks which filter and its new name.",
			env:      accessTokenEnv,
			examples: []string{"rename", "rename Spam Junk", "rename Spam Junk --no-confirm"},
			run:      runRename,
		},
		{
			name:  "run",
			short: "Run Proton filters on existing mail",
			long: "Runs filters on every email in every existing folder, not only new mail.\n" +
				"In a terminal with no names, shows the filters on Proton to tick. With\n" +
				"names, runs those; --all runs every enabled filter. Proton's version of a\n" +
				"filter runs, even if the local file differs. Nothing is changed in the\n" +
				"filters themselves, so no backup is made.",
			env:      accessTokenEnv,
			examples: []string{"run", "run --all --no-confirm", "run Spam Travel --dry-run"},
			run:      runCmd,
		},
		{
			name:  "backup",
			short: "Show backups",
			long: "Lists the backups taken before each sync, copy and delete, newest first,\n" +
				"for each side. Choose one to open its folder, then copy the filters you\n" +
				"want from there.",
			run: runBackup,
		},
		{
			name:  "sync",
			short: "Make one side match the other",
			long: "Compares the .sieve files in the filters folder with Proton Mail, then lets\n" +
				"you tick what to do: create filters that only exist on the source side,\n" +
				"update filters that differ, and delete filters that only exist on the side being\n" +
				"changed. 'Verify with a dry-run' shows the result first.\n\n" +
				"--from local --to proton changes Proton Mail; every script is linted offline\n" +
				"and checked by Proton first. --from proton --to local changes the files. A\n" +
				"backup of the side being changed is saved first (see 'settings').\n\n" +
				"A filters.json beside the .sieve files holds what they can't, such as\n" +
				"{\"order\": [\"a\", \"b\"], \"disabled\": [\"b\"]}. --to proton enables, disables\n" +
				"and orders filters as it says; without it they are left alone. --to local\n" +
				"writes it.\n\n" +
				"--no-create, --no-update, --no-delete and --no-order untick a kind of change;\n" +
				"--no-confirm skips the questions and makes the changes the flags allow. If\n" +
				"that would delete every filter on Proton because there are no local ones,\n" +
				"it also needs --allow-empty.",
			env:      accessTokenEnv,
			examples: []string{"sync --from local --to proton", "sync --to local --dry-run --diff", "sync --to proton --dry-run --exit-code", "sync --to proton --no-delete --no-confirm"},
			run:      runSync,
		},
		{
			name:  "settings",
			short: "Show or change settings",
			long: "Each profile has its own settings, filters and backups, in its own folder\n" +
				"(--profile picks it; the default is 'default'):\n\n" +
				"  filters-path   where the .sieve files are (--filters-dir overrides it)\n" +
				"  backup-path    where backups are saved before changes\n" +
				"  backups-kept   how many backups to keep per side (at least 1)\n\n" +
				"With no arguments in a terminal, choose a setting to change.",
			examples: []string{"settings", "settings filters-path ~/proton-filters", "settings backups-kept 20"},
			run:      runSettings,
		},
		{
			name:  "update",
			short: "Update to the newest release",
			long: "Downloads the newest release for this system, checks it against the\n" +
				"release's checksums, and replaces this program. A copy installed with\n" +
				"Homebrew or 'go install' prints the command to update it instead.\n\n" +
				"--check only says whether a newer release exists.",
			examples: []string{"update", "update --check", "update --no-confirm"},
			run:      runUpdate,
		},
		{
			name:     "version",
			short:    "Show the version",
			examples: []string{"version"},
			run:      runVersion,
		},
		{
			name:  "init",
			short: "Choose where filters and backups are stored",
			long: "Asks where filters and backups go: the app folder (the default) or a\n" +
				"custom folder, for multiple profiles or for the default profile only.\n" +
				"Each profile's settings.json sits next to its filters, with relative paths.\n\n" +
				"Nothing is moved: init prints where your files were, and the command that\n" +
				"goes back. It runs once the first time the menu opens in a terminal.",
			examples: []string{"init", "init --app", "init --default-in ~/filters", "init --profiles-in ./config/proton"},
			run:      runInit,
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

func prog() string { return filepath.Base(os.Args[0]) }

// lookup finds a command by its full name, such as "sync".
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
		if d.interactive() {
			return runMenu()
		}
		printHelp(d.helpOut)
		return 0
	}
	switch args[0] {
	case "-h", "--help":
		printHelp(d.helpOut)
		return 0
	case "--version":
		return runVersion(nil)
	case "help":
		if len(args) > 1 {
			return dispatch(append(append([]string{}, args[1:]...), "--help"))
		}
		printHelp(d.helpOut)
		return 0
	}
	if hint := movedTo(args); hint != "" {
		fmt.Fprintf(os.Stderr, "That command has moved: run '%s %s'.\n", prog(), hint)
		return 1
	}
	return run(commands, "", args)
}

// movedTo says what replaced a command that no longer exists, or "".
func movedTo(args []string) string {
	rest := strings.Join(args[1:], " ")
	switch args[0] {
	case "filter":
		if len(args) > 1 && !strings.HasPrefix(args[1], "-") {
			return rest
		}
	case "restore":
		return "backup"
	case "fetch":
		return "copy --from proton --to local " + rest
	case "sync":
		if len(args) > 1 {
			switch args[1] {
			case "cloud":
				return "sync --from local --to proton " + strings.Join(args[2:], " ")
			case "local":
				return "sync --from proton --to local " + strings.Join(args[2:], " ")
			}
		}
	}
	return ""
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
			printGroupHelp(d.helpOut, c)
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
	for _, e := range []string{"login", "list", "copy", "sync --from local --to proton --dry-run", "sync --from proton --to local"} {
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
	switch c.path {
	case "copy", "delete", "run":
		usage = "[name...] [flags]"
	case "rename":
		usage = "[<old> <new>] [flags]"
	case "settings":
		usage = "[<name> <value>] [flags]"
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
	allowArgs bool     // positional arguments, such as the filter names of copy
	args      []string // the positional arguments, wherever among the flags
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
	// Flags may come before, between and after the names.
	err := fs.Parse(args)
	for err == nil && fs.NArg() > 0 && c.allowArgs {
		c.args = append(c.args, fs.Arg(0))
		err = fs.Parse(fs.Args()[1:])
	}
	switch {
	case errors.Is(err, flag.ErrHelp):
		printCommandHelp(d.helpOut, lookup(c.name), fs)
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
		err = credentials.CheckProfile(c.profile)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\nRun '%s %s --help' for usage.\n", err, prog(), c.name)
		return 1, false
	}
	return 0, true
}

// ---- menu ----

// runMenu shows the menu until the person quits. After a command finishes
// it comes back to the menu, on the same entry.
func runMenu() int {
	firstRun()
	d.activeProfile = startProfile()
	focus := ""
	for {
		i, _, ok := d.showScreen(nil, menuRows(menu, focus))
		if !ok {
			return 0
		}
		chosen := chosenItem(menu, i)
		focus = chosen.label
		if chosen.act == "profile" {
			d.activeProfile = chooseProfile(d.activeProfile)
			continue
		}
		if len(chosen.args) == 0 {
			return 0 // quit
		}
		args := withProfile(chosen.args)
		fmt.Fprintf(os.Stderr, "$ %s %s\n\n", prog(), strings.Join(args, " "))
		d.skipPause = false
		dispatch(args)
		if d.skipPause {
			continue
		}
		// A blank line, then the prompt. waitForKey erases the prompt, so the
		// menu starts right under the blank line.
		fmt.Fprintln(os.Stderr)
		d.waitForKey()
	}
}

// chosenItem is the menu item behind row i of menuRows.
func chosenItem(items []menuItem, i int) menuItem { return items[i] }

// ---- spinner ----

// spin shows msg with a spinner on stderr until stopSpinner is called, or the
// next spin replaces it.
func spin(msg string) { d.spinner.Start(msg) }

// stopSpinner clears the spinner, if one is showing.
func stopSpinner() { d.spinner.Stop() }
