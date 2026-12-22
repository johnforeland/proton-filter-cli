package api

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"unicode"

	"github.com/johnforeland/proton-filter-cli/v2/internal/safetext"
)

const (
	// SieveVersion2 enables the full set of supported Sieve extensions.
	SieveVersion2 = 2
	// StatusEnabled marks a filter as active.
	StatusEnabled = 1
	// StatusDisabled marks a filter as switched off.
	StatusDisabled = 0
)

// Filter represents a single Proton Mail sieve filter as returned by the API.
type Filter struct {
	ID       string `json:"ID"`
	Name     string `json:"Name"`
	Status   int    `json:"Status"`
	Priority int    `json:"Priority"`
	Version  int    `json:"Version"`
	Sieve    string `json:"Sieve"`
}

// listFiltersResponse wraps GET /mail/v4/filters.
type listFiltersResponse struct {
	Code    int      `json:"Code"`
	Filters []Filter `json:"Filters"`
}

// filterResponse wraps POST/PUT /mail/v4/filters responses.
type filterResponse struct {
	Code   int    `json:"Code"`
	Filter Filter `json:"Filter"`
}

// filterWriteRequest is used for both create (POST) and update (PUT).
type filterWriteRequest struct {
	Name    string `json:"Name"`
	Status  int    `json:"Status"`
	Version int    `json:"Version"`
	Sieve   string `json:"Sieve"`
}

// ListFilters returns all sieve filters for the authenticated account.
func (c *Client) ListFilters() ([]Filter, error) {
	resp, err := c.do(http.MethodGet, "/mail/v4/filters", nil)
	if err != nil {
		return nil, fmt.Errorf("list filters: %w", err)
	}
	var out listFiltersResponse
	if err := readResponse(resp, &out); err != nil {
		return nil, fmt.Errorf("list filters: %w", err)
	}
	for i := range out.Filters {
		out.Filters[i].Name = cleanText(out.Filters[i].Name, false)
		out.Filters[i].Sieve = cleanText(out.Filters[i].Sieve, true)
	}
	return out.Filters, nil
}

// cleanText drops control characters, so a name or script from Proton can't
// move the cursor or rewrite the screen when it is printed. Names also lose
// Unicode direction overrides. Scripts keep their line breaks and tabs, and
// are otherwise shown through safetext.Visible.
func cleanText(s string, multiline bool) string {
	return strings.Map(func(r rune) rune {
		switch {
		case multiline && (r == '\n' || r == '\r' || r == '\t'):
			return r
		case unicode.IsControl(r), !multiline && safetext.Hidden(r):
			return -1
		}
		return r
	}, s)
}

// CreateFilter creates a new enabled sieve filter with the given name and script.
func (c *Client) CreateFilter(name, sieve string) (*Filter, error) {
	return c.CreateFilterWithStatus(name, sieve, StatusEnabled)
}

// CreateFilterWithStatus is CreateFilter for a filter that starts enabled or
// disabled, so a disabled one is never briefly active.
func (c *Client) CreateFilterWithStatus(name, sieve string, status int) (*Filter, error) {
	body := filterWriteRequest{
		Name:    name,
		Status:  status,
		Version: SieveVersion2,
		Sieve:   sieve,
	}
	resp, err := c.do(http.MethodPost, "/mail/v4/filters", body)
	if err != nil {
		return nil, fmt.Errorf("create filter %q: %w", name, err)
	}
	var out filterResponse
	if err := readResponse(resp, &out); err != nil {
		return nil, fmt.Errorf("create filter %q: %w", name, err)
	}
	return &out.Filter, nil
}

// UpdateFilter replaces the sieve script for an existing filter identified by id.
// status is the filter's current Status, so a disabled filter stays disabled.
func (c *Client) UpdateFilter(id, name, sieve string, status int) (*Filter, error) {
	body := filterWriteRequest{
		Name:    name,
		Status:  status,
		Version: SieveVersion2,
		Sieve:   sieve,
	}
	resp, err := c.do(http.MethodPut, "/mail/v4/filters/"+url.PathEscape(id), body)
	if err != nil {
		return nil, fmt.Errorf("update filter %q (%s): %w", name, id, err)
	}
	var out filterResponse
	if err := readResponse(resp, &out); err != nil {
		return nil, fmt.Errorf("update filter %q (%s): %w", name, id, err)
	}
	return &out.Filter, nil
}

