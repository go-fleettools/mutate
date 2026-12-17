package main

import (
	"fmt"
	"go/scanner"
	"go/token"
	"strings"
)

// sourceSum is a sum of the Go TOKENS of a file (comments included, white space not):
// the sweep sees the bytes of the working file and the gate those of a commit, and a
// reformat between them must not unbind a verdict. "" when the file does not scan.
func sourceSum(name string, src []byte) string {
	fset := token.NewFileSet()
	f := fset.AddFile(name, fset.Base(), len(src))
	var s scanner.Scanner
	bad := false
	s.Init(f, src, func(token.Position, string) { bad = true }, scanner.ScanComments)
	var b strings.Builder
	for {
		_, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		fmt.Fprintf(&b, "%d\x00%s\x01", tok, lit)
	}
	if bad {
		return ""
	}
	return hashOf([]byte(b.String()))
}

// draftKey is the content of a guard (cond, body) of file in the bytes of one tree.
// Per copy: a copy is a (sum, line); the last verdict of each copy, in each branch's
// order, must be caught, and every copy of that content in those bytes counts, so two
// identical drafts cannot share one caught verdict to excuse a survivor. An entry
// without a verdict (a ledger older than this) is unjudged, and judges nothing.
type draftKey struct{ file, cond, body, sum string }

// draftsCaught reads the ledger ONCE for every draftKey: true when each of its copies
// was last found caught, by every branch that asked it. Absent: no verdict, or none
// caught.
func draftsCaught(l ledger) map[draftKey]bool {
	type copyAt struct {
		branch string
		key    draftKey
		line   int
	}
	last := map[copyAt]string{}
	for br, entries := range l.Branches {
		for _, e := range entries {
			if e.Sum != "" {
				last[copyAt{br, draftKey{e.File, e.Cond, e.Body, e.Sum}, e.Line}] = e.Verdict
			}
		}
	}
	// A copy a branch found caught that another branch's later sweep found otherwise
	// is not caught: the lines are compared across branches.
	out := map[draftKey]bool{}
	for k, v := range last {
		if _, seen := out[k.key]; !seen {
			out[k.key] = true
		}
		if v != string(caught) {
			out[k.key] = false
		}
	}
	return out
}

// headSwept says whether every guard of the head's function fn (or of the functions
// follow tied to it) is held by a sweep of the head's own bytes. A function the head
// no longer has holds nothing: a draft whose function is gone is not replaced.
func headSwept(head state, graph *callGraph, moves [][2]string, fn string, holds func(place) bool) bool {
	n := 0
	for _, name := range headNames(graph, moves, fn) {
		for _, places := range head[name] {
			for _, p := range places {
				if !holds(p) {
					return false
				}
				n++
			}
		}
	}
	return n > 0
}
