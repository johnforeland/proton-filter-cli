package auth

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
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

// VerifyFunc shows the person the CAPTCHA page at url and returns once they
// have solved it there, or an error to give up.
type VerifyFunc func(url string) error

// HumanVerificationError is returned when Proton wants a CAPTCHA solved and
// there is no VerifyFunc to ask for it.
type HumanVerificationError struct {
	What  string
	URL   string
	token string
}

func (e *HumanVerificationError) Error() string {
	return fmt.Sprintf("%s: Proton asks for a CAPTCHA. Run 'proton-filter-cli login' in a terminal to solve it, "+
		"or sign in at https://account.proton.me from the same network and try again", e.What)
}

// humanVerificationDetails is the Details object of a code 9001 response.
type humanVerificationDetails struct {
	HumanVerificationToken   string   `json:"HumanVerificationToken"`
	HumanVerificationMethods []string `json:"HumanVerificationMethods"`
	WebURL                   string   `json:"WebUrl"`
}

// verifyPage is where a CAPTCHA is solved when Proton sends no WebUrl.
const verifyPage = "https://verify.proton.me/"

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
	Details *humanVerificationDetails `json:"Details"`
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
	Details *humanVerificationDetails `json:"Details"`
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

// LoginWithTOTP is LoginWithVerification without a way to solve a CAPTCHA:
// when Proton asks for one it returns a *HumanVerificationError.
func LoginWithTOTP(apiBase, username string, password []byte, totp TOTPFunc) (*Credentials, error) {
	return LoginWithVerification(apiBase, username, password, totp, nil)
}

// LoginWithVerification performs a full SRP authentication against the Proton
// API and returns session credentials. The password is consumed as bytes and
// zeroed on return. totp is called only if the account requires a two-factor
// code, and verify only if Proton asks for a CAPTCHA; the login is then tried
// once more with the solved verification.
//
// Security note: the returned credentials grant broad account access.
// This program only uses them to call /mail/v4/filters endpoints.
func LoginWithVerification(apiBase, username string, password []byte, totp TOTPFunc, verify VerifyFunc) (*Credentials, error) {
	defer zeroBytes(password)

	creds, err := login(apiBase, username, password, totp, "")
	var hv *HumanVerificationError
	if verify == nil || !errors.As(err, &hv) || hv.token == "" {
		return creds, err
	}
	if err := verify(hv.URL); err != nil {
		return nil, err
	}
	return login(apiBase, username, password, totp, hv.token)
}

// login runs one SRP login. hvToken, when set, is a solved CAPTCHA token.
func login(apiBase, username string, password []byte, totp TOTPFunc, hvToken string) (*Credentials, error) {
	client := &http.Client{Timeout: 30 * time.Second}

	// Step 1 — request SRP challenge.
	info, err := getAuthInfo(client, apiBase, username, hvToken)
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
	authResp, err := sendAuthRequest(client, apiBase, username, info.SRPSession, proofs, hvToken)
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
		return responseError("two-factor authentication failed", resp.StatusCode, result.Code, result.Error, nil)
	}
	return nil
}

// responseError describes a failed auth call. A CAPTCHA request becomes a
// *HumanVerificationError that says where to solve it.
func responseError(what string, status, code int, message string, details *humanVerificationDetails) error {
	if code == codeHumanVerification {
		hv := &HumanVerificationError{What: what}
		if details != nil && details.HumanVerificationToken != "" && slices.Contains(details.HumanVerificationMethods, "captcha") {
			hv.token = details.HumanVerificationToken
			hv.URL = verifyPage + "?methods=captcha&token=" + url.QueryEscape(hv.token)
			if strings.HasPrefix(details.WebURL, verifyPage) {
				hv.URL = details.WebURL
			}
		}
		return hv
	}
	if message != "" {
		return fmt.Errorf("%s (code %d): %s", what, code, message)
	}
	return fmt.Errorf("%s: HTTP %d", what, status)
}

func getAuthInfo(client *http.Client, apiBase, username, hvToken string) (*authInfoResponse, error) {
	body, _ := json.Marshal(authInfoRequest{Username: username})
	req, err := http.NewRequest(http.MethodPost, apiBase+"/auth/v4/info", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build auth info request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-pm-appversion", "web-mail@5.0.999.999")
	setHumanVerification(req, hvToken)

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
		return nil, responseError("auth info failed", resp.StatusCode, info.Code, info.Error, info.Details)
	}
	return &info, nil
}

func sendAuthRequest(
	client *http.Client,
	apiBase, username, srpSession string,
	proofs *srp.Proofs,
	hvToken string,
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
	setHumanVerification(req, hvToken)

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
		return nil, responseError("authentication failed", resp.StatusCode, authResp.Code, authResp.Error, authResp.Details)
	}

	if authResp.AccessToken == "" || authResp.UID == "" {
		return nil, fmt.Errorf("authentication succeeded but no access token was returned")
	}

	return &authResp, nil
}

// setHumanVerification adds a solved CAPTCHA token to a request.
func setHumanVerification(req *http.Request, token string) {
	if token != "" {
		req.Header.Set("x-pm-human-verification-token-type", "captcha")
		req.Header.Set("x-pm-human-verification-token", token)
	}
}

// zeroBytes overwrites a byte slice with zeros to limit the lifetime of
// sensitive data (e.g. passwords) in memory.
func zeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
