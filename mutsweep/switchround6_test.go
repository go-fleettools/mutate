package main

import (
	"go/ast"
	"go/types"
	"strings"
	"testing"
)

// N2, the review's own shape: the clause `case verdict: return false` of a result type
// verdict that a local shadows. Its zero value is false, spelled as the literal
// `false`; the type is a bool declared in the package, so only the type checker can say
// the literal is the zero. A test that asserts the value reached through the clause
// holds it: the sweep must read it caught and the hook must let the push through.
func TestAShadowedBoolResultReturningFalseFromItsClauseIsCaught(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	const src = `package g

type verdict bool

func allowed(host, deny string) verdict {
	verdict := deny
	switch host {
	case verdict:
		return false
	}
	return true
}
`
	const test = `package g

import "testing"

func TestAllowed(t *testing.T) {
	if allowed("evil", "evil") || !allowed("good", "evil") {
		t.Fatal("wrong")
	}
}
`
	work := removalRepo(t, map[string]string{"g.go": "package g\n"}, map[string]string{"g.go": src, "g_test.go": test})
	bin := buildMutate(t)
	var out, errOut strings.Builder
	if c := run([]string{"-dir", work, "-mutate-bin", bin, "--", "go", "test", "./..."}, &out, &errOut); c != 0 {
		t.Fatalf("the sweep exited %d, want 0:\n%s\n%s", c, out.String(), errOut.String())
	}
	if code, _, why := hookOn(t, work, "gitpush -u origin feature"); code != 0 {
		t.Fatalf("the hook exited %d:\n%s", code, why)
	}
	// The exit says nothing of the verdict: read the verdict of the clause itself.
	if got := sweepClause(t, bin, src, test); got.verdict != caught {
		t.Errorf("verdict %q (%s), want %q", got.verdict, got.note, caught)
	}
}

// The guards a nil could reach, asserted by the value they return.
func TestAResultNobodyGaveATypeHasNoLiteral(t *testing.T) {
	if got := zeroLiteral(nil); got != "" {
		t.Errorf("zeroLiteral(nil) = %q, want none", got)
	}
	if got := nonZeroLiteral(fnResult{}, func(ast.Node) string { return "T" }); got != "" {
		t.Errorf("nonZeroLiteral of a result with no type = %q, want none", got)
	}
}

// A function with no result: every reader of its results gets the answer for none.
func TestAFunctionWithNoResultHasNoResultValues(t *testing.T) {
	fset, f := parsed(t, "package g\n\nfunc F(n int) {\n\tswitch n {\n\tcase 1:\n\t\treturn\n\t}\n}\n")
	fd := f.Decls[0].(*ast.FuncDecl)
	if got := resultsOf(fset, f, fd.Type.Results); got != nil {
		t.Errorf("resultsOf = %v, want nil", got)
	}
	if got := resultsIn(fd.Type.Results, nil); got != nil {
		t.Errorf("resultsIn = %v, want nil", got)
	}
	cc := fd.Body.List[0].(*ast.SwitchStmt).Body.List[0].(*ast.CaseClause)
	if !zeroReturn(cc, fd.Type.Results) {
		t.Error("a bare return of a function with no result is the zero return")
	}
	ret := cc.Body[0].(*ast.ReturnStmt)
	if got := nonZeroResults(fset, f, nil, fd.Type.Results, ret); got != nil {
		t.Errorf("nonZeroResults = %v, want nil", got)
	}
}

// A result the checker could not resolve gets the invalid type, never a nil one.
func TestAnUnresolvedResultTypeIsInvalidNotNil(t *testing.T) {
	fset, f := parsed(t, "package g\n\nimport \"time\"\n\nfunc F() time.Duration { return 0 }\n")
	fd := f.Decls[1].(*ast.FuncDecl)
	if rs := resultsIn(fd.Type.Results, nil); len(rs) != 1 || rs[0].typ != types.Typ[types.Invalid] {
		t.Errorf("no view: results %v, want one of the invalid type", rs)
	}
	if rs := resultsOf(fset, f, fd.Type.Results); len(rs) != 1 || rs[0].typ != types.Typ[types.Invalid] {
		t.Errorf("resultsOf = %v, want one of the invalid type", rs)
	}
}

// A switch with no init, taken out, is not wrapped: the exact mutation.
func TestAnInitlessSwitchTakenOutIsExactly(t *testing.T) {
	got := takenOutOf(t, "package g\n\nfunc F(s string) int {\n\tswitch s {\n\tcase \"a\":\n\t\treturn 0\n\t}\n\treturn 0\n}\n")
	const want = "if false { return 0; _ = []any{\"a\"} }; switch s {\n\t"
	if got != want {
		t.Errorf("mutation %q, want %q", got, want)
	}
}

