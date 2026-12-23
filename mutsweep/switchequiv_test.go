package main

import (
	"go/ast"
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
