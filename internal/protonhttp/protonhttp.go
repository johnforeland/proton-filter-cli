// Package protonhttp holds what every request to Proton's API shares, so the
// api and auth packages name the client the same way.
package protonhttp

import "net/http"

// AppVersion is how requests name the client, as Proton's web app does.
const AppVersion = "web-mail@5.0.999.999"

// Prepare sets the headers every request carries: the app version, and the
// session's UID when there is one. Body-carrying requests are JSON.
func Prepare(req *http.Request, uid string, json bool) {
	req.Header.Set("x-pm-appversion", AppVersion)
	if uid != "" {
		req.Header.Set("x-pm-uid", uid)
	}
	if json {
		req.Header.Set("Content-Type", "application/json")
	}
}
