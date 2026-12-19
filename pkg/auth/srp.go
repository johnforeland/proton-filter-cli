package auth

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	srp "github.com/ProtonMail/go-srp"
)

const srpBitLength = 2048

// Bits of the "2FA.Enabled" field in the auth response.
const (
	twoFATOTP  = 1
	twoFAFIDO2 = 2
)

// codeHumanVerification is returned when Proton wants a CAPTCHA to be solved.
const codeHumanVerification = 9001

// ErrTwoFactorRequired is returned when the account needs a two-factor code
// and there is no way to ask for one.
var ErrTwoFactorRequired = errors.New(
	"this account uses two-factor authentication: run 'proton-filter-cli login' in a terminal, " +
		"or supply PROTON_UID and PROTON_REFRESH_TOKEN from a previous login")

// TOTPFunc returns the current two-factor code for the account.
type TOTPFunc func() (string, error)

// authInfoRequest is sent to POST /auth/v4/info.
type authInfoRequest struct {
	Username string `json:"Username"`
}

// authInfoResponse holds the SRP challenge returned by the server.
type authInfoResponse struct {
	Code            int    `json:"Code"`
	Error           string `json:"Error"`
	Modulus         string `json:"Modulus"`
	ServerEphemeral string `json:"ServerEphemeral"`
	Version         int    `json:"Version"`
	Salt            string `json:"Salt"`
	SRPSession      string `json:"SRPSession"`
	TwoFA           struct {
		Enabled int `json:"Enabled"`
	} `json:"2FA"`
}

// authRequest is sent to POST /auth/v4.
type authRequest struct {
	Username        string `json:"Username"`
	ClientEphemeral string `json:"ClientEphemeral"`
	ClientProof     string `json:"ClientProof"`
	SRPSession      string `json:"SRPSession"`
}

// authAPIResponse is received from POST /auth/v4.
type authAPIResponse struct {
	Code         int    `json:"Code"`
	Error        string `json:"Error"`
	UID          string `json:"UID"`
	AccessToken  string `json:"AccessToken"`
	RefreshToken string `json:"RefreshToken"`
	TokenType    string `json:"TokenType"`
	ServerProof  string `json:"ServerProof"`
	TwoFA        struct {
		Enabled int `json:"Enabled"`
	} `json:"2FA"`
}

// Credentials holds the tokens returned after a successful login.
type Credentials struct {
	UID          string
	AccessToken  string
	RefreshToken string
}

// twoFARequest is sent to POST /auth/v4/2fa.
type twoFARequest struct {
	TwoFactorCode string `json:"TwoFactorCode"`
}

// Login is LoginWithTOTP for accounts without two-factor authentication.
// It returns ErrTwoFactorRequired if the account has it enabled.
func Login(apiBase, username string, password []byte) (*Credentials, error) {
	return LoginWithTOTP(apiBase, username, password, nil)
}

// LoginWithTOTP performs a full SRP authentication against the Proton API and
// returns session credentials. The password is consumed as bytes and zeroed on
// return. totp is called only if the account requires a two-factor code.
//
// Security note: the returned credentials grant broad account access.
// This program only uses them to call /mail/v4/filters endpoints.
func LoginWithTOTP(apiBase, username string, password []byte, totp TOTPFunc) (*Credentials, error) {
	defer zeroBytes(password)

	client := &http.Client{Timeout: 30 * time.Second}

	// Step 1 — request SRP challenge.
	info, err := getAuthInfo(client, apiBase, username)
	if err != nil {
		return nil, err
	}

	// Step 2 — compute SRP proofs.
	auth, err := srp.NewAuth(info.Version, username, password, info.Salt, info.Modulus, info.ServerEphemeral)
	if err != nil {
		return nil, fmt.Errorf("compute SRP auth: %w", err)
	}
	proofs, err := auth.GenerateProofs(srpBitLength)
	if err != nil {
		return nil, fmt.Errorf("generate SRP proofs: %w", err)
	}

	// Step 3 — authenticate.
	authResp, err := sendAuthRequest(client, apiBase, username, info.SRPSession, proofs)
	if err != nil {
		return nil, err
	}

	// Step 4 — verify server proof to guard against MITM. This must happen
	// before a two-factor code is sent.
	serverProof, err := base64.StdEncoding.DecodeString(authResp.ServerProof)
	if err != nil {
		return nil, fmt.Errorf("decode server proof: %w", err)
	}
	if !bytes.Equal(serverProof, proofs.ExpectedServerProof) {
		return nil, fmt.Errorf("SRP server proof mismatch — possible MITM attack")
	}

	creds := &Credentials{
		UID:          authResp.UID,
		AccessToken:  authResp.AccessToken,
		RefreshToken: authResp.RefreshToken,
	}

	// Step 5 — unlock the session with a two-factor code if needed.
	if authResp.TwoFA.Enabled != 0 {
		if err := completeTwoFactor(client, apiBase, creds, authResp.TwoFA.Enabled, totp); err != nil {
			return nil, err
		}
	}

	return creds, nil
}

