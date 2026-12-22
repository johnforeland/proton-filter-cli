package sieve

import (
	"slices"
	"strings"

	"github.com/foxcpp/go-sieve/lexer"
	"github.com/foxcpp/go-sieve/parser"
)

// adapter rewrites a parsed script into one go-sieve can load, checking what it
// takes out. Positions are kept, so go-sieve's errors point into the source.
type adapter struct{ required map[string]bool }

func (a adapter) need(pos lexer.Position, ext string) error {
	if !a.required[ext] {
		return lexer.ErrorAt(pos, "missing require %q", ext)
	}
	return nil
}

func (a adapter) commands(cmds []parser.Cmd) ([]parser.Cmd, error) {
	if cmds == nil {
		return nil, nil // no block, unlike an empty one
	}
	out := []parser.Cmd{}
	for _, cmd := range cmds {
		var err error
		switch strings.ToLower(cmd.Id) {
		case "require":
			var ok bool
			if cmd, ok = withoutNotInGoSieve(cmd); !ok {
				continue
			}
		case "return":
			// Like stop, as far as checking goes.
			if err = a.need(cmd.Position, "include"); err != nil {
				return nil, err
			}
			cmd.Id = "stop"
		case "include":
			if err = a.include(cmd); err != nil {
				return nil, err
			}
			continue
		case "global":
			if err = a.global(cmd); err != nil {
				return nil, err
			}
			continue
		}
		if cmd.Tests, err = a.tests(cmd.Tests); err != nil {
			return nil, err
		}
		if cmd.Block, err = a.commands(cmd.Block); err != nil {
			return nil, err
		}
		out = append(out, cmd)
	}
	return out, nil
}

func (a adapter) tests(tests []parser.Test) ([]parser.Test, error) {
	if tests == nil {
		return nil, nil
	}
	out := make([]parser.Test, len(tests))
	for i, t := range tests {
		var err error
		if t.Tests, err = a.tests(t.Tests); err != nil {
			return nil, err
		}
		if strings.EqualFold(t.Id, "spamtest") {
			if t, err = a.spamtest(t); err != nil {
				return nil, err
			}
		}
		out[i] = t
	}
	return out, nil
}

// spamtest turns "spamtest <match> <value>" into a header test, which takes the
// same match type and comparator.
func (a adapter) spamtest(t parser.Test) (parser.Test, error) {
	if err := a.need(t.Position, "spamtest"); err != nil {
		return t, err
	}
	n := len(t.Args)
	if n == 0 {
		return t, lexer.ErrorAt(t.Position, "spamtest requires a value")
	}
	value, ok := t.Args[n-1].(parser.StringArg)
	if !ok {
		line, col := t.Args[n-1].LineCol()
		return t, lexer.ErrorAt(lexer.Position{File: t.File, Line: line, Col: col}, "spamtest requires a single string value")
	}
	name := parser.StringArg{Value: "X-Spam", Position: value.Position}
	t.Id = "header"
	t.Args = append(slices.Clone(t.Args[:n-1]), name, value)
	return t, nil
}

func (a adapter) include(cmd parser.Cmd) error {
	if err := a.need(cmd.Position, "include"); err != nil {
		return err
	}
	names := 0
	for _, arg := range cmd.Args {
		line, col := arg.LineCol()
		pos := lexer.Position{File: cmd.File, Line: line, Col: col}
		switch v := arg.(type) {
		case parser.TagArg:
			switch strings.ToLower(v.Value) {
			case "personal", "global", "once", "optional":
			default:
				return lexer.ErrorAt(pos, "unknown tagged argument: %v", v.Value)
			}
		case parser.StringArg:
			names++
		default:
			return lexer.ErrorAt(pos, "include requires a script name")
		}
	}
	if names != 1 || len(cmd.Tests) > 0 || cmd.Block != nil {
		return lexer.ErrorAt(cmd.Position, "include requires one script name")
	}
	return nil
}

func (a adapter) global(cmd parser.Cmd) error {
	for _, ext := range []string{"include", "variables"} {
		if err := a.need(cmd.Position, ext); err != nil {
			return err
		}
	}
	ok := len(cmd.Args) == 1 && len(cmd.Tests) == 0 && cmd.Block == nil
	if ok {
		switch cmd.Args[0].(type) {
		case parser.StringArg, parser.StringListArg:
		default:
			ok = false
		}
	}
	if !ok {
		return lexer.ErrorAt(cmd.Position, "global requires variable names")
	}
	return nil
}

// withoutNotInGoSieve drops the extensions go-sieve can't load from a require,
// and reports whether any are left to load. A malformed require is left as is,
// for go-sieve to reject.
func withoutNotInGoSieve(cmd parser.Cmd) (parser.Cmd, bool) {
	if len(cmd.Args) != 1 || len(cmd.Tests) > 0 || cmd.Block != nil {
		return cmd, true
	}
	var names []string
	var pos lexer.Position
	switch v := cmd.Args[0].(type) {
	case parser.StringArg:
		names, pos = []string{v.Value}, v.Position
	case parser.StringListArg:
		names, pos = v.Value, v.Position
	default:
		return cmd, true
	}
	if len(names) == 0 {
		return cmd, true
	}
	kept := slices.DeleteFunc(slices.Clone(names), func(n string) bool { return slices.Contains(notInGoSieve, n) })
	cmd.Args = []parser.Arg{parser.StringListArg{Value: kept, Position: pos}}
	return cmd, len(kept) > 0
}
