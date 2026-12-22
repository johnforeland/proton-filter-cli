package backup

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWrite_SavesScriptsAndEventAndPrunes(t *testing.T) {
	base := t.TempDir()
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	var first string
	for i := 0; i < 3; i++ {
		dir := Dir(base, "proton", at.Add(time.Duration(i)*time.Second))
		if i == 0 {
			first = dir
		}
		ev := Event{Event: "sync", Side: "proton", Changes: []Change{NewChange("a", "update", "x", "y")}}
		if _, err := Write(dir, 2, map[string]string{"a": "keep;", "../bad": "stop;"}, nil, ev, at); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(first); err == nil {
		t.Error("the oldest backup was kept")
	}
	entries, _ := os.ReadDir(filepath.Join(base, "proton"))
	if len(entries) != 2 {
		t.Fatalf("kept %d backups, want 2", len(entries))
	}
	dir := filepath.Join(base, "proton", entries[1].Name())
	if b, _ := os.ReadFile(filepath.Join(dir, "a.sieve")); string(b) != "keep;" {
		t.Errorf("a.sieve = %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "..%2Fbad.sieve")); err != nil {
		t.Errorf("an unsafe name wasn't escaped: %v", err)
	}
	var ev Event
	data, _ := os.ReadFile(filepath.Join(dir, "event.json"))
	if err := json.Unmarshal(data, &ev); err != nil || ev.Time != "2026-01-02T03:04:05Z" || len(ev.Changes) != 1 {
		t.Errorf("event = %+v, %v", ev, err)
	}
}

func TestDir_IsUTC(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("x", 3600))
	if got, want := Dir("/b", "local", at), "/b/local/20260102T020405Z"; got != want {
		t.Errorf("Dir = %q, want %q", got, want)
	}
}

func TestList_NewestFirstAndLoad(t *testing.T) {
	base := t.TempDir()
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for i, side := range []string{"proton", "local", "proton"} {
		when := at.Add(time.Duration(i) * time.Hour)
		ev := Event{Event: "sync", Side: side, Changes: []Change{NewChange("a", "update", "x", "y")}}
		if _, err := Write(Dir(base, side, when), 5, map[string]string{"a": "keep;", "../odd": "stop;"}, nil, ev, when); err != nil {
			t.Fatal(err)
		}
	}
	// A folder that isn't a backup, and one with no event.json.
	_ = os.MkdirAll(filepath.Join(base, "proton", "notes"), 0o700)
	_ = os.MkdirAll(filepath.Join(base, "local", "20250101T000000Z"), 0o700)

	got, err := List(base, "local", "proton", "missing")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range got {
		names = append(names, e.Side+" "+e.Name)
	}
	want := []string{"proton 20260102T050405Z", "local 20260102T040405Z", "proton 20260102T030405Z", "local 20250101T000000Z"}
	if !slices.Equal(names, want) {
		t.Errorf("List = %v, want %v", names, want)
	}
	if got[0].Event.Event != "sync" || got[3].Event.Event != "" {
		t.Errorf("events = %q and %q", got[0].Event.Event, got[3].Event.Event)
	}
	scripts, err := Load(got[0].Dir)
	if err != nil || scripts["a"] != "keep;" || scripts["../odd"] != "stop;" || len(scripts) != 2 {
		t.Errorf("Load = %q, %v; want a and ../odd back under their own names", scripts, err)
	}
}

func TestWrite_LeavesOtherFoldersAlone(t *testing.T) {
	base := t.TempDir()
	others := []string{"1-my-project", "notes", "20260101T000000Z-old"}
	for _, n := range others {
		if err := os.MkdirAll(filepath.Join(base, "local", n), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 2 {
		at := time.Date(2026, 1, 2, 3, 4, i, 0, time.UTC)
		if _, err := Write(Dir(base, "local", at), 1, nil, nil, Event{}, at); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range others {
		if _, err := os.Stat(filepath.Join(base, "local", n)); err != nil {
			t.Errorf("%s was removed: %v", n, err)
		}
	}
}

func TestWrite_SameSecondKeepsBoth(t *testing.T) {
	base := t.TempDir()
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, script := range []string{"first", "second", "third", "fourth"} {
		if _, err := Write(Dir(base, "local", at), 2, map[string]string{"a": script}, nil, Event{}, at); err != nil {
			t.Fatal(err)
		}
	}
	got, err := List(base, "local")
	if err != nil || len(got) != 2 {
		t.Fatalf("List = %+v, %v; want the two newest", got, err)
	}
	for i, want := range []string{"fourth", "third"} {
		if b, _ := os.ReadFile(filepath.Join(got[i].Dir, "a.sieve")); string(b) != want {
			t.Errorf("backup %d = %q, want %q", i, b, want)
		}
	}
}

// Names that differ only in case are one file on macOS and Windows.
func TestWrite_NamesDifferingInCaseAreAllKept(t *testing.T) {
	base := t.TempDir()
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	scripts := map[string]string{"Spam": "keep;", "spam": "stop;", "spam~2": "discard;"}
	dir, err := Write(Dir(base, "proton", at), 5, scripts, nil, Event{}, at)
	if err != nil {
		t.Fatal(err)
	}
	var ev Event
	data, _ := os.ReadFile(filepath.Join(dir, "event.json"))
	if err := json.Unmarshal(data, &ev); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.sieve"))
	got := map[string]string{}
	folded := map[string]bool{}
	for _, f := range files {
		file := filepath.Base(f)
		folded[strings.ToLower(file)] = true
		name, renamed := ev.Files[file]
		if !renamed {
			name = strings.TrimSuffix(file, ".sieve")
		}
		b, _ := os.ReadFile(f)
		got[name] = string(b)
	}
	if !maps.Equal(got, scripts) || len(folded) != len(scripts) {
		t.Errorf("backup holds %q in %v, want %q", got, files, scripts)
	}
}
