package main

// A guard whose condition is unchanged and still present is not a removed refusal
// when it moved and its body does other work but still returns the same results.

import "testing"

const movedBase = "package g\n\ntype C struct{ exact bool }\n\nfunc (c *C) misses(x int) bool { return x > 3 }\n\nfunc (c *C) charge(b *int) { *b-- }\n\n" +
	"func F(c *C, x int, budget *int, out []int) []int {\n\tif x <= 0 || *budget <= 1 {\n\t\t*budget--\n\t\treturn append(out, 0)\n\t}\n" +
	"\tif c != nil && c.misses(x) {\n\t\t*budget--\n\t\treturn append(out, x)\n\t}\n\treturn out\n}\n"

func movedHead(guardBody, flatBody string) string {
	return "package g\n\ntype C struct{ exact bool }\n\nfunc (c *C) misses(x int) bool { return x > 3 }\n\nfunc (c *C) charge(b *int) { *b-- }\n\n" +
		"func F(c *C, x int, budget *int, out []int) []int {\n\tif c != nil && c.misses(x) {\n" + guardBody + "\t}\n" +
		"\tif x <= 0 || *budget <= 1 {\n" + flatBody + "\t}\n\treturn out\n}\n"
}

const movedFlat = "\t\t*budget--\n\t\treturn append(out, 0)\n"

func TestAMovedGuardWithAnotherBodyAndTheSameResultsIsNotRemoved(t *testing.T) {
	head := movedHead("\t\tif c.exact && x > 1 {\n\t\t\tc.charge(budget)\n\t\t}\n\t\tc.charge(budget)\n\t\treturn append(out, x)\n", movedFlat)
	work := removalRepo(t, map[string]string{"g.go": movedBase}, map[string]string{"g.go": head})
	failOpenBuilds(t, work)
	if got := removedOf(judged(t, work)); len(got) != 0 {
		t.Errorf("a guard kept with its condition and results was reported removed: %v", got)
	}
}

func TestAMovedGuardWhoseResultsOrFlowChangedIsStillRemoved(t *testing.T) {
	for name, body := range map[string]string{
		"another value":       "\t\tc.charge(budget)\n\t\treturn append(out, 0)\n",
		"a result dropped":    "\t\tc.charge(budget)\n\t\treturn out\n",
		"an added return":     "\t\tif c.exact {\n\t\t\treturn nil\n\t\t}\n\t\tc.charge(budget)\n\t\treturn append(out, x)\n",
		"a panic first":       "\t\tpanic(\"x\")\n\t\treturn append(out, x)\n",
		"a branch first":      "\t\tfor {\n\t\t\tbreak\n\t\t}\n\t\tgoto done\n\tdone:\n\t\treturn append(out, x)\n",
		"no final return":     "\t\tc.charge(budget)\n\t\tif c.exact {\n\t\t\treturn append(out, x)\n\t\t}\n",
		"a closure result":    "\t\tf := func() []int { return append(out, x) }\n\t\treturn f()\n",
		"a swallowed results": "\t\tc.charge(budget)\n\t\treturn append(out, x)[:0]\n",
	} {
		t.Run(name, func(t *testing.T) {
			failOpenWants(t, "g.go", movedBase, movedHead(body, movedFlat))
		})
	}
}
