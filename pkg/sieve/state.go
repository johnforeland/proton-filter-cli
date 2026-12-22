package sieve

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// StateFile is the optional file in the filters folder holding what a .sieve
// file can't: the order the filters run in, and which are disabled.
const StateFile = "filters.json"

// State is the content of StateFile. A nil *State means there is no file, and
// its methods that only read say so: nothing is disabled, nothing is ordered.
type State struct {
	// Order is the names in the order they run. Filters not listed go last.
	Order []string `json:"order,omitempty"`
	// Disabled is the names of the filters that are switched off.
	Disabled []string `json:"disabled,omitempty"`
}

// LoadState reads dir's StateFile. It returns nil when there is none.
func LoadState(dir string) (*State, error) {
	path := filepath.Join(dir, StateFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading %q: %w", path, err)
	}
	s := &State{}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields() // a misspelt key would otherwise do nothing
	if err := dec.Decode(s); err != nil {
		return nil, fmt.Errorf("reading %q: %w", path, err)
	}
	return s, nil
}

// Save writes the state to dir's StateFile.
func (s *State) Save(dir string) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, StateFile), append(data, '\n'), 0o644)
}

// IsDisabled reports whether the filter is listed as disabled.
func (s *State) IsDisabled(name string) bool {
	return s != nil && slices.Contains(s.Disabled, name)
}

// Sort returns names in the order they should run: the listed ones first, as
// listed, then the rest as they came.
func (s *State) Sort(names []string) []string {
	out := make([]string, 0, len(names))
	if s != nil {
		for _, n := range s.Order {
			if slices.Contains(names, n) && !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	for _, n := range names {
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// Clone is a copy that can be changed; of a nil state, an empty one.
func (s *State) Clone() *State {
	if s == nil {
		return &State{}
	}
	return &State{Order: slices.Clone(s.Order), Disabled: slices.Clone(s.Disabled)}
}

// Equal reports whether two states say the same. No file equals an empty one.
func (s *State) Equal(o *State) bool {
	a, b := s.Clone(), o.Clone()
	slices.Sort(a.Disabled)
	slices.Sort(b.Disabled)
	return slices.Equal(a.Order, b.Order) && slices.Equal(a.Disabled, b.Disabled)
}

// SetDisabled lists or unlists a filter as disabled.
func (s *State) SetDisabled(name string, disabled bool) {
	switch has := slices.Contains(s.Disabled, name); {
	case disabled && !has:
		s.Disabled = append(s.Disabled, name)
		slices.Sort(s.Disabled)
	case !disabled && has:
		s.Disabled = slices.DeleteFunc(s.Disabled, func(n string) bool { return n == name })
	}
}

// Remove forgets a filter.
func (s *State) Remove(name string) {
	is := func(n string) bool { return n == name }
	s.Order = slices.DeleteFunc(s.Order, is)
	s.Disabled = slices.DeleteFunc(s.Disabled, is)
}

// Rename keeps a filter's place and status under a new name.
func (s *State) Rename(old, new string) {
	s.Remove(new)
	for _, list := range [][]string{s.Order, s.Disabled} {
		if i := slices.Index(list, old); i >= 0 {
			list[i] = new
		}
	}
	slices.Sort(s.Disabled)
}

// Unknown is the names the state lists that have no script in local.
func (s *State) Unknown(local map[string]string) []string {
	if s == nil {
		return nil
	}
	var out []string
	for _, n := range append(slices.Clone(s.Order), s.Disabled...) {
		if _, ok := local[n]; !ok && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}
