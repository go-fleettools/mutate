package main

// # A GUARD THAT WAS NARROWED IS NOT A GUARD REMOVED
//
// A fix often adds a case to the guard it fixes: a clause inside the switch that
// sits in the refusal's body, so that one input stops falling into the refusal. The
// body then differs from the base's (sameBody is false) and the gate said "its
// returned value or error changed", although the refusal is still there, at the end
// of the body, reached by everything the new clause does not take. Only a public
// trailer answered it, and a trailer for a guard that is plainly still there is
// going around the problem.
//
// narrowed says when the head's body is the base's body with EXITS ADDED and
// nothing else, and the refusal still reachable:
//
//   - (a) INSERTION ONLY. Every statement of the base body appears in the head's, in
//     order, either token for token or as a compound statement of the same kind
//     (block, if/else, for, range, switch, type switch, select) whose header is the
//     same tokens and whose statement lists and clauses match again by this rule;
//     clauses are matched in order by their `case` header. The head only ADDS whole
//     statements or whole clauses, and each one it adds EXITS: it ends in a return
//     or a panic on every path, so it cannot change the state the refusal reads.
//     The last top-level statement of the base body is the last top-level
//     statement of the head's, token for token: it is the refusal.
//   - (b) STILL REACHABLE, a cheap syntactic filter. No added clause is a `default`
//     (nor, in a tagless switch, holds the constant true); no statement added at the
//     TOP of the body is terminating in the sense of the Go specification, or an
//     `if` whose condition is constant true; and no top-level statement the base
//     could fall out of became terminating. Terminating statements:
//     https://go.dev/ref/spec#Terminating_statements
//
// This file only SAYS a guard is narrowed; nothing is allowed because of it. What
// would answer it is two mutants of the head guard, both caught by a sweep: M_ref,
// the refusal's last statement deleted (some test still feeds an input the refusal
// takes), and M_new, the inserted statements and clauses deleted (some test
// exercises the new case). A sweep deleting the whole guard is not enough: it
// deletes the inserted case too, so a test of the new case alone kills it and the
// refusal stays untested. Neither mutant exists yet.
//
// ⚠ LIMITS: a BODY EDIT is out of scope. Wrapping an existing statement of the
// guard in a condition (`v.idx = build(); return` becoming `if stale { v.idx =
// build(); record() }; return`), changing one, or dropping one
// (`w.WriteHeader(403); return` becoming `return`) changes what the guard DOES, not
// WHEN it refuses, so it is not insertion-only and stays refused as a changed
// guard. For a function with no results, the message says "what its body does
// changed". A rule "same condition, bare return releases" was rejected for the
// same reason.
//
// ⚠ LIMITS: (b) is NOT SOUND. `case <the guard's own condition>:` added to the
// switch slips through, a clause the base never reached is accepted, and an inner
// condition that is always true but not literally (`x == x`) is not seen; a call
// that never returns without being `panic` (os.Exit, log.Fatal) added at the top of
// the body is not seen as terminating. A guard whose body grows past three
// statements is no longer a guard (guardsOfIf) and is not compared at all. A clause
// added inside the guard is not itself swept until switch clauses are guards (#91).

import (
	"go/ast"
	"go/token"
)

// bodySide is one refusal's body as parsed (its statements), with the bytes that
// give their tokens. It is a value: the zero one has no statements, and narrowed
// answers false for it without any test of "is there a body".
type bodySide struct {
	fset *token.FileSet
	src  []byte
	list []ast.Stmt
}

// text is the tokens (tokensOf) of the source from a to b.
func (s bodySide) text(a, b token.Pos) string {
	return tokensOf(s.src[s.fset.Position(a).Offset:s.fset.Position(b).Offset])
}

func (s bodySide) stmt(n ast.Node) string { return s.text(n.Pos(), n.End()) }

// narrowed says whether head is base with statements or clauses added and its
// refusal still reachable (see the top of this file).
func narrowed(base, head ref) bool {
	b, h := base.side.list, head.side.list
	// The last statement of each, when there is one: a slice of at most one.
	lb, lh := b[max(len(b)-1, 0):], h[max(len(h)-1, 0):]
	m := matcher{base.side, head.side}
	return len(lb) == 1 && len(lh) == 1 && m.b.stmt(lb[0]) == m.h.stmt(lh[0]) &&
		m.stmts(b[:len(b)-1], h[:len(h)-1], true)
}

type matcher struct{ b, h bodySide }

// align says whether the nb items of the base can each be paired with one of the nh
// items of the head, in order, every head item left alone being one addOK accepts.
// It fills the table from the end, one cell once: a pair of positions reached by two
// paths is not walked twice, with nothing to remember it (the cost stays nb*nh).
func align(nb, nh int, match func(i, j int) bool, addOK func(j int) bool) bool {
	ok := make([]bool, (nb+1)*(nh+1)) // ok[i*(nh+1)+j]: base[i:] fits head[j:]
	at := func(i, j int) bool { return ok[i*(nh+1)+j] }
	for i := nb; i >= 0; i-- {
		for j := nh; j >= 0; j-- {
			var v bool
			switch {
			case j == nh:
				v = i == nb
			case i == nb:
				v = at(i, j+1) && addOK(j)
			default:
				v = at(i+1, j+1) && match(i, j) || at(i, j+1) && addOK(j)
			}
			ok[i*(nh+1)+j] = v
		}
	}
	return at(0, 0)
}

