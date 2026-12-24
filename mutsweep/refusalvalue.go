package main

// # A REFUSAL WHOSE VALUE CHANGED, AND CAUGHT
//
// The removal check (removed.go) reads a guard whose condition the head still has
// but whose body is not the base's as "its returned value or error changed", and
// refuses it: the body may have lost the refusal. bodyedit.go answers one such
// edit, an inserted condition. This answers another: the guard returns another
// error (a sentinel now wrapped with %w), and nothing else changed.
//
// A sweep that catches the guard by assertion shows that a test sees the guard is
// there, never what it returns: a test that pins an accepting outcome behind the
// condition fails just as well when the guard is deleted. So "the head still
// refuses" is read from the source, and by what is ALLOWED, never by a list of
// what is not. Every one of these has to hold:
//
//  1. the head has exactly one guard of the condition in the function, at the line
//     the removal matched, a REFUSAL as guards.go says it (guardsOfIf,
//     caseGuards), ending in a return;
//  2. the function, head against base, has the same tokens (literals as written)
//     but for results of that return: no statement added, lost or moved, no defer
//     gained, no condition inserted around or inside the guard;
//  3. the function has no named result;
//  4. each result that changed is, on both sides, a call of fmt.Errorf or
//     errors.New, the package resolved against the file's imports, which is never
//     nil; and the arguments of the two calls that are not a literal, a name or a
//     selector of names are the same, once each and in the same order, so that
//     nothing is called again, no longer called or called in another order. A
//     selector can panic, so when the function has a defer, which could recover
//     and return accepting zero results, selectors are held to the same;
//  5. a sweep of the head's own bytes holds the guard line by an ASSERTION.
//
// What changed is then only which error the refusal returns. That is a declared
// change of behaviour, visible in the diff.
//
// What is NOT answered, and stays refused: every other changed result (a
// variable, a literal, a pointer, a boolean, another call); any other change in
// the function; a guard caught by PANIC, survived, hung, or that no sweep of these
// bytes asked about, and a record that cannot be trusted (heldByAssertion); a
// generated file, two guards of the condition, a source that cannot be read or
// parsed. What a caller does with the error is another function's matter.

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/scanner"
	"go/token"
	"path"
	"slices"
	"strconv"
	"strings"
)

// refusalValueChanged says whether r is a kept refusal whose error alone changed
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
	if !ok || !head.refuses || !onlyTheErrorChanged(r.fn, old, head) {
		return false
	}
	return heldByAssertion(v, r.file, now, []int{r.edit.now})
}

