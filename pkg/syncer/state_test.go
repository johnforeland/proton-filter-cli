package syncer

import (
	"fmt"
	"slices"
	"testing"

	"github.com/johnforeland/proton-filter-cli/v2/pkg/api"
	"github.com/johnforeland/proton-filter-cli/v2/pkg/sieve"
)

// stateClient records the writes made to it.
type stateClient struct {
	remote []api.Filter
	calls  []string
}

func (c *stateClient) ListFilters() ([]api.Filter, error) { return c.remote, nil }
func (c *stateClient) ValidateSieve(string) error         { return nil }
func (c *stateClient) CreateFilter(name, sieve string) (*api.Filter, error) {
	return c.CreateFilterWithStatus(name, sieve, api.StatusEnabled)
}
func (c *stateClient) CreateFilterWithStatus(name, _ string, status int) (*api.Filter, error) {
	c.calls = append(c.calls, fmt.Sprintf("create %s %d", name, status))
	return &api.Filter{ID: "id-" + name}, nil
}
func (c *stateClient) UpdateFilter(id, _, _ string, _ int) (*api.Filter, error) {
	c.calls = append(c.calls, "update "+id)
	return &api.Filter{ID: id, Status: api.StatusEnabled}, nil // as Proton does
}
func (c *stateClient) DeleteFilter(id string) error {
	c.calls = append(c.calls, "delete "+id)
	return nil
}
func (c *stateClient) SetFilterEnabled(id string, on bool) error {
	c.calls = append(c.calls, fmt.Sprintf("enabled %s %v", id, on))
	return nil
}
func (c *stateClient) SetFilterOrder(ids []string) error {
	c.calls = append(c.calls, fmt.Sprintf("order %v", ids))
	return nil
}

func server() *stateClient {
	return &stateClient{remote: []api.Filter{
		{ID: "id-a", Name: "a", Status: 1, Priority: 1, Sieve: "keep;"},
		{ID: "id-b", Name: "b", Status: 0, Priority: 2, Sieve: "keep;"},
		{ID: "id-gone", Name: "gone", Status: 1, Priority: 3, Sieve: "keep;"},
	}}
}

var localScripts = map[string]string{"a": "keep;", "b": "keep;", "new": "stop;"}

func TestSync_State(t *testing.T) {
	c := server()
	_, err := Sync(localScripts, c, Options{Delete: true, State: &sieve.State{Order: []string{"new", "b"}, Disabled: []string{"a", "new"}}})
	if err != nil {
		t.Fatal(err)
	}
	// The delete and the disable free room first; the order goes last.
	want := []string{"delete id-gone", "enabled id-a false", "enabled id-b true", "create new 0", "order [id-new id-b id-a]"}
	if !slices.Equal(c.calls, want) {
		t.Errorf("calls = %q, want %q", c.calls, want)
	}
}

func TestSync_WithoutStateLeavesStatusAndOrder(t *testing.T) {
	c := server()
	if _, err := Sync(localScripts, c, Options{}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"create new 1"}; !slices.Equal(c.calls, want) {
		t.Errorf("calls = %q, want %q", c.calls, want)
	}
}

// Proton turns a disabled filter on when its script is updated.
func TestSync_UpdateKeepsADisabledFilterOff(t *testing.T) {
	for name, state := range map[string]*sieve.State{"no file": nil, "file": {Disabled: []string{"b"}}} {
		c := server()
		if _, err := Sync(map[string]string{"b": "stop;"}, c, Options{State: state}); err != nil {
			t.Fatal(err)
		}
		if want := []string{"update id-b", "enabled id-b false"}; !slices.Equal(c.calls, want) {
			t.Errorf("%s: calls = %q, want %q", name, c.calls, want)
		}
	}
}

func TestPlanToLocalState(t *testing.T) {
	remote := map[string]api.Filter{}
	for _, f := range server().remote {
		remote[f.Name] = f
	}
	local := map[string]string{"a": "keep;", "b": "keep;", "gone": "keep;"}

	// No file yet: b's status is a change, and the file gets Proton's order.
	p, next, err := PlanToLocalState(local, remote, nil, true, true, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Updates) != 1 || p.Updates[0].Name != "b" || p.Updates[0].Status != StatusDisable {
		t.Errorf("updates = %+v", p.Updates)
	}
	want := &sieve.State{Order: []string{"a", "b", "gone"}, Disabled: []string{"b"}}
	if !next.Equal(want) || !slices.Equal(p.Order, want.Order) {
		t.Errorf("state = %+v, order = %v", next, p.Order)
	}

	// The file it saved leaves nothing to do.
	p, _, err = PlanToLocalState(local, remote, next, true, true, true, true)
	if err != nil || !p.Empty() {
		t.Errorf("second plan = %+v, %v", p, err)
	}

	// Left out, status and order stay as they were.
	_, next, err = PlanToLocalState(local, remote, nil, true, false, true, false)
	if err != nil || !next.Equal(nil) {
		t.Errorf("state = %+v, %v; want nothing", next, err)
	}
}
