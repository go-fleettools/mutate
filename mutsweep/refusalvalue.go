package main

// # A REFUSAL WHOSE VALUE CHANGED, AND CAUGHT
//
// The removal check (removed.go) reads a guard whose condition the head still has
// but whose body is not the base's as "its returned value or error changed", and
// refuses it: the body may have lost the refusal. bodyedit.go answers one such
// edit, an inserted condition. This answers another: the guard returns something
// else (an error gained a sentinel wrapped with %w), and nothing else it did is
// gone. Every one of these has to hold:
//
//  1. the head has exactly one guard of the condition in the function, at the line
//     the removal matched, and it is a REFUSAL as guards.go says it (guardsOfIf,
//     caseGuards): it still ends in a return. A result that is not nil in the base
//     is not nil in the head, a `true`/`false` result is not changed, and the count
//     of results is the same: under the condition the function still refuses;
//  2. every statement of the base's body but its return is still in the head's,
//     compared by printed node as a multiset, and the `if`'s init statement and
//     else arm are the same: nothing else the guard did was lost;
//  3. no statement the head added can choose or leave (a condition, a loop, a
//     switch, a select, a return, a jump): a condition inserted into the body is
//     bodyedit.go's to answer;
//  4. a sweep of the head's own bytes holds the guard line by an ASSERTION: a test
//     witnesses that refusal.
//
// What changed is then only the value of the refusal. That is a declared change of
// behaviour, visible in the diff, and the head's assertion pins it.
//
// What is NOT answered, and stays refused:
//
//   - a return turned into a non-refusal (an error made nil, a bool flipped), or a
//     body that no longer ends in a return;
//   - a statement of the base that the head lost;
//   - a guard caught by PANIC, survived, hung, or that no sweep of these bytes
//     asked about, and a record that cannot be trusted (heldByAssertion);
//   - a guard whose condition changed too;
//   - a generated file, two guards of the condition, a source that cannot be read
//     or parsed.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
)

// refusalValueChanged says whether r is a kept refusal whose value alone changed
// and that the sweep of the head's bytes holds: see the top of this file.
// Anything it cannot read or establish is false: the removal stays refused.
func refusalValueChanged(v *verdictOf, base string, worktree bool, r removal) bool {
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
	if line, n := keptForm(r.file, now, r.fn, r.cond); n != 1 || line != r.edit.now {
		return false
	}
	old, ok := guardOf(r.file, was, r.edit.was, r.cond, r.clause)
	if !ok {
		return false
	}
	head, ok := guardOf(r.file, now, r.edit.now, r.cond, "*")
	if !ok || !head.refuses || old.around != head.around {
		return false
	}
	if !stillRefuses(old, head) || !nothingLost(old, head) {
		return false
	}
	return heldByAssertion(v, r.file, now, []int{r.edit.now})
}

// guardNode is one guard as one side has it.
type guardNode struct {
	fset *token.FileSet
	list []ast.Stmt
	// around is what an `if` does beside its body: its init statement and its else
	// arm. "" when it has neither, and for a clause.
	around  string
	refuses bool // guards.go makes it a refusal
}

// guardOf is the guard of cond that starts on line of src, of the form clause says
// (see guardStmts).
func guardOf(file string, src []byte, line int, cond, clause string) (guardNode, bool) {
	fset := token.NewFileSet()
	f, err := parseSource(fset, path.Clean(file), src, parser.ParseComments)
	if err != nil {
		return guardNode{}, false
	}
	list, ok := guardStmts(fset, f, line, cond, clause)
	if !ok {
		return guardNode{}, false
	}
	g := guardNode{fset: fset, list: list}
	if ifs := guardAt(fset, f, line, cond); ifs != nil && (clause == "" || clause == "*") {
		g.refuses = len(guardsOfIf("", file, fset, src, ifs, false, false, false)) > 0
		if ifs.Init != nil || ifs.Else != nil {
			beside := *ifs
			beside.Body = &ast.BlockStmt{}
			g.around = stmtText(fset, &beside)
		}
		return g, true
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if sw, is := n.(*ast.SwitchStmt); is {
			for _, cg := range caseGuards(fset, sw) {
				if cg.line == line && cg.cond == cond && !cg.neverFires() {
					g.refuses = true
				}
			}
		}
		return true
	})
	return g, true
}

// lastReturn is the return that ends list.
func lastReturn(list []ast.Stmt) (*ast.ReturnStmt, bool) {
	if len(list) == 0 {
		return nil, false
	}
	ret, is := list[len(list)-1].(*ast.ReturnStmt)
	return ret, is
}

// stillRefuses says whether the head's return refuses as the base's did: as many
// results, none that became nil, and no bool literal changed.
func stillRefuses(old, head guardNode) bool {
	was, ok1 := lastReturn(old.list)
	now, ok2 := lastReturn(head.list)
	if !ok1 || !ok2 || len(was.Results) != len(now.Results) {
		return false
	}
	for i, w := range was.Results {
		n := now.Results[i]
		if stmtText(old.fset, w) == stmtText(head.fset, n) {
			continue
		}
		if (isNilResult(n) && !isNilResult(w)) || isBoolLiteral(w) || isBoolLiteral(n) {
			return false
		}
	}
	return true
}

// isNilResult says whether e is nil, parenthesised or converted: `(nil)`,
// `error(nil)`. A call of one nil argument reads as a conversion, which errs
// toward refusing.
func isNilResult(e ast.Expr) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		return x.Name == "nil"
	case *ast.CallExpr:
		return len(x.Args) == 1 && isNilResult(x.Args[0])
	}
	return false
}

// isBoolLiteral says whether e is `true` or `false`.
func isBoolLiteral(e ast.Expr) bool {
	id, is := ast.Unparen(e).(*ast.Ident)
	return is && (id.Name == "true" || id.Name == "false")
}

// nothingLost says whether every statement of the base's body but the last is in
// the head's, and whether none the head added can choose or leave.
func nothingLost(old, head guardNode) bool {
	_, wrest := lastAndRest(old.fset, old.list)
	_, nrest := lastAndRest(head.fset, head.list)
	want := map[string]int{}
	for _, text := range wrest {
		want[text]++
	}
	for i, text := range nrest {
		if want[text] > 0 {
			want[text]--
		} else if choosesOrLeaves(head.list[i]) {
			return false
		}
	}
	for _, n := range want {
		if n > 0 {
			return false
		}
	}
	return true
}

// choosesOrLeaves says whether s holds a condition, a loop or a way out.
func choosesOrLeaves(s ast.Stmt) bool {
	found := false
	ast.Inspect(s, func(n ast.Node) bool {
		switch n.(type) {
		case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt, *ast.ReturnStmt, *ast.BranchStmt:
			found = true
		}
		return !found
	})
	return found
}
