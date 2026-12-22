package cli

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/johnforeland/proton-filter-cli/v2/internal/account"
	"github.com/johnforeland/proton-filter-cli/v2/internal/paths"
	"github.com/johnforeland/proton-filter-cli/v2/internal/ui"
)

// tokenAccount is the folder used with PROTON_ACCESS_TOKEN and no --account.
const tokenAccount = "access-token"

// accounts is the accounts in the folder the program was started in.
func accounts() (cwd string, names []string, err error) {
	if cwd, err = d.cwd(); err == nil {
		names, err = account.List(cwd)
	}
	return cwd, names, err
}

// chooseAccount lets the person pick one of names, with current selected. It
// returns false on Esc.
func chooseAccount(names []string, current string) (string, bool) {
	rows := make([]ui.Row, len(names))
	for i, n := range names {
		rows[i] = ui.Row{Text: n, Focus: n == current}
	}
	i, _, ok := d.showScreen([]string{heading("Choose Account"), ""}, rows)
	if !ok {
		return "", false
	}
	return names[i], true
}

// pickAccount settles which account the command uses, in c.account: the one
// --account names, or else the only one here, or the one chosen.
func (c *commonFlags) pickAccount() bool {
	switch {
	case c.account != "": // --account, or already picked
		return true
	case os.Getenv("PROTON_ACCESS_TOKEN") != "":
		c.account = tokenAccount
		return true
	}
	_, names, err := accounts()
	switch {
	case err != nil:
		fmt.Fprintf(os.Stderr, "error: looking for accounts: %v\n", err)
	case len(names) == 0:
		fmt.Fprintf(os.Stderr, "error: no account in this folder; run '%s login'\n", prog())
	case len(names) == 1:
		c.account = names[0]
		return true
	case !d.interactive():
		fmt.Fprintf(os.Stderr, "error: several accounts here; pass --account with one of: %s\n", strings.Join(names, ", "))
	default:
		name, ok := chooseAccount(names, "")
		if !ok {
			d.skipPause = true
			return false
		}
		c.account = name
		return true
	}
	return false
}

// folder is where the account's files are. It fails when this folder has none,
// unless the account only stands for an access token.
func folder(name string) (cwd string, err error) {
	cwd, err = d.cwd()
	switch {
	case err != nil:
		return "", err
	case name == tokenAccount && os.Getenv("PROTON_ACCESS_TOKEN") != "":
		return cwd, nil
	case !account.Exists(cwd, name):
		return "", errors.New("no account " + name + " in " + paths.Tilde(cwd))
	}
	return cwd, nil
}

// filtersFolder is the folder of .sieve files: the --filters-dir flag if
// given, otherwise the account's.
func filtersFolder(common *commonFlags, flagValue string) (string, bool) {
	if !common.pickAccount() {
		return "", false
	}
	if flagValue != "" {
		return flagValue, true
	}
	cwd, err := folder(common.account)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v; run '%s login --account %s' or pass --filters-dir\n", err, prog(), common.account)
		return "", false
	}
	return account.FiltersDir(cwd, common.account), true
}

// backupFolder is the folder of backups: the --backup-dir flag if given,
// otherwise the account's, which the first backup makes.
func backupFolder(common *commonFlags, flagValue string) (string, bool) {
	if flagValue != "" {
		return flagValue, true
	}
	if !common.pickAccount() {
		return "", false
	}
	cwd, err := d.cwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return "", false
	}
	return account.BackupDir(cwd, common.account), true
}

// startAccount is the account the menu starts with: the only one here, the one
// chosen, or "" when there is none. It returns false when the person backs out.
func startAccount() (string, bool) {
	_, names, err := accounts()
	switch {
	case err != nil:
		fmt.Fprintf(os.Stderr, "error: looking for accounts: %v\n", err)
		return "", false
	case len(names) == 0:
		return "", true
	case len(names) == 1:
		return names[0], true
	}
	return chooseAccount(names, "")
}

// withAccount adds --account to a menu entry's command line when there is
// more than one account, so the line shown is the line that runs. login takes
// its account from Proton, and update has none.
func withAccount(args []string) []string {
	_, names, err := accounts()
	if err != nil || len(names) < 2 || args[0] == "login" || args[0] == "update" || !slices.Contains(names, d.activeAccount) {
		return args
	}
	return append(slices.Clone(args), "--account", d.activeAccount)
}

// missingSession is what the menu says about the current account's session
// when there is none, or "". It only reads the store: no token is spent.
func missingSession() string {
	if os.Getenv("PROTON_ACCESS_TOKEN") != "" {
		return ""
	}
	if d.activeAccount == "" {
		return "(no account here, please login)"
	}
	common := commonFlags{file: os.Getenv("PROTON_CREDENTIALS_FILE")}
	if stored, err := common.store().Load(d.activeAccount); err != nil || stored != nil {
		return ""
	}
	return "(missing token for current account, please login)"
}
