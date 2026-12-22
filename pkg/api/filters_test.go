package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// testServer spins up a mock HTTP server and returns a Client pointing at it.
func testServer(t *testing.T, handler http.Handler) (*Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	client := New(srv.URL, "test-uid", "test-token", nil)
	return client, srv
}

// mustJSON encodes v to JSON or fails the test.
func mustJSON(t *testing.T, v interface{}) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	return b
}

// ---- ListFilters ----

func TestListFilters_Success(t *testing.T) {
	want := []Filter{
		{ID: "id1", Name: "spam-filter", Status: 1, Version: 2, Sieve: `require ["fileinto"];`},
		{ID: "id2", Name: "archive", Status: 1, Version: 2, Sieve: `require ["fileinto"]; fileinto "Archive";`},
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET, got %s", r.Method)
		}
		if r.URL.Path != "/mail/v4/filters" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		assertAuthHeaders(t, r)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(mustJSON(t, map[string]interface{}{
			"Code":    1000,
			"Filters": want,
		}))
	})

	client, _ := testServer(t, handler)
	got, err := client.ListFilters()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("expected 2 filters, got %d", len(got))
	}
	if got[0].ID != "id1" || got[0].Name != "spam-filter" {
		t.Errorf("unexpected first filter: %+v", got[0])
	}
}

func TestListFilters_Empty(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(mustJSON(t, map[string]interface{}{
			"Code":    1000,
			"Filters": []Filter{},
		}))
	})
	client, _ := testServer(t, handler)
	got, err := client.ListFilters()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("expected 0 filters, got %d", len(got))
	}
}

func TestListFilters_ServerError(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write(mustJSON(t, map[string]interface{}{
			"Code":  2000,
			"Error": "internal server error",
		}))
	})
	client, _ := testServer(t, handler)
	_, err := client.ListFilters()
	if err == nil {
		t.Error("expected error, got nil")
	}
}

// ---- CreateFilter ----

func TestCreateFilter_Success(t *testing.T) {
	created := Filter{ID: "new-id", Name: "my-filter", Status: 1, Version: 2, Sieve: `require ["fileinto"];`}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}
		if r.URL.Path != "/mail/v4/filters" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		assertAuthHeaders(t, r)
		assertContentType(t, r)

		var body filterWriteRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body.Name != "my-filter" {
			t.Errorf("expected name %q, got %q", "my-filter", body.Name)
		}
		if body.Status != StatusEnabled {
			t.Errorf("expected status %d, got %d", StatusEnabled, body.Status)
		}
		if body.Version != SieveVersion2 {
			t.Errorf("expected version %d, got %d", SieveVersion2, body.Version)
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(mustJSON(t, map[string]interface{}{
			"Code":   1000,
			"Filter": created,
		}))
	})

	client, _ := testServer(t, handler)
	got, err := client.CreateFilter("my-filter", `require ["fileinto"];`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID != "new-id" {
		t.Errorf("expected ID %q, got %q", "new-id", got.ID)
	}
}

func TestCreateFilter_APIError(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write(mustJSON(t, map[string]interface{}{
			"Code":  422,
			"Error": "invalid sieve script",
		}))
	})
	client, _ := testServer(t, handler)
	_, err := client.CreateFilter("bad-filter", "not valid sieve")
	if err == nil {
		t.Error("expected error, got nil")
	}
	if !strings.Contains(err.Error(), "invalid sieve script") {
		t.Errorf("expected error to mention 'invalid sieve script', got: %v", err)
	}
}

// ---- UpdateFilter ----

func TestUpdateFilter_Success(t *testing.T) {
	updated := Filter{ID: "upd-id", Name: "updated-filter", Status: 1, Version: 2, Sieve: `require ["fileinto"]; fileinto "Inbox";`}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			t.Errorf("expected PUT, got %s", r.Method)
		}
		if r.URL.Path != "/mail/v4/filters/upd-id" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		assertAuthHeaders(t, r)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(mustJSON(t, map[string]interface{}{
			"Code":   1000,
			"Filter": updated,
		}))
	})

	client, _ := testServer(t, handler)
	got, err := client.UpdateFilter("upd-id", "updated-filter", `require ["fileinto"]; fileinto "Inbox";`, StatusEnabled)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID != "upd-id" {
		t.Errorf("expected ID %q, got %q", "upd-id", got.ID)
	}
}

func TestUpdateFilter_NotFound(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write(mustJSON(t, map[string]interface{}{
			"Code":  404,
			"Error": "filter not found",
		}))
	})
	client, _ := testServer(t, handler)
	_, err := client.UpdateFilter("nonexistent", "filter", "# sieve", StatusEnabled)
	if err == nil {
		t.Error("expected error, got nil")
	}
}

