package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"

	"github.com/johnforeland/proton-filter-cli/internal/paths"
	"github.com/johnforeland/proton-filter-cli/internal/ui"
	"github.com/johnforeland/proton-filter-cli/internal/update"
)

// version is set at release time: -X .../internal/cli.version=1.8.0.
var version = ""

// buildVersion is this build's release version, from the release build or
// from 'go install ...@v1.8.0'; "dev" for any other build.
func buildVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		if v := info.Main.Version; v != "" && v != "(devel)" {
			return v
		}
	}
	return "dev"
}

func defaultExePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// goPath is where 'go install' puts programs, under bin.
func goPath() string {
	if p := os.Getenv("GOPATH"); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "go")
}

func runVersion(args []string) int {
	if len(args) > 0 {
		fmt.Fprintf(os.Stderr, "error: unexpected argument %q\n", args[0])
		return 1
	}
	fmt.Println(d.version)
	return 0
}

func runUpdate(args []string) int {
	fs, common := newFlagSet("update")
	check := fs.Bool("check", false, "Only say whether a newer release exists")
	noConfirm := fs.Bool("no-confirm", false, "Don't ask before updating")
	if exit, ok := common.parse(fs, args); !ok {
		return exit
	}
	spin("Checking for updates")
	rel, err := update.Latest(d.httpClient, d.githubBase)
	stopSpinner()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	newer, err := update.Newer(d.version, rel.Tag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: this is a %s build, which can't update itself\n", d.version)
		return 1
	}
	if !newer {
		fmt.Printf("%s is up to date\n", d.version)
		return 0
	}
	fmt.Printf("%s → %s\n", d.version, rel.Tag)
	if *check {
		return 0
	}
	exe, err := d.exePath()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	switch update.Manager(exe, goPath()) {
	case "brew":
		fmt.Println("Installed with Homebrew: run 'brew upgrade proton-filter'")
		return 0
	case "go":
		fmt.Println("Installed with Go: run 'go install github.com/johnforeland/proton-filter-cli/cmd/proton-filter@latest'")
		return 0
	}
	if !*noConfirm {
		if !d.interactive() {
			fmt.Fprintln(os.Stderr, "error: not in a terminal, so nothing was changed; pass --no-confirm to go ahead without asking")
			return 1
		}
		i, _, ok := d.showScreen([]string{heading("Update"), "", rel.Tag + " replaces " + paths.Tilde(exe), ""}, []ui.Row{{Text: "Update"}, {Text: "Back"}})
		if !ok || i != 0 {
			d.skipPause = true
			return 0
		}
	}
	spin("Downloading " + rel.Tag)
	err = update.Install(d.httpClient, rel, runtime.GOOS, runtime.GOARCH, exe)
	stopSpinner()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	fmt.Printf("Updated to %s\n", rel.Tag)
	return 0
}
