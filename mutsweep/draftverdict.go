package main

import (
	"fmt"
	"go/scanner"
	"go/token"
	"slices"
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

// draftCopy is ONE copy of a guard: the file and function that hold it, what it is
// (cond, body), the token sum of the file's bytes and which of the function's copies
// of that content it is, from 1. Line numbers move with white space; the sum and the
// order do not.
type draftCopy struct {
	file, fn, cond, body, sum string
	nth                       int
}

// draftsCaught reads the ledger ONCE for every draftCopy: true when its last verdict,
// in each branch's order, is caught on every branch that asked it. A copy no sweep
// asked about is absent, so unjudged; so is an entry without a sum or a position (a
// ledger older than these).
func draftsCaught(l ledger) map[draftCopy]bool {
	type asked struct {
		branch string
		copy   draftCopy
	}
	last := map[asked]string{}
	for br, entries := range l.Branches {
		for _, e := range entries {
			if e.Sum != "" && e.Nth > 0 {
				last[asked{br, draftCopy{e.File, e.Fn, e.Cond, e.Body, e.Sum, e.Nth}}] = e.Verdict
			}
		}
	}
	// A copy a branch found caught that another branch's sweep found otherwise is
	// not caught.
	out := map[draftCopy]bool{}
	for k, v := range last {
		if _, seen := out[k.copy]; !seen {
			out[k.copy] = true
		}
		if v != string(caught) {
			out[k.copy] = false
		}
	}
	return out
}

// everyCopyCaught says whether EVERY copy of (cond, body) in copies (one tree's
// places, each function's in its order) was found caught, each on its own: a copy
// never asked about is not excused by the verdict of another. sum gives the token
// sum of a file of that tree.
func everyCopyCaught(verdicts map[draftCopy]bool, copies []place, cond, body string, sum func(file string) string) bool {
	seen := map[[2]string]int{}
	for _, p := range copies {
		in := [2]string{p.file, p.fn}
		seen[in]++
		if !verdicts[draftCopy{p.file, p.fn, cond, body, sum(p.file), seen[in]}] {
			return false
		}
	}
	return true
}

// builtByEither is the platforms of a and those of b; nil is none.
func builtByEither(a, b []bool) []bool {
	out := make([]bool, max(len(a), len(b)))
	copy(out, a)
	for i, on := range b {
		out[i] = out[i] || on
	}
	return out
}

// someOf names the first three of names and counts the rest.
func someOf(names []string) string {
	if len(names) <= 3 {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:3], ", "), len(names)-3)
}

// headGone is funcGone for the draft excuse: whether the lost function is gone
// and, when it is not where it was, what stands in the way.
func (t *trees) headGone(h *headRead, rev string, moves [][2]string, fn string) (gone bool, why string) {
	s := t.funcGone(h, rev, moves, fn)
	switch {
	case s.gone():
		return true, ""
	case s.inPlace:
		return false, ""
	case s.unread != "":
		return false, s.unread
	case s.named != "":
		return false, s.named
	}
	return false, mayLiveOn(append(s.sameName, s.renamed...))
}

// headReplaces says whether the head's function fn holds a guard that replaces the
// lost one, id: one of which it has more copies than any tree of held that held
// more of id than the head does. A guard that stood beside the lost one replaces
// nothing, so deleting a draft guard and adding none is a removal. Only the
// copies plain accepts count: a replacement is a guard a sweep plainly caught.
// was is the copies of every version of the lost guard, whichever tree held it: a copy
// of the head that is not built wherever each of them was (builtWherever) is not
// counted, neither as the replacement nor as the lost guard still there, for the
// function runs without it in that build.
// why says what is missing when nothing replaces it: the guard, its platforms, or
// its verdict.
func headReplaces(all state, held []state, graph *callGraph, moves [][2]string, fn, id string, was []place, plain func(place) bool) (why string, ok bool) {
	names := headNames(graph, moves, fn)
	head := builtWhere(all, append([]string{fn}, names...), was)
	var had []state
	for _, st := range held {
		if len(st[fn][id]) > len(head[fn][id]) {
			had = append(had, st)
		}
	}
	for _, name := range names {
		for other, copies := range head[name] {
			n := mostOf(had, fn, other)
			caughtCopies := 0
			for _, p := range copies {
				if plain(p) {
					caughtCopies++
				}
			}
			if caughtCopies > n {
				return "", true
			}
		}
	}
	why = noNewGuard
	if gainsGuard(all, had, names, fn) {
		why = newGuardNarrower
	}
	if gainsGuard(head, had, names, fn) {
		why = newGuardNotCaught
	}
	return why, false
}

// builtWherever says whether every build that compiles q's file compiles p's. A build
// may be given any tag the go command does not set itself, and which files that adds or
// takes away is not in their platforms (`!foo` reads as built on them all). So a file
// under such a tag is known to be built only where one under the same constraints is,
// and only one that no platform leaves out is built wherever such a file is.
func (p place) builtWherever(q place) bool {
	switch {
	case p.tags != "":
		return p.tags == q.tags
	case q.tags != "":
		return !slices.Contains(p.on, false)
	}
	return covers(p.on, q.on)
}

// builtWhere is the guards of head's functions names that are built wherever each of was
// was.
func builtWhere(head state, names []string, was []place) state {
	out := state{}
	for _, name := range names {
		out[name] = map[string][]place{}
		for id, copies := range head[name] {
			for _, p := range copies {
				if !slices.ContainsFunc(was, func(q place) bool { return !p.builtWherever(q) }) {
					out[name][id] = append(out[name][id], p)
				}
			}
		}
	}
	return out
}

// What headReplaces says is missing.
const (
	noNewGuard        = "the function stays and no new guard stands in its place"
	newGuardNarrower  = "a new guard stands in its place, and is built on fewer platforms"
	newGuardNotCaught = "a new guard stands in its place, and no sweep plainly caught it"
)

// gainsGuard says whether the head's functions names hold a guard, caught or not,
// of which they have more copies than fn had in any tree of had.
func gainsGuard(head state, had []state, names []string, fn string) bool {
	for _, name := range names {
		for other, places := range head[name] {
			n := mostOf(had, fn, other)
			if len(places) > n {
				return true
			}
		}
	}
	return false
}

// mostOf is the most copies of the guard id that fn has in one tree of had.
func mostOf(had []state, fn, id string) int {
	n := 0
	for _, st := range had {
		n = max(n, len(st[fn][id]))
	}
	return n
}

// headSwept says whether every guard of the head's function fn (or of the functions
// follow tied to it) is held by a sweep of the head's own bytes. A function that
// holds no guard is not held: a draft guard dropped from it is not replaced.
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