// DeleteFilter removes the filter with the given server-side ID.
func (c *Client) DeleteFilter(id string) error {
	resp, err := c.do(http.MethodDelete, "/mail/v4/filters/"+url.PathEscape(id), nil)
	if err != nil {
		return fmt.Errorf("delete filter %q: %w", id, err)
	}
	if err := readResponse(resp, nil); err != nil {
		return fmt.Errorf("delete filter %q: %w", id, err)
	}
	return nil
}

// SetFilterEnabled switches a filter on or off.
func (c *Client) SetFilterEnabled(id string, enabled bool) error {
	action := "disable"
	if enabled {
		action = "enable"
	}
	resp, err := c.do(http.MethodPut, "/mail/v4/filters/"+url.PathEscape(id)+"/"+action, nil)
	if err == nil {
		err = readResponse(resp, nil)
	}
	if err != nil {
		return fmt.Errorf("%s filter %q: %w", action, id, err)
	}
	return nil
}

// orderRequest is the body for PUT /mail/v4/filters/order.
type orderRequest struct {
	FilterIDs []string `json:"FilterIDs"`
}

// SetFilterOrder makes the filters run in the order of ids.
func (c *Client) SetFilterOrder(ids []string) error {
	resp, err := c.do(http.MethodPut, "/mail/v4/filters/order", orderRequest{FilterIDs: ids})
	if err == nil {
		err = readResponse(resp, nil)
	}
	if err != nil {
		return fmt.Errorf("order filters: %w", err)
	}
	return nil
}

// applyFiltersRequest is the body for POST /mail/v4/messages/apply-filters.
type applyFiltersRequest struct {
	SearchContext *string  `json:"SearchContext"`
	Version       *int     `json:"Version"`
	Sieve         *string  `json:"Sieve"`
	AllFilters    int      `json:"AllFilters"`
	FilterIDs     []string `json:"FilterIDs"`
	AllowList     int      `json:"AllowList"`
	BlockList     int      `json:"BlockList"`
	SpamList      int      `json:"SpamList"`
}

// ApplyFilters starts the filters with the given IDs on the mail already in
// the mailbox, in every folder. all also sets AllFilters, for "every filter".
// Proton works through it in the background.
func (c *Client) ApplyFilters(ids []string, all bool) error {
	body := applyFiltersRequest{FilterIDs: ids}
	if all {
		body.AllFilters = 1
	}
	resp, err := c.do(http.MethodPost, "/mail/v4/messages/apply-filters", body)
	if err != nil {
		return fmt.Errorf("apply filters: %w", err)
	}
	if err := readResponse(resp, nil); err != nil {
		return fmt.Errorf("apply filters: %w", err)
	}
	return nil
}

// validateSieveRequest is the body for PUT /mail/v4/filters/check.
type validateSieveRequest struct {
	Sieve   string `json:"Sieve"`
	Version int    `json:"Version"`
}

// validateSieveResponse holds any issues returned by the check endpoint.
type validateSieveResponse struct {
	Code   int          `json:"Code"`
	Issues []sieveIssue `json:"Issues"`
}

// sieveIssue accepts both a flat line number and the editor annotation shape
// used by Proton's web client, where From.Line counts from zero.
type sieveIssue struct {
	LineNumber int    `json:"LineNumber"`
	Message    string `json:"Message"`
	From       *struct {
		Line int `json:"Line"`
	} `json:"From"`
}

func (i sieveIssue) String() string {
	line := i.LineNumber
	if line == 0 && i.From != nil {
		line = i.From.Line + 1
	}
	message := cleanText(i.Message, false)
	if line > 0 {
		return fmt.Sprintf("line %d: %s", line, message)
	}
	return message
}

// ValidateSieve checks the syntax of a sieve script without persisting it.
func (c *Client) ValidateSieve(sieve string) error {
	body := validateSieveRequest{Sieve: sieve, Version: SieveVersion2}
	resp, err := c.do(http.MethodPut, "/mail/v4/filters/check", body)
	if err != nil {
		return fmt.Errorf("validate sieve: %w", err)
	}
	var out validateSieveResponse
	if err := readResponse(resp, &out); err != nil {
		return fmt.Errorf("validate sieve: %w", err)
	}
	if len(out.Issues) > 0 {
		msgs := make([]string, len(out.Issues))
		for i, issue := range out.Issues {
			msgs[i] = issue.String()
		}
		return fmt.Errorf("invalid sieve: %s", strings.Join(msgs, "; "))
	}
	return nil
}
