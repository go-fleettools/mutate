package main

import "testing"

// Sorts with a_panicassert_test.go on purpose (see it): noPanic turns the panic
// of a deleted guard into an assertion.

// parseDecl wants three colon-separated parts. A value with fewer is not a
// declaration: nil, not a read past the end.
func TestParseDeclOfFewerThanThreePartsIsNil(t *testing.T) {
	for _, v := range []string{"", "a.go", "a.go:F"} {
		noPanic(t, "parseDecl("+v+")", func() {
			if d := parseDecl(v); d != nil {
				t.Errorf("parseDecl(%q) = %+v, want nil", v, d)
			}
		})
	}
	d := parseDecl("a.go:F:x > 0: proof")
	if d == nil || d.file != "a.go" || d.fn != "F" || d.rest != "x > 0: proof" {
		t.Fatalf("parseDecl of three parts = %+v", d)
	}
}

// claimAt answers (proof, true) for the declaration it finds and ("", false)
// when none matches: the second answer must not be a use of a nil declaration.
func TestClaimAtFindsADeclarationAndSaysSoWhenThereIsNone(t *testing.T) {
	q := &equivalents{decls: []*equivalent{parseDecl("a.go:F:x > 0: why")}}
	noPanic(t, "claimAt of another function", func() {
		if proof, ok := q.claimAt("a.go", "G", "x > 0", 0); ok || proof != "" {
			t.Errorf("a declaration of another function answered: %q, %v", proof, ok)
		}
	})
	if proof, ok := q.claimAt("a.go", "F", "x > 0", 0); !ok || proof != "why" {
		t.Errorf("claimAt = %q, %v, want why, true", proof, ok)
	}
	noPanic(t, "claimAt of a used declaration", func() {
		if proof, ok := q.claimAt("a.go", "F", "x > 0", 0); ok || proof != "" {
			t.Errorf("a used declaration answered again: %q, %v", proof, ok)
		}
	})
}
