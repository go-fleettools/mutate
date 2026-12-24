package main

import "testing"

// guardsInUntyped must report a parse error, not walk a partial tree.
func TestGuardsInUntypedParseErrorByValue(t *testing.T) {
	gs, err := guardsInUntyped(".", "bad.go", []byte("package p\nfunc f( {\n"))
	if err == nil {
		t.Errorf("guardsInUntyped(unparsable source) error = nil, want a parse error (guards %v)", gs)
	}
	if gs != nil {
		t.Errorf("guardsInUntyped(unparsable source) guards = %v, want nil", gs)
	}
}

// zeroLiteral of a nil type is "" (the zero fnResult). A panic is turned into an
// assertion failure so that the guard's removal fails by value, not only by crash.
func TestZeroLiteralNilTypeByValue(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("zeroLiteral(nil) panicked with %v, want %q", r, "")
		}
	}()
	if got := zeroLiteral(nil); got != "" {
		t.Errorf("zeroLiteral(nil) = %q, want %q", got, "")
	}
}

// nonZeroLiteral of the zero fnResult is "".
func TestNonZeroLiteralNilTypeByValue(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("nonZeroLiteral(fnResult{}) panicked with %v, want %q", r, "")
		}
	}()
	if got := nonZeroLiteral(fnResult{}, nil); got != "" {
		t.Errorf("nonZeroLiteral(fnResult{}) = %q, want %q", got, "")
	}
}