// ---- DeleteFilter ----

func TestDeleteFilter_Success(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			t.Errorf("expected DELETE, got %s", r.Method)
		}
		if r.URL.Path != "/mail/v4/filters/del-id" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		assertAuthHeaders(t, r)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(mustJSON(t, map[string]interface{}{"Code": 1000}))
	})

	client, _ := testServer(t, handler)
	if err := client.DeleteFilter("del-id"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDeleteFilter_NotFound(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write(mustJSON(t, map[string]interface{}{
			"Code":  404,
			"Error": "filter not found",
		}))
	})
	client, _ := testServer(t, handler)
	err := client.DeleteFilter("missing")
	if err == nil {
		t.Error("expected error, got nil")
	}
}

// ---- Token refresh on 401 ----

func TestClient_TokenRefreshOn401(t *testing.T) {
	callCount := 0
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		authHeader := r.Header.Get("Authorization")
		if callCount == 1 {
			// First call returns 401 with old token.
			if authHeader != "Bearer old-token" {
				t.Errorf("expected old-token on first call, got %q", authHeader)
			}
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write(mustJSON(t, map[string]interface{}{
				"Code":  401,
				"Error": "token expired",
			}))
			return
		}
		// Second call should use new token.
		if authHeader != "Bearer new-token" {
			t.Errorf("expected new-token on retry, got %q", authHeader)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(mustJSON(t, map[string]interface{}{
			"Code":    1000,
			"Filters": []Filter{},
		}))
	})

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	refreshCalled := false
	client := New(srv.URL, "uid", "old-token", func() (string, error) {
		refreshCalled = true
		return "new-token", nil
	})

	_, err := client.ListFilters()
	if err != nil {
		t.Fatalf("unexpected error after refresh: %v", err)
	}
	if !refreshCalled {
		t.Error("expected refresh function to be called")
	}
	if callCount != 2 {
		t.Errorf("expected 2 HTTP calls, got %d", callCount)
	}
}

// ---- ValidateSieve ----

func TestValidateSieve_NoIssues(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			t.Errorf("expected PUT, got %s", r.Method)
		}
		if r.URL.Path != "/mail/v4/filters/check" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(mustJSON(t, map[string]interface{}{
			"Code":   1000,
			"Issues": []interface{}{},
		}))
	})
	client, _ := testServer(t, handler)
	if err := client.ValidateSieve(`require ["fileinto"];`); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestValidateSieve_WithIssues(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(mustJSON(t, map[string]interface{}{
			"Code": 1000,
			"Issues": []map[string]interface{}{
				{"Type": "error", "LineNumber": 3, "Message": "unexpected token"},
			},
		}))
	})
	client, _ := testServer(t, handler)
	err := client.ValidateSieve("bad sieve script")
	if err == nil {
		t.Error("expected error, got nil")
	}
	if !strings.Contains(err.Error(), "line 3") {
		t.Errorf("expected error to mention line number, got: %v", err)
	}
}

// ---- Auth header helpers ----

func assertAuthHeaders(t *testing.T, r *http.Request) {
	t.Helper()
	if r.Header.Get("Authorization") == "" {
		t.Error("missing Authorization header")
	}
	if r.Header.Get("x-pm-uid") == "" {
		t.Error("missing x-pm-uid header")
	}
}

func assertContentType(t *testing.T, r *http.Request) {
	t.Helper()
	ct := r.Header.Get("Content-Type")
	if !strings.Contains(ct, "application/json") {
		t.Errorf("expected JSON Content-Type, got %q", ct)
	}
}

func TestUpdateFilter_KeepsStatus(t *testing.T) {
	client, _ := testServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body filterWriteRequest
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Status != 0 {
			t.Errorf("status = %d, want 0", body.Status)
		}
		_, _ = w.Write([]byte(`{"Code":1000}`))
	}))
	if _, err := client.UpdateFilter("id", "name", "keep;", 0); err != nil {
		t.Fatal(err)
	}
}

