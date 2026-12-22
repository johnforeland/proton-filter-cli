package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/johnforeland/proton-filter-cli/internal/protonhttp"
)

// DefaultAPIBase is the Proton Mail API base URL.
const DefaultAPIBase = "https://mail.proton.me/api"

// TokenRefreshFunc is called by the Client when it receives a 401 response.
// It should return a fresh access token or an error.
type TokenRefreshFunc func() (newAccessToken string, err error)

// Client is an HTTP client scoped to /mail/v4/filters endpoints, plus
// /mail/v4/messages/apply-filters. No other Proton API paths are reachable
// through this type.
type Client struct {
	baseURL     string
	uid         string
	accessToken string
	http        *http.Client
	onRefresh   TokenRefreshFunc
}

// New creates a new API Client.
// onRefresh is optional; when provided it is called once upon receiving a 401
// to obtain a fresh access token before retrying the request.
func New(baseURL, uid, accessToken string, onRefresh TokenRefreshFunc) *Client {
	if baseURL == "" {
		baseURL = DefaultAPIBase
	}
	return &Client{
		baseURL:     baseURL,
		uid:         uid,
		accessToken: accessToken,
		http:        &http.Client{Timeout: 30 * time.Second},
		onRefresh:   onRefresh,
	}
}

// do executes an authenticated request, retrying once on 401 after a token refresh.
func (c *Client) do(method, path string, body interface{}) (*http.Response, error) {
	resp, err := c.doOnce(method, path, body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode == http.StatusUnauthorized && c.onRefresh != nil {
		resp.Body.Close()
		newToken, refreshErr := c.onRefresh()
		if refreshErr != nil {
			return nil, fmt.Errorf("token refresh: %w", refreshErr)
		}
		c.accessToken = newToken
		return c.doOnce(method, path, body)
	}

	return resp, nil
}

func (c *Client) doOnce(method, path string, body interface{}) (*http.Response, error) {
	var bodyReader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshal request: %w", err)
		}
		bodyReader = bytes.NewReader(data)
	}

	req, err := http.NewRequest(method, c.baseURL+path, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.accessToken)
	req.Header.Set("Accept", "application/vnd.protonmail.v1+json")
	protonhttp.Prepare(req, c.uid, body != nil)

	return c.http.Do(req)
}

// apiError is the minimal error envelope returned by the Proton API.
type apiError struct {
	Code  int    `json:"Code"`
	Error string `json:"Error"`
}

// maxResponse caps a response's size; the filter list holds every script.
const maxResponse = 16 << 20

// readResponse decodes the HTTP response body into out (may be nil to discard).
// Returns an error for non-2xx status codes or non-1000 API codes.
func readResponse(resp *http.Response, out interface{}) error {
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return fmt.Errorf("read response body: %w", err)
	}
	if len(data) > maxResponse {
		return fmt.Errorf("response too large (over %d MiB)", maxResponse>>20)
	}

	var base apiError
	_ = json.Unmarshal(data, &base)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if base.Error != "" {
			return fmt.Errorf("API error (code %d): %s", base.Code, base.Error)
		}
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	// Proton uses Code 1000 for success; 0 means the field was absent (also fine).
	if base.Code != 0 && base.Code != 1000 {
		return fmt.Errorf("API error (code %d): %s", base.Code, base.Error)
	}

	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
	}
	return nil
}
