package auth

import (
	"cmp"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/johnforeland/proton-filter-cli/v2/internal/protonhttp"
)

// Signing in with a QR code ("Sign in on another device" in the Proton apps).
// The flow is Proton's session fork, as in their web clients
// (packages/account/signInWithAnotherDevice):
//
//  1. This machine opens a session with nobody behind it, and asks it for a
//     fork: a selector it keeps, and a user code.
//  2. It shows the code as a QR code. A device that is already signed in
//     scans it and approves it, which hands the account to the fork.
//  3. This machine polls the fork with the selector until it holds a session
//     of its own.
//
// No password or two-factor code is typed here. The approving app also seals
// the account's key password to a one-time key in the code; this tool never
// unlocks keys, so it never opens that payload.

// clientID is how the new session names itself, matching x-pm-appversion.
const clientID = "web-mail"

// Polling: how often the fork is asked about, and how long a code lasts.
var (
	forkPoll = 3 * time.Second
	forkLife = 9 * time.Minute
)

// ErrQRCodeExpired is returned when nobody approves the code in time.
var ErrQRCodeExpired = errors.New("nobody approved the code in time; run 'login' again for a new one")

// ShowCodeFunc shows the person the code to scan. It returns an error to give up.
type ShowCodeFunc func(code string) error

type session struct {
	UID          string `json:"UID"`
	AccessToken  string `json:"AccessToken"`
	RefreshToken string `json:"RefreshToken"`
}

// LoginWithQR signs in by having another, signed-in device approve a code.
// show is called once with the text to draw as a QR code.
func LoginWithQR(apiBase string, show ShowCodeFunc) (*Credentials, error) {
	client := &http.Client{Timeout: 30 * time.Second}

	var anon struct {
		Code  int    `json:"Code"`
		Error string `json:"Error"`
		session
	}
	status, err := call(client, http.MethodPost, apiBase+"/auth/v4/sessions", nil,
		map[string]string{"x-enforce-unauthsession": "true"}, strings.NewReader("{}"), &anon)
	if err != nil {
		return nil, fmt.Errorf("open a session: %w", err)
	}
	if !ok(status, anon.Code) || anon.UID == "" || anon.AccessToken == "" {
		return nil, responseError("open a session", status, anon.Code, anon.Error, nil)
	}

	var fork struct {
		Code     int    `json:"Code"`
		Error    string `json:"Error"`
		Selector string `json:"Selector"`
		UserCode string `json:"UserCode"`
	}
	status, err = call(client, http.MethodGet, apiBase+"/auth/v4/sessions/forks", &anon.session, nil, nil, &fork)
	if err != nil {
		return nil, fmt.Errorf("open a fork: %w", err)
	}
	if !ok(status, fork.Code) || fork.Selector == "" || fork.UserCode == "" {
		return nil, responseError("open a fork", status, fork.Code, fork.Error, nil)
	}

	code, err := qrText(fork.UserCode)
	if err != nil {
		return nil, err
	}
	if err := show(code); err != nil {
		return nil, err
	}

	deadline := time.Now().Add(forkLife)
	for {
		var pulled struct {
			Code  int    `json:"Code"`
			Error string `json:"Error"`
			session
		}
		status, err := call(client, http.MethodGet, apiBase+"/auth/v4/sessions/forks/"+url.PathEscape(fork.Selector),
			&anon.session, nil, nil, &pulled)
		switch {
		case err != nil:
			return nil, fmt.Errorf("wait for approval: %w", err)
		case status == http.StatusUnprocessableEntity:
			// Not approved yet.
		case !ok(status, pulled.Code) || pulled.UID == "" || pulled.RefreshToken == "":
			return nil, responseError("wait for approval", status, pulled.Code, pulled.Error, nil)
		default:
			return &Credentials{UID: pulled.UID, AccessToken: pulled.AccessToken, RefreshToken: pulled.RefreshToken}, nil
		}
		if time.Now().After(deadline) {
			return nil, ErrQRCodeExpired
		}
		time.Sleep(forkPoll)
	}
}

// Username is the signed-in account's name: its user name, or its email
// address when it has none.
func Username(apiBase, uid, accessToken string) (string, error) {
	var resp struct {
		Code  int    `json:"Code"`
		Error string `json:"Error"`
		User  struct {
			Name  string `json:"Name"`
			Email string `json:"Email"`
		} `json:"User"`
	}
	status, err := call(&http.Client{Timeout: 30 * time.Second}, http.MethodGet, apiBase+"/core/v4/users",
		&session{UID: uid, AccessToken: accessToken}, nil, nil, &resp)
	if err != nil {
		return "", fmt.Errorf("get the user name: %w", err)
	}
	if !ok(status, resp.Code) {
		return "", responseError("get the user name", status, resp.Code, resp.Error, nil)
	}
	if name := cmp.Or(resp.User.Name, resp.User.Email); name != "" {
		return name, nil
	}
	return "", errors.New("get the user name: Proton sent none")
}

// qrText is the code in Proton's format, "0:<user code>:<key>:<client ID>".
// The key is fresh and thrown away: Proton's apps expect one, and seal the
// key password to it, which this tool doesn't need.
func qrText(userCode string) (string, error) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return "", fmt.Errorf("make a key for the code: %w", err)
	}
	return strings.Join([]string{"0", userCode, base64.StdEncoding.EncodeToString(key), clientID}, ":"), nil
}

func ok(status, code int) bool {
	return status == http.StatusOK && (code == 0 || code == 1000)
}

// call sends one request with the usual headers, and the session's when
// given, and decodes a JSON answer into out. It returns the HTTP status.
func call(client *http.Client, method, url string, as *session, headers map[string]string, body io.Reader, out any) (int, error) {
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		return 0, err
	}
	uid := ""
	if as != nil {
		uid = as.UID
	}
	protonhttp.Prepare(req, uid, true)
	if as != nil {
		req.Header.Set("Authorization", "Bearer "+as.AccessToken)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil && resp.StatusCode == http.StatusOK {
			return resp.StatusCode, fmt.Errorf("decode response: %w", err)
		}
	}
	return resp.StatusCode, nil
}
