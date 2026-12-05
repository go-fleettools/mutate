package main

// Round 5 of #57: both sides of the guards the sweep found held only by luck.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// A body that is not Go, or that has none, is not a refusal; the parser recovers a
// partial tree from the first, whose return would read as one.
func TestARefusalBodyThatDoesNotParseOrIsAbsentIsNotOne(t *testing.T) {
	for _, body := range []string{"", "{ return errors.New(\"x\") ) }", "{ return errors.New(\"x\"", "{ return errors.New(\"x\") }"} {
		want := body == "{ return errors.New(\"x\") }"
		if got := answers(t, "refusesBody", func() bool { return refusesBody(body) }); got != want {
			t.Errorf("refusesBody(%q) = %v, want %v", body, got, want)
		}
	}
}

// answers runs f and turns a panic into an assertion failure: a guard whose absence
// crashes is held by what it is for, not by the crash.
func answers(t *testing.T, what string, f func() bool) (got bool) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("%s panicked: %v", what, r)
		}
	}()
	return f()
}

func cmpOf(t *testing.T, fset *token.FileSet, src string) *ast.BinaryExpr {
	t.Helper()
	e, err := parser.ParseExprFrom(fset, "", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	return e.(*ast.BinaryExpr)
}

// Two comparisons of one left operand contradict only when they are `==` to two
// different literals of one kind, or opposite operators over one right operand.
func TestContradictReadsBothSidesOfItsLiteralRule(t *testing.T) {
	for _, tt := range []struct {
		a, b string
		want bool
	}{
		{"x == 1", "x == 2", true},
		{"x == 1", "x == 0x1", false},
		{"x == 1", "x == y", false},
		{"x == y", "x == 1", false},
		{"x == 1", "x != 2", false},
		{"x != 1", "x == 2", false},
		{"x == 1", "x == \"a\"", false},
		{"x == 1", "x != 1", true},
		{"x == 1", "x == 1", false},
	} {
		fset := token.NewFileSet()
		a, b := cmpOf(t, fset, tt.a), cmpOf(t, fset, tt.b)
		if got := answers(t, "contradict", func() bool { return contradict(fset, a, b) }); got != tt.want {
			t.Errorf("contradict(%s, %s) = %v, want %v", tt.a, tt.b, got, tt.want)
		}
	}
}
