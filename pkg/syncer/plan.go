package syncer

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/johnforeland/proton-filter-cli/v2/pkg/api"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/sieve"
)

// Item is one filter a sync would change. Source is the script being
// copied, Dest the one it replaces.
type Item struct {
	Name, Source, Dest string
	// Status is StatusEnable or StatusDisable when the change switches the
	// filter on or off, or creates it switched off.
	Status string
}

// The ways a change switches a filter.
const (
	StatusEnable  = "enable"
	StatusDisable = "disable"
)

// Plan is what a sync in one direction would do, whichever side changes.
type Plan struct {
	Creates, Updates, Deletes []Item
	// Order is the order the changed side gets, or nil when it stays.
	Order []string
}

// Empty reports whether the plan changes nothing.
func (p *Plan) Empty() bool {
	return len(p.Creates)+len(p.Updates)+len(p.Deletes) == 0 && p.Order == nil
}

// Only is the plan with the kinds of change that aren't wanted left out.
func (p *Plan) Only(create, update, del bool) *Plan {
	q := &Plan{Order: p.Order}
	if create {
		q.Creates = p.Creates
	}
	if update {
		q.Updates = p.Updates
	}
	if del {
		q.Deletes = p.Deletes
	}
	return q
}

// PlanToProton plans changing Proton to match local. It uses Sync, so Proton
// also checks every new or changed script; nothing is changed.
func PlanToProton(local map[string]string, client FilterClient) (*Plan, error) {
	result, err := Sync(local, client, Options{DryRun: true, Delete: true, AllowEmpty: true})
	if err != nil {
		return nil, err
	}
	return result.Plan(), nil
}

// PlanToLocal plans changing the local files to match Proton. It fails if a
// filter's name can't be a file name.
func PlanToLocal(local map[string]string, remote map[string]api.Filter) (*Plan, error) {
	p := &Plan{}
	folded := map[string]string{}
	for _, n := range slices.Sorted(maps.Keys(remote)) {
		if _, err := sieve.FileName(n); err != nil {
			return nil, err
		}
		if other, ok := folded[strings.ToLower(n)]; ok {
			return nil, fmt.Errorf("filter names %q and %q differ only in case, so they can't both be files; rename one in Proton Mail", other, n)
		}
		folded[strings.ToLower(n)] = n
		script, exists := local[n]
		switch {
		case !exists:
			p.Creates = append(p.Creates, Item{Name: n, Source: remote[n].Sieve})
		case !sieve.Same(script, remote[n].Sieve):
			p.Updates = append(p.Updates, Item{Name: n, Source: remote[n].Sieve, Dest: script})
		}
	}
	for _, n := range slices.Sorted(maps.Keys(local)) {
		if _, ok := remote[n]; !ok {
			p.Deletes = append(p.Deletes, Item{Name: n, Dest: local[n]})
		}
	}
	return p, nil
}

// LocalResult counts what ApplyToLocal did, and what went wrong.
type LocalResult struct {
	Created, Updated, Deleted int
	Errors                    []error
	// Failed is the names of the filters whose change didn't happen.
	Failed []string
}

// ApplyToLocal makes the plan's changes in dir, creating it if needed,
// deletes first: on a file system that ignores case, renaming "spam" to "Spam"
// would otherwise delete the new file. A create never overwrites a file. A
// change that fails is recorded and the rest go on.
func ApplyToLocal(dir string, p *Plan) (*LocalResult, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	res := &LocalResult{}
	update := func(it Item) error {
		if it.Status != "" && sieve.Same(it.Source, it.Dest) {
			return nil // only its status changes, which filters.json holds
		}
		return sieve.WriteFile(dir, it.Name, it.Source)
	}
	create := func(it Item) error { return sieve.CreateFile(dir, it.Name, it.Source) }
	run := func(items []Item, do func(Item) error, done *int) {
		for _, it := range items {
			if err := do(it); err != nil {
				res.Errors = append(res.Errors, err)
				res.Failed = append(res.Failed, it.Name)
				continue
			}
			*done++
		}
	}
	run(p.Deletes, func(it Item) error { return os.Remove(filepath.Join(dir, it.Name+".sieve")) }, &res.Deleted)
	run(p.Creates, create, &res.Created)
	run(p.Updates, update, &res.Updated)
	return res, nil
}

// PlanToLocalState is PlanToLocal with the local filters.json: state is what
// the folder has now, nil for no file. It also returns the state to save,
// made from Proton's order and status. Status counts as an update and order
// as its own kind of change, so each can be left out.
func PlanToLocalState(local map[string]string, remote map[string]api.Filter, state *sieve.State, create, update, del, order bool) (*Plan, *sieve.State, error) {
	all, err := PlanToLocal(local, remote)
	if err != nil {
		return nil, nil, err
	}
	// Filters whose script is the same but whose status isn't are updates too.
	for _, n := range slices.Sorted(maps.Keys(remote)) {
		script, exists := local[n]
		if exists && sieve.Same(script, remote[n].Sieve) && state.IsDisabled(n) != (remote[n].Status == api.StatusDisabled) {
			all.Updates = append(all.Updates, Item{Name: n, Source: remote[n].Sieve, Dest: script})
		}
	}
	slices.SortFunc(all.Updates, func(a, b Item) int { return cmp.Compare(a.Name, b.Name) })
	p := all.Only(create, update, del)

	next := state.Clone()
	after := map[string]bool{}
	for n := range local {
		after[n] = true
	}
	for _, it := range p.Deletes {
		delete(after, it.Name)
		next.Remove(it.Name)
	}
	follow := func(items []Item, created bool) {
		for i, it := range items {
			off := remote[it.Name].Status == api.StatusDisabled
			if off != state.IsDisabled(it.Name) {
				items[i].Status = StatusEnable
				if off {
					items[i].Status = StatusDisable
				}
			}
			next.SetDisabled(it.Name, off)
			if created {
				after[it.Name] = true
			}
		}
	}
	follow(p.Creates, true)
	follow(p.Updates, false)

	if order {
		var names []string
		for _, f := range InOrder(slices.Collect(maps.Values(remote))) {
			if after[f.Name] {
				names = append(names, f.Name)
			}
		}
		// Filters only kept locally stay at the end.
		for _, n := range state.Sort(slices.Sorted(maps.Keys(after))) {
			if _, ok := remote[n]; !ok {
				names = append(names, n)
			}
		}
		if !slices.Equal(names, next.Order) {
			next.Order, p.Order = names, names
		}
	}
	return p, next, nil
}
