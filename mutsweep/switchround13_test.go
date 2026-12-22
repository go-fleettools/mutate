package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"testing"
)

// Round 13: the clauses of the NOT JUDGED reader and of the package cache that a
// sweep found nothing holding, each asserted by the value it returns.

func clauseOf(t *testing.T, body string) *ast.CaseClause {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "x.go", "package g\n\nfunc F(n int) {\n\tswitch {\n\tdefault:\n"+body+"\n\t}\n}\n", 0)
	if err != nil {
		t.Fatal(err)
	}
	var cc *ast.CaseClause
	ast.Inspect(f, func(n ast.Node) bool {
		if c, ok := n.(*ast.CaseClause); ok {
			cc = c
		}
		return true
	})
	if cc == nil {
		t.Fatal("no clause")
	}
	return cc
}

var intResult = fnResult{typ: types.Typ[types.Int]}

// mustAnswer calls f, the guarded function with the input its guard exists for, and
// fails by name when it panics instead of answering.
func mustAnswer[T any](t *testing.T, fn string, f func() T) T {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("%s failed to answer: %v", fn, r)
		}
	}()
	return f()
}

func TestADefaultShapeThatIsNotAReturnOfTheResultsIsNeverUnknown(t *testing.T) {
	f, _ := parser.ParseFile(token.NewFileSet(), "x.go", "package g\n", 0)
	unk := "time.Duration(0)"
	for _, tt := range []struct {
		name string
		cc   *ast.CaseClause
		rs   []fnResult
	}{
		{"an empty body", &ast.CaseClause{}, []fnResult{intResult}},
		{"no result to return", clauseOf(t, "return"), nil},
		{"a last statement that is not a return", clauseOf(t, "_ = n"), []fnResult{intResult}},
		{"fewer values than results", clauseOf(t, "return "+unk), []fnResult{intResult, intResult}},
		{"more values than results", clauseOf(t, "return "+unk+", "+unk), []fnResult{intResult}},
		{"a statement before the return that does something", clauseOf(t, "n++\nreturn "+unk), []fnResult{intResult}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := mustAnswer(t, "zeroDefaultUnknown", func() bool { return zeroDefaultUnknown(tt.cc, tt.rs, f, nil) })
			if got {
				t.Fatalf("zeroDefaultUnknown = true, want false")
			}
		})
	}
	if !zeroDefaultUnknown(clauseOf(t, "return "+unk), []fnResult{intResult}, f, nil) {
		t.Fatalf("the control (one result, one value, a conversion the checker cannot read) is unknown")
	}
}

func TestAnIdentifierIsUnknownOnlyWhenNothingDeclaresItAndTheCheckerHasNoTypeForIt(t *testing.T) {
	id := ast.NewIdent("Unknown")
	err := fnResult{typ: types.Universe.Lookup("error").Type()}
	// Nothing declares it, no type: unknown (the interface result rules the later
	// fallbacks out, so only this clause can say so).
	if k := zeroKind(id, err, &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{}}, nil); k != kindUnknown {
		t.Fatalf("an undeclared name the checker has nothing on: kind %d, want unknown %d", k, kindUnknown)
	}
	// Nothing declares it but the checker has a type for it: nothing shows it to be
	// anything but a value fixed by the source, so it is not shown to differ either.
	typed := &types.Info{
		Types: map[ast.Expr]types.TypeAndValue{id: {Type: types.Typ[types.Int]}},
		Uses:  map[*ast.Ident]types.Object{},
	}
	if k := zeroKind(id, intResult, typed, nil); k != kindUnknown {
		t.Fatalf("a typed name with no object: kind %d, want unknown %d", k, kindUnknown)
	}
	// Declared (a variable) and the checker has no type for it: a parameter is the
	// caller's value, any other variable holds whatever was put in it.
	v := types.NewVar(token.NoPos, nil, "Unknown", types.Typ[types.Int])
	declared := &types.Info{
		Types: map[ast.Expr]types.TypeAndValue{},
		Uses:  map[*ast.Ident]types.Object{id: v},
	}
	if k := zeroKind(id, err, declared, map[types.Object]bool{v: true}); k != kindNonZero {
		t.Fatalf("a parameter: kind %d, want non-zero %d", k, kindNonZero)
	}
	if k := zeroKind(id, err, declared, map[types.Object]bool{}); k != kindUnknown {
		t.Fatalf("a variable that is no parameter: kind %d, want unknown %d", k, kindUnknown)
	}
}

func TestAFileOutsideThePackageHasNoCachedEntry(t *testing.T) {
	dir := t.TempDir()
	for n, src := range map[string]string{
		"a.go": "package x\n\nvar A = 1\n",
		"b.go": "package y\n\nvar B = 1\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if e := packageOf(dir, "a.go", "x"); e == nil || e.files["a.go"] == nil || e.files["b.go"] != nil {
		t.Fatalf("a.go is a file of package x, got %+v", e)
	}
	if e := packageOf(dir, "b.go", "x"); e != nil {
		t.Fatalf("b.go is a file of package y, want no entry for x, got %+v", e)
	}
	if e := packageOf(dir, "missing.go", "x"); e != nil {
		t.Fatalf("a file that is not there has no entry, got %+v", e)
	}
}
