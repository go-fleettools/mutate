package main

import (
	"strings"
	"testing"
)

// A constant that is not a string is not a message: nonEmptyString answers false for
// it, and must not read it as a string (constant.StringVal panics on a number). The
// panic is recovered into a failure here, so that a guard lifted fails THIS test by an
// assertion, never by a crash of the test binary that another test would cause first.
// The file name sorts before every other test file for the same reason: with
// -failfast this is the first test that reaches a number constant.
func TestANumberConstantIsNotAStringAndNeverPanics(t *testing.T) {
	defer func() {
		if p := recover(); p != nil {
			t.Fatalf("a number constant was read as a string: %v", p)
		}
	}()
	base := messageFn(messageBase, "")
	for _, tc := range []struct {
		name, head string
	}{
		{"a number in place of a string", "package g\n\nfunc F(a int, p string) (bool, int) {\n\tif a < 0 {\n\t\treturn false, 7\n\t}\n\treturn true, 0\n}\n"},
		{"a number joined to a number", "package g\n\nfunc F(a int, p string) (bool, int) {\n\tif a < 0 {\n\t\treturn false, 7 + a\n\t}\n\treturn true, 0\n}\n"},
	} {
		v := judged(t, removalRepo(t, map[string]string{"g.go": base}, map[string]string{"g.go": tc.head}))
		if got := removedOf(v); strings.Join(got, "|") != changedMsg {
			t.Errorf("%s: removed = %q, want %q", tc.name, got, changedMsg)
		}
	}
}
