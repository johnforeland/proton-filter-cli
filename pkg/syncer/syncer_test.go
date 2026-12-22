package syncer

import (
	"errors"
	"fmt"
	"testing"

	"github.com/johnforeland/proton-filter-cli/v2/pkg/api"
)

// mockClient is a test double for FilterClient.
type mockClient struct {
	filters       []api.Filter
	listErr       error
	createErr     error
	updateErr     error
	deleteErr     error
	createdNames  []string
	updatedIDs    []string
	deletedIDs    []string
	nextCreatedID string
	invalid       map[string]bool // scripts that ValidateSieve rejects
	updatedStatus []int
	calls         []string // "create <name>" and "delete <id>", in order
}

func (m *mockClient) ValidateSieve(sieve string) error {
	if m.invalid[sieve] {
		return errors.New("line 1: unknown command")
	}
	return nil
}

func (m *mockClient) ListFilters() ([]api.Filter, error) {
	if m.listErr != nil {
		return nil, m.listErr
	}
	return m.filters, nil
}

func (m *mockClient) CreateFilter(name, sieve string) (*api.Filter, error) {
	if m.createErr != nil {
		return nil, m.createErr
	}
	m.createdNames = append(m.createdNames, name)
	m.calls = append(m.calls, "create "+name)
	id := m.nextCreatedID
	if id == "" {
		id = "created-" + name
	}
	return &api.Filter{ID: id, Name: name, Sieve: sieve}, nil
}

func (m *mockClient) UpdateFilter(id, name, sieve string, status int) (*api.Filter, error) {
	if m.updateErr != nil {
		return nil, m.updateErr
	}
	m.updatedIDs = append(m.updatedIDs, id)
	m.updatedStatus = append(m.updatedStatus, status)
	return &api.Filter{ID: id, Name: name, Sieve: sieve}, nil
}

func (m *mockClient) DeleteFilter(id string) error {
	if m.deleteErr != nil {
		return m.deleteErr
	}
	m.deletedIDs = append(m.deletedIDs, id)
	m.calls = append(m.calls, "delete "+id)
	return nil
}

// A rename with --delete must free the old filter's slot before creating the
// new one: Proton's free plan allows one active filter.
func TestSync_DeletesBeforeCreating(t *testing.T) {
	mc := &mockClient{filters: []api.Filter{{ID: "1", Name: "old", Sieve: "keep;"}}}
	result, err := Sync(map[string]string{"new": "keep;"}, mc, Options{Delete: true})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"delete 1", "create new"}; fmt.Sprint(mc.calls) != fmt.Sprint(want) {
		t.Errorf("calls = %v, want %v", mc.calls, want)
	}
	if len(result.Changes) != 2 || result.Changes[0].Action != ActionCreate || result.Changes[1].Action != ActionDelete {
		t.Errorf("changes = %+v, want the create listed before the delete", result.Changes)
	}
}

// ---- Test cases ----

