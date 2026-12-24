package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// translate of no recorded info is no answer: nil, not a walk over a nil Info.
func TestTranslateNilInfoByValue(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "a.go", "package p\nvar x = 1\n", 0)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	var _ ast.Node = f
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("translate(nil, f, f) panicked with %v, want nil", r)
		}
	}()
	if got := translate(nil, f, f); got != nil {
		t.Errorf("translate(nil, f, f) = %v, want nil", got)
	}
}
