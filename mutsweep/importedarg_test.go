package main

import (
	"slices"
	"testing"
)

// gateOnMove is what the gate says of a branch that swept a guard in F, then moved it
// into helper and swept it there. src writes n.go with the guard in F or in helper.
func gateOnMove(t *testing.T, src func(inF, inHelper bool) string) verdictOf {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"n.go": src(false, false)}, map[string]string{"h.go": "package g\n"})
	for _, form := range []string{src(true, false), src(false, true)} {
		ciPut(t, work, "n.go", form)
		ciSweep(t, work, "n.go", form)
		ciClean(t, "n.go", form)
		gitIn(t, work, "add", "-A")
		gitIn(t, work, "commit", "-q", "-m", "edit n.go")
	}
	return judged(t, work)
}

func wantGone(t *testing.T, v verdictOf, want []string) {
	t.Helper()
	var gone []string
	for _, r := range v.removed {
		gone = append(gone, r.fn)
	}
	if !slices.Equal(gone, want) || len(v.unread) != 0 || len(v.failed) != 0 {
		t.Errorf("removed %q, want those of %q (unread %q failed %q)", removedOf(v), want, v.unread, v.failed)
	}
}

// A guard moved into a helper is answered by the helper its function calls, also when
// the only argument is of a type the checker does not read. The same argument handed
// to another function calls that one, not the helper.
func TestAnArgumentOfAnImportedTypeCallsOnlyTheFunctionItIsHandedTo(t *testing.T) {
	const refuses = "\tif n == nil {\n\t\treturn errors.New(\"none\")\n\t}\n"
	for _, tc := range []struct {
		callee string
		gone   []string
	}{
		{"helper", nil},
		{"other", []string{"F"}},
	} {
		t.Run(tc.callee, func(t *testing.T) {
			wantGone(t, gateOnMove(t, func(inF, inHelper bool) string {
				guard := map[bool]string{true: refuses}
				return "package g\n\nimport (\n\t\"errors\"\n\t\"go/ast\"\n)\n\nvar _ = errors.New\n\n" +
					"func F(n ast.Node) error {\n" + guard[inF] + "\treturn " + tc.callee + "(n)\n}\n\n" +
					"func helper(n ast.Node) error {\n" + guard[inHelper] + "\treturn nil\n}\n\n" +
					"func other(n ast.Node) error { return nil }\n"
			}), tc.gone)
		})
	}
}

// A constant may name a variable, for its type alone. The helper that is handed one is
// not asked the caller's question, and a type the checker cannot read does not make
// the constant a variable.
func TestAConstantThatNamesAVariableOfAnUnreadTypeAnswersNothing(t *testing.T) {
	const refuses = "\tif x < 0 {\n\t\treturn errors.New(\"neg\")\n\t}\n"
	for _, tc := range []struct{ name, imports, decl, param, arg string }{
		{"len of an array, its length imported", "\t\"crypto/sha256\"\n", "", "h [sha256.Size]byte", "len(h)"},
		{"cap of an array, its length imported", "\t\"crypto/sha256\"\n", "", "h [sha256.Size]byte", "cap(h)"},
		{"parenthesised len", "\t\"crypto/sha256\"\n", "", "h [sha256.Size]byte", "(len)((h))"},
		{"len of a pointer to an array", "\t\"crypto/sha256\"\n", "", "h *[sha256.Size]byte", "len(h)"},
		{"len of a named array", "\t\"crypto/sha256\"\n", "type D [sha256.Size]byte\n\n", "h D", "len(h)"},
		{"len of a field", "\t\"crypto/sha256\"\n", "type S struct{ sum [sha256.Size]byte }\n\n", "h S", "len(h.sum)"},
		{"len of another package's array", "\t\"example.com/p\"\n", "", "h p.Digest", "len(h)"},
		{"len inside an expression", "\t\"crypto/sha256\"\n", "", "h [sha256.Size]byte", "len(h) + 1"},
		{"unsafe", "\t\"go/ast\"\n\t\"unsafe\"\n", "", "h ast.Node", "int(unsafe.Sizeof(h))"},
		{"unsafe under another name", "\t\"go/ast\"\n\tu \"unsafe\"\n", "", "h ast.Node", "int(u.Sizeof(h))"},
		{"unsafe under no name", "\t\"go/ast\"\n\t. \"unsafe\"\n", "", "h ast.Node", "int(Sizeof(h))"},
		{"Alignof under no name", "\t\"go/ast\"\n\t. \"unsafe\"\n", "", "h ast.Node", "int(Alignof(h))"},
		{"Offsetof under no name", "\t\"go/ast\"\n\t. \"unsafe\"\n", "", "h ast.Field", "int(Offsetof(h.Tag))"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wantGone(t, gateOnMove(t, func(inF, inHelper bool) string {
				guard := map[bool]string{true: refuses}
				return "package g\n\nimport (\n\t\"errors\"\n" + tc.imports + ")\n\nvar _ = errors.New\n\n" + tc.decl +
					"func F(" + tc.param + ", x int) error {\n" + guard[inF] + "\treturn helper(" + tc.arg + ")\n}\n\n" +
					"func helper(x int) error {\n" + guard[inHelper] + "\treturn nil\n}\n"
			}), []string{"F"})
		})
	}
}