// stmts matches a statement list; top says it is the body of the guard itself.
func (m matcher) stmts(b, h []ast.Stmt, top bool) bool {
	return align(len(b), len(h),
		func(i, j int) bool { return m.stmt(b[i], h[j], top) },
		func(j int) bool { return addable(h[j], top) })
}

// exits says whether every way through s ends in a return or a panic: an inserted
// statement must be one, so that it cannot change the state the refusal reads.
func exits(s ast.Stmt) bool {
	switch x := s.(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.ExprStmt:
		if c, ok := ast.Unparen(x.X).(*ast.CallExpr); ok {
			id, isID := ast.Unparen(c.Fun).(*ast.Ident)
			return isID && id.Name == "panic"
		}
		return false
	case *ast.BlockStmt:
		return endsInExit(x.List)
	case *ast.IfStmt:
		return endsInExit(x.Body.List) && (x.Else == nil || exits(x.Else))
	}
	return false
}

// endsInExit says whether the last statement of a list is an exit.
func endsInExit(l []ast.Stmt) bool { return len(l) > 0 && exits(l[len(l)-1]) }

// addable says whether a statement added to a list is one an insertion may be: it
// exits (exits), and, at the top of the guard's body, it leaves the refusal reachable.
func addable(s ast.Stmt, top bool) bool {
	if !exits(s) {
		return false
	}
	if !top {
		return true
	}
	if x, ok := s.(*ast.IfStmt); ok && alwaysTrue(x.Cond) {
		return false
	}
	return !terminating(s, "")
}

// stmt matches one statement of the base with one of the head.
func (m matcher) stmt(b, h ast.Stmt, top bool) bool {
	ok := m.b.stmt(b) == m.h.stmt(h) || m.compound(b, h)
	// A top-level statement the base could fall out of must still be one.
	return ok && !(top && terminating(h, "") && !terminating(b, ""))
}

// header is a compound statement's text up to its body's opening brace.
func (s bodySide) header(n ast.Node, body *ast.BlockStmt) string {
	return s.text(n.Pos(), body.Lbrace)
}

// compound matches two statements of one kind that are not the same tokens. Each
// case reads the head as the base's kind with a checked assertion, so a head of
// another kind is false by its own `ok`, not by a test made before.
func (m matcher) compound(b, h ast.Stmt) bool {
	switch x := b.(type) {
	case *ast.BlockStmt:
		y, ok := h.(*ast.BlockStmt)
		return ok && m.stmts(x.List, y.List, false)
	case *ast.IfStmt:
		y, ok := h.(*ast.IfStmt)
		// An else the head adds, or drops, is not an insertion.
		return ok && m.b.header(x, x.Body) == m.h.header(y, y.Body) && m.stmts(x.Body.List, y.Body.List, false) &&
			(x.Else == nil && y.Else == nil || x.Else != nil && y.Else != nil && m.stmt(x.Else, y.Else, false))
	case *ast.ForStmt:
		y, ok := h.(*ast.ForStmt)
		return ok && m.b.header(x, x.Body) == m.h.header(y, y.Body) && m.stmts(x.Body.List, y.Body.List, false)
	case *ast.RangeStmt:
		y, ok := h.(*ast.RangeStmt)
		return ok && m.b.header(x, x.Body) == m.h.header(y, y.Body) && m.stmts(x.Body.List, y.Body.List, false)
	case *ast.SwitchStmt:
		y, ok := h.(*ast.SwitchStmt)
		return ok && m.b.header(x, x.Body) == m.h.header(y, y.Body) && m.clauses(x.Body.List, y.Body.List, y.Tag == nil)
	case *ast.TypeSwitchStmt:
		y, ok := h.(*ast.TypeSwitchStmt)
		return ok && m.b.header(x, x.Body) == m.h.header(y, y.Body) && m.clauses(x.Body.List, y.Body.List, false)
	case *ast.SelectStmt:
		y, ok := h.(*ast.SelectStmt)
		return ok && m.clauses(x.Body.List, y.Body.List, false)
	}
	return false
}

// clauseOf is a clause's header text, its statements, and whether adding it would
// catch what no other clause did: `default`, or in a tagless switch a constant true.
// Anything else than a clause (the body of a switch or select holds nothing else) has
// no text and no statements, and is a catch-all, so it can neither match nor be added.
func (s bodySide) clauseOf(c ast.Stmt, tagless bool) (head string, body []ast.Stmt, catchAll bool) {
	switch x := c.(type) {
	case *ast.CaseClause:
		catchAll = x.List == nil
		for _, e := range x.List {
			catchAll = catchAll || tagless && alwaysTrue(e)
		}
		return s.text(x.Case, x.Colon), x.Body, catchAll
	case *ast.CommClause:
		return s.text(x.Case, x.Colon), x.Body, x.Comm == nil
	}
	return "", nil, true
}

// clauses matches the clauses of a switch or select: in order, by header, and the
// ones the head adds may not be catch-alls (tagless says a constant true is one).
func (m matcher) clauses(b, h []ast.Stmt, tagless bool) bool {
	return align(len(b), len(h),
		func(i, j int) bool {
			bh, bb, _ := m.b.clauseOf(b[i], false)
			hh, hb, _ := m.h.clauseOf(h[j], false)
			return bh == hh && m.stmts(bb, hb, false)
		},
		func(j int) bool {
			_, body, catchAll := m.h.clauseOf(h[j], tagless)
			return !catchAll && endsInExit(body)
		})
}

// terminating (calls.go) is the specification's terminating statement.