func TestValidateSieve_EditorIssueShape(t *testing.T) {
	client, _ := testServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"Code":1000,"Issues":[{"message":"unknown command","severity":"error","from":{"line":2,"ch":0}}]}`))
	}))
	err := client.ValidateSieve("bad")
	if err == nil || !strings.Contains(err.Error(), "line 3: unknown command") {
		t.Errorf("error = %v, want it to name line 3", err)
	}
}

func TestListFilters_StripsControlCharacters(t *testing.T) {
	client, _ := testServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(mustJSON(t, map[string]interface{}{
			"Code":    1000,
			"Filters": []Filter{{ID: "1", Name: "a\x1b[2Jb\x07", Sieve: "keep;\r\n\t\x1b]0;x\x07stop;\u009b"}},
		}))
	}))
	got, err := client.ListFilters()
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Name != "a[2Jb" {
		t.Errorf("Name = %q", got[0].Name)
	}
	if got[0].Sieve != "keep;\r\n\t]0;xstop;" {
		t.Errorf("Sieve = %q", got[0].Sieve)
	}
}

// ---- ApplyFilters ----

func TestApplyFilters(t *testing.T) {
	var got struct {
		FilterIDs  []string
		AllFilters int
		Sieve      *string
	}
	var raw map[string]any
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/mail/v4/messages/apply-filters" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		assertAuthHeaders(t, r)
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &got)
		_ = json.Unmarshal(data, &raw)
		_, _ = w.Write([]byte(`{"Code":1000}`))
	})
	client, _ := testServer(t, handler)
	if err := client.ApplyFilters([]string{"a", "b"}, false); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, k := range []string{"SearchContext", "Version", "Sieve", "AllFilters", "FilterIDs", "AllowList", "BlockList", "SpamList"} {
		if _, ok := raw[k]; !ok {
			t.Errorf("body lacks %s: %v", k, raw)
		}
	}
	if got.AllFilters != 0 || got.Sieve != nil {
		t.Errorf("AllFilters = %d, Sieve = %v", got.AllFilters, got.Sieve)
	}
	if len(got.FilterIDs) != 2 || got.FilterIDs[0] != "a" || got.FilterIDs[1] != "b" {
		t.Errorf("FilterIDs = %v", got.FilterIDs)
	}
}

func TestApplyFilters_APIError(t *testing.T) {
	client, _ := testServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"Code":2011,"Error":"Nope"}`))
	}))
	if err := client.ApplyFilters([]string{"a"}, false); err == nil || !strings.Contains(err.Error(), "Nope") {
		t.Errorf("err = %v", err)
	}
}

func TestApplyFilters_All(t *testing.T) {
	var got struct{ AllFilters int }
	client, _ := testServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"Code":1000}`))
	}))
	if err := client.ApplyFilters([]string{"a"}, true); err != nil || got.AllFilters != 1 {
		t.Errorf("err = %v, AllFilters = %d, want 1", err, got.AllFilters)
	}
}

func TestCleanText_DirectionOverrides(t *testing.T) {
	if got := cleanText("a\u202eb", false); got != "ab" {
		t.Errorf("name = %q", got)
	}
	if got := cleanText("a\u202eb", true); got != "a\u202eb" {
		t.Errorf("script = %q; it must stay as Proton has it", got)
	}
}

func TestListFilters_LargeResponse(t *testing.T) {
	for size, ok := range map[int]bool{2 << 20: true, maxResponse: false} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprintf(w, `{"Code":1000,"Filters":[{"ID":"1","Name":"big","Sieve":"%s"}]}`, strings.Repeat("a", size))
		}))
		got, err := New(srv.URL, "uid", "access", nil).ListFilters()
		srv.Close()
		switch {
		case ok && (err != nil || len(got) != 1 || len(got[0].Sieve) != size):
			t.Errorf("%d bytes: %d filters, %v", size, len(got), err)
		case !ok && (err == nil || !strings.Contains(err.Error(), "too large")):
			t.Errorf("%d bytes: err = %v, want too large", size, err)
		}
	}
}

func TestClient_WaitsWhenRateLimited(t *testing.T) {
	for name, tt := range map[string]struct {
		refusals int
		after    string
		waits    []time.Duration
		ok       bool
	}{
		"once":            {refusals: 1, after: "3", waits: []time.Duration{3 * time.Second}, ok: true},
		"no header":       {refusals: 1, waits: []time.Duration{2 * time.Second}, ok: true},
		"keeps refusing":  {refusals: 9, after: "1", waits: []time.Duration{time.Second, time.Second, time.Second}},
		"too long a wait": {refusals: 9, after: "3600"},
	} {
		n := 0
		client, _ := testServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if n++; n <= tt.refusals {
				if tt.after != "" {
					w.Header().Set("Retry-After", tt.after)
				}
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			_, _ = w.Write([]byte(`{"Code":1000}`))
		}))
		var waits []time.Duration
		client.sleep = func(d time.Duration) { waits = append(waits, d) }
		err := client.DeleteFilter("1")
		if (err == nil) != tt.ok || !slices.Equal(waits, tt.waits) {
			t.Errorf("%s: err = %v, waited %v", name, err, waits)
		}
	}
}

func TestReadResponse_CleansTheMessage(t *testing.T) {
	client, _ := testServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"Code":1,"Error":"no\u001b[2Jpe"}`))
	}))
	if err := client.DeleteFilter("1"); err == nil || strings.ContainsRune(err.Error(), 0x1b) {
		t.Errorf("err = %q", err)
	}
}
