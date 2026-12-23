package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"
)

// typedZeroClause is the first case clause of the switch in `func f(x int) (int, error) { switch x { <clause> } }`.
func typedZeroClause(t *testing.T, clause string) *ast.CaseClause {
	t.Helper()
	src := "package p\nfunc f(x int) (int, error) {\n\tswitch x {\n\t" + clause + "\n\t}\n\treturn 0, nil\n}\n"
	f, err := parser.ParseFile(token.NewFileSet(), "a.go", src, 0)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	var cc *ast.CaseClause
	ast.Inspect(f, func(n ast.Node) bool {
		if c, ok := n.(*ast.CaseClause); ok && cc == nil {
			cc = c
		}
		return true
	})
	if cc == nil {
		t.Fatalf("no case clause in %q", clause)
	}
	return cc
}

// typedZero is false for a clause that is not a return of exactly as many values as
// there are results, whatever the checker says; a wrong shape must not be indexed.
func TestTypedZeroShapeByValue(t *testing.T) {
	two := []fnResult{{}, {}}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}}
	for _, c := range []struct {
		name, clause string
	}{
		{"not a return", "default:\n\t\tx++"},
		{"fewer results", "default:\n\t\treturn 0"},
		{"bare return", "default:\n\t\treturn"},
		{"more results", "default:\n\t\treturn 0, nil, nil"},
		{"right arity, nothing recorded", "default:\n\t\treturn 0, nil"},
	} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("typedZero(%s) panicked with %v, want false", c.name, r)
				}
			}()
			if got := typedZero(typedZeroClause(t, c.clause), two, info); got {
				t.Errorf("typedZero(%s) = true, want false", c.name)
			}
		}()
	}
}

// constAlt with no type information is "": no literal, not a read of a nil Info.
func TestConstAltNilInfoByValue(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("constAlt(e, nil) panicked with %v, want %q", r, "")
		}
	}()
	if got := constAlt(&ast.BasicLit{Kind: token.INT, Value: "0"}, nil); got != "" {
		t.Errorf("constAlt(e, nil) = %q, want %q", got, "")
	}
}