func completeTwoFactor(client *http.Client, apiBase string, creds *Credentials, methods int, totp TOTPFunc) error {
	if methods&twoFATOTP == 0 {
		if methods&twoFAFIDO2 != 0 {
			return errors.New("this account only allows security keys, which are not supported; add an authenticator app to it")
		}
		return fmt.Errorf("unsupported two-factor method (%d)", methods)
	}
	if totp == nil {
		return ErrTwoFactorRequired
	}
	code, err := totp()
	if err != nil {
		return fmt.Errorf("read two-factor code: %w", err)
	}
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if code == "" {
		return errors.New("two-factor code is required")
	}

	body, err := json.Marshal(twoFARequest{TwoFactorCode: code})
	if err != nil {
		return fmt.Errorf("marshal two-factor request: %w", err)
	}
	req, err := http.NewRequest(http.MethodPost, apiBase+"/auth/v4/2fa", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build two-factor request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-pm-appversion", "web-mail@5.0.999.999")
	req.Header.Set("x-pm-uid", creds.UID)
	req.Header.Set("Authorization", "Bearer "+creds.AccessToken)

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("send two-factor request: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("read two-factor response: %w", err)
	}
	var result struct {
		Code  int    `json:"Code"`
		Error string `json:"Error"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return fmt.Errorf("decode two-factor response (HTTP %d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK || (result.Code != 0 && result.Code != 1000) {
		return responseError("two-factor authentication failed", resp.StatusCode, result.Code, result.Error)
	}
	return nil
}

// responseError describes a failed auth call, with advice when Proton asks for
// a CAPTCHA, which this tool cannot show.
func responseError(what string, status, code int, message string) error {
	if code == codeHumanVerification {
		return fmt.Errorf("%s: Proton asks for a CAPTCHA, which this tool cannot show; "+
			"sign in at https://account.proton.me from the same network, then try again", what)
	}
	if message != "" {
		return fmt.Errorf("%s (code %d): %s", what, code, message)
	}
	return fmt.Errorf("%s: HTTP %d", what, status)
}

func getAuthInfo(client *http.Client, apiBase, username string) (*authInfoResponse, error) {
	body, _ := json.Marshal(authInfoRequest{Username: username})
	req, err := http.NewRequest(http.MethodPost, apiBase+"/auth/v4/info", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build auth info request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-pm-appversion", "web-mail@5.0.999.999")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("get auth info: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read auth info response: %w", err)
	}

	var info authInfoResponse
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, fmt.Errorf("decode auth info: %w", err)
	}
	if resp.StatusCode != http.StatusOK || (info.Code != 0 && info.Code != 1000) {
		return nil, responseError("auth info failed", resp.StatusCode, info.Code, info.Error)
	}
	return &info, nil
}

func sendAuthRequest(
	client *http.Client,
	apiBase, username, srpSession string,
	proofs *srp.Proofs,
) (*authAPIResponse, error) {
	reqBody := authRequest{
		Username:        username,
		ClientEphemeral: base64.StdEncoding.EncodeToString(proofs.ClientEphemeral),
		ClientProof:     base64.StdEncoding.EncodeToString(proofs.ClientProof),
		SRPSession:      srpSession,
	}
	data, _ := json.Marshal(reqBody)

	req, err := http.NewRequest(http.MethodPost, apiBase+"/auth/v4", bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("build auth request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-pm-appversion", "web-mail@5.0.999.999")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("send auth request: %w", err)
	}
	defer resp.Body.Close()

	respData, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read auth response: %w", err)
	}

	var authResp authAPIResponse
	if err := json.Unmarshal(respData, &authResp); err != nil {
		return nil, fmt.Errorf("decode auth response: %w", err)
	}
	if resp.StatusCode != http.StatusOK || (authResp.Code != 0 && authResp.Code != 1000) {
		return nil, responseError("authentication failed", resp.StatusCode, authResp.Code, authResp.Error)
	}

	if authResp.AccessToken == "" || authResp.UID == "" {
		return nil, fmt.Errorf("authentication succeeded but no access token was returned")
	}

	return &authResp, nil
}

// zeroBytes overwrites a byte slice with zeros to limit the lifetime of
// sensitive data (e.g. passwords) in memory.
func zeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