func TestSync_Create(t *testing.T) {
	mc := &mockClient{
		filters: []api.Filter{}, // nothing on server
	}
	local := map[string]string{
		"new-filter": `require ["fileinto"];`,
	}

	result, err := Sync(local, mc, Options{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	if len(mc.createdNames) != 1 || mc.createdNames[0] != "new-filter" {
		t.Errorf("expected create of new-filter, got %v", mc.createdNames)
	}
	if !hasChange(result.Changes, ActionCreate, "new-filter") {
		t.Errorf("expected create change for new-filter, got %v", result.Changes)
	}
}

func TestSync_Update(t *testing.T) {
	mc := &mockClient{
		filters: []api.Filter{
			{ID: "srv-1", Name: "existing-filter", Sieve: "# old content"},
		},
	}
	local := map[string]string{
		"existing-filter": "# new content",
	}

	result, err := Sync(local, mc, Options{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	if len(mc.updatedIDs) != 1 || mc.updatedIDs[0] != "srv-1" {
		t.Errorf("expected update of srv-1, got %v", mc.updatedIDs)
	}
	if !hasChange(result.Changes, ActionUpdate, "existing-filter") {
		t.Errorf("expected update change for existing-filter, got %v", result.Changes)
	}
}

func TestSync_Delete(t *testing.T) {
	mc := &mockClient{
		filters: []api.Filter{
			{ID: "srv-del", Name: "removed-filter", Sieve: "# some sieve"},
		},
	}
	local := map[string]string{"other": "# other"}

	result, err := Sync(local, mc, Options{Delete: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	if len(mc.deletedIDs) != 1 || mc.deletedIDs[0] != "srv-del" {
		t.Errorf("expected delete of srv-del, got %v", mc.deletedIDs)
	}
	if !hasChange(result.Changes, ActionDelete, "removed-filter") {
		t.Errorf("expected delete change for removed-filter, got %v", result.Changes)
	}
}

func TestSync_Skip(t *testing.T) {
	sieve := `require ["fileinto"];`
	mc := &mockClient{
		filters: []api.Filter{
			{ID: "srv-skip", Name: "unchanged-filter", Sieve: sieve},
		},
	}
	local := map[string]string{
		"unchanged-filter": sieve,
	}

	result, err := Sync(local, mc, Options{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	if len(mc.createdNames) != 0 || len(mc.updatedIDs) != 0 || len(mc.deletedIDs) != 0 {
		t.Errorf("expected no mutations for unchanged filter")
	}
	if !hasChange(result.Changes, ActionSkip, "unchanged-filter") {
		t.Errorf("expected skip change, got %v", result.Changes)
	}
}

func TestSync_WhitespaceTrimmedForComparison(t *testing.T) {
	// Filters differing only in surrounding whitespace should be skipped.
	mc := &mockClient{
		filters: []api.Filter{
			{ID: "srv-ws", Name: "ws-filter", Sieve: "  # sieve  \n"},
		},
	}
	local := map[string]string{
		"ws-filter": "# sieve",
	}

	result, err := Sync(local, mc, Options{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(mc.updatedIDs) != 0 {
		t.Errorf("expected no update for whitespace-only diff, got updates: %v", mc.updatedIDs)
	}
	if !hasChange(result.Changes, ActionSkip, "ws-filter") {
		t.Errorf("expected skip, got %v", result.Changes)
	}
}

func TestSync_DryRun_NoMutations(t *testing.T) {
	mc := &mockClient{
		filters: []api.Filter{
			{ID: "srv-1", Name: "keep", Sieve: "# old"},
			{ID: "srv-2", Name: "delete-me", Sieve: "# sieve"},
		},
	}
	local := map[string]string{
		"keep":      "# new content",
		"new-thing": "# new sieve",
	}

	result, err := Sync(local, mc, Options{DryRun: true, Delete: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	// No actual mutations should have been made.
	if len(mc.createdNames) != 0 || len(mc.updatedIDs) != 0 || len(mc.deletedIDs) != 0 {
		t.Errorf("dry run must not mutate: created=%v updated=%v deleted=%v",
			mc.createdNames, mc.updatedIDs, mc.deletedIDs)
	}
	// But changes should still be planned.
	if !hasChange(result.Changes, ActionUpdate, "keep") {
		t.Errorf("expected update change for 'keep'")
	}
	if !hasChange(result.Changes, ActionCreate, "new-thing") {
		t.Errorf("expected create change for 'new-thing'")
	}
	if !hasChange(result.Changes, ActionDelete, "delete-me") {
		t.Errorf("expected delete change for 'delete-me'")
	}
}

func TestSync_ListFiltersError(t *testing.T) {
	mc := &mockClient{
		listErr: errors.New("network error"),
	}
	_, err := Sync(map[string]string{}, mc, Options{})
	if err == nil {
		t.Error("expected error when ListFilters fails")
	}
}

func TestSync_CreateError_CollectedNotFatal(t *testing.T) {
	mc := &mockClient{
		filters:   []api.Filter{},
		createErr: errors.New("quota exceeded"),
	}
	local := map[string]string{
		"filter-a": "# a",
		"filter-b": "# b",
	}

	result, err := Sync(local, mc, Options{})
	if err != nil {
		t.Fatalf("Sync itself should not return an error; errors go into Result: %v", err)
	}
	if len(result.Errors) != 2 {
		t.Errorf("expected 2 collected errors, got %d: %v", len(result.Errors), result.Errors)
	}
}

func TestSync_UpdateError_CollectedNotFatal(t *testing.T) {
	mc := &mockClient{
		filters: []api.Filter{
			{ID: "srv-1", Name: "my-filter", Sieve: "# old"},
		},
		updateErr: errors.New("server error"),
	}
	local := map[string]string{
		"my-filter": "# new",
	}

	result, err := Sync(local, mc, Options{})
	if err != nil {
		t.Fatalf("unexpected fatal error: %v", err)
	}
	if len(result.Errors) != 1 {
		t.Errorf("expected 1 collected error, got %d", len(result.Errors))
	}
}

func TestSync_DeleteError_CollectedNotFatal(t *testing.T) {
	mc := &mockClient{
		filters: []api.Filter{
			{ID: "srv-gone", Name: "stale", Sieve: "# old"},
		},
		deleteErr: errors.New("permission denied"),
	}

	result, err := Sync(map[string]string{"other": "# other"}, mc, Options{Delete: true})
	if err != nil {
		t.Fatalf("unexpected fatal error: %v", err)
	}
	if len(result.Errors) != 1 {
		t.Errorf("expected 1 collected error, got %d", len(result.Errors))
	}
}

func TestSync_MixedOperations(t *testing.T) {
	mc := &mockClient{
		filters: []api.Filter{
			{ID: "keep-id", Name: "keep", Sieve: "# same"},
			{ID: "upd-id", Name: "update-me", Sieve: "# old"},
			{ID: "del-id", Name: "delete-me", Sieve: "# bye"},
		},
	}
	local := map[string]string{
		"keep":      "# same",
		"update-me": "# new",
		"new-one":   "# fresh",
	}

	result, err := Sync(local, mc, Options{Delete: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}

	checkAction := func(action Action, name string) {
		t.Helper()
		if !hasChange(result.Changes, action, name) {
			t.Errorf("expected %s for %q, changes: %v", action, name, result.Changes)
		}
	}

	checkAction(ActionSkip, "keep")
	checkAction(ActionUpdate, "update-me")
	checkAction(ActionCreate, "new-one")
	checkAction(ActionDelete, "delete-me")

	if len(mc.updatedIDs) != 1 || mc.updatedIDs[0] != "upd-id" {
		t.Errorf("expected update of upd-id, got %v", mc.updatedIDs)
	}
	if len(mc.deletedIDs) != 1 || mc.deletedIDs[0] != "del-id" {
		t.Errorf("expected delete of del-id, got %v", mc.deletedIDs)
	}
	if len(mc.createdNames) != 1 || mc.createdNames[0] != "new-one" {
		t.Errorf("expected create of new-one, got %v", mc.createdNames)
	}
}

// ---- helpers ----

func hasChange(changes []Change, action Action, name string) bool {
	for _, c := range changes {
		if c.Action == action && c.Name == name {
			return true
		}
	}
	return false
}

// Ensure mockClient satisfies the interface at compile time.
var _ FilterClient = (*mockClient)(nil)

// Ensure errors are collected for multiple failures.
func TestSync_MultipleErrors(t *testing.T) {
	mc := &mockClient{
		filters: []api.Filter{
			{ID: "id1", Name: "existing", Sieve: "# old"},
		},
		updateErr: fmt.Errorf("update failed"),
	}
	local := map[string]string{
		"existing": "# new",
	}

	result, err := Sync(local, mc, Options{})
	if err != nil {
		t.Fatalf("unexpected fatal error: %v", err)
	}
	if len(result.Errors) == 0 {
		t.Error("expected collected errors, got none")
	}
}

func TestSync_KeepsServerOnlyFiltersByDefault(t *testing.T) {
	mc := &mockClient{filters: []api.Filter{{ID: "1", Name: "made-in-ui"}}}
	result, err := Sync(map[string]string{}, mc, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(mc.deletedIDs) != 0 {
		t.Errorf("deleted %v", mc.deletedIDs)
	}
	if !hasChange(result.Changes, ActionUnmanaged, "made-in-ui") {
		t.Errorf("expected an unmanaged filter, got %v", result.Changes)
	}
}

func TestSync_DeleteRefusesEmptyLocal(t *testing.T) {
	mc := &mockClient{filters: []api.Filter{{ID: "1", Name: "a"}}}
	if _, err := Sync(nil, mc, Options{Delete: true}); !errors.Is(err, ErrNothingToKeep) {
		t.Errorf("error = %v, want ErrNothingToKeep", err)
	}
	if len(mc.deletedIDs) != 0 {
		t.Errorf("deleted %v", mc.deletedIDs)
	}
}

func TestSync_DuplicateServerNames(t *testing.T) {
	mc := &mockClient{filters: []api.Filter{{ID: "1", Name: "a"}, {ID: "2", Name: "a"}}}
	if _, err := Sync(map[string]string{"a": "# new", "b": "# b"}, mc, Options{}); err == nil {
		t.Error("expected an error")
	}
	if len(mc.createdNames)+len(mc.updatedIDs) != 0 {
		t.Error("changed filters despite the error")
	}
}

func TestSync_KeepsStatusOnUpdate(t *testing.T) {
	for _, status := range []int{0, 1} {
		mc := &mockClient{filters: []api.Filter{{ID: "1", Name: "a", Status: status, Sieve: "# old"}}}
		if _, err := Sync(map[string]string{"a": "# new"}, mc, Options{}); err != nil {
			t.Fatal(err)
		}
		if len(mc.updatedStatus) != 1 || mc.updatedStatus[0] != status {
			t.Errorf("updated status = %v, want [%d]", mc.updatedStatus, status)
		}
	}
}

func TestSync_InvalidScriptStopsEverything(t *testing.T) {
	for _, dryRun := range []bool{false, true} {
		mc := &mockClient{
			filters: []api.Filter{{ID: "1", Name: "gone"}},
			invalid: map[string]bool{"bad": true},
		}
		local := map[string]string{"a": "good", "b": "bad"}
		if _, err := Sync(local, mc, Options{DryRun: dryRun, Delete: true}); err == nil {
			t.Error("expected an error")
		}
		if len(mc.createdNames)+len(mc.deletedIDs) != 0 {
			t.Error("changed filters despite an invalid script")
		}
	}
}

func TestSync_MarksFailedChanges(t *testing.T) {
	mc := &mockClient{createErr: errors.New("quota exceeded")}
	result, err := Sync(map[string]string{"a": "# a"}, mc, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Changes) != 1 || result.Changes[0].Err == nil {
		t.Errorf("failure not marked: %+v", result.Changes)
	}
}

func TestSync_StableOrder(t *testing.T) {
	mc := &mockClient{filters: []api.Filter{{ID: "1", Name: "z"}, {ID: "2", Name: "y"}}}
	result, err := Sync(map[string]string{"c": "", "a": "", "b": ""}, mc, Options{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	var got string
	for _, c := range result.Changes {
		got += c.Name
	}
	if got != "abcyz" {
		t.Errorf("order = %q, want %q", got, "abcyz")
	}
}

func TestSync_UpdateOnly(t *testing.T) {
	mc := &mockClient{filters: []api.Filter{
		{ID: "1", Name: "both", Sieve: "keep;"},
		{ID: "2", Name: "remote", Sieve: "keep;"},
	}}
	local := map[string]string{"both": "stop;", "local": "stop;"}
	result, err := Sync(local, mc, Options{UpdateOnly: true, Delete: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(mc.createdNames) != 0 || len(mc.deletedIDs) != 0 || fmt.Sprint(mc.updatedIDs) != "[1]" {
		t.Errorf("created %v, deleted %v, updated %v; want only filter 1 updated", mc.createdNames, mc.deletedIDs, mc.updatedIDs)
	}
	got := map[string]Action{}
	for _, c := range result.Changes {
		got[c.Name] = c.Action
	}
	want := map[string]Action{"both": ActionUpdate, "local": ActionLocalOnly, "remote": ActionUnmanaged}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("changes = %v, want %v", got, want)
	}
	for _, c := range result.Changes {
		if c.Name == "both" && (c.Local != "stop;" || c.Remote != "keep;") {
			t.Errorf("update carries local %q, remote %q", c.Local, c.Remote)
		}
	}
	// With no local files, update-only deletes nothing, so it isn't refused.
	if _, err := Sync(map[string]string{}, mc, Options{UpdateOnly: true, Delete: true, DryRun: true}); err != nil {
		t.Errorf("empty local, update only: %v", err)
	}
}

func TestSync_NoCreateNoUpdate(t *testing.T) {
	mc := &mockClient{filters: []api.Filter{
		{ID: "1", Name: "both", Sieve: "keep;"},
		{ID: "2", Name: "remote", Sieve: "keep;"},
	}}
	local := map[string]string{"both": "stop;", "local": "stop;"}
	result, err := Sync(local, mc, Options{NoCreate: true, NoUpdate: true, Delete: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(mc.createdNames) != 0 || len(mc.updatedIDs) != 0 || fmt.Sprint(mc.deletedIDs) != "[2]" {
		t.Errorf("created %v, updated %v, deleted %v; want only filter 2 deleted", mc.createdNames, mc.updatedIDs, mc.deletedIDs)
	}
	got := map[string]Action{}
	for _, c := range result.Changes {
		got[c.Name] = c.Action
	}
	want := map[string]Action{"both": ActionHeld, "local": ActionLocalOnly, "remote": ActionDelete}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("changes = %v, want %v", got, want)
	}
}

func TestSync_AllowEmpty(t *testing.T) {
	mc := &mockClient{filters: []api.Filter{{ID: "1", Name: "a", Sieve: "keep;"}, {ID: "2", Name: "b", Sieve: "keep;"}}}
	if _, err := Sync(map[string]string{}, mc, Options{Delete: true}); !errors.Is(err, ErrNothingToKeep) {
		t.Fatalf("default: err = %v, want ErrNothingToKeep", err)
	}
	if len(mc.deletedIDs) != 0 {
		t.Fatalf("refused sync deleted %v", mc.deletedIDs)
	}
	if _, err := Sync(map[string]string{}, mc, Options{Delete: true, AllowEmpty: true}); err != nil {
		t.Fatalf("AllowEmpty: %v", err)
	}
	if fmt.Sprint(mc.deletedIDs) != "[1 2]" && fmt.Sprint(mc.deletedIDs) != "[2 1]" {
		t.Errorf("deleted %v, want both", mc.deletedIDs)
	}
}
