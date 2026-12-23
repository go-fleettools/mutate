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
	if r.clause != "" {
		// A clause is found by its condition as an `if` is; one that two clauses of
		// the function share cannot be told apart, and stays refused.
		line, n := keptClause(r.file, now, r.fn, r.cond)
		if n > 1 {
			return false
		}
		r.edit.now = line
	} else {
		r.edit.now = keptLine(r.file, now, r.fn, r.cond)
	}
	if r.edit.now == 0 {
		return true // the guard is gone: the sweep of the edited line judges it
	}
	inserted, ok := insertedConds(r, was, now)
	if !ok {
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

// keptLine is the line of the first `if` of cond in the function key of file's
// source src, or 0.
func keptLine(file string, src []byte, key, cond string) int {
	fset := token.NewFileSet()
	f, err := parseSource(fset, path.Clean(file), src, parser.ParseComments)
	if err != nil {
		return 0
	}
	line := 0
	for _, d := range f.Decls {
		if fd, is := d.(*ast.FuncDecl); is && fd.Body != nil && funcKey(fd) == key {
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if ifs, is := n.(*ast.IfStmt); is && line == 0 && norm(fset, ifs.Cond) == cond {
					line = fset.PositionFor(ifs.Pos(), false).Line
				}
				return line == 0
			})
		}
	}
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

// keptClause is the line of the clause of cond in the function key of file's source
// src and how many clauses of that function have that condition: line is 0 when none
// does, and the caller refuses when more than one does.
func keptClause(file string, src []byte, key, cond string) (line, n int) {
	fset := token.NewFileSet()
	f, err := parseSource(fset, path.Clean(file), src, parser.ParseComments)
	if err != nil {
		return 0, 0
	}
	for _, d := range f.Decls {
		if fd, is := d.(*ast.FuncDecl); is && fd.Body != nil && funcKey(fd) == key {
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

// insertedConds is the head lines of the conditions the head's guard holds in its
// body that the base's did not: matched one for one by their text, so a condition
// the base spelled once and the head twice is inserted once. ok is false when
// either guard is not found, or when nothing was inserted.
func insertedConds(r removal, was, now []byte) (lines []int, ok bool) {
	oldConds, _, ok1 := innerIfsOf(r.file, was, r.edit.was, r.cond, r.clause)
	newConds, newLines, ok2 := innerIfsOf(r.file, now, r.edit.now, r.cond, r.clause)
	if !ok1 || !ok2 {
		return nil, false
	}
	for i, c := range newConds {
		if j := slices.Index(oldConds, c); j >= 0 {
			oldConds = slices.Delete(oldConds, j, j+1)
			continue
		}
		lines = append(lines, newLines[i])
	}
	return lines, len(lines) > 0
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
// in f: of the `if`, or, when clause is "case" or "default", of the clause. ok is
// false when there is none, or, for a clause, more than one.
func guardStmts(fset *token.FileSet, f *ast.File, line int, cond, clause string) (list []ast.Stmt, ok bool) {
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
	fset := token.NewFileSet()
	f, err := parseSource(fset, path.Clean(file), src, parser.ParseComments)
	if err != nil {
		return nil, nil, false
	}
	list, found := guardStmts(fset, f, line, cond, clause)
	for _, s := range list {
		ast.Inspect(s, func(n ast.Node) bool {
			if ifs, is := n.(*ast.IfStmt); is {
				conds = append(conds, norm(fset, ifs.Cond))
				lines = append(lines, fset.PositionFor(ifs.Pos(), false).Line)
			}
			return true
		})
	}
	return conds, lines, found
}
