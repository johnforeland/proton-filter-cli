package cli

import (
	"fmt"
	"os"
	"slices"

	"github.com/johnforeland/proton-filter-cli/v2/internal/backup"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/api"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/sieve"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/syncer"
)

// loadState reads the folder's filters.json, nil if there is none. It is read
// before signing in, so a mistake in it spends no token.
func loadState(dir string) (*sieve.State, bool) {
	state, err := sieve.LoadState(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return nil, false
	}
	return state, true
}

// protonNames is the names of the filters on Proton, in the order they run.
func protonNames(remote map[string]api.Filter) []string {
	var names []string
	for _, f := range syncer.InOrder(filterList(remote)) {
		names = append(names, f.Name)
	}
	return names
}

// protonState is the status and order Proton has now.
func protonState(remote map[string]api.Filter) *sieve.State {
	state := &sieve.State{Order: protonNames(remote)}
	for _, n := range state.Order {
		state.SetDisabled(n, remote[n].Status == api.StatusDisabled)
	}
	return state
}

// statusDiffers reports whether filters.json and Proton disagree about a
// filter on both sides. Without the file they can't.
func (b both) statusDiffers(n string) bool {
	return b.state != nil && b.inLocal(n) && b.inRemote(n) && b.state.IsDisabled(n) != (b.remote[n].Status == api.StatusDisabled)
}

// withStatus notes on a change to side how a copy switches the filter.
func (b both) withStatus(c backup.Change, side string) backup.Change {
	if b.state == nil {
		return c
	}
	from, to := b.inRemote(c.Name) && b.remote[c.Name].Status == api.StatusDisabled, b.state.IsDisabled(c.Name)
	if side == sideLocal {
		from, to = to, from
	}
	switch {
	case from == to:
	case to:
		c.Status = syncer.StatusDisable
	default:
		c.Status = syncer.StatusEnable
	}
	return c
}

// keepFailed puts what next says about the failed filters back to what old
// said: nothing about them changed.
func keepFailed(next, old *sieve.State, failed []string) {
	for _, n := range failed {
		listed := old != nil && slices.Contains(old.Order, n)
		switch {
		case !listed:
			next.Order = slices.DeleteFunc(next.Order, func(o string) bool { return o == n })
		case !slices.Contains(next.Order, n):
			next.Order = append(next.Order, n)
		}
		next.SetDisabled(n, old.IsDisabled(n))
	}
}

// saveState writes filters.json if it says something new. A folder without
// one doesn't get an empty one.
func saveState(dir string, old, next *sieve.State) (saved bool, err error) {
	if next.Equal(old) && (old == nil || slices.Equal(old.Order, next.Order)) {
		return false, nil
	}
	return true, next.Save(dir)
}
