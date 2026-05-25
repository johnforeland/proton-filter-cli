package syncer

import (
	"fmt"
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
)

// Change records a single filter operation, planned or applied.
type Change struct {
	Action Action
	Name   string
	// ID is the server-side filter ID; populated for update, delete, and
	// successfully completed creates.
	ID string
}

// Result holds the complete outcome of a Sync call.
type Result struct {
	Changes []Change
	Errors  []error
}

// FilterClient is the interface used by Sync to interact with the Proton API.
// Defining it here (rather than importing *api.Client directly) keeps the sync
// logic independent of HTTP concerns and easy to mock in tests.
type FilterClient interface {
	ListFilters() ([]api.Filter, error)
	CreateFilter(name, sieve string) (*api.Filter, error)
	UpdateFilter(id, name, sieve string) (*api.Filter, error)
	DeleteFilter(id string) error
}

// Sync reconciles local sieve files with the server state.
//
// local maps filter name → sieve script content. The filter name is the
// filename without the ".sieve" extension.
//
// When dryRun is true, no mutating API calls are made; Result.Changes still
// describes exactly what would be applied.
//
// The server filter list is always fetched, even during dry runs.
func Sync(local map[string]string, client FilterClient, dryRun bool) (*Result, error) {
	remote, err := client.ListFilters()
	if err != nil {
		return nil, fmt.Errorf("listing remote filters: %w", err)
	}

	remoteByName := make(map[string]api.Filter, len(remote))
	for _, f := range remote {
		remoteByName[f.Name] = f
	}

	result := &Result{}

	// Creates and updates.
	for name, localSieve := range local {
		if remoteFilter, exists := remoteByName[name]; exists {
			if strings.TrimSpace(localSieve) == strings.TrimSpace(remoteFilter.Sieve) {
				result.Changes = append(result.Changes, Change{
					Action: ActionSkip,
					Name:   name,
					ID:     remoteFilter.ID,
				})
			} else {
				if !dryRun {
					if _, err := client.UpdateFilter(remoteFilter.ID, name, localSieve); err != nil {
						result.Errors = append(result.Errors, fmt.Errorf("update %q: %w", name, err))
					}
				}
				result.Changes = append(result.Changes, Change{
					Action: ActionUpdate,
					Name:   name,
					ID:     remoteFilter.ID,
				})
			}
		} else {
			var createdID string
			if !dryRun {
				created, err := client.CreateFilter(name, localSieve)
				if err != nil {
					result.Errors = append(result.Errors, fmt.Errorf("create %q: %w", name, err))
				} else {
					createdID = created.ID
				}
			}
			result.Changes = append(result.Changes, Change{
				Action: ActionCreate,
				Name:   name,
				ID:     createdID,
			})
		}
	}

	// Deletes — on server but absent locally.
	for name, remoteFilter := range remoteByName {
		if _, exists := local[name]; !exists {
			if !dryRun {
				if err := client.DeleteFilter(remoteFilter.ID); err != nil {
					result.Errors = append(result.Errors, fmt.Errorf("delete %q: %w", name, err))
				}
			}
			result.Changes = append(result.Changes, Change{
				Action: ActionDelete,
				Name:   name,
				ID:     remoteFilter.ID,
			})
		}
	}

	return result, nil
}
