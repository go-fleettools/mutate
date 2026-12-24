package main

import (
	"strings"
	"testing"
)

// The two shapes of #91 N2: the value of a sibling clause that is safe only under the
// condition of that clause, for a result type that has no literal (a function).
const (
	indexedSibling = "package x\n\nfunc one() int { return 1 }\n\nvar table = []func() int{one}\n\n" +
		"func F(k int) func() int {\n\tswitch {\n\tcase k >= 0 && k < len(table):\n\t\treturn table[k]\n\tdefault:\n\t\treturn nil\n\t}\n}\n"
	fieldSibling = "package x\n\ntype H struct{ fn func() int }\n\n" +
		"func F(h *H) func() int {\n\tswitch {\n\tcase h != nil:\n\t\treturn h.fn\n\tdefault:\n\t\treturn nil\n\t}\n}\n"
	nameSibling = "package x\n\n" +
		"func F(k int, f func() int) func() int {\n\tswitch k {\n\tcase 1:\n\t\treturn f\n\tdefault:\n\t\treturn nil\n\t}\n}\n"
)

// N2: a mutant that puts an index, a field of a pointer or a call in the default panics
// on the inputs of the default, and "caught by PANIC" would be said of a test that only
// reaches it. Only a name stands for itself.
func TestADefaultIsNeverGivenASiblingValueThatPanicsOnItsInputs(t *testing.T) {
	for _, tt := range []struct{ name, src string }{
		{"an index", indexedSibling},
		{"a field of a pointer", fieldSibling},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := defaultOf(t, strings.ReplaceAll(tt.src, "package x", "package g"), nil)
			if !g.mustJudge {
				t.Fatalf("a zero default must be judged, got %+v", g)
			}
			if strings.Contains(g.altTo, "table[k]") || strings.Contains(g.altTo, "h.fn") {
				t.Fatalf("the default is given a value that panics on its inputs: %q", g.altTo)
			}
		})
	}
}

func TestADefaultIsStillGivenTheNameOfASibling(t *testing.T) {
	g := defaultOf(t, strings.ReplaceAll(nameSibling, "package x", "package g"), nil)
	if g.altTo != "return f" {
		t.Fatalf("a name stands for itself and is a valid value, got from %q to %q", g.altFrom, g.altTo)
	}
}

// N2, end to end: a test that only REACHES the default asserts nothing of it and is
// refused, not read as caught.
func TestATestThatOnlyReachesTheDefaultIsNotJudgedCaught(t *testing.T) {
	mutateBin := buildMutate(t)
	for _, tt := range []struct{ name, src, test string }{
		{"an index", indexedSibling,
			"package x\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) {\n\tif F(0)() != 1 {\n\t\tt.Fatal(\"wrong\")\n\t}\n\t_ = F(5)\n}\n"},
		{"a field of a pointer", fieldSibling,
			"package x\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) {\n\tif F(&H{fn: func() int { return 1 }})() != 1 {\n\t\tt.Fatal(\"wrong\")\n\t}\n\t_ = F(nil)\n}\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := sweepClause(t, mutateBin, tt.src, tt.test)
			if r.verdict == caught || r.verdict == caughtByPanic {
				t.Fatalf("verdict %q (%s): a test that only reaches the default is not holding it", r.verdict, r.note)
			}
		})
	}
}
