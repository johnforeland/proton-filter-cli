package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRefreshTokens_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}
		if r.URL.Path != "/auth/v4/refresh" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.Header.Get("x-pm-uid") != "test-uid" {
			t.Errorf("expected x-pm-uid=test-uid, got %q", r.Header.Get("x-pm-uid"))
		}

		var body refreshRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body.GrantType != "refresh_token" {
			t.Errorf("expected GrantType refresh_token, got %q", body.GrantType)
		}
		if body.UID != "test-uid" {
			t.Errorf("expected UID test-uid, got %q", body.UID)
		}
		if body.RefreshToken != "old-refresh" {
			t.Errorf("expected RefreshToken old-refresh, got %q", body.RefreshToken)
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(refreshAPIResponse{
			Code:         1000,
			UID:          "test-uid",
			AccessToken:  "new-access",
			RefreshToken: "new-refresh",
			TokenType:    "Bearer",
		})
	}))
	defer srv.Close()

	access, refresh, err := RefreshTokens(srv.URL, "test-uid", "old-refresh")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if access != "new-access" {
		t.Errorf("expected access=new-access, got %q", access)
	}
	if refresh != "new-refresh" {
		t.Errorf("expected refresh=new-refresh, got %q", refresh)
	}
}

func TestRefreshTokens_HTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"Code":  401,
			"Error": "invalid refresh token",
		})
	}))
	defer srv.Close()

	_, _, err := RefreshTokens(srv.URL, "uid", "bad-token")
	if err == nil {
		t.Error("expected error, got nil")
	}
}

func TestRefreshTokens_APIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		// Non-1000 code in body.
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"Code":  401,
			"Error": "session expired",
		})
	}))
	defer srv.Close()

	_, _, err := RefreshTokens(srv.URL, "uid", "expired-token")
	if err == nil {
		t.Error("expected error, got nil")
	}
}

func TestRefreshTokens_EmptyAccessToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(refreshAPIResponse{
			Code:         1000,
			AccessToken:  "", // missing
			RefreshToken: "new-refresh",
		})
	}))
	defer srv.Close()

	_, _, err := RefreshTokens(srv.URL, "uid", "token")
	if err == nil {
		t.Error("expected error for empty access token")
	}
}

func TestRefreshTokens_InvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("not json"))
	}))
	defer srv.Close()

	_, _, err := RefreshTokens(srv.URL, "uid", "token")
	if err == nil {
		t.Error("expected error for invalid JSON")
	}
}

func TestRefreshTokens_RotatesRefreshToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(refreshAPIResponse{
			Code:         1000,
			AccessToken:  "access-v2",
			RefreshToken: "refresh-v2",
		})
	}))
	defer srv.Close()

	access, refresh, err := RefreshTokens(srv.URL, "uid", "refresh-v1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if access != "access-v2" {
		t.Errorf("access: want access-v2, got %q", access)
	}
	if refresh != "refresh-v2" {
		t.Errorf("refresh: want refresh-v2, got %q", refresh)
	}
}

func TestRefreshTokens_EmptyRefreshToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"Code":1000,"AccessToken":"access"}`))
	}))
	defer srv.Close()
	if _, _, err := RefreshTokens(srv.URL, "uid", "token"); err == nil {
		t.Error("an answer with no refresh token was accepted")
	}
}

func TestRefreshTokens_CleansTheMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"Code":1,"Error":"no\u001b[2Jpe"}`))
	}))
	defer srv.Close()
	_, _, err := RefreshTokens(srv.URL, "uid", "token")
	if err == nil || strings.ContainsRune(err.Error(), 0x1b) {
		t.Errorf("err = %q", err)
	}
}
