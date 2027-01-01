package main

import (
	"cmp"
	"fmt"
	"go/scanner"
	"go/token"
	"path"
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
//
// The head is read under fn, as the trees of held are: follow files what a function
// holds under its first name in every one of them. The name the head itself gives it
// holds nothing there, or is another function's.
func headReplaces(all state, held []state, fn, id string, was []place, plain func(place) bool) (why string, ok bool) {
	head := builtWhere(all, fn, was)
	var had []state
	for _, st := range held {
		if len(st[fn][id]) > len(head[fn][id]) {
			had = append(had, st)
		}
	}
	for other, copies := range head[fn] {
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
	why = noNewGuard
	if gainsGuard(all, had, fn) {
		why = newGuardNarrower
	}
	if gainsGuard(head, had, fn) {
		why = newGuardNotCaught
	}
	return why, false
}

// leftNames says what of the head still gives a meaning to a name the lost function fn
// left behind ("" when nothing does). A guard the head's function gained replaces the
// lost one for those who reach that function: a caller of a name it no longer goes by
// reaches another, which gained nothing. The names are those moves gave the function,
// but for the one the head holds it under (at, its guards there): the same function of
// the same package, whatever its file. Each is asked of every tree of revs, the versions
// of the lost guard, as headGone asks it of a function that is gone (stillNamed).
func (t *trees) leftNames(h *headRead, revs []string, moves [][2]string, fn string, at map[string][]place) (why string) {
	names := aliases(moves, fn)
	left := slices.DeleteFunc(slices.Clone(names), func(name string) bool {
		for _, copies := range at {
			for _, p := range copies {
				if !samePackageFunc(name, p.file+"\x00"+p.fn) {
					return false
				}
			}
		}
		return true
	})
	for _, rev := range revs {
		if len(left) == 0 {
			break
		}
		// Reads what is new in the head since rev, which stillNamed asks for.
		if s := t.funcGone(h, rev, moves, fn); s.unread != "" {
			return s.unread
		}
		on, err := t.heldOn(rev, names)
		if err == nil {
			why, err = t.stillNamed(h, rev, left, on)
		}
		if err != nil {
			return err.Error()
		}
		if why != "" {
			return why
		}
	}
	return ""
}

// samePackageFunc says whether two names ("file\x00key") are one function's to those
// who call it: the same key in the same directory, both in test files or neither (the
// test files of a directory may be another package).
func samePackageFunc(a, b string) bool {
	test := func(name string) bool { return strings.HasSuffix(fileOf(name), "_test.go") }
	return nameOf(a) == nameOf(b) && path.Dir(fileOf(a)) == path.Dir(fileOf(b)) && test(a) == test(b)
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

// builtWhere is the guards of head's function fn that are built wherever each of was was.
func builtWhere(head state, fn string, was []place) state {
	out := map[string][]place{}
	for id, copies := range head[fn] {
		for _, p := range copies {
			if !slices.ContainsFunc(was, func(q place) bool { return !p.builtWherever(q) }) {
				out[id] = append(out[id], p)
			}
		}
	}
	return state{fn: out}
}

// What is said of a lost guard of which no copy counts as plainly caught: a sweep judged
// one where the guard stood, and either none caught it or two sweeps disagree, or no sweep
// judged any there.
const (
	neverCaught = "its sweeps do not all plainly catch it: a survivor, a PANIC or an unread answer excuses nothing"
	neverJudged = "no sweep has a verdict for it: the same condition and body were swept in another function or file, or by a mutsweep too old to say which copy"
)

// notCaught says which of the two holds for the guard (cond, body) that stood at copies.
// judgedAt holds the guards some sweep has a verdict for, whatever it says, without sum or
// position. It only words a refusal.
func notCaught(judgedAt map[draftCopy]bool, copies []place, cond, body string) string {
	for c := range judgedAt {
		if c.cond == cond && c.body == body && slices.ContainsFunc(copies, func(p place) bool { return p.file == c.file && p.fn == c.fn }) {
			return neverCaught
		}
	}
	return neverJudged
}

// What headReplaces says is missing.
const (
	noNewGuard        = "the function stays and no new guard stands in its place"
	newGuardNarrower  = "a new guard stands in its place, and is built on fewer platforms"
	newGuardNotCaught = "a new guard stands in its place, and its sweep does not plainly catch it"
)

// gainsGuard says whether the head's function fn holds a guard, caught or not, of
// which it has more copies than in any tree of had.
func gainsGuard(head state, had []state, fn string) bool {
	for other, places := range head[fn] {
		n := mostOf(had, fn, other)
		if len(places) > n {
			return true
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

// headSwept says whether every guard of the head's function fn (its first name, under
// which follow files the guards of the functions it tied to it) is held by a sweep of
// the head's own bytes. A function that holds no guard is not held: a draft guard
// dropped from it is not replaced.
func headSwept(head state, fn string, holds func(place) bool) bool {
	n := 0
	for _, places := range head[fn] {
		for _, p := range places {
			if !holds(p) {
				return false
			}
			n++
		}
	}
	return n > 0
}

// headUnswept completes why, what already stands in the way of the excuse, with what
// headSwept found missing in the head's function fn: the guards no sweep of the head
// holds, in the order of the file, or that it has no guard at all. It only words a
// refusal headSwept has decided.
func headUnswept(why string, head state, fn string, holds func(place) bool) string {
	if len(head[fn]) == 0 {
		return cmp.Or(why, noNewGuard)
	}
	type waiting struct {
		at   place
		cond string
	}
	var left []waiting
	for id, places := range head[fn] {
		cond, _, _ := strings.Cut(id, "\x00")
		for _, p := range places {
			if !holds(p) {
				left = append(left, waiting{p, cond})
			}
		}
	}
	if len(left) == 0 {
		return why
	}
	slices.SortFunc(left, func(a, b waiting) int {
		return cmp.Or(cmp.Compare(a.at.file, b.at.file), cmp.Compare(a.at.line, b.at.line), cmp.Compare(a.cond, b.cond))
	})
	names := make([]string, len(left))
	for i, w := range left {
		guard := "if " + w.cond
		switch w.at.clause {
		case "case":
			guard = "case " + w.cond
		case "default":
			guard = "default (taken when " + w.cond + ")"
		}
		names[i] = fmt.Sprintf("%s:%d %s", w.at.file, w.at.line, guard)
	}
	missing := "no sweep of the head holds " + someOf(names)
	if why == "" {
		return missing
	}
	return why + "; " + missing
}
