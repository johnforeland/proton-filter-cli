package syncer

import (
	"os"
	"path/filepath"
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
