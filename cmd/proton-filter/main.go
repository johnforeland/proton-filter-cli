// Command proton-filter syncs local Sieve files to Proton Mail filters.
package main

import (
	"os"

	"github.com/johnforeland/proton-filter-cli/v2/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}
