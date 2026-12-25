package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// A kept guard (its unconditional return went, the refusal now sits elsewhere in the
// function) falls through, so EVERY `if` and clause inside it must be held by an
// assertion: a statement that matches the base's text has not the base's role, since
// the base ran it before a return and the head does not. These rows go through judged().
const (
	mvIfBase = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tif b > 0 {\n\t\t\tb++\n\t\t}\n\t\treturn b\n\t}\n\treturn 0\n}\n"
	// The base's statement went to the other refusal; the kept guard holds a gate of the same text.
	mvIfMoved = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tif b > 0 {\n\t\t\ta = 1\n\t\t}\n\t}\n\tif 0 > a {\n\t\tif b > 0 {\n\t\t\tb++\n\t\t}\n\t\treturn b\n\t}\n\treturn 0\n}\n"
	// The same, with another text for the gate.
	mvIfMovedNew = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tif b > 1 {\n\t\t\ta = 1\n\t\t}\n\t}\n\tif 0 > a {\n\t\tif b > 0 {\n\t\t\tb++\n\t\t}\n\t\treturn b\n\t}\n\treturn 0\n}\n"
	// The kept guard still holds the base's statement, as it was.
	mvIfStays = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tif b > 0 {\n\t\t\tb++\n\t\t}\n\t}\n\tif 0 > a {\n\t\tif b > 0 {\n\t\t\tb++\n\t\t}\n\t\treturn b\n\t}\n\treturn 0\n}\n"
	// A new wrapper of the same condition around the base's statement (line 7).
	mvIfNested = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tif b > 0 {\n\t\t\tb -= 5\n\t\t\tif b > 0 {\n\t\t\t\tb++\n\t\t\t}\n\t\t}\n\t}\n\tif 0 > a {\n\t\tif b > 0 {\n\t\t\tb++\n\t\t}\n\t\treturn b\n\t}\n\treturn 0\n}\n"
	// A statement whose text differs from the base's only inside a string literal.
	mvLitBase = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tif b > 0 {\n\t\t\ta = len(\"p q\") - 4\n\t\t}\n\t\treturn b\n\t}\n\treturn 0\n}\n"
	mvLitHead = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tif b > 0 {\n\t\t\ta = len(\"p  q\") - 4\n\t\t}\n\t}\n\tif 0 > a {\n\t\tif b > 0 {\n\t\t\ta = len(\"p q\") - 4\n\t\t}\n\t\treturn b\n\t}\n\treturn 0\n}\n"

	mvClauseBase  = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tswitch {\n\t\tcase b > 0:\n\t\t\treturn 2\n\t\t}\n\t\treturn b\n\t}\n\treturn 0\n}\n"
	mvClauseMoved = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tswitch {\n\t\tcase b > 0:\n\t\t\ta = 1\n\t\t}\n\t}\n\tif 0 > a {\n\t\tswitch {\n\t\tcase b > 0:\n\t\t\treturn 2\n\t\t}\n\t\treturn b\n\t}\n\treturn 0\n}\n"
	mvClauseStays = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tswitch {\n\t\tcase b > 0:\n\t\t\treturn 2\n\t\t}\n\t}\n\tif 0 > a {\n\t\tswitch {\n\t\tcase b > 0:\n\t\t\treturn 2\n\t\t}\n\t\treturn b\n\t}\n\treturn 0\n}\n"
)

// An implied guard answers a base refusal only when no guard of the old condition
// stayed in the head: the control (nothing stayed) is answered, the same with one
// stayed guard is a plain removal. condsOf counts every `if` and clause, refusal or not.
func TestAnImpliedGuardDoesNotAnswerWhileTheOldGuardStays(t *testing.T) {
	u := ref{cond: "a < 0", body: "return b", line: 4}
	r := ref{cond: "0 > a", body: "return b", line: 9}
	if got := answered("f.go", "F", []ref{u}, []ref{r}, nil); len(got) != 0 {
		t.Fatalf("control: an implied guard, nothing stayed, yet %+v", got)
	}
	got := answered("f.go", "F", []ref{u}, []ref{r}, map[string]int{"a < 0": 1})
	if len(got) != 1 || got[0].changed {
		t.Fatalf("a guard of the old condition stayed, yet %+v", got)
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "f.go", mvClauseMoved, 0)
	if err != nil {
		t.Fatal(err)
	}
	conds := condsOf(fset, f.Decls[0].(*ast.FuncDecl).Body, map[string]int{})
	if conds["a < 0"] != 1 || conds["0 > a"] != 1 || conds["b > 0"] != 2 {
		t.Errorf("condsOf = %v", conds)
	}
}

