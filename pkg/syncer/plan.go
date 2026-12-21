package syncer

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/johnforeland/proton-filter-cli/pkg/api"
	"github.com/johnforeland/proton-filter-cli/pkg/sieve"
)

// Item is one filter a sync would change. Source is the script being
// copied, Dest the one it replaces.
type Item struct {
	Name, Source, Dest string
}

// Plan is what a sync in one direction would do, whichever side changes.
type Plan struct {
	Creates, Updates, Deletes []Item
}

// Empty reports whether the plan changes nothing.
func (p *Plan) Empty() bool {
	return len(p.Creates)+len(p.Updates)+len(p.Deletes) == 0
}

// Only is the plan with the kinds of change that aren't wanted left out.
func (p *Plan) Only(create, update, del bool) *Plan {
	q := &Plan{}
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
	p := &Plan{}
	for _, c := range result.Changes {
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
	return p, nil
}

// PlanToLocal plans changing the local files to match Proton. It fails if a
// filter's name can't be a file name.
func PlanToLocal(local map[string]string, remote map[string]api.Filter) (*Plan, error) {
	p := &Plan{}
	for _, n := range slices.Sorted(maps.Keys(remote)) {
		if _, err := sieve.FileName(n); err != nil {
			return nil, err
		}
		script, exists := local[n]
		switch {
		case !exists:
			p.Creates = append(p.Creates, Item{n, remote[n].Sieve, ""})
		case !sieve.Same(script, remote[n].Sieve):
			p.Updates = append(p.Updates, Item{n, remote[n].Sieve, script})
		}
	}
	for _, n := range slices.Sorted(maps.Keys(local)) {
		if _, ok := remote[n]; !ok {
			p.Deletes = append(p.Deletes, Item{n, "", local[n]})
		}
	}
	return p, nil
}

// ApplyResult counts what ApplyToProton or ApplyToLocal did, and what went
// wrong.
type ApplyResult struct {
	Created, Updated, Deleted int
	Errors                    []error
}

// LocalResult is the old name of ApplyResult.
type LocalResult = ApplyResult

// run makes one kind of change to each item. A change that fails is recorded
// and the rest go on.
func (r *ApplyResult) run(action Action, items []Item, do func(Item) error, done *int) {
	for _, it := range items {
		if err := do(it); err != nil {
			r.Errors = append(r.Errors, fmt.Errorf("%s %q: %w", action, it.Name, err))
			continue
		}
		*done++
	}
}

// ApplyToProton makes exactly the plan's changes on Proton, deletes first.
// remote is the listing the plan was made from: it gives each filter's ID and
// status. Nothing is listed or planned again, so check the scripts first
// (PlanToProton does).
func ApplyToProton(p *Plan, remote map[string]api.Filter, client FilterClient) *ApplyResult {
	res := &ApplyResult{}
	do := func(action Action) func(Item) error {
		return func(it Item) error {
			f, exists := remote[it.Name]
			if !exists && action != ActionCreate {
				return errors.New("no such filter on the server")
			}
			return apply(&Change{Action: action, Name: it.Name, ID: f.ID}, it.Source, f, client)
		}
	}
	res.run(ActionDelete, p.Deletes, do(ActionDelete), &res.Deleted)
	res.run(ActionCreate, p.Creates, do(ActionCreate), &res.Created)
	res.run(ActionUpdate, p.Updates, do(ActionUpdate), &res.Updated)
	return res
}

// ApplyToLocal makes the plan's changes in dir, creating it if needed,
// deletes first: on a file system that ignores case, renaming "spam" to "Spam"
// would otherwise delete the new file. A create never overwrites a file.
func ApplyToLocal(dir string, p *Plan) (*ApplyResult, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	res := &ApplyResult{}
	write := func(flag int) func(Item) error {
		return func(it Item) error {
			file, err := sieve.FileName(it.Name)
			if err != nil {
				return err
			}
			f, err := os.OpenFile(filepath.Join(dir, file), os.O_WRONLY|os.O_CREATE|flag, 0o644)
			if err != nil {
				return err
			}
			_, err = f.WriteString(strings.TrimRight(it.Source, "\n") + "\n")
			return errors.Join(err, f.Close())
		}
	}
	remove := func(it Item) error { return os.Remove(filepath.Join(dir, it.Name+".sieve")) }
	res.run(ActionDelete, p.Deletes, remove, &res.Deleted)
	res.run(ActionCreate, p.Creates, write(os.O_EXCL), &res.Created)
	res.run(ActionUpdate, p.Updates, write(os.O_TRUNC), &res.Updated)
	return res, nil
}
