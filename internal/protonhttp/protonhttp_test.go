package protonhttp

import (
	"net/http"
	"testing"
)

func TestPrepare(t *testing.T) {
	req, _ := http.NewRequest(http.MethodPost, "http://x", nil)
	Prepare(req, "uid1", true)
	if req.Header.Get("x-pm-appversion") != AppVersion || req.Header.Get("x-pm-uid") != "uid1" || req.Header.Get("Content-Type") != "application/json" {
		t.Errorf("headers = %v", req.Header)
	}
	req, _ = http.NewRequest(http.MethodGet, "http://x", nil)
	Prepare(req, "", false)
	if req.Header.Get("x-pm-uid") != "" || req.Header.Get("Content-Type") != "" {
		t.Errorf("headers = %v", req.Header)
	}
}