// The guards that stayed are counted per key, as the refusals are: over every
// declaration of a key (`func _` twice), and for the package level, whose refusals
// sit in function literals. Counting only the last declaration, or nothing for the
// package level (a nil map: the hook panicked), let the implied guard answer while a
// guard of the old condition stayed. Each pair: the stayed guard, then the control
// without it, which the implication does answer.
func TestTheGuardsThatStayedAreCountedPerKey(t *testing.T) {
	const (
		twoBase  = "package g\n\nfunc _(a, b int) int {\n\treturn 0\n}\n\nfunc _(a, b int) int {\n\tif a < 0 {\n\t\treturn b\n\t}\n\treturn 0\n}\n"
		twoStays = "package g\n\nfunc _(a, b int) int {\n\tif a < 0 {\n\t\tb++\n\t}\n\treturn b\n}\n\nfunc _(a, b int) int {\n\tif 0 > a {\n\t\treturn b\n\t}\n\treturn 0\n}\n"
		twoNone  = "package g\n\nfunc _(a, b int) int {\n\treturn b\n}\n\nfunc _(a, b int) int {\n\tif 0 > a {\n\t\treturn b\n\t}\n\treturn 0\n}\n"
		pkgBase  = "package g\n\nvar G = func(a, b int) int {\n\treturn b\n}\n\nvar F = func(a, b int) int {\n\tif a < 0 {\n\t\treturn b\n\t}\n\treturn 0\n}\n"
		pkgStays = "package g\n\nvar G = func(a, b int) int {\n\tif a < 0 {\n\t\tb++\n\t}\n\treturn b\n}\n\nvar F = func(a, b int) int {\n\tif 0 > a {\n\t\treturn b\n\t}\n\treturn 0\n}\n"
		pkgNone  = "package g\n\nvar G = func(a, b int) int {\n\treturn b\n}\n\nvar F = func(a, b int) int {\n\tif 0 > a {\n\t\treturn b\n\t}\n\treturn 0\n}\n"
	)
	for _, tc := range []struct {
		name, base, head string
		kept             bool
	}{
		{"two declarations of a key, a guard stayed in the first", twoBase, twoStays, true},
		{"two declarations of a key, nothing stayed", twoBase, twoNone, false},
		{"package level, a guard stayed in another literal", pkgBase, pkgStays, true},
		{"package level, nothing stayed", pkgBase, pkgNone, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := beRepo(t, tc.base, tc.head)
			var lines []int
			for i, n := 1, strings.Count(tc.head, "\n"); i <= n; i++ {
				lines = append(lines, i)
			}
			beSweep(t, tc.head, lines)
			v := judged(t, work)
			if got := len(v.removed) != 0; got != tc.kept {
				t.Errorf("removal kept = %v, want %v: %+v", got, tc.kept, v)
			}
		})
	}
}

func TestEveryConditionInAKeptGuardMustBeHeldByAnAssertion(t *testing.T) {
	for _, tc := range []struct {
		name, base, head string
		panicLine        int // a line caught by PANIC only; 0: none
		skipLine         int // a line the sweep never asked about; 0: none
		kept             bool
	}{
		{"if form, moved gate, PANIC", mvIfBase, mvIfMoved, 5, 0, true},
		{"if form, moved gate, never asked about", mvIfBase, mvIfMoved, 0, 5, true},
		// #119 flip (R3): at a=-1, b=1 the base returns 2; the head sets a = 1 in the
		// kept guard, skips `if 0 > a` and returns 0. The refusal narrowed: refused.
		{"if form, moved gate, every line held", mvIfBase, mvIfMoved, 0, 0, true},
		{"if form, moved gate, another text, PANIC", mvIfBase, mvIfMovedNew, 5, 0, true},
		{"clause form, moved gate, PANIC", mvClauseBase, mvClauseMoved, 6, 0, true},
		{"clause form, moved gate, never asked about", mvClauseBase, mvClauseMoved, 0, 6, true},
		// A clause with no return is no site, so no sweep can hold it: refused.
		{"clause form, moved gate, every line asked", mvClauseBase, mvClauseMoved, 0, 0, true},
		{"if form, base statement stays, PANIC", mvIfBase, mvIfStays, 5, 0, true},
		{"if form, base statement stays, never asked about", mvIfBase, mvIfStays, 0, 5, true},
		// #119 flip (R3): at a=-1, b=1 the base returns 2; the head runs b++ twice
		// (kept guard, then `if 0 > a`) and returns 3. Another value: refused.
		{"if form, base statement stays, every line held", mvIfBase, mvIfStays, 0, 0, true},
		{"clause form, base clause stays, PANIC", mvClauseBase, mvClauseStays, 6, 0, true},
		{"clause form, base clause stays, never asked about", mvClauseBase, mvClauseStays, 0, 6, true},
		{"if form, wrapper around a base statement, inner never asked about", mvIfBase, mvIfNested, 0, 7, true},
		{"if form, wrapper around a base statement, outer never asked about", mvIfBase, mvIfNested, 0, 5, true},
		// #119 flip (R3): at a=-1, b=1 the base returns 2; the head's kept guard sets
		// b = -4, so `if 0 > a` skips b++ and returns -4. Another value: refused.
		{"if form, wrapper around a base statement, every line held", mvIfBase, mvIfNested, 0, 0, true},
		{"if form, text differs in a literal, never asked about", mvLitBase, mvLitHead, 0, 5, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := beRepo(t, tc.base, tc.head)
			var needed []entry
			if tc.panicLine != 0 {
				needed = append(needed, entry{Line: tc.panicLine, Verdict: caughtByPanic})
			}
			var lines []int
			for i, n := 1, strings.Count(tc.head, "\n"); i <= n; i++ {
				if i != tc.skipLine {
					lines = append(lines, i)
				}
			}
			beSweep(t, tc.head, lines, needed...)
			v := judged(t, work)
			if got := len(v.removed) != 0; got != tc.kept {
				t.Errorf("removal kept = %v, want %v: %+v", got, tc.kept, v)
			}
		})
	}
}