// guardNode is one guard as one side has it.
type guardNode struct {
	fset    *token.FileSet
	file    *ast.File
	list    []ast.Stmt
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
	g := guardNode{fset: fset, file: f, list: list}
	if ifs := guardAt(fset, f, line, cond); ifs != nil && (clause == "" || clause == "*") {
		g.refuses = len(guardsOfIf("", file, fset, src, ifs, false, false, false)) > 0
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

// refusalReturn is the return that ends the guard, and the function named key
// that holds it.
func refusalReturn(key string, g guardNode) (*ast.ReturnStmt, *ast.FuncDecl, bool) {
	if len(g.list) == 0 {
		return nil, nil, false
	}
	ret, is := g.list[len(g.list)-1].(*ast.ReturnStmt)
	if !is {
		return nil, nil, false
	}
	for _, d := range g.file.Decls {
		if fd, is := d.(*ast.FuncDecl); is && funcKey(fd) == key && fd.Pos() <= ret.Pos() && ret.End() <= fd.End() {
			return ret, fd, true
		}
	}
	return nil, nil, false
}

// onlyTheErrorChanged says whether the function of the guard is the same on both
// sides but for results of the guard's return that are errors never nil. It
// rewrites those results in both parsed files before comparing.
func onlyTheErrorChanged(key string, old, head guardNode) bool {
	was, wfd, ok1 := refusalReturn(key, old)
	now, nfd, ok2 := refusalReturn(key, head)
	if !ok1 || !ok2 || namedResults(nfd) || len(was.Results) != len(now.Results) {
		return false
	}
	recovers := hasDefer(nfd)
	for i, w := range was.Results {
		n := now.Results[i]
		if exactText(old.fset, w) == exactText(head.fset, n) {
			continue
		}
		wcall, ok1 := errorCall(old.file, w)
		ncall, ok2 := errorCall(head.file, n)
		if !ok1 || !ok2 || !inertArgs(old.fset, wcall, head.fset, ncall, recovers) {
			return false
		}
		was.Results[i] = &ast.Ident{NamePos: w.Pos(), Name: "_"}
		now.Results[i] = &ast.Ident{NamePos: n.Pos(), Name: "_"}
	}
	wfd.Doc, nfd.Doc = nil, nil
	return exactText(old.fset, wfd) == exactText(head.fset, nfd)
}

// exactText is n as its tokens: white space and layout do not count, what is
// inside a literal does. stmtText collapses both, which is too coarse here.
func exactText(fset *token.FileSet, n ast.Node) string {
	var b bytes.Buffer
	printer.Fprint(&b, fset, n)
	var s scanner.Scanner
	s.Init(token.NewFileSet().AddFile("", -1, b.Len()), b.Bytes(), nil, 0)
	var out []string
	for {
		_, tok, lit := s.Scan()
		switch {
		case tok == token.EOF:
			return strings.Join(out, "\x00")
		case tok == token.SEMICOLON:
			lit = ";"
		case lit == "":
			lit = tok.String()
		}
		// The semicolon before a closing brace or parenthesis is layout.
		if (tok == token.RBRACE || tok == token.RPAREN) && len(out) > 0 && out[len(out)-1] == ";" {
			out = out[:len(out)-1]
		}
		out = append(out, lit)
	}
}

// hasDefer says whether fd, or a function literal in it, defers a call.
func hasDefer(fd *ast.FuncDecl) bool {
	found := false
	ast.Inspect(fd, func(n ast.Node) bool {
		_, is := n.(*ast.DeferStmt)
		found = found || is
		return !found
	})
	return found
}

// namedResults says whether fd, or a function literal in it, names a result.
func namedResults(fd *ast.FuncDecl) bool {
	found := false
	ast.Inspect(fd, func(n ast.Node) bool {
		if ft, is := n.(*ast.FuncType); is && ft.Results != nil {
			for _, field := range ft.Results.List {
				found = found || len(field.Names) > 0
			}
		}
		return !found
	})
	return found
}

// errorCall is e when it calls fmt.Errorf or errors.New: the name before the dot
// is the one f imports that package under, and nothing declared in f.
func errorCall(f *ast.File, e ast.Expr) (*ast.CallExpr, bool) {
	call, is := e.(*ast.CallExpr)
	if !is {
		return nil, false
	}
	sel, is := call.Fun.(*ast.SelectorExpr)
	if !is {
		return nil, false
	}
	pkg, is := sel.X.(*ast.Ident)
	if !is || pkg.Obj != nil {
		return nil, false
	}
	for _, spec := range f.Imports {
		// The parser accepted the file, so the path is a quoted string.
		from, _ := strconv.Unquote(spec.Path.Value)
		name := path.Base(from)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		if name == pkg.Name {
			full := from + "." + sel.Sel.Name
			return call, full == "fmt.Errorf" || full == "errors.New"
		}
	}
	return nil, false
}

// inertArgs says whether the arguments of now evaluate what those of was did, and
// nothing that does anything besides: see evaluated. Each one of was is there
// once, in the same order, so none is run twice, dropped or moved.
func inertArgs(wfset *token.FileSet, was *ast.CallExpr, nfset *token.FileSet, now *ast.CallExpr, recovers bool) bool {
	return slices.Equal(evaluated(wfset, was, recovers), evaluated(nfset, now, recovers))
}

// evaluated is the text of each argument of call whose evaluation may do
// something: all but literals and names, and but selectors of names too, unless a
// panic can be recovered, since a selector panics through a nil value.
func evaluated(fset *token.FileSet, call *ast.CallExpr, recovers bool) []string {
	var out []string
	for _, a := range call.Args {
		if _, selects := a.(*ast.SelectorExpr); !isName(a) || selects && recovers {
			out = append(out, exactText(fset, a))
		}
	}
	return out
}

// isName says whether e is a literal, a name or a selector of names.
func isName(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.BasicLit, *ast.Ident:
		return true
	case *ast.SelectorExpr:
		return isName(x.X)
	}
	return false
}
