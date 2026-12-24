package main

import (
	"go/ast"
	"go/types"
	"testing"
)

// staticZero with no type information is no answer: false, not a read of a nil Info.
func TestStaticZeroNilInfoByValue(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("staticZero(e, fnResult{}, nil) panicked with %v, want false", r)
		}
	}()
	if got := staticZero(&ast.Ident{Name: "x"}, fnResult{}, nil); got {
		t.Errorf("staticZero(e, fnResult{}, nil) = true, want false")
	}
}

// staticZero of an expression the checker recorded nothing on is false, whatever the
// result's type: with a result nobody typed, the answer must not reach r.typ.
func TestStaticZeroUnrecordedExprByValue(t *testing.T) {
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}}
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("staticZero(unrecorded e, fnResult{}, empty info) panicked with %v, want false", r)
		}
	}()
	if got := staticZero(&ast.Ident{Name: "x"}, fnResult{}, info); got {
		t.Errorf("staticZero(unrecorded e, fnResult{}, empty info) = true, want false")
	}
}
