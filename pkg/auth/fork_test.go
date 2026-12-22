package auth

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// forkAPI fakes Proton's fork endpoints. The fork is approved after
// waitPolls unanswered polls; a negative value never approves it.
type forkAPI struct {
	t         *testing.T
	waitPolls int

	mu    sync.Mutex
	polls int
	calls []string
}

func (f *forkAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	if r.Header.Get("x-pm-appversion") == "" {
		f.t.Errorf("%s %s: no x-pm-appversion", r.Method, r.URL.Path)
	}
	anon := func() bool {
		if r.Header.Get("x-pm-uid") != "anon-uid" || r.Header.Get("Authorization") != "Bearer anon-access" {
			f.t.Errorf("%s %s: not sent as the anonymous session", r.Method, r.URL.Path)
			return false
		}
		return true
	}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/auth/v4/sessions":
		if r.Header.Get("x-enforce-unauthsession") != "true" {
			f.t.Error("anonymous session asked for without x-enforce-unauthsession")
		}
		w.Write([]byte(`{"Code":1000,"UID":"anon-uid","AccessToken":"anon-access","RefreshToken":"anon-refresh"}`))
	case r.Method == http.MethodGet && r.URL.Path == "/auth/v4/sessions/forks":
		anon()
		w.Write([]byte(`{"Code":1000,"Selector":"sel","UserCode":"ABCD1234"}`))
	case r.Method == http.MethodGet && r.URL.Path == "/auth/v4/sessions/forks/sel":
		anon()
		if f.waitPolls < 0 || f.polls < f.waitPolls {
			f.polls++
			w.WriteHeader(http.StatusUnprocessableEntity)
			w.Write([]byte(`{"Code":2501,"Error":"Fork not yet approved"}`))
			return
		}
		w.Write([]byte(`{"Code":1000,"UID":"new-uid","AccessToken":"new-access","RefreshToken":"new-refresh","Payload":"sealed"}`))
	default:
		f.t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}
}

func fastPolls(t *testing.T, life time.Duration) {
	poll, oldLife := forkPoll, forkLife
	forkPoll, forkLife = time.Millisecond, life
	t.Cleanup(func() { forkPoll, forkLife = poll, oldLife })
}

func TestLoginWithQR_WaitsForApproval(t *testing.T) {
	fastPolls(t, time.Minute)
	f := &forkAPI{t: t, waitPolls: 3}
	srv := httptest.NewServer(f)
	defer srv.Close()

	var shown []string
	creds, err := LoginWithQR(srv.URL, func(code string) error {
		shown = append(shown, code)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if *creds != (Credentials{UID: "new-uid", AccessToken: "new-access", RefreshToken: "new-refresh"}) {
		t.Errorf("credentials = %+v, want the forked session", creds)
	}
	if f.polls != 3 {
		t.Errorf("polls before approval = %d, want 3", f.polls)
	}

	if len(shown) != 1 {
		t.Fatalf("code shown %d times, want once", len(shown))
	}
	parts := strings.Split(shown[0], ":")
	if len(parts) != 4 || parts[0] != "0" || parts[1] != "ABCD1234" || parts[3] != clientID {
		t.Fatalf("code = %q, want 0:ABCD1234:<key>:%s", shown[0], clientID)
	}
	if key, err := base64.StdEncoding.DecodeString(parts[2]); err != nil || len(key) != 32 {
		t.Errorf("key = %q, want 32 bytes in base64", parts[2])
	}
}

func TestLoginWithQR_Expires(t *testing.T) {
	fastPolls(t, 20*time.Millisecond)
	srv := httptest.NewServer(&forkAPI{t: t, waitPolls: -1})
	defer srv.Close()

	_, err := LoginWithQR(srv.URL, func(string) error { return nil })
	if !errors.Is(err, ErrQRCodeExpired) {
		t.Errorf("err = %v, want ErrQRCodeExpired", err)
	}
}

func TestLoginWithQR_ShowFails(t *testing.T) {
	fastPolls(t, time.Minute)
	f := &forkAPI{t: t}
	srv := httptest.NewServer(f)
	defer srv.Close()

	stop := errors.New("can't show")
	if _, err := LoginWithQR(srv.URL, func(string) error { return stop }); !errors.Is(err, stop) {
		t.Errorf("err = %v, want the show error", err)
	}
	for _, c := range f.calls {
		if strings.HasPrefix(c, "GET /auth/v4/sessions/forks/") {
			t.Errorf("polled after the code couldn't be shown: %v", f.calls)
		}
	}
}

func TestLoginWithQR_Errors(t *testing.T) {
	fastPolls(t, time.Minute)
	for path, answer := range map[string]string{
		"/auth/v4/sessions":           `{"Code":2028,"Error":"Too many requests"}`,
		"/auth/v4/sessions/forks":     `{"Code":2028,"Error":"Too many requests"}`,
		"/auth/v4/sessions/forks/sel": `{"Code":10013,"Error":"Fork expired"}`,
	} {
		t.Run(path, func(t *testing.T) {
			f := &forkAPI{t: t}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == path {
					w.WriteHeader(http.StatusBadRequest)
					w.Write([]byte(answer))
					return
				}
				f.ServeHTTP(w, r)
			}))
			defer srv.Close()

			_, err := LoginWithQR(srv.URL, func(string) error { return nil })
			if err == nil || !strings.Contains(err.Error(), strings.Split(answer, `"Error":"`)[1][:8]) {
				t.Errorf("err = %v, want Proton's message", err)
			}
		})
	}
}

func TestUsername(t *testing.T) {
	for _, tt := range []struct{ body, want string }{
		{`{"Code":1000,"User":{"Name":"jane","Email":"jane@pm.me"}}`, "jane"},
		{`{"Code":1000,"User":{"Name":"","Email":"jane@example.com"}}`, "jane@example.com"},
		{`{"Code":1000,"User":{}}`, ""},
		{`{"Code":2000,"Error":"no"}`, ""},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != "/core/v4/users" || r.Header.Get("x-pm-uid") != "uid" || r.Header.Get("Authorization") != "Bearer access" {
				t.Errorf("request = %s %s %v", r.Method, r.URL.Path, r.Header)
			}
			_, _ = w.Write([]byte(tt.body))
		}))
		got, err := Username(srv.URL, "uid", "access")
		srv.Close()
		if got != tt.want || (err == nil) != (tt.want != "") {
			t.Errorf("%s: Username = %q, %v; want %q", tt.body, got, err, tt.want)
		}
	}
}
