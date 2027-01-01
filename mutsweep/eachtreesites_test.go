package main

import (
	"slices"
	"testing"
)

// Two trees of a push hold one condition at two sites, never both at once, and the
// head holds it once. Where the guard only moved, that copy answers for both; where
// each site refused something of its own, the one that is gone is said, by name.
func TestTwoSitesNoTreeHeldTogetherAreAnsweredOnlyWhereTheGuardMoved(t *testing.T) {
	const refuses = "\tif x < 0 {\n\t\treturn errors.New(\"neg\")\n\t}\n"
	const swallows = "\tif x < 0 {\n\t\treturn nil\n\t}\n"
	// src is A, B and check with what each does before its last line.
	src := func(a, aEnd, b, bEnd, check string) string {
		return "package g\n\nimport \"errors\"\n\nvar _ = errors.New\n\n" +
			"func A(x int) error {\n" + a + "\treturn " + aEnd + "\n}\n\n" +
			"func B(x int) error {\n" + b + "\treturn " + bEnd + "\n}\n\n" +
			"func check(x int) error {\n" + check + "\treturn nil\n}\n"
	}
	for _, tc := range []struct {
		name       string
		aEnd, bEnd string // what A and B return once past their guard
		b, check   string // what B and check hold in the head
		gone       []string
	}{
		{"moved into a helper both call", "check(x)", "check(x)", "", refuses, nil},
		{"the head keeps the second site, which the first calls", "B(x)", "nil", refuses, "", nil},
		{"the head keeps the second site, which the first never calls", "nil", "nil", refuses, "", []string{"A"}},
		{"the helper is called by the second site alone", "nil", "check(x)", "", refuses, []string{"A"}},
		{"the helper both call swallows it", "check(x)", "check(x)", "", swallows, []string{"A", "B"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(recordsEnv, t.TempDir())
			work := removalRepo(t, map[string]string{"n.go": src("", tc.aEnd, "", tc.bEnd, "")}, map[string]string{"h.go": "package g\n"})
			for _, form := range []string{
				src(refuses, tc.aEnd, "", tc.bEnd, ""),
				src("", tc.aEnd, refuses, tc.bEnd, ""),
				src("", tc.aEnd, tc.b, tc.bEnd, tc.check) + "\n// the head\n",
			} {
				ciPut(t, work, "n.go", form)
				ciSweep(t, work, "n.go", form)
				ciClean(t, "n.go", form)
				gitIn(t, work, "add", "-A")
				gitIn(t, work, "commit", "-q", "-m", "edit n.go")
			}
			v := judged(t, work)
			var gone []string
			for _, r := range v.removed {
				gone = append(gone, r.fn)
			}
			slices.Sort(gone)
			if !slices.Equal(gone, tc.gone) || len(v.unread) != 0 || len(v.failed) != 0 {
				t.Errorf("removed %q, want those of %q (unread %q failed %q)", removedOf(v), tc.gone, v.unread, v.failed)
			}
		})
	}
}
