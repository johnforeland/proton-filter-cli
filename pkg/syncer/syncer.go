package syncer

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/johnforeland/proton-filter-cli/v2/pkg/api"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/sieve"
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
	// State, when set, is the local filters.json: filters are made enabled or
	// disabled as it says, and put in its order. The client must then be a
	// StateClient.
	State *sieve.State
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
	// Status is the server filter's status before the change, and Want the one
	// it should have after. They differ only with Options.State; a new filter
	// has Want alone.
	Status, Want int
	// Err is set if applying the change failed.
	Err error
}

// Result holds the complete outcome of a Sync call.
type Result struct {
	// KeepOrder leaves the server's order alone when the changes are applied.
	KeepOrder bool
	// current is the server's filters in the order they ran, and state the
	// order they should run in.
	current []api.Filter
	state   *sieve.State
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

// StateClient is a FilterClient that can also set status and order, which
// Options.State needs.
type StateClient interface {
	FilterClient
	CreateFilterWithStatus(name, sieve string, status int) (*api.Filter, error)
	SetFilterEnabled(id string, enabled bool) error
	SetFilterOrder(ids []string) error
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
	if _, ok := client.(StateClient); opts.State != nil && !ok {
		return nil, errors.New("this client can't set the status and order that Options.State asks for")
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
	return &Result{Changes: changes, current: InOrder(remote), state: opts.State}, nil
}

// InOrder is the filters in the order they run.
func InOrder(filters []api.Filter) []api.Filter {
	out := slices.Clone(filters)
	slices.SortFunc(out, func(a, b api.Filter) int {
		return cmp.Or(cmp.Compare(a.Priority, b.Priority), cmp.Compare(a.Name, b.Name))
	})
	return out
}

// Apply makes the changes in r, without listing the server again. A change
// that fails is recorded in it and the rest go on. The order is set last,
// when new filters have their IDs.
func Apply(r *Result, client FilterClient) {
	// Deletes and then disables go first, so they free room before anything is
	// created or enabled: Proton's free plan allows one active filter, and
	// renaming a file with Delete is a create plus a delete.
	pass := func(c Change) int {
		switch {
		case c.Action == ActionDelete:
			return 0
		case c.Action == ActionUpdate && c.Want != c.Status && c.Want == api.StatusDisabled:
			return 1
		}
		return 2
	}
	reorder := r.Order() != nil
	for p := range 3 {
		for i := range r.Changes {
			c := &r.Changes[i]
			if pass(*c) != p {
				continue
			}
			if err := apply(c, client); err != nil {
				c.Err = err
				r.Errors = append(r.Errors, fmt.Errorf("%s %q: %w", c.Action, c.Name, err))
			}
		}
	}
	if !reorder {
		return
	}
	// Order leaves out what failed: a filter that wasn't created has no ID.
	ids := map[string]string{}
	for _, f := range r.current {
		ids[f.Name] = f.ID
	}
	for _, c := range r.Changes {
		if c.Action == ActionCreate && c.Err == nil {
			ids[c.Name] = c.ID
		}
	}
	var order []string
	for _, n := range r.state.Sort(r.names()) {
		order = append(order, ids[n])
	}
	if c, ok := client.(StateClient); ok {
		if err := c.SetFilterOrder(order); err != nil {
			r.Errors = append(r.Errors, err)
		}
	}
}

// names is the server's filters as the changes leave them, in the order the
// server has them: new ones go last.
func (r *Result) names() []string {
	gone := map[string]bool{}
	var created []string
	for _, c := range r.Changes {
		switch {
		case c.Action == ActionDelete && c.Err == nil:
			gone[c.Name] = true
		case c.Action == ActionCreate && c.Err == nil:
			created = append(created, c.Name)
		}
	}
	var out []string
	for _, f := range r.current {
		if !gone[f.Name] {
			out = append(out, f.Name)
		}
	}
	return append(out, created...)
}

// Order is the order applying r would put the filters in, or nil when it
// leaves the server's order as it is.
func (r *Result) Order() []string {
	if r.KeepOrder || r.state == nil || len(r.state.Order) == 0 {
		return nil
	}
	now := r.names()
	if want := r.state.Sort(now); !slices.Equal(now, want) {
		return want
	}
	return nil
}

// Only is the result with the kinds of change that aren't wanted left out.
// Status counts as an update; see KeepOrder for the order.
func (r *Result) Only(create, update, del bool) *Result {
	out := &Result{KeepOrder: r.KeepOrder, current: r.current, state: r.state}
	for _, c := range r.Changes {
		if c.Action == ActionCreate && !create || c.Action == ActionUpdate && !update || c.Action == ActionDelete && !del {
			continue
		}
		out.Changes = append(out.Changes, c)
	}
	return out
}

// Plan is the creates, updates, deletes and order of the result.
func (r *Result) Plan() *Plan {
	p := &Plan{Order: r.Order()}
	for _, c := range r.Changes {
		it := Item{Name: c.Name, Source: c.Local, Dest: c.Remote}
		switch c.Action {
		case ActionCreate:
			if c.Want == api.StatusDisabled && r.state != nil {
				it.Status = StatusDisable
			}
			p.Creates = append(p.Creates, it)
		case ActionUpdate:
			it.Status = statusChange(c.Status, c.Want)
			p.Updates = append(p.Updates, it)
		case ActionDelete:
			p.Deletes = append(p.Deletes, it)
		}
	}
	return p
}

func statusChange(from, to int) string {
	switch {
	case from == to:
		return ""
	case to == api.StatusDisabled:
		return StatusDisable
	}
	return StatusEnable
}

// plan works out the changes in a stable order and checks the scripts they need.
func plan(local map[string]string, remote map[string]api.Filter, client FilterClient, opts Options) ([]Change, error) {
	var (
		changes []Change
		invalid []error
	)
	for _, name := range slices.Sorted(maps.Keys(local)) {
		f, exists := remote[name]
		// Without a state a filter keeps its status, and a new one is enabled.
		want := api.StatusEnabled
		switch {
		case opts.State.IsDisabled(name):
			want = api.StatusDisabled
		case exists && opts.State == nil:
			want = f.Status
		}
		sameScript := exists && sieve.Same(local[name], f.Sieve)
		if sameScript && want == f.Status {
			changes = append(changes, Change{Action: ActionSkip, Name: name, ID: f.ID})
			continue
		}
		if exists && opts.NoUpdate {
			changes = append(changes, Change{Action: ActionHeld, Name: name, ID: f.ID, Status: f.Status, Want: want, Remote: f.Sieve, Local: local[name]})
			continue
		}
		if !exists && (opts.UpdateOnly || opts.NoCreate) {
			changes = append(changes, Change{Action: ActionLocalOnly, Name: name, Local: local[name]})
			continue
		}
		if !sameScript {
			if err := client.ValidateSieve(local[name]); err != nil {
				invalid = append(invalid, fmt.Errorf("check %q: %w", name, err))
			}
		}
		action := ActionCreate
		if exists {
			action = ActionUpdate
		}
		changes = append(changes, Change{Action: action, Name: name, ID: f.ID, Status: f.Status, Want: want, Remote: f.Sieve, Local: local[name]})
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
		var created *api.Filter
		var err error
		if sc, ok := client.(StateClient); ok && c.Want == api.StatusDisabled {
			created, err = sc.CreateFilterWithStatus(c.Name, c.Local, c.Want)
		} else {
			created, err = client.CreateFilter(c.Name, c.Local)
		}
		if err != nil {
			return err
		}
		c.ID = created.ID
		if c.Want == api.StatusDisabled {
			return keepStatus(client, created, c.ID, c.Want)
		}
	case ActionUpdate:
		if !sieve.Same(c.Local, c.Remote) {
			updated, err := client.UpdateFilter(c.ID, c.Name, c.Local, c.Status)
			if err != nil {
				return err
			}
			// The status may be changing too, so what the server answers
			// with is what counts.
			return keepStatus(client, updated, c.ID, c.Want)
		}
		if sc, ok := client.(StateClient); ok && c.Want != c.Status {
			return sc.SetFilterEnabled(c.ID, c.Want == api.StatusEnabled)
		}
	case ActionDelete:
		return client.DeleteFilter(c.ID)
	}
	return nil
}

// keepStatus switches a filter just written back to the status wanted: Proton
// turns a disabled filter on when it is updated, whatever status is sent.
// written is the server's answer to the write.
func keepStatus(client FilterClient, written *api.Filter, id string, want int) error {
	c, ok := client.(interface {
		SetFilterEnabled(id string, enabled bool) error
	})
	if !ok || written == nil || written.Status == want {
		return nil
	}
	return c.SetFilterEnabled(id, want == api.StatusEnabled)
}
