package main

import (
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"testing"
)

// constAlt names a literal only for a recorded constant that is the zero of its kind:
// no value, or a value that is not zero, gives "" and a zero gives a non-zero literal.
func TestConstAltByValue(t *testing.T) {
	e := &ast.Ident{Name: "c"}
	for _, c := range []struct {
		name string
		tv   types.TypeAndValue
		want string
	}{
		{"not a constant", types.TypeAndValue{}, ""},
		{"non-zero int", types.TypeAndValue{Value: constant.MakeInt64(1)}, ""},
		{"non-empty string", types.TypeAndValue{Value: constant.MakeString("a")}, ""},
		{"true", types.TypeAndValue{Value: constant.MakeBool(true)}, ""},
		{"zero int", types.TypeAndValue{Value: constant.MakeInt64(0)}, "1"},
		{"empty string", types.TypeAndValue{Value: constant.MakeString("")}, `"mutsweep"`},
		{"false", types.TypeAndValue{Value: constant.MakeBool(false)}, "1 == 1"},
	} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("constAlt(%s) panicked with %v, want %q", c.name, r, c.want)
				}
			}()
			info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{e: c.tv}}
			if got := constAlt(e, info); got != c.want {
				t.Errorf("constAlt(%s) = %q, want %q", c.name, got, c.want)
			}
		}()
	}
}

// siblingValue with no type view is "" even for a neighbour that returns a bare name,
// which is the one shape that reaches the checker's maps.
func TestSiblingValueNilInfoNameByValue(t *testing.T) {
	const src = "package g\n\nvar v int\n\nfunc F(n int) int {\n\tswitch {\n\tcase n < 0:\n\t\treturn v\n\tdefault:\n\t\treturn 0\n\t}\n}\n"
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "g.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	sw := f.Decls[1].(*ast.FuncDecl).Body.List[0].(*ast.SwitchStmt)
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("siblingValue(neighbour returning v, nil info) panicked with %v, want %q", r, "")
		}
	}()
	got := siblingValue([]byte(src), func(p token.Pos) int { return fset.Position(p).Offset },
		caseGuard{stmt: sw, clause: sw.Body.List[1].(*ast.CaseClause)}, 0, 1, "0", nil)
	if got != "" {
		t.Errorf("siblingValue(neighbour returning v, nil info) = %q, want %q", got, "")
	}
}
