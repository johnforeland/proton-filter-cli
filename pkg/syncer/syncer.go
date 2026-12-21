package syncer

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/johnforeland/proton-filter-cli/pkg/api"
)

// Action describes what the syncer will do for a given filter.
type Action string

const (
	ActionCreate Action = "create"
	ActionUpdate Action = "update"
	ActionDelete Action = "delete"
	ActionSkip   Action = "skip"
	// ActionUnmanaged marks a server filter with no local file that was left
	// alone because Options.Delete is off.
	ActionUnmanaged Action = "unmanaged"
	// ActionLocalOnly marks a local filter that isn't on the server and was
	// not created, because Options.UpdateOnly or NoCreate is on.
	ActionLocalOnly Action = "local-only"
	// ActionHeld marks a filter whose script differs but was not updated,
	// because Options.NoUpdate is on.
	ActionHeld Action = "held"
)

// ErrNothingToKeep is returned when deleting is on but there are no local
// filters, which would wipe every filter on the server.
var ErrNothingToKeep = errors.New("refusing to delete every filter on the server: no local .sieve files found")

// Options controls a Sync call.
type Options struct {
	// DryRun plans changes without applying them.
	DryRun bool
	// Delete removes server filters that have no local file.
	Delete bool
	// UpdateOnly changes only filters that exist on both sides: nothing is
	// created, and nothing is deleted even with Delete.
	UpdateOnly bool
	// NoCreate leaves local filters that aren't on the server uncreated.
	NoCreate bool
	// NoUpdate leaves filters whose script differs as they are.
	NoUpdate bool
	// AllowEmpty lets Delete run with no local filters, which deletes every
	// filter on the server. Without it, that is refused with ErrNothingToKeep.
	AllowEmpty bool
}

// Change records a single filter operation, planned or applied.
type Change struct {
	Action Action
	Name   string
	// ID is the server-side filter ID. It is empty for creates that are
	// planned or failed.
	ID string
	// Remote is the server's script before the change, for updates and
	// deletes; Local is the local script, for creates and updates.
	Remote, Local string
	// Status is the server filter's status, which an update keeps.
	Status int
	// Err is set if applying the change failed.
	Err error
}

// Result holds the complete outcome of a Sync call.
type Result struct {
	// Changes lists creates, updates and skips by name, followed by deletes
	// and unmanaged filters by name. Deletes are applied before the rest.
	Changes []Change
	Errors  []error
}

// FilterClient is the interface used by Sync to interact with the Proton API.
// Defining it here (rather than importing *api.Client directly) keeps the sync
// logic independent of HTTP concerns and easy to mock in tests.
type FilterClient interface {
	ListFilters() ([]api.Filter, error)
	ValidateSieve(sieve string) error
	CreateFilter(name, sieve string) (*api.Filter, error)
	UpdateFilter(id, name, sieve string, status int) (*api.Filter, error)
	DeleteFilter(id string) error
}

// Sync reconciles local sieve files with the server state.
//
// local maps filter name → sieve script content. The filter name is the
// filename without the ".sieve" extension.
//
// Server filters without a local file are deleted only if opts.Delete is set.
//
// Every new or changed script is checked by the server before anything is
// changed, also during dry runs. Sync returns an error, having changed nothing,
// if a script is invalid or if two server filters share a name. Failures while
// applying changes are collected in the Result instead.
func Sync(local map[string]string, client FilterClient, opts Options) (*Result, error) {
	if opts.wipes(local) {
		return nil, ErrNothingToKeep
	}
	remote, err := client.ListFilters()
	if err != nil {
		return nil, fmt.Errorf("listing remote filters: %w", err)
	}
	result, err := Prepare(local, remote, client, opts)
	if err != nil || opts.DryRun {
		return result, err
	}
	Apply(result, client)
	return result, nil
}

// wipes reports whether these options would delete every server filter
// without having been told that is wanted.
func (o Options) wipes(local map[string]string) bool {
	return o.Delete && !o.UpdateOnly && !o.AllowEmpty && len(local) == 0
}

