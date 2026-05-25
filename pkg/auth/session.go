package auth

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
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
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-pm-uid", uid)
	req.Header.Set("x-pm-appversion", "web-mail@5.0.999.999")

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
		if result.Error != "" {
			return "", "", fmt.Errorf("token refresh failed (code %d): %s", result.Code, result.Error)
		}
		return "", "", fmt.Errorf("token refresh failed: HTTP %d", resp.StatusCode)
	}
	if result.AccessToken == "" {
		return "", "", fmt.Errorf("token refresh succeeded but no access token was returned")
	}

	return result.AccessToken, result.RefreshToken, nil
}
