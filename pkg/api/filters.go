package api

import (
	"fmt"
	"net/http"
	"net/url"
)

const (
	// SieveVersion2 enables the full set of supported Sieve extensions.
	SieveVersion2 = 2
	// StatusEnabled marks a filter as active.
	StatusEnabled = 1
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
	return out.Filters, nil
}

// CreateFilter creates a new enabled sieve filter with the given name and script.
func (c *Client) CreateFilter(name, sieve string) (*Filter, error) {
	body := filterWriteRequest{
		Name:    name,
		Status:  StatusEnabled,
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
func (c *Client) UpdateFilter(id, name, sieve string) (*Filter, error) {
	body := filterWriteRequest{
		Name:    name,
		Status:  StatusEnabled,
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

// validateSieveRequest is the body for PUT /mail/v4/filters/check.
type validateSieveRequest struct {
	Sieve   string `json:"Sieve"`
	Version int    `json:"Version"`
}

// validateSieveResponse holds any issues returned by the check endpoint.
type validateSieveResponse struct {
	Code   int `json:"Code"`
	Issues []struct {
		Type       string `json:"Type"`
		LineNumber int    `json:"LineNumber"`
		Message    string `json:"Message"`
	} `json:"Issues"`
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
		first := out.Issues[0]
		return fmt.Errorf("sieve syntax error at line %d: %s (%s)", first.LineNumber, first.Message, first.Type)
	}
	return nil
}
