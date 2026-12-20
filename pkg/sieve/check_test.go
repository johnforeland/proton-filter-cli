package sieve

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCheck(t *testing.T) {
	tests := []struct {
		name        string
		script      string
		wantProblem string // "line:col: substring", or "" for none
		wantPartial []string
	}{
		{
			name: "Proton-style filter",
			script: `require ["fileinto", "imap4flags"];
if anyof (address :domain :is "from" "example.com", header :contains "subject" "invoice") {
    fileinto "Receipts";
    addflag "\\Seen";
    stop;
}
`,
		},
		{
			name:   "variables, relational and the numeric comparator",
			script: "require [\"variables\", \"relational\", \"comparator-i;ascii-numeric\"];\nset \"n\" \"5\";\nif string :value \"gt\" :comparator \"i;ascii-numeric\" \"${n}\" \"3\" { keep; }\n",
		},
		{
			name:        "syntax error",
			script:      "if header :contains \"subject\" \"x\" {\n  keep;\n",
			wantProblem: "closing brace",
		},
		{
			name:        "missing require",
			script:      "if true {\n  fileinto \"A\";\n}\n",
			wantProblem: "2:3: missing require \"fileinto\"",
		},
		{
			name:        "unknown command",
			script:      "keep;\nfrobnicate;\n",
			wantProblem: "2:1: unsupported command",
		},
		{
			name:        "extension Proton doesn't support",
			script:      "require [\"fileinto\", \"envelope\"];\nkeep;\n",
			wantProblem: "1:9: extension \"envelope\"",
		},
		{
			name:        "single-string require",
			script:      "require \"body\";\nkeep;\n",
			wantProblem: "1:9: extension \"body\"",
		},
		{
			name:        "spamtest: syntax and extensions only",
			script:      "require [\"spamtest\", \"relational\", \"comparator-i;ascii-numeric\"];\nif spamtest :value \"ge\" :comparator \"i;ascii-numeric\" \"5\" { discard; }\n",
			wantPartial: []string{"spamtest"},
		},
		{
			name: "Proton's generated spam guard: include and return",
			script: `require ["include", "environment", "variables", "relational", "comparator-i;ascii-numeric", "spamtest"];
require ["fileinto", "imap4flags"];
if allof (environment :matches "vnd.proton.spam-threshold" "*", spamtest :value "ge" :comparator "i;ascii-numeric" "${1}") {
    return;
}
if header :contains "subject" "invoice" {
    fileinto "Receipts";
}
`,
			wantPartial: []string{"include", "spamtest"},
		},
		{
			name:        "include with a bad extension still fails",
			script:      "require [\"include\", \"envelope\"];\nkeep;\n",
			wantProblem: "extension \"envelope\"",
		},
		{
			name:        "spamtest with a bad extension still fails",
			script:      "require [\"spamtest\", \"copy\"];\nkeep;\n",
			wantProblem: "extension \"copy\"",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Check("f.sieve", tt.script)
			if !slices.Equal(got.Partial, tt.wantPartial) {
				t.Errorf("partial = %v, want %v", got.Partial, tt.wantPartial)
			}
			if tt.wantProblem == "" {
				if len(got.Problems) > 0 {
					t.Fatalf("problems = %v, want none", got.Problems)
				}
				return
			}
			if len(got.Problems) == 0 {
				t.Fatalf("no problems, want %q", tt.wantProblem)
			}
			if s := got.Problems[0].String(); !strings.HasPrefix(s, "f.sieve:") || !strings.Contains(s, tt.wantProblem) {
				t.Errorf("problem = %q, want it to start with f.sieve: and contain %q", s, tt.wantProblem)
			}
		})
	}
}

func TestCheck_Examples(t *testing.T) {
	paths, _ := filepath.Glob("../../examples/*.sieve")
	if len(paths) == 0 {
		t.Fatal("no examples found")
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := Check(path, string(data)); len(got.Problems) > 0 {
			t.Errorf("%s: %v", path, got.Problems)
		}
	}
}

func TestProblem_String(t *testing.T) {
	if got := (Problem{File: "a.sieve", Line: 3, Col: 7, Message: "m"}).String(); got != "a.sieve:3:7: m" {
		t.Errorf("got %q", got)
	}
	if got := (Problem{File: "a.sieve", Message: "m"}).String(); got != "a.sieve: m" {
		t.Errorf("got %q", got)
	}
}
