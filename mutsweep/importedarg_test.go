package main

import (
	"slices"
	"testing"
)

// A guard moved into a helper is answered by the helper its function calls, also when
// an argument is of a type the checker does not read. The same argument handed to
// another function calls that one, not the helper.
func TestAnArgumentOfAnImportedTypeCallsOnlyTheFunctionItIsHandedTo(t *testing.T) {
	const refuses = "\tif x < 0 {\n\t\treturn errors.New(\"neg\")\n\t}\n"
	src := func(guard, callee, helper string) string {
		return "package g\n\nimport (\n\t\"errors\"\n\t\"go/ast\"\n)\n\nvar _ = errors.New\n\n" +
			"func F(n ast.Node, x int) error {\n" + guard + "\treturn " + callee + "(n, x)\n}\n\n" +
			"func helper(n ast.Node, x int) error {\n" + helper + "\treturn nil\n}\n\n" +
			"func other(n ast.Node, x int) error { return nil }\n"
	}
	for _, tc := range []struct {
		callee string
		gone   []string
	}{
		{"helper", nil},
		{"other", []string{"F"}},
	} {
		t.Run(tc.callee, func(t *testing.T) {
			t.Setenv(recordsEnv, t.TempDir())
			work := removalRepo(t, map[string]string{"n.go": src("", tc.callee, "")}, map[string]string{"h.go": "package g\n"})
			for _, form := range []string{src(refuses, tc.callee, ""), src("", tc.callee, refuses)} {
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
			if !slices.Equal(gone, tc.gone) || len(v.unread) != 0 || len(v.failed) != 0 {
				t.Errorf("removed %q, want those of %q (unread %q failed %q)", removedOf(v), tc.gone, v.unread, v.failed)
			}
		})
	}
}
