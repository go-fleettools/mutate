package main

import (
	"go/ast"
	"go/types"
	"testing"
)

// panicFree is false for a selector whose operand is not a name (a call, an index),
// and it decides that before it reads the type information, which may be nil.
func TestPanicFreeNonIdentSelectorByValue(t *testing.T) {
	for _, c := range []struct {
		name string
		x    ast.Expr
	}{
		{"call", &ast.CallExpr{Fun: ast.NewIdent("f")}},
		{"index", &ast.IndexExpr{X: ast.NewIdent("a"), Index: ast.NewIdent("i")}},
	} {
		sel := &ast.SelectorExpr{X: c.x, Sel: ast.NewIdent("m")}
		for _, v := range []struct {
			name string
			info *types.Info
		}{
			{"nil info", nil},
			{"empty info", &types.Info{}},
		} {
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("panicFree(selector of a %s, %s) panicked with %v, want false", c.name, v.name, r)
					}
				}()
				if got := panicFree(sel, v.info); got {
					t.Errorf("panicFree(selector of a %s, %s) = true, want false", c.name, v.name)
				}
			}()
		}
	}
}
