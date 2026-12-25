package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"
)

const unknownSrc = "package g\n\nimport \"errors\"\n\nvar ErrX = errors.New(\"x\")\n\nfunc F(a int) int {\n\treturn a\n}\n"

func parseUnknown(t *testing.T) (*token.FileSet, *ast.File) {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "g.go", unknownSrc, 0)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	return fset, f
}

// paramsAt with no type information is the empty set, whatever function holds pos.
func TestParamsAtNilInfoByValue(t *testing.T) {
	_, f := parseUnknown(t)
	fn := f.Decls[2].(*ast.FuncDecl)
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("paramsAt(f, pos in F, nil) panicked with %v, want an empty set", r)
		}
	}()
	if got := paramsAt(f, fn.Body.Pos(), nil); got == nil || len(got) != 0 {
		t.Errorf("paramsAt(f, pos in F, nil) = %v, want an empty non-nil set", got)
	}
}

// sentinelsOf with no type information is the empty set, even for a variable declared
// from errors.New.
func TestSentinelsOfNilInfoByValue(t *testing.T) {
	_, f := parseUnknown(t)
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("sentinelsOf(f, nil) panicked with %v, want an empty set", r)
		}
	}()
	if got := sentinelsOf(f, nil); got == nil || len(got) != 0 {
		t.Errorf("sentinelsOf(f, nil) = %v, want an empty non-nil set", got)
	}
}

// neverNilConstructor is false for an expression that is not a call.
func TestNeverNilConstructorNotACallByValue(t *testing.T) {
	for _, e := range []ast.Expr{
		ast.NewIdent("x"),
		&ast.BasicLit{Kind: token.INT, Value: "1"},
		&ast.SelectorExpr{X: ast.NewIdent("errors"), Sel: ast.NewIdent("New")},
	} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("neverNilConstructor(%T) panicked with %v, want false", e, r)
				}
			}()
			if got := neverNilConstructor(e, &types.Info{}); got {
				t.Errorf("neverNilConstructor(%T) = true, want false", e)
			}
		}()
	}
}
