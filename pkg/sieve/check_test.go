package sieve

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheck(t *testing.T) {
	tests := []struct {
		name        string
		script      string
		wantProblem string // "line:col: substring", or "" for none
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
			name:   "spamtest",
			script: "require [\"spamtest\", \"relational\", \"comparator-i;ascii-numeric\"];\nif spamtest :value \"ge\" :comparator \"i;ascii-numeric\" \"5\" { discard; }\n",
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
		{
			name:        "unknown command with include",
			script:      "require \"include\";\nfrobnicate;\n",
			wantProblem: "2:1: unsupported command",
		},
		{
			name:        "missing require with spamtest",
			script:      "require \"spamtest\";\nif spamtest \"5\" {\n  fileinto \"A\";\n}\n",
			wantProblem: "3:3: missing require \"fileinto\"",
		},
		{
			name:        "bad argument with include",
			script:      "require [\"include\", \"fileinto\"];\nfileinto :nope \"A\";\n",
			wantProblem: "2:10: unknown tagged argument",
		},
		{
			name:   "spamtest nested in other tests",
			script: "require \"spamtest\";\nif allof (not SpamTest \"5\", true) { keep; }\n",
		},
		{
			name:        "spamtest without require",
			script:      "if spamtest \"5\" { keep; }\n",
			wantProblem: "1:4: missing require \"spamtest\"",
		},
		{
			name:        "spamtest without a value",
			script:      "require \"spamtest\";\nif spamtest { keep; }\n",
			wantProblem: "2:4: ",
		},
		{
			name:        "spamtest with a list",
			script:      "require \"spamtest\";\nif spamtest [\"1\", \"2\"] { keep; }\n",
			wantProblem: "2:13: ",
		},
		{
			name:        "spamtest :value without relational",
			script:      "require \"spamtest\";\nif spamtest :value \"ge\" \"5\" { keep; }\n",
			wantProblem: "missing require 'relational'",
		},
		{
			name:        "return without require",
			script:      "return;\n",
			wantProblem: "1:1: missing require \"include\"",
		},
		{
			name:        "return with an argument",
			script:      "require \"include\";\nreturn \"x\";\n",
			wantProblem: "2:8: too many arguments",
		},
		{
			name:   "include",
			script: "require \"include\";\ninclude :personal :once :optional \"other\";\ninclude :global \"shared\";\n",
		},
		{
			name:        "include without require",
			script:      "include \"other\";\n",
			wantProblem: "1:1: missing require \"include\"",
		},
		{
			name:        "include without a name",
			script:      "require \"include\";\ninclude :once;\n",
			wantProblem: "2:1: ",
		},
		{
			name:        "include with an unknown tag",
			script:      "require \"include\";\ninclude :twice \"other\";\n",
			wantProblem: "2:9: unknown tagged argument",
		},
		{
			name:   "global",
			script: "require [\"include\", \"variables\"];\nglobal [\"a\", \"b\"];\n",
		},
		{
			name:        "global without variables",
			script:      "require \"include\";\nglobal \"a\";\n",
			wantProblem: "2:1: missing require \"variables\"",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Check("f.sieve", tt.script)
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
