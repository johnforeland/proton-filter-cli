package syncer

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/johnforeland/proton-filter-cli/pkg/api"
)

func TestPlanToLocal_AndApply(t *testing.T) {
	remote := map[string]api.Filter{
		"new": {Name: "new", Sieve: "keep;"},
		"chg": {Name: "chg", Sieve: "stop;"},
		"eq":  {Name: "eq", Sieve: "keep;"},
	}
	local := map[string]string{"chg": "keep;", "eq": "keep;\n", "gone": "stop;"}
	p, err := PlanToLocal(local, remote)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Creates) != 1 || p.Creates[0].Name != "new" || len(p.Updates) != 1 || p.Updates[0].Name != "chg" ||
		len(p.Deletes) != 1 || p.Deletes[0].Name != "gone" {
		t.Fatalf("plan = %+v", p)
	}
	if got := p.Only(true, false, false); len(got.Updates) != 0 || len(got.Creates) != 1 {
		t.Errorf("Only = %+v", got)
	}

	dir := filepath.Join(t.TempDir(), "filters")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for n, s := range local {
		if err := os.WriteFile(filepath.Join(dir, n+".sieve"), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	res, err := ApplyToLocal(dir, p)
	if err != nil || len(res.Errors) != 0 || res.Created != 1 || res.Updated != 1 || res.Deleted != 1 {
		t.Fatalf("result = %+v, %v", res, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "chg.sieve")); string(b) != "stop;\n" {
		t.Errorf("chg = %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "gone.sieve")); err == nil {
		t.Error("gone.sieve was not deleted")
	}
}

func TestPlanToLocal_RefusesUnsafeNames(t *testing.T) {
	if _, err := PlanToLocal(nil, map[string]api.Filter{"../x": {Name: "../x"}}); err == nil {
		t.Error("an unsafe name was accepted")
	}
}

func TestApplyToLocal_CaseOnlyRename(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "spam.sieve"), []byte("keep;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := PlanToLocal(map[string]string{"spam": "keep;\n"}, map[string]api.Filter{"Spam": {Name: "Spam", Sieve: "keep;"}})
	if err != nil {
		t.Fatal(err)
	}
	res, err := ApplyToLocal(dir, p)
	if err != nil || len(res.Errors) != 0 {
		t.Fatalf("result = %+v, %v", res, err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "Spam.sieve")); err != nil || string(b) != "keep;\n" {
		t.Errorf("Spam.sieve = %q, %v", b, err)
	}
}

func TestApplyToLocal_CreateNeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.sieve")
	if err := os.WriteFile(file, []byte("mine;"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := ApplyToLocal(dir, &Plan{Creates: []Item{{Name: "a", Source: "keep;"}}})
	if err != nil || len(res.Errors) != 1 || res.Created != 0 {
		t.Fatalf("result = %+v, %v", res, err)
	}
	if b, _ := os.ReadFile(file); string(b) != "mine;" {
		t.Errorf("file = %q", b)
	}
}

func TestPlanToLocal_IgnoresLineEndings(t *testing.T) {
	p, err := PlanToLocal(map[string]string{"a": "a;\r\nb;\r\n"}, map[string]api.Filter{"a": {Name: "a", Sieve: "a;\nb;"}})
	if err != nil || !p.Empty() {
		t.Errorf("plan = %+v, %v; want nothing to change", p, err)
	}
}

func TestApplyToProton_DeletesFirstAndKeepsStatus(t *testing.T) {
	remote := map[string]api.Filter{"old": {ID: "1", Name: "old"}, "chg": {ID: "2", Name: "chg", Status: 0}}
	mc := &mockClient{}
	res := ApplyToProton(&Plan{
		Creates: []Item{{Name: "new", Source: "keep;"}},
		Updates: []Item{{Name: "chg", Source: "stop;"}},
		Deletes: []Item{{Name: "old"}, {Name: "gone"}},
	}, remote, mc)
	if res.Created != 1 || res.Updated != 1 || res.Deleted != 1 || len(res.Errors) != 1 {
		t.Fatalf("result = %+v", res)
	}
	if want := []string{"delete 1", "create new"}; !slices.Equal(mc.calls, want) {
		t.Errorf("calls = %v, want %v", mc.calls, want)
	}
	if !slices.Equal(mc.updatedIDs, []string{"2"}) || !slices.Equal(mc.updatedStatus, []int{0}) {
		t.Errorf("updated %v with status %v", mc.updatedIDs, mc.updatedStatus)
	}
}
