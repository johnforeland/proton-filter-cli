package sieve

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDir_Empty(t *testing.T) {
	dir := t.TempDir()
	filters, err := LoadDir(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(filters) != 0 {
		t.Errorf("expected 0 filters, got %d", len(filters))
	}
}

func TestLoadDir_SingleFile(t *testing.T) {
	dir := t.TempDir()
	script := `require ["fileinto"];
if header :contains "Subject" "invoice" { fileinto "Archive"; }`
	writeFile(t, dir, "archive-invoices.sieve", script)

	filters, err := LoadDir(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(filters) != 1 {
		t.Errorf("expected 1 filter, got %d", len(filters))
	}
	if filters["archive-invoices"] != script {
		t.Errorf("unexpected content: %q", filters["archive-invoices"])
	}
}

func TestLoadDir_MultipleFiles(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "filter-a.sieve", "# filter a")
	writeFile(t, dir, "filter-b.sieve", "# filter b")
	writeFile(t, dir, "filter-c.sieve", "# filter c")

	filters, err := LoadDir(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(filters) != 3 {
		t.Errorf("expected 3 filters, got %d", len(filters))
	}
	for _, name := range []string{"filter-a", "filter-b", "filter-c"} {
		if _, ok := filters[name]; !ok {
			t.Errorf("expected filter %q to be present", name)
		}
	}
}

func TestLoadDir_IgnoresNonSieveFiles(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "my-filter.sieve", "# sieve")
	writeFile(t, dir, "README.md", "# readme")
	writeFile(t, dir, "notes.txt", "notes")

	filters, err := LoadDir(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(filters) != 1 {
		t.Errorf("expected 1 filter, got %d", len(filters))
	}
	if _, ok := filters["my-filter"]; !ok {
		t.Error("expected my-filter to be loaded")
	}
}

func TestLoadDir_IgnoresSubdirectories(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "top-level.sieve", "# top")
	subDir := filepath.Join(dir, "subdir")
	if err := os.Mkdir(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, subDir, "nested.sieve", "# nested")

	filters, err := LoadDir(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(filters) != 1 {
		t.Errorf("expected 1 filter (top-level only), got %d", len(filters))
	}
}

func TestLoadDir_MissingDirectory(t *testing.T) {
	_, err := LoadDir("/nonexistent/path/that/does/not/exist")
	if err == nil {
		t.Error("expected error for missing directory")
	}
}

func TestLoadDir_FilterNameStripsExtension(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "my.filter.sieve", "# content")

	filters, err := LoadDir(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := filters["my.filter"]; !ok {
		t.Error("expected filter name to be 'my.filter' (only trailing .sieve stripped)")
	}
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
