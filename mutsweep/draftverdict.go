package main

import (
	"fmt"
	"go/scanner"
	"go/token"
	"path"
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

// headFile is one file of the head as headGone read it: its functions, none when
// the file is absent; unread when it could not be read or parsed.
type headFile struct {
	fns    map[string]*fnRefusals
	unread bool
}

// headGone says whether the function fn, held by the draft's tree rev, is gone
// from the head: it is under none of its names where it was, AND nothing the
// head declares anywhere could be it (heirs). A moved or renamed function has
// not disappeared. It reads the files themselves, since a head without guards in
// a function says nothing about whether it has the function. A file that cannot
// be read or parsed is not an absence. why says what stood in the way, for a
// function that is not where it was.
func (t *trees) headGone(h *headRead, rev string, moves [][2]string, fn string) (gone bool, why string) {
	names := aliases(moves, fn)
	for _, name := range names {
		file, in, _ := strings.Cut(name, "\x00")
		f, read := h.files[file]
		if !read {
			src, err := source{root: t.root, ref: h.ref}.read(file)
			if err != nil {
				f.unread = !t.missingAt(h.ref, file)
			} else {
				f.fns, err = funcsOf(path.Dir(file), path.Base(file), src)
				f.unread = err != nil
			}
			h.files[file] = f
		}
		if f.unread {
			return false, file + " could not be read"
		}
		if f.fns[in] != nil {
			return false, ""
		}
	}
	news, read := h.news[rev]
	if !read {
		news.list, news.err = t.arrivals(rev, h.ref, h.base)
		h.news[rev] = news
	}
	if news.err != nil {
		return false, news.err.Error()
	}
	if could := heirs(names, news.list); len(could) > 0 {
		return false, mayLiveOn(could)
	}
	return true, ""
}

// headReplaces says whether the head's function fn holds a guard that replaces the
// lost one, id: one of which it has more copies than any tree of held that held
// more of id than the head does. A guard that stood beside the lost one replaces
// nothing, so deleting a draft guard and adding none is a removal. Only the
// copies plain accepts count: a replacement is a guard a sweep plainly caught.
func headReplaces(head state, held []state, graph *callGraph, moves [][2]string, fn, id string, plain func(place) bool) bool {
	var had []state
	for _, st := range held {
		if len(st[fn][id]) > len(head[fn][id]) {
			had = append(had, st)
		}
	}
	for _, name := range headNames(graph, moves, fn) {
		for other, places := range head[name] {
			n := 0
			for _, st := range had {
				n = max(n, len(st[fn][other]))
			}
			caughtCopies := 0
			for _, p := range places {
				if plain(p) {
					caughtCopies++
				}
			}
			if caughtCopies > n {
				return true
			}
		}
	}
	return false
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
