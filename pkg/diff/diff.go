// Package diff compares two versions of a Sieve script line by line.
//
// Throughout, "+" lines are only in the local script and "-" lines only in
// the remote (Proton) one.
package diff

import (
	"fmt"
	"strings"
)

// NoDifferences is the line Unified adds when the scripts are the same.
const NoDifferences = "No differences."

func lines(script string) []string {
	s := strings.ReplaceAll(strings.TrimSpace(script), "\r\n", "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// Lines compares local with remote line by line, longest common
// subsequence first. Each line starts with "+ ", "- " or "  ".
func Lines(local, remote string) []string {
	a, b := lines(local), lines(remote)
	lcs := make([][]int, len(a)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	var out []string
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			out = append(out, "  "+a[i])
			i, j = i+1, j+1
		case j < len(b) && (i == len(a) || lcs[i][j+1] >= lcs[i+1][j]):
			out = append(out, "- "+b[j])
			j++
		default:
			out = append(out, "+ "+a[i])
			i++
		}
	}
	return out
}

// Count is how many lines are only local (plus) and only remote (minus).
func Count(local, remote string) (plus, minus int) {
	for _, l := range Lines(local, remote) {
		switch l[0] {
		case '+':
			plus++
		case '-':
			minus++
		}
	}
	return plus, minus
}

// Unified is a diff in git's style, from the remote script to the local
// one, with three lines of context around each change. It is plain text:
// colour it by each line's first characters.
func Unified(name, local, remote string) []string {
	ops := Lines(local, remote)
	oldNo, newNo := make([]int, len(ops)+1), make([]int, len(ops)+1)
	o, n := 1, 1
	for i, l := range ops {
		oldNo[i], newNo[i] = o, n
		switch l[0] {
		case '-':
			o++
		case '+':
			n++
		default:
			o, n = o+1, n+1
		}
	}
	oldName, newName := "a/proton/"+name+".sieve", "b/local/"+name+".sieve"
	if strings.TrimSpace(remote) == "" {
		oldName = "/dev/null"
	}
	if strings.TrimSpace(local) == "" {
		newName = "/dev/null"
	}
	out := []string{
		"diff --git a/proton/" + name + ".sieve b/local/" + name + ".sieve",
		"--- " + oldName,
		"+++ " + newName,
	}
	const context = 3
	for i := 0; i < len(ops); {
		if ops[i][0] == ' ' {
			i++
			continue
		}
		start, last := max(0, i-context), i
		for j := i; j < len(ops); j++ {
			if ops[j][0] != ' ' {
				last = j
			} else if j-last > 2*context {
				break
			}
		}
		end := min(len(ops), last+1+context)
		oldCount, newCount := 0, 0
		for _, l := range ops[start:end] {
			if l[0] != '+' {
				oldCount++
			}
			if l[0] != '-' {
				newCount++
			}
		}
		out = append(out, fmt.Sprintf("@@ -%d,%d +%d,%d @@", oldNo[start], oldCount, newNo[start], newCount))
		for _, l := range ops[start:end] {
			switch l[0] {
			case '+':
				out = append(out, "+"+l[2:])
			case '-':
				out = append(out, "-"+l[2:])
			default:
				out = append(out, " "+l[2:])
			}
		}
		i = end
	}
	if len(out) == 3 {
		out = append(out, NoDifferences)
	}
	return out
}

// Pair is one row of a side-by-side comparison: the line on Proton (Old) and
// the local one (New). Removed marks a line only on Proton, Added a line
// only in the local script; a side with nothing on this row is empty.
type Pair struct {
	Old, New       string
	Removed, Added bool
}

// SideBySide lines the Proton script up beside the local one. Lines both
// have share a row; a run of changes puts the Proton lines on the left and
// the local ones on the right.
func SideBySide(local, remote string) []Pair {
	var out []Pair
	var old, nw []string
	flush := func() {
		for i := 0; i < max(len(old), len(nw)); i++ {
			var p Pair
			if i < len(old) {
				p.Old, p.Removed = old[i], true
			}
			if i < len(nw) {
				p.New, p.Added = nw[i], true
			}
			out = append(out, p)
		}
		old, nw = nil, nil
	}
	for _, l := range Lines(local, remote) {
		switch l[0] {
		case '-':
			old = append(old, l[2:])
		case '+':
			nw = append(nw, l[2:])
		default:
			flush()
			out = append(out, Pair{Old: l[2:], New: l[2:]})
		}
	}
	flush()
	return out
}
