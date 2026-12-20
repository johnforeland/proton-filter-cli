package sieve

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	gosieve "github.com/foxcpp/go-sieve"
	"github.com/foxcpp/go-sieve/lexer"
	"github.com/foxcpp/go-sieve/parser"
)

// ProtonExtensions are the Sieve extensions Proton Mail accepts in filters.
// Anything else is rejected, including extensions go-sieve knows but Proton
// doesn't (envelope, body, copy, reject, subaddress...).
var ProtonExtensions = []string{
	"fileinto",
	"imap4flags",
	"environment",
	"variables",
	"relational",
	"comparator-i;ascii-numeric",
	"spamtest",
	"include",
}

// notInGoSieve are Proton extensions go-sieve can't load. A script that
// requires one is checked for syntax and extensions only.
var notInGoSieve = []string{"spamtest", "include"}

// Problem is one error in a script, at a 1-based line and column when known.
type Problem struct {
	File      string
	Line, Col int
	Message   string
}

func (p Problem) String() string {
	if p.Line > 0 {
		return fmt.Sprintf("%s:%d:%d: %s", p.File, p.Line, p.Col, p.Message)
	}
	return fmt.Sprintf("%s: %s", p.File, p.Message)
}

// Result is the outcome of checking one script.
type Result struct {
	Problems []Problem
	// Partial is set when the script requires an extension go-sieve can't
	// load (spamtest, include), so only syntax and extensions were checked.
	Partial []string
}

// Check validates one script offline, with no network: it parses it,
// accepts only Proton's extensions, and loads it in go-sieve's interpreter
// unless it needs an extension go-sieve doesn't have. file labels the
// problems. go-sieve accepts some invalid scripts, so Proton's own check is
// still the final word.
func Check(file, script string) Result {
	opts := gosieve.DefaultOptions()
	opts.Lexer.Filename = file

	toks, err := lexer.Lex(strings.NewReader(script), &opts.Lexer)
	if err != nil {
		return Result{Problems: []Problem{problem(file, err)}}
	}
	cmds, err := parser.Parse(lexer.NewStream(toks), &opts.Parser)
	if err != nil {
		return Result{Problems: []Problem{problem(file, err)}}
	}

	var result Result
	for _, req := range requires(cmds) {
		switch {
		case !slices.Contains(ProtonExtensions, req.name):
			result.Problems = append(result.Problems, Problem{File: file, Line: req.line, Col: req.col,
				Message: fmt.Sprintf("extension %q is not supported by Proton Mail", req.name)})
		case slices.Contains(notInGoSieve, req.name) && !slices.Contains(result.Partial, req.name):
			result.Partial = append(result.Partial, req.name)
		}
	}
	if len(result.Problems) > 0 {
		result.Partial = nil
		return result
	}
	if len(result.Partial) > 0 {
		return result
	}

	if _, err := gosieve.Load(strings.NewReader(script), opts); err != nil {
		result.Problems = append(result.Problems, problem(file, err))
	}
	return result
}

type require struct {
	name      string
	line, col int
}

// requires lists every extension named by a require command, anywhere.
func requires(cmds []parser.Cmd) []require {
	var out []require
	for _, cmd := range cmds {
		if cmd.Id == "require" {
			for _, arg := range cmd.Args {
				line, col := arg.LineCol()
				switch a := arg.(type) {
				case parser.StringArg:
					out = append(out, require{a.Value, line, col})
				case parser.StringListArg:
					for _, v := range a.Value {
						out = append(out, require{v, line, col})
					}
				}
			}
		}
		out = append(out, requires(cmd.Block)...)
	}
	return out
}

// position finds go-sieve's "line:col: " inside an error message, which may
// be wrapped in context such as "LoadCmd if: LoadCmd fileinto: 2:3: ...".
var position = regexp.MustCompile(`(?:^|: )(\d+):(\d+): (.*)$`)

// loaderPrefix is go-sieve's internal context, such as "LoadBlock: ".
var loaderPrefix = regexp.MustCompile(`^(Load\w+(?: \w+)?: )+`)

// missingRequire matches go-sieve's message, which lacks a closing quote.
var missingRequire = regexp.MustCompile(`^missing require '([^']+)$`)

func cleanMessage(msg string) string {
	msg = loaderPrefix.ReplaceAllString(msg, "")
	return missingRequire.ReplaceAllString(msg, `missing require "$1"`)
}

func problem(file string, err error) Problem {
	msg := err.Error()
	if m := position.FindStringSubmatch(msg); m != nil {
		line, _ := strconv.Atoi(m[1])
		col, _ := strconv.Atoi(m[2])
		return Problem{File: file, Line: line, Col: col, Message: cleanMessage(m[3])}
	}
	return Problem{File: file, Message: cleanMessage(msg)}
}
