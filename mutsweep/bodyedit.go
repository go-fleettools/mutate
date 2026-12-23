package main

// # A BODY EDITED IN PLACE, AND CAUGHT
//
// The removal check (removed.go) reads a guard whose condition the head still has
// but whose body is not the base's as "its returned value or error changed", and
// refuses it: the body may have lost the refusal. One edit is no loss and is
// answered here: a condition INSERTED into the body (the closed branch that
// rebuilt an index unconditionally now rebuilds it only `if v.idx == nil || ...`),
// when a sweep of the head's own bytes asked about the guard and about EVERY such
// condition and a test failed on an ASSERTION for each. What the sweep holds is the
// head's bytes, by content (record.go): a record of other bytes vouches for nothing.
//
// What is NOT answered, and stays refused:
//
//   - a body that only lost statements, with no condition inserted (a `return` the
//     sweep never deleted in the new shape is not shown to be held);
//   - an inserted condition that was caught by PANIC (the suite went red by luck, not
//     by an assertion), survived, hung, or that no sweep of these bytes asked about;
//   - a guard line that no sweep of these bytes caught;
//   - a record of other bytes, one that cannot be read, or one whose statuses a runner
//     uses for something else (judgeFile's reading, unchanged).
//
// The sites are those of `-sites all`: a guard whose body holds statements is a
// [branch] site, visited by that sweep only.

