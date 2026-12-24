package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"testing"
)

// TestNeverNilConstructorReceiverNotANameByValue holds the fact neverNilConstructor
// relies on since its `if !ok` after the receiver's assertion went (27160e2): a
// receiver that is not a plain name asserts to a nil *ast.Ident, which info.Uses
// never holds, so the call is not a constructor. Each receiver below carries an
// identifier that IS recorded as the errors package, so only the name test could
// have refused it; the control proves the same info answers true for errors.New.
func TestNeverNilConstructorReceiverNotANameByValue(t *testing.T) {
	errorsPkg := types.NewPackage("errors", "errors")
	inner := ast.NewIdent("errors")
	info := &types.Info{Uses: map[*ast.Ident]types.Object{
		inner: types.NewPkgName(token.NoPos, nil, "errors", errorsPkg),
	}}
	call := func(x ast.Expr) ast.Expr {
		return &ast.CallExpr{Fun: &ast.SelectorExpr{X: x, Sel: ast.NewIdent("New")}}
	}

	if !neverNilConstructor(call(inner), info) {
		t.Fatalf("control: neverNilConstructor(errors.New(...)) = false, want true")
	}
	if !neverNilConstructor(call(&ast.ParenExpr{X: inner}), info) {
		t.Fatalf("control: neverNilConstructor((errors).New(...)) = false, want true")
	}

	for name, x := range map[string]ast.Expr{
		"call":     &ast.CallExpr{Fun: inner},                           // errors().New(...)
		"selector": &ast.SelectorExpr{X: ast.NewIdent("v"), Sel: inner}, // v.errors.New(...)
		"index":    &ast.IndexExpr{X: inner, Index: ast.NewIdent("i")},  // errors[i].New(...)
		"star":     &ast.StarExpr{X: inner},                             // (*errors).New(...)
	} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%s: neverNilConstructor panicked with %v, want false", name, r)
				}
			}()
			if neverNilConstructor(call(x), info) {
				t.Errorf("%s: neverNilConstructor = true for a receiver that is not a name, want false", name)
			}
		}()
	}
	if _, held := info.Uses[nil]; held {
		t.Errorf("info.Uses holds a nil key: the comma-ok assertion no longer stands for the removed test")
	}
}

// TestReadSiblingOfADirectoryIsNil holds what replaced readSibling's Lstat pre-check
// (bdb2de6): a path that is not a regular file and not a link — here a directory,
// which an O_NOFOLLOW open accepts — is refused by the Stat of the opened handle.
func TestReadSiblingOfADirectoryIsNil(t *testing.T) {
	dir := t.TempDir()
	if fi, err := os.Stat(dir); err != nil || fi.Mode().IsRegular() {
		t.Fatalf("control: %q is not a directory (%v, %v)", dir, fi, err)
	}
	if got := readSibling(dir); got != nil {
		t.Errorf("readSibling(directory) = %q, want nil", got)
	}
}

// TestParamsAtOutsideEveryFunctionWithCheckedInfo holds the FuncDecl containment test
// of paramsAt: with a checked Info, whose Defs hold every parameter, a position before
// the first function and one just past the end of the last (End() itself, which is
// not inside it) are in no function, so no parameter is chosen by a caller there.
func TestParamsAtOutsideEveryFunctionWithCheckedInfo(t *testing.T) {
	const src = "package g\n\nfunc A() {}\n\nvar B = func() {}\n\nfunc C(n int) int { return n }\n"
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	info := checkedInfo("g", fset, []*ast.File{f})
	last := f.Decls[len(f.Decls)-1]
	if got := len(paramsAt(f, last.Pos()+1, info)); got != 1 {
		t.Fatalf("control: paramsAt inside C = %d parameters, want 1", got)
	}
	for name, pos := range map[string]token.Pos{
		"package clause":     f.Package,
		"just after the end": last.End(),
	} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("paramsAt at the %s failed to answer: %v", name, r)
				}
			}()
			if got := paramsAt(f, pos, info); len(got) != 0 {
				t.Errorf("paramsAt at the %s: %d parameters, want 0", name, len(got))
			}
		}()
	}
}
