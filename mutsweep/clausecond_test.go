package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// guardStmts and innerIfsOf stay closed when the clause at a line cannot be told from
// another: two clauses with the same condition on one line (valid Go, not gofmt'd),
// or no such clause at the line.
func TestAClauseNotFoundUniquelyAtItsLineStaysClosed(t *testing.T) {
	const twoOnALine = "package g\n\nfunc F(a int) int {\n\tswitch {\n\tcase a < 0: return 1; case a < 0: return 2\n\t}\n\treturn 0\n}\n"
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "f.go", twoOnALine, 0)
	if err != nil {
		t.Fatal(err)
	}
	for name, line := range map[string]int{"two clauses": 5, "no clause": 7} {
		list, ok := guardStmts(fset, f, line, "a < 0", "case")
		if list != nil || ok {
			t.Errorf("%s: guardStmts = (%v, %v), want (nil, false)", name, list, ok)
		}
		conds, lines, ok := innerIfsOf("f.go", []byte(twoOnALine), line, "a < 0", "case")
		if conds != nil || lines != nil || ok {
			t.Errorf("%s: innerIfsOf = (%v, %v, %v), want nothing and not ok", name, conds, lines, ok)
		}
	}
}

// innerIfsOf takes every statement of a switch body for a clause and keys it by
// clauseCond, never empty: the parser puts only clauses in a switch body, and a clause
// has a value, or is a default.
func TestClauseCondIsNeverEmpty(t *testing.T) {
	for name, tc := range map[string]struct {
		src  string
		want []string // the key of each clause, in order
	}{
		"one value":          {"switch {\ncase a < 0:\n}", []string{"a < 0"}},
		"several values":     {"switch {\ncase a < 0, b > 1:\n}", []string{"a < 0 || b > 1"}},
		"tagged":             {"switch a {\ncase 1, 2:\n}", []string{"a == 1 || a == 2"}},
		"default alone":      {"switch {\ndefault:\n}", []string{"true"}},
		"default and others": {"switch {\ncase a < 0:\ndefault:\n}", []string{"a < 0", "!(a < 0)"}},
	} {
		t.Run(name, func(t *testing.T) {
			src := "package g\n\nfunc F(a, b int) {\n" + tc.src + "\n}\n"
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, "f.go", src, 0)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			ast.Inspect(f, func(n ast.Node) bool {
				if sw, ok := n.(*ast.SwitchStmt); ok {
					for _, st := range sw.Body.List {
						got = append(got, clauseCond(fset, sw, st.(*ast.CaseClause)))
					}
				}
				return true
			})
			if len(got) != len(tc.want) {
				t.Fatalf("keys = %q, want %q", got, tc.want)
			}
			for i := range got {
				if got[i] == "" || got[i] != tc.want[i] {
					t.Errorf("clause %d key = %q, want %q", i, got[i], tc.want[i])
				}
			}
		})
	}
}

// A switch inside a guard lists every one of its clauses as a condition, keyed as
// caseGuards keys them, with the line each clause starts on.
func TestInnerIfsListsEveryClauseOfASwitchInTheGuard(t *testing.T) {
	const src = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tswitch b {\n\t\tcase 1:\n\t\t\treturn 1\n\t\tdefault:\n\t\t}\n\t\treturn 2\n\t}\n\treturn 0\n}\n"
	conds, lines, ok := innerIfs("f.go", []byte(src), 4, "a < 0")
	want := []string{"case\x00b == 1", "case\x00!(b == 1)"}
	if !ok || len(conds) != len(want) || len(lines) != 2 || lines[0] != 6 || lines[1] != 8 {
		t.Fatalf("innerIfs = %q %v %v, want %q [6 8] true", conds, lines, ok, want)
	}
	for i := range want {
		if conds[i] != want[i] {
			t.Errorf("clause %d = %q, want %q", i, conds[i], want[i])
		}
	}
}
