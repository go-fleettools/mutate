package main

// The shape of a block decides: a guard that kept its condition but whose body
// changed is reported as changed, even when it still returns the same results.
// The report says what changed, the body.

import (
	"strings"
	"testing"
)

const movedBase = "package g\n\ntype C struct{ exact bool }\n\nfunc (c *C) misses(x int) bool { return x > 3 }\n\nfunc (c *C) charge(b *int) { *b-- }\n\n" +
	"func F(c *C, x int, budget *int, out []int) []int {\n\tif c != nil && c.misses(x) {\n\t\t*budget--\n\t\treturn append(out, x)\n\t}\n\treturn out\n}\n"

func TestAGuardKeptWithAnotherBodyIsReportedAsABodyChange(t *testing.T) {
	head := "package g\n\ntype C struct{ exact bool }\n\nfunc (c *C) misses(x int) bool { return x > 3 }\n\nfunc (c *C) charge(b *int) { *b-- }\n\n" +
		"func F(c *C, x int, budget *int, out []int) []int {\n\tif c != nil && c.misses(x) {\n\t\tc.charge(budget)\n\t\treturn append(out, x)\n\t}\n\treturn out\n}\n"
	work := removalRepo(t, map[string]string{"g.go": movedBase}, map[string]string{"g.go": head})
	failOpenBuilds(t, work)
	got := removedOf(judged(t, work))
	if len(got) != 1 || !strings.Contains(got[0], "if c != nil && c.misses(x)  (its guard body changed)") {
		t.Errorf("removed = %q, want the guard, reported as a body change", got)
	}
}