// Prepare works out what Sync would do to the server filters in remote,
// which the caller has listed, and has the server check the scripts. Nothing
// is changed: pass the result to Apply to make exactly these changes.
func Prepare(local map[string]string, remote []api.Filter, client FilterClient, opts Options) (*Result, error) {
	if opts.wipes(local) {
		return nil, ErrNothingToKeep
	}
	remoteByName := make(map[string]api.Filter, len(remote))
	for _, f := range remote {
		if _, exists := remoteByName[f.Name]; exists {
			return nil, fmt.Errorf("two server filters are named %q: rename or remove one in Proton Mail", f.Name)
		}
		remoteByName[f.Name] = f
	}
	changes, err := plan(local, remoteByName, client, opts)
	if err != nil {
		return nil, err
	}
	return &Result{Changes: changes}, nil
}

// Apply makes the changes in r, without listing the server again. A change
// that fails is recorded in it and the rest go on.
func Apply(r *Result, client FilterClient) {
	// Deletes go first, so they free room before anything is created: Proton's
	// free plan allows one active filter, and renaming a file with Delete
	// is a create plus a delete.
	for _, deletes := range []bool{true, false} {
		for i := range r.Changes {
			c := &r.Changes[i]
			if (c.Action == ActionDelete) != deletes {
				continue
			}
			if err := apply(c, client); err != nil {
				c.Err = err
				r.Errors = append(r.Errors, fmt.Errorf("%s %q: %w", c.Action, c.Name, err))
			}
		}
	}
}

// Only is the result with the kinds of change that aren't wanted left out.
func (r *Result) Only(create, update, del bool) *Result {
	out := &Result{}
	for _, c := range r.Changes {
		if c.Action == ActionCreate && !create || c.Action == ActionUpdate && !update || c.Action == ActionDelete && !del {
			continue
		}
		out.Changes = append(out.Changes, c)
	}
	return out
}

// Plan is the creates, updates and deletes of the result.
func (r *Result) Plan() *Plan {
	p := &Plan{}
	for _, c := range r.Changes {
		it := Item{c.Name, c.Local, c.Remote}
		switch c.Action {
		case ActionCreate:
			p.Creates = append(p.Creates, it)
		case ActionUpdate:
			p.Updates = append(p.Updates, it)
		case ActionDelete:
			p.Deletes = append(p.Deletes, it)
		}
	}
	return p
}

// plan works out the changes in a stable order and checks the scripts they need.
func plan(local map[string]string, remote map[string]api.Filter, client FilterClient, opts Options) ([]Change, error) {
	var (
		changes []Change
		invalid []error
	)
	for _, name := range slices.Sorted(maps.Keys(local)) {
		f, exists := remote[name]
		if exists && strings.TrimSpace(local[name]) == strings.TrimSpace(f.Sieve) {
			changes = append(changes, Change{Action: ActionSkip, Name: name, ID: f.ID})
			continue
		}
		if exists && opts.NoUpdate {
			changes = append(changes, Change{Action: ActionHeld, Name: name, ID: f.ID, Remote: f.Sieve, Local: local[name]})
			continue
		}
		if !exists && (opts.UpdateOnly || opts.NoCreate) {
			changes = append(changes, Change{Action: ActionLocalOnly, Name: name, Local: local[name]})
			continue
		}
		if err := client.ValidateSieve(local[name]); err != nil {
			invalid = append(invalid, fmt.Errorf("check %q: %w", name, err))
		}
		action := ActionCreate
		if exists {
			action = ActionUpdate
		}
		changes = append(changes, Change{Action: action, Name: name, ID: f.ID, Status: f.Status, Remote: f.Sieve, Local: local[name]})
	}
	if len(invalid) > 0 {
		return nil, errors.Join(invalid...)
	}

	action := ActionUnmanaged
	if opts.Delete && !opts.UpdateOnly {
		action = ActionDelete
	}
	for _, name := range slices.Sorted(maps.Keys(remote)) {
		if _, exists := local[name]; !exists {
			changes = append(changes, Change{Action: action, Name: name, ID: remote[name].ID, Remote: remote[name].Sieve})
		}
	}
	return changes, nil
}

func apply(c *Change, client FilterClient) error {
	switch c.Action {
	case ActionCreate:
		created, err := client.CreateFilter(c.Name, c.Local)
		if err != nil {
			return err
		}
		c.ID = created.ID
	case ActionUpdate:
		_, err := client.UpdateFilter(c.ID, c.Name, c.Local, c.Status)
		return err
	case ActionDelete:
		return client.DeleteFilter(c.ID)
	}
	return nil
}
