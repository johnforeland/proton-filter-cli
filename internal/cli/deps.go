package cli

import (
	"io"
	"net/http"
	"os"
	"time"

	"github.com/johnforeland/proton-filter-cli/v2/internal/ui"
	"github.com/johnforeland/proton-filter-cli/v2/internal/update"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/api"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/auth"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/credentials"
)

// deps is everything the commands reach outside themselves for: the terminal,
// the keyring, the clock, the app folder, Proton's address. Production uses
// defaultDeps; tests replace single fields to answer for the person, point
// at a local server or fix the time. It also holds the run's own state.
type deps struct {
	apiBase     string // Proton's API address
	githubBase  string // GitHub's API address, for update
	version     string // this build's release version, or "dev"
	exePath     func() (string, error)
	httpClient  *http.Client
	appDir      func() (string, error)
	newKeyring  func() credentials.Store
	loginWithQR func(apiBase string, show auth.ShowCodeFunc) (*auth.Credentials, error)
	now         func() time.Time
	helpOut     io.Writer
	colour      bool // whether stdout is painted

	// The terminal.
	interactive func() bool
	waitForKey  func()
	readLine    func(prompt string) (string, error)
	readPath    func(prompt string) (string, error)
	readSetting func(prompt string, path bool) (string, bool)
	showScreen  func(header []string, rows []ui.Row) (int, []ui.Row, bool)
	showLive    func(header func([]ui.Row) []string, rows []ui.Row) (int, []ui.Row, bool)
	openFolder  func(dir string) error
	showBox     func(header, cols []string, rows [][]ui.Cell, actions []ui.Row, at ui.GridPos) (ui.GridEvent, [][]ui.Cell, bool)
	showGrid    func(header, cols []string, rows [][]ui.Cell, actions []ui.Row, at ui.GridPos) (ui.GridEvent, [][]ui.Cell, bool)

	spinner *ui.Spinner

	// State of the run.
	skipPause     bool   // a cancelled command: the menu comes straight back
	activeProfile string // the profile the menu runs its commands with
}

func defaultDeps() deps {
	return deps{
		apiBase:       api.DefaultAPIBase,
		githubBase:    update.DefaultAPIBase,
		version:       buildVersion(),
		exePath:       defaultExePath,
		httpClient:    &http.Client{Timeout: 2 * time.Minute},
		appDir:        defaultAppDir,
		newKeyring:    func() credentials.Store { return credentials.Keyring{} },
		loginWithQR:   auth.LoginWithQR,
		now:           time.Now,
		helpOut:       os.Stdout,
		colour:        ui.StdoutStyler().On,
		interactive:   ui.Interactive,
		waitForKey:    ui.WaitForKey,
		readLine:      ui.ReadLine,
		readPath:      defaultReadPath,
		readSetting:   defaultReadSetting,
		showScreen:    ui.Show,
		showLive:      ui.ShowLive,
		openFolder:    openInFileManager,
		showBox:       defaultShowBox,
		showGrid:      defaultShowGrid,
		spinner:       &ui.Spinner{},
		activeProfile: "default",
	}
}

// d is the one set of dependencies the package runs with.
var d deps

func init() {
	d = defaultDeps()
	demoDeps(&d)
}
