package auth

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	srp "github.com/ProtonMail/go-srp"
)

const srpBitLength = 2048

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

// Login performs a full SRP authentication against the Proton API and returns
// session credentials. The password is consumed as bytes and zeroed on return.
//
// Security note: the returned credentials grant broad account access.
// This program only uses them to call /mail/v4/filters endpoints.
func Login(apiBase, username string, password []byte) (*Credentials, error) {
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
	creds, serverProofB64, err := sendAuthRequest(client, apiBase, username, info.SRPSession, proofs)
	if err != nil {
		return nil, err
	}

	// Step 4 — verify server proof to guard against MITM.
	serverProof, err := base64.StdEncoding.DecodeString(serverProofB64)
	if err != nil {
		return nil, fmt.Errorf("decode server proof: %w", err)
	}
	if !bytes.Equal(serverProof, proofs.ExpectedServerProof) {
		return nil, fmt.Errorf("SRP server proof mismatch — possible MITM attack")
	}

	return creds, nil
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
		if info.Error != "" {
			return nil, fmt.Errorf("auth info error (code %d): %s", info.Code, info.Error)
		}
		return nil, fmt.Errorf("auth info HTTP %d", resp.StatusCode)
	}
	return &info, nil
}

func sendAuthRequest(
	client *http.Client,
	apiBase, username, srpSession string,
	proofs *srp.Proofs,
) (*Credentials, string, error) {
	reqBody := authRequest{
		Username:        username,
		ClientEphemeral: base64.StdEncoding.EncodeToString(proofs.ClientEphemeral),
		ClientProof:     base64.StdEncoding.EncodeToString(proofs.ClientProof),
		SRPSession:      srpSession,
	}
	data, _ := json.Marshal(reqBody)

	req, err := http.NewRequest(http.MethodPost, apiBase+"/auth/v4", bytes.NewReader(data))
	if err != nil {
		return nil, "", fmt.Errorf("build auth request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-pm-appversion", "web-mail@5.0.999.999")

	resp, err := client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("send auth request: %w", err)
	}
	defer resp.Body.Close()

	respData, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, "", fmt.Errorf("read auth response: %w", err)
	}

	var authResp authAPIResponse
	if err := json.Unmarshal(respData, &authResp); err != nil {
		return nil, "", fmt.Errorf("decode auth response: %w", err)
	}
	if resp.StatusCode != http.StatusOK || (authResp.Code != 0 && authResp.Code != 1000) {
		if authResp.Error != "" {
			return nil, "", fmt.Errorf("authentication failed (code %d): %s", authResp.Code, authResp.Error)
		}
		return nil, "", fmt.Errorf("authentication failed: HTTP %d", resp.StatusCode)
	}

	if authResp.TwoFA.Enabled > 0 {
		return nil, "", fmt.Errorf(
			"two-factor authentication is required for this account; " +
				"2FA is not yet supported — disable 2FA or use an account without it",
		)
	}

	if authResp.AccessToken == "" || authResp.UID == "" {
		return nil, "", fmt.Errorf("authentication succeeded but no access token was returned")
	}

	return &Credentials{
		UID:          authResp.UID,
		AccessToken:  authResp.AccessToken,
		RefreshToken: authResp.RefreshToken,
	}, authResp.ServerProof, nil
}

// zeroBytes overwrites a byte slice with zeros to limit the lifetime of
// sensitive data (e.g. passwords) in memory.
func zeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
