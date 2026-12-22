package auth

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/johnforeland/proton-filter-cli/v2/internal/protonhttp"
)

// refreshRequest is the body for POST /auth/v4/refresh.
type refreshRequest struct {
	UID          string `json:"UID"`
	RefreshToken string `json:"RefreshToken"`
	ResponseType string `json:"ResponseType"`
	GrantType    string `json:"GrantType"`
	RedirectURI  string `json:"RedirectURI"`
}

// refreshAPIResponse is received from POST /auth/v4/refresh.
type refreshAPIResponse struct {
	Code         int    `json:"Code"`
	Error        string `json:"Error"`
	UID          string `json:"UID"`
	AccessToken  string `json:"AccessToken"`
	RefreshToken string `json:"RefreshToken"`
	TokenType    string `json:"TokenType"`
}

// codeInvalidRefreshToken is returned for a refresh token that has expired,
// been revoked or been used before.
const codeInvalidRefreshToken = 10013

// ErrSessionExpired matches, with errors.Is, a refresh that Proton refused
// because the session no longer exists.
var ErrSessionExpired = errors.New("the session has expired")

// sessionExpired keeps Proton's message and matches ErrSessionExpired.
type sessionExpired struct{ error }

func (sessionExpired) Is(target error) bool { return target == ErrSessionExpired }

// RefreshTokens exchanges a refresh token for a new access + refresh token pair.
// Proton rotates refresh tokens on every call; callers must store the returned
// newRefreshToken for the next refresh.
func RefreshTokens(apiBase, uid, refreshToken string) (newAccessToken, newRefreshToken string, err error) {
	body := refreshRequest{
		UID:          uid,
		RefreshToken: refreshToken,
		ResponseType: "token",
		GrantType:    "refresh_token",
		RedirectURI:  "https://protonmail.com",
	}
	data, err := json.Marshal(body)
	if err != nil {
		return "", "", fmt.Errorf("marshal refresh request: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, apiBase+"/auth/v4/refresh", bytes.NewReader(data))
	if err != nil {
		return "", "", fmt.Errorf("build refresh request: %w", err)
	}
	protonhttp.Prepare(req, uid, true)

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("send refresh request: %w", err)
	}
	defer resp.Body.Close()

	respData, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", "", fmt.Errorf("read refresh response: %w", err)
	}

	var result refreshAPIResponse
	if err := json.Unmarshal(respData, &result); err != nil {
		return "", "", fmt.Errorf("decode refresh response: %w", err)
	}
	if resp.StatusCode != http.StatusOK || (result.Code != 0 && result.Code != 1000) {
		err := responseError("token refresh failed", resp.StatusCode, result.Code, result.Error, nil)
		if result.Code == codeInvalidRefreshToken {
			err = sessionExpired{err}
		}
		return "", "", err
	}
	if result.AccessToken == "" {
		return "", "", fmt.Errorf("token refresh succeeded but no access token was returned")
	}
	if result.RefreshToken == "" {
		return "", "", fmt.Errorf("token refresh succeeded but no refresh token was returned")
	}

	return result.AccessToken, result.RefreshToken, nil
}

// Revoke ends the session on Proton, so its tokens stop working.
func Revoke(apiBase, uid, accessToken string) error {
	var result struct {
		Code  int    `json:"Code"`
		Error string `json:"Error"`
	}
	client := &http.Client{Timeout: 30 * time.Second}
	status, err := call(client, http.MethodDelete, apiBase+"/auth/v4",
		&session{UID: uid, AccessToken: accessToken}, nil, nil, &result)
	if err != nil {
		return fmt.Errorf("revoke the session: %w", err)
	}
	if !ok(status, result.Code) {
		return responseError("revoke the session", status, result.Code, result.Error, nil)
	}
	return nil
}
