package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"sync/atomic"
	"testing"
)

// countChecks counts the runs of the type checker while the test runs. The nil
// checks on a function's results (#91 review) save a run of it, which no result shows:
// the count is what a test can assert, so deleting one is a failure, not a slower run.
func countChecks(t *testing.T) *atomic.Int64 {
	t.Helper()
	var n atomic.Int64
	old := runChecker
	runChecker = func(c *types.Config, name string, fset *token.FileSet, files []*ast.File, info *types.Info) {
		n.Add(1)
		old(c, name, fset, files, info)
	}
	t.Cleanup(func() { runChecker = old })
	return &n
}

func parsed(t *testing.T, src string) (*token.FileSet, *ast.File) {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "g.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	return fset, f
}

func TestAFunctionWithNoResultIsNeverTypeChecked(t *testing.T) {
	src := "package x\n\nfunc F(k int) {\n\tswitch k {\n\tcase 1:\n\t\treturn\n\t}\n}\n"
	fset, f := parsed(t, src)
	fn := f.Decls[0].(*ast.FuncDecl)
	ret := fn.Body.List[0].(*ast.SwitchStmt).Body.List[0].(*ast.CaseClause).Body[0].(*ast.ReturnStmt)
	n := countChecks(t)
	if rs := resultsOf(fset, f, fn.Type.Results); rs != nil {
		t.Errorf("results %v of a function with none", rs)
	}
	if vals := nonZeroResults(fset, f, []byte(src), fn.Type.Results, ret); vals != nil {
		t.Errorf("values %v of a function with no result", vals)
	}
	if got := n.Load(); got != 0 {
		t.Errorf("the checker ran %d times for a function with no result, want 0", got)
	}
	// The control: a function with a result is checked, once per reading.
	src = "package x\n\nfunc F(k int) bool {\n\tswitch k {\n\tcase 1:\n\t\treturn false\n\t}\n\treturn true\n}\n"
	fset, f = parsed(t, src)
	fn = f.Decls[0].(*ast.FuncDecl)
	ret = fn.Body.List[0].(*ast.SwitchStmt).Body.List[0].(*ast.CaseClause).Body[0].(*ast.ReturnStmt)
	resultsOf(fset, f, fn.Type.Results)
	nonZeroResults(fset, f, []byte(src), fn.Type.Results, ret)
	if got := n.Load(); got != 2 {
		t.Errorf("the checker ran %d times for a function with a result, want 2", got)
	}
}

func TestAClauseOfAFunctionWithNoResultReadsNoPackage(t *testing.T) {
	src := "package x\n\nfunc F(k int) {\n\tswitch k {\n\tcase 1:\n\t\treturn\n\tdefault:\n\t\treturn\n\t}\n}\n"
	n := countChecks(t)
	gs, err := guardsIn(t.TempDir(), "g.go", []byte(src), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(gs) == 0 {
		t.Fatal("no guard found")
	}
	if got := n.Load(); got != 0 {
		t.Errorf("the checker ran %d times, want 0", got)
	}
}
