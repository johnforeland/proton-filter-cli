package syncer

import (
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

// LocalResult counts what ApplyToLocal did, and what went wrong.
type LocalResult struct {
	Created, Updated, Deleted int
	Errors                    []error
}

// ApplyToLocal makes the plan's changes in dir, creating it if needed. A
// change that fails is recorded and the rest go on.
func ApplyToLocal(dir string, p *Plan) (*LocalResult, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	res := &LocalResult{}
	write := func(it Item) error {
		file, err := sieve.FileName(it.Name)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, file), []byte(strings.TrimRight(it.Source, "\n")+"\n"), 0o644)
	}
	run := func(items []Item, do func(Item) error, done *int) {
		for _, it := range items {
			if err := do(it); err != nil {
				res.Errors = append(res.Errors, err)
				continue
			}
			*done++
		}
	}
	run(p.Creates, write, &res.Created)
	run(p.Updates, write, &res.Updated)
	run(p.Deletes, func(it Item) error { return os.Remove(filepath.Join(dir, it.Name+".sieve")) }, &res.Deleted)
	return res, nil
}
