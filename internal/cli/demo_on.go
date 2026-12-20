//go:build demo

package cli

import (
	"fmt"
	"net/url"
	"os"
)

// demoAPI is set at build time (-X) by demo/setup.sh. It is Proton's address
// and GitHub's address in a demo build, so the demo binary reaches only the
// mock server on this machine.
var demoAPI = ""

// demoDeps points a demo build at the mock server and refuses anything that
// isn't on the loopback address.
func demoDeps(x *deps) {
	u, err := url.Parse(demoAPI)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" {
		fmt.Fprintf(os.Stderr, "demo build: demoAPI %q is not http://127.0.0.1:<port>\n", demoAPI)
		os.Exit(2)
	}
	x.apiBase = demoAPI
	x.githubBase = demoAPI
}
