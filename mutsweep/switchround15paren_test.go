package main

import "testing"

// c4bcd69 reads a parenthesised empty literal through ast.Unparen in staticZero. By value:
// `return (P{})` is the zero of P on the typed walk, so the default is a zero default, not
// an unknown one: it is judged by a non-zero value in place of the zeros (alt, altTo, no
// remedy), and never by the maybeZero fallback (maybeFrom, remedy).
func TestAParenthesisedEmptyLiteralDefaultIsReadAsAZeroByValue(t *testing.T) {
	g := defaultOf(t, "package g\n\ntype P struct{ n int }\n\nfunc F(n int) P {\n\tswitch {\n\tcase n > 0:\n\t\treturn P{n: n}\n\tdefault:\n\t\treturn (P{})\n\t}\n}\n", nil)
	if g.alt != "a non-zero value of each result in place of the zeros" {
		t.Fatalf("alt = %q, want the non-zero-value mutant of a zero default", g.alt)
	}
	if !g.mustJudge || g.altTo == "" || g.remedy != "" || g.maybeFrom != "" || g.maybeTo != "" {
		t.Fatalf("want a zero default with a mutant and no remedy or maybe-fallback, got mustJudge %v altTo %q remedy %q maybeFrom %q maybeTo %q",
			g.mustJudge, g.altTo, g.remedy, g.maybeFrom, g.maybeTo)
	}
}