import (
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Seams: the tests replace them to force the error paths a real file system and a
// real parser reach only by accident, and assert the refusal each one gives.
var (
	editRead        = func(s source, file string) ([]byte, error) { return s.read(file) }
	parseSource     = parser.ParseFile
	guardsInSitesOf = guardsInSites
	guardsInOf      = guardsIn
)

// bodyEditCaught says whether r is a guard edited in place that the sweep of the
// head's bytes answers: see the top of this file. Anything it cannot read or
// establish is false: the removal stays refused.
func bodyEditCaught(v *verdictOf, base string, worktree bool, r removal) bool {
	if !r.changed || r.edit.was == 0 || r.edit.now == 0 {
		return false
	}
	headRef := "HEAD"
	if worktree {
		headRef = ""
	}
	was, err := editRead(source{root: v.root, ref: base}, r.file)
	if err != nil {
		return false
	}
	now, err := editRead(source{root: v.root, ref: headRef}, r.file)
	if err != nil || isGenerated(now) {
		return false
	}
	inserted, ok := insertedConds(r, was, now)
	if !ok || !bodyKept(r, was, now) {
		return false
	}
	return heldByAssertion(v, r.file, now, append([]int{r.edit.now}, inserted...))
}

// keptGuardHeld says whether r, a base refusal that the head answers only by a
// refusal of the same body elsewhere in its function, is to be dropped from the
// removals: it is, unless the head KEPT the guard (same condition, no longer a
// refusal because its unconditional return went) and inserted conditions into it
// that a sweep of the head's bytes does not hold by an assertion. The kept guard
// is not a site itself (it no longer ends in a return): its inserted conditions
// are, and each must be caught by an assertion, not by PANIC, or the guard falls
// through on inputs nothing shows to be refused.
func keptGuardHeld(v *verdictOf, base string, worktree bool, r removal) bool {
	if !r.edit.kept {
		return false
	}
	headRef := "HEAD"
	if worktree {
		headRef = ""
	}
	// A source that cannot be read judges nothing: the removal stays refused.
	was, err := editRead(source{root: v.root, ref: base}, r.file)
	if err != nil {
		return false
	}
	now, err := editRead(source{root: v.root, ref: headRef}, r.file)
	if err != nil {
		return false
	}
	if isGenerated(now) {
		return true
	}
	// The guard is looked for in the head in ANY form, whatever the base had: a
	// refusal re-spelled as an `if`, a case or a default keeps its condition all the
	// same. Two guards of the function with that condition cannot be told apart, and
	// the removal stays refused.
	line, n := keptForm(r.file, now, r.fn, r.cond)
	if n > 1 {
		return false
	}
	r.edit.now = line
	if r.edit.now == 0 {
		return true // the guard is gone: the sweep of the edited line judges it
	}
	inserted, found := insertedIn(r, was, now, "*", true)
	if !found {
		return false // a guard that cannot be read on a side judges nothing
	}
	if len(inserted) == 0 {
		return true // nothing inserted: not the shape this answers
	}
	return heldByAssertion(v, r.file, now, inserted)
}

// heldByAssertion says whether a sweep recorded for the bytes now of file holds
// every line of lines by an assertion. Anything it cannot read or trust is false.
func heldByAssertion(v *verdictOf, file string, now []byte, lines []int) bool {
	dir, name := filepath.Join(v.root, filepath.Dir(file)), filepath.Base(file)
	if in, _, err := partitionByBuild(dir, []string{name}); err != nil || len(in) == 0 {
		return false
	}
	rec, found, err := lookupRecord(contentKey(now))
	if err != nil || !found || rec.Version > recordVersion || len(rec.suspectCaught()) > 0 {
		return false
	}
	sites, err := guardsInSitesOf(dir, name, now, false, true)
	if err != nil {
		return false
	}
	plain, err := guardsInOf(dir, name, now, false)
	if err != nil {
		return false
	}
	return caughtByAssertion(rec, sites, len(plain), lines)
}

// keptLine is the line of the guard of cond in the function key of file's source
// src (see keptForm), or 0.
func keptLine(file string, src []byte, key, cond string) int {
	line, _ := keptForm(file, src, key, cond)
	return line
}

// clausesOf is the case and default clauses of the expression switches under n whose
// condition, as guards.go forms it, is cond.
func clausesOf(fset *token.FileSet, n ast.Node, cond string) []*ast.CaseClause {
	var out []*ast.CaseClause
	ast.Inspect(n, func(x ast.Node) bool {
		if sw, is := x.(*ast.SwitchStmt); is && sw.Body != nil {
			for _, s := range sw.Body.List {
				if cc, is := s.(*ast.CaseClause); is && clauseCond(fset, sw, cc) == cond {
					out = append(out, cc)
				}
			}
		}
		return true
	})
	return out
}

// keptForm is the line of the guard of cond in the function key of file's source src,
// in ANY form (an `if`, a case or a default whose clauseCond is cond), and how many
// there are: line is 0 when none is, and the caller refuses when more than one is.
func keptForm(file string, src []byte, key, cond string) (line, n int) {
	fset := token.NewFileSet()
	f, err := parseSource(fset, path.Clean(file), src, parser.ParseComments)
	if err != nil {
		return 0, 0
	}
	for _, d := range f.Decls {
		if fd, is := d.(*ast.FuncDecl); is && fd.Body != nil && funcKey(fd) == key {
			ast.Inspect(fd.Body, func(x ast.Node) bool {
				if ifs, is := x.(*ast.IfStmt); is && norm(fset, ifs.Cond) == cond {
					line = fset.PositionFor(ifs.Pos(), false).Line
					n++
				}
				return true
			})
			for _, cc := range clausesOf(fset, fd.Body, cond) {
				line = fset.PositionFor(cc.Pos(), false).Line
				n++
			}
		}
	}
	return line, n
}

// caughtByAssertion says whether every one of lines is a site of the swept bytes
// that the record's sweep asked about and held by an assertion: the record lists
// what nothing holds (survived, hung, caught by PANIC), so a line it names is not.
// plain is the number of refusals of the default walk, which a full default sweep
// covers; the other sites ask for a sweep of their own shape.
func caughtByAssertion(rec record, sites []guard, plain int, lines []int) bool {
	for _, line := range lines {
		i := slices.IndexFunc(sites, func(g guard) bool { return g.line == line })
		site, found := guard{}, i >= 0
		if found {
			site = sites[i]
		}
		if !found {
			return false
		}
		total := len(sites)
		if site.kind == "" {
			total = plain
		}
		if !rec.covers(line, total) || slices.ContainsFunc(rec.Needed, func(e entry) bool { return e.Line == line }) {
			return false
		}
	}
	return true
}

// countOf is how many of conds are c.
func countOf(conds []string, c string) int {
	n := 0
	for _, x := range conds {
		if x == c {
			n++
		}
	}
	return n
}

// insertedConds is the head lines of the conditions the head's guard holds in its
// body that the base's did not: the conditions are compared as a multiset by their
// text. When the head holds a text more often than the base, EVERY head line with
// that text is inserted, since which copy is the new one cannot be told and each
// must be held by an assertion; when it holds it no more often, none is. That
// over-refusal on a duplicated text is intended. ok is false when either guard is
// not found, or when nothing was inserted. The caller checks by bodyKept that no
// statement of the base's body went missing, which the text of a condition alone
// does not show.
func insertedConds(r removal, was, now []byte) (lines []int, ok bool) {
	lines, found := insertedIn(r, was, now, r.clause, false)
	return lines, found && len(lines) > 0
}

// insertedIn is insertedConds with "no guard found" told apart from "nothing
// inserted": found is false when either side has no single guard of r.cond at its
// line. form is how the guard is looked for (see guardStmts): "*" takes an `if`, a
// case or a default, whichever the side holds, so that a guard re-spelled in another
// form is compared by the conditions of its body all the same.
//
// With whole set, a condition is keyed by the whole statement that holds it (the
// `if` or the clause with its body), not by its text: a condition of the same text
// whose body is not the base's is a statement the base never had, and it is
// inserted. A caller with no bodyKept check needs it, because the head can move
// the base's statement out of the guard, to where the refusal that sameBody matched
// holds it, and write a gate of the same condition in its place: by text alone the
// counts tie and the gate is never judged.
func insertedIn(r removal, was, now []byte, form string, whole bool) (lines []int, found bool) {
	oldConds, _, ok1 := innerKeysOf(r.file, was, r.edit.was, r.cond, form, whole)
	newConds, newLines, ok2 := innerKeysOf(r.file, now, r.edit.now, r.cond, form, whole)
	if !ok1 || !ok2 {
		return nil, false
	}
	for i, c := range newConds {
		if countOf(newConds, c) > countOf(oldConds, c) {
			lines = append(lines, newLines[i])
		}
	}
	return lines, true
}

// guardAt is the first `if` of f that starts on line with the condition cond, or nil.
func guardAt(fset *token.FileSet, f *ast.File, line int, cond string) *ast.IfStmt {
	var guard *ast.IfStmt
	ast.Inspect(f, func(n ast.Node) bool {
		if ifs, is := n.(*ast.IfStmt); is && guard == nil && fset.PositionFor(ifs.Pos(), false).Line == line && norm(fset, ifs.Cond) == cond {
			guard = ifs
		}
		return guard == nil
	})
	return guard
}

// guardStmts is the statements of the body of the guard of cond that starts on line
// in f: of the `if`, or, when clause is "case" or "default", of the clause; "*" is
// any of the three, whatever form the guard has. ok is false when there is none, or,
// for a clause or "*", more than one.
func guardStmts(fset *token.FileSet, f *ast.File, line int, cond, clause string) (list []ast.Stmt, ok bool) {
	if clause == "*" {
		var lists [][]ast.Stmt
		ast.Inspect(f, func(n ast.Node) bool {
			if ifs, is := n.(*ast.IfStmt); is && fset.PositionFor(ifs.Pos(), false).Line == line && norm(fset, ifs.Cond) == cond {
				lists = append(lists, ifs.Body.List)
			}
			return true
		})
		for _, cc := range clausesOf(fset, f, cond) {
			if fset.PositionFor(cc.Pos(), false).Line == line {
				lists = append(lists, cc.Body)
			}
		}
		if len(lists) != 1 {
			return nil, false
		}
		return lists[0], true
	}
	if clause == "" {
		if guard := guardAt(fset, f, line, cond); guard != nil {
			return guard.Body.List, true
		}
		return nil, false
	}
	var at []*ast.CaseClause
	for _, cc := range clausesOf(fset, f, cond) {
		if fset.PositionFor(cc.Pos(), false).Line == line && (cc.List == nil) == (clause == "default") {
			at = append(at, cc)
		}
	}
	if len(at) != 1 {
		return nil, false
	}
	return at[0].Body, true
}

// stmtText is a statement as the printer writes it, on one line.
func stmtText(fset *token.FileSet, n ast.Node) string {
	var b strings.Builder
	printer.Fprint(&b, fset, n)
	return strings.Join(strings.Fields(b.String()), " ")
}

// guardBody is the statements of the body of the guard of cond at line in src, with
// the file set their positions belong to; none when src does not parse or holds no
// such guard.
func guardBody(file string, src []byte, line int, cond, clause string) (*token.FileSet, []ast.Stmt) {
	fset := token.NewFileSet()
	f, err := parseSource(fset, path.Clean(file), src, parser.ParseComments)
	if err != nil {
		return fset, nil
	}
	list, _ := guardStmts(fset, f, line, cond, clause)
	return fset, list
}

// lastAndRest is the text of the last statement of list and the texts of the others;
// the last is "" for an empty list.
func lastAndRest(fset *token.FileSet, list []ast.Stmt) (last string, rest []string) {
	for i, s := range list {
		if i == len(list)-1 {
			last = stmtText(fset, s)
		} else {
			rest = append(rest, stmtText(fset, s))
		}
	}
	return last, rest
}

// bodyKept says whether the head's body of the guard still does everything the
// base's did: its last statement (the refusal's return, with its value) is the same
// text, and every other statement of the base's body is still in the head's, in
// place or inside a condition the head inserted. Compared by printed node, never by
// line: a sweep that holds the inserted condition holds nothing about a statement
// that went missing from the body (a `w.WriteHeader(403)` dropped beside a decoy
// `if verbose {...}` is a refusal that lost its answer).
func bodyKept(r removal, was, now []byte) bool {
	wf, wl := guardBody(r.file, was, r.edit.was, r.cond, r.clause)
	nf, nl := guardBody(r.file, now, r.edit.now, r.cond, r.clause)
	wlast, wrest := lastAndRest(wf, wl)
	nlast, _ := lastAndRest(nf, nl)
	if wlast == "" || wlast != nlast {
		return false
	}
	old := map[string]bool{}
	for _, s := range wl {
		ast.Inspect(s, func(n ast.Node) bool {
			if ifs, is := n.(*ast.IfStmt); is {
				old[norm(wf, ifs.Cond)] = true
			}
			return true
		})
	}
	have := map[string]int{}
	var collect func(list []ast.Stmt)
	collect = func(list []ast.Stmt) {
		for _, s := range list {
			have[stmtText(nf, s)]++
			if ifs, is := s.(*ast.IfStmt); is && !old[norm(nf, ifs.Cond)] {
				collect(ifs.Body.List)
			}
		}
	}
	collect(nl)
	for _, text := range wrest {
		if have[text] == 0 {
			return false
		}
		have[text]--
	}
	return true
}

// innerIfs lists the conditions of the `if` statements inside the body of the guard
// at line whose condition is cond, at any depth, with the line each starts on.
func innerIfs(file string, src []byte, line int, cond string) (conds []string, lines []int, ok bool) {
	return innerIfsOf(file, src, line, cond, "")
}

// innerIfsOf is innerIfs for the guard that is the clause "case" or "default" of a
// switch when clause says so.
func innerIfsOf(file string, src []byte, line int, cond, clause string) (conds []string, lines []int, ok bool) {
	return innerKeysOf(file, src, line, cond, clause, false)
}

// innerKeysOf is innerIfsOf, keyed by the condition alone, or, when whole is set, by
// the whole printed statement (the `if` or the clause with its body): two statements
// of the same condition and another body are then two keys.
func innerKeysOf(file string, src []byte, line int, cond, clause string, whole bool) (conds []string, lines []int, ok bool) {
	fset := token.NewFileSet()
	f, err := parseSource(fset, path.Clean(file), src, parser.ParseComments)
	if err != nil {
		return nil, nil, false
	}
	list, found := guardStmts(fset, f, line, cond, clause)
	for _, s := range list {
		ast.Inspect(s, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.IfStmt:
				key := norm(fset, n.Cond)
				if whole {
					key = "if\x00" + stmtText(fset, n)
				}
				conds = append(conds, key)
				lines = append(lines, fset.PositionFor(n.Pos(), false).Line)
			case *ast.SwitchStmt:
				// A clause of an expression switch is a condition like an `if`, keyed
				// as caseGuards keys it so that the base and the head compare alike.
				// EVERY clause counts, as every `if` does, whatever its body: a gate
				// can leave by a goto, a flag, a labelled break or a panic as well as
				// by a return. A clause that is no site is then not held by an
				// assertion, and the removal stays refused (an intended over-refusal).
				for _, st := range n.Body.List {
					cc, isClause := st.(*ast.CaseClause)
					key := ""
					if isClause {
						key = clauseCond(fset, n, cc)
					}
					if key == "" {
						found = false // a clause that cannot be keyed judges nothing
						continue
					}
					line := fset.PositionFor(cc.Pos(), false).Line
					if whole {
						key += "\x00" + stmtText(fset, cc)
					}
					conds = append(conds, "case\x00"+key)
					lines = append(lines, line)
				}
			}
			return true
		})
	}
	return conds, lines, found
}