// A function with no result, a clause of its switch: the guard it yields.
func TestAClauseOfAFunctionWithNoResultYieldsItsGuard(t *testing.T) {
	src := "package g\n\nfunc F(n int) {\n\tswitch n {\n\tcase 1:\n\t\treturn\n\t}\n}\n"
	got := takenOutOf(t, src)
	const want = "if false { return; _ = []any{1} }; switch n {\n\t"
	if got != want {
		t.Errorf("mutation %q, want %q", got, want)
	}
}

// A function with no result, a clause that does more than return: the clause is
// replaced by a bare return, spelled with nothing after it (no result to list).
func TestAClauseOfAFunctionWithNoResultIsReplacedByABareReturn(t *testing.T) {
	src := "package g\n\nfunc F(n int) {\n\tswitch n {\n\tcase 1:\n\t\tprintln(n)\n\t\treturn\n\t}\n}\n"
	got := takenOutOf(t, src)
	if !strings.HasSuffix(got, "if false { println(n)\n\t\treturn }; return") {
		t.Errorf("mutation %q, want one ending in a bare return with nothing after it", got)
	}
}

// typedZero reads a clause of ONE statement: a second one after the return is dead
// code, and is no zero return, by value. This test holds no clause without a
// statement, so deleting the guard gives a wrong value here and no panic.
func TestATypedZeroClauseHoldsExactlyOneStatement(t *testing.T) {
	fset, f := parsed(t, "package g\n\nfunc F(n int) int {\n\tswitch n {\n\tcase 1:\n\t\treturn 0\n\t\tprintln()\n\tcase 3:\n\t\treturn 0\n\t}\n\treturn 1\n}\n")
	info := checkedInfo("g", fset, []*ast.File{f})
	fd := f.Decls[0].(*ast.FuncDecl)
	rs := resultsIn(fd.Type.Results, info)
	cl := fd.Body.List[0].(*ast.SwitchStmt).Body.List
	for i, want := range []bool{false, true} {
		if got := typedZero(cl[i].(*ast.CaseClause), rs, info); got != want {
			t.Errorf("clause %d: typedZero = %v, want %v", i+1, got, want)
		}
	}
}

// A clause of no statement has nothing to read: no zero return. Without the guard it
// indexes an empty body and panics; the panic is taken here and reported as the wrong
// value it is, so the verdict does not depend on which test runs first.
func TestATypedZeroClauseOfNoStatementIsNoZeroReturn(t *testing.T) {
	fset, f := parsed(t, "package g\n\nfunc F(n int) int {\n\tswitch n {\n\tcase 2:\n\t}\n\treturn 1\n}\n")
	info := checkedInfo("g", fset, []*ast.File{f})
	fd := f.Decls[0].(*ast.FuncDecl)
	rs := resultsIn(fd.Type.Results, info)
	cc := fd.Body.List[0].(*ast.SwitchStmt).Body.List[0].(*ast.CaseClause)
	got := func() (zero bool) {
		defer func() {
			if recover() != nil {
				zero = true
			}
		}()
		return typedZero(cc, rs, info)
	}()
	if got {
		t.Error("a clause of no statement read as a zero return (or was indexed past its end)")
	}
}

// staticZero of an expression the checker recorded nothing on is no answer: the zero
// TypeAndValue is neither nil, nor a constant, nor a typed literal. The guard keeping
// this is equivalent to the tests below it (every later branch reads false on the zero
// value), so the value is what is asserted.
func TestAnExpressionTheCheckerHasNothingOnIsNoZero(t *testing.T) {
	fset, f := parsed(t, "package g\n\nfunc F() struct{} { return struct{}{} }\n")
	info := checkedInfo("g", fset, []*ast.File{f})
	ret := f.Decls[0].(*ast.FuncDecl).Body.List[0].(*ast.ReturnStmt)
	rs := resultsIn(f.Decls[0].(*ast.FuncDecl).Type.Results, info)
	if !staticZero(ret.Results[0], rs[0], info) {
		t.Fatal("an empty struct literal the checker typed is a zero")
	}
	delete(info.Types, ret.Results[0])
	if staticZero(ret.Results[0], rs[0], info) {
		t.Error("the same literal, unrecorded, must not be called a zero")
	}
}
