package main

import "testing"

// Second-round review of #89. Each case states the right answer.

const probeMethodPlain = "func (T) Check(n int) error { return nil }\n"
const probeMethodGuard = "func (T) Check(n int) error {\n\tif n < 0 {\n\t\treturn errBad\n\t}\n\treturn nil\n}\n"

func probeA(imp, call string, guard bool, method string) string {
	g := ""
	if guard {
		g = "\tif n < 0 {\n\t\treturn errBad\n\t}\n"
	}
	return "package g\n\n" + imp + "\n\ntype T struct{}\n\nvar errBad error\n\n" + method +
		"\nfunc F(n int) error {\n" + g + "\treturn " + call + "\n}\n"
}

// The guard leaves F for a method that F does not call (conv is an import in
// every file the native build compiles): a name only a file the build leaves out
// declares does not make it local. Right answer: 1 removal.
func TestAQualifierOnlyAnExcludedFileDeclaresIsStillAnImport(t *testing.T) {
	imp := `import "example.com/x/conv"`
	for name, other := range map[string]string{
		"ignore-tagged generator": "//go:build ignore\n\npackage g\n\nvar conv = 1\n",
		"other-OS file":           "//go:build plan9\n\npackage g\n\nvar conv = 1\n",
	} {
		got := removedInPackage(t, "a.go",
			map[string]string{"a.go": probeA(imp, "conv.Check(n)", true, probeMethodPlain), "z.go": other},
			map[string]string{"a.go": probeA(imp, "conv.Check(n)", false, probeMethodGuard), "z.go": other})
		if len(got) != 1 {
			t.Errorf("%s: %d removed, want 1: %v", name, len(got), got)
		}
	}
}

// An import renamed after a predeclared identifier is the import in its file.
func TestAnImportRenamedToAPredeclaredNameIsStillAnImport(t *testing.T) {
	for _, alias := range []string{"len", "string", "any"} {
		imp := `import ` + alias + ` "example.com/x/conv"`
		got := removedInPackage(t, "a.go",
			map[string]string{"a.go": probeA(imp, alias+".Check(n)", true, probeMethodPlain)},
			map[string]string{"a.go": probeA(imp, alias+".Check(n)", false, probeMethodGuard)})
		if len(got) != 1 {
			t.Errorf("alias %s: %d removed, want 1: %v", alias, len(got), got)
		}
	}
}

// An UNRENAMED import whose package is named after a predeclared identifier
// (github.com/otiai10/copy is package copy), or whose path says its name with a
// `go-` prefix, a `.vN` suffix or a `/vN` major version: F calls the import, not
// T.Run. Right answer: 1 removal each.
func TestAnUnrenamedImportNamedLikeABuiltinIsStillAnImport(t *testing.T) {
	for name, c := range map[string][2]string{
		"copy":        {`import "github.com/otiai10/copy"`, "copy"},
		"max":         {`import "example.com/x/max"`, "max"},
		"new":         {`import "example.com/x/new"`, "new"},
		"go- prefix":  {`import "example.com/x/go-max"`, "max"},
		".vN suffix":  {`import "example.com/x/min.v2"`, "min"},
		"go- and .vN": {`import "example.com/x/go-print.v3"`, "print"},
		"/vN major":   {`import "example.com/x/close/v2"`, "close"},
		"raw string":  {"import \"example.com/x/real\"\nimport `example.com/x/copy`", "copy"},
		"renamed other": {`import (
	"example.com/x/real"
	len "example.com/x/conv"
)`, "len"},
	} {
		plain := "func (T) Run(n int) error { return nil }\n"
		guard := "func (T) Run(n int) error {\n\tif n < 0 {\n\t\treturn errBad\n\t}\n\treturn nil\n}\n"
		got := removedInPackage(t, "a.go",
			map[string]string{"a.go": probeA(c[0], c[1]+".Run(n)", true, plain)},
			map[string]string{"a.go": probeA(c[0], c[1]+".Run(n)", false, guard)})
		if len(got) != 1 {
			t.Errorf("%s: %d removed, want 1: %v", name, len(got), got)
		}
	}
}

// The package clause, not the path, names an unrenamed import: these paths do not
// spell the predeclared name their package declares. Only `error` has methods, so
// copy.Run is the import's. Right answer: 1 removal each (fourth review, F1).
func TestAPredeclaredPackageNameThePathDoesNotSpellIsStillAnImport(t *testing.T) {
	for name, c := range map[string][2]string{
		"copy-go":  {`import "example.com/x/copy-go"`, "copy"},
		"maxlib":   {`import "example.com/x/maxlib"`, "max"},
		"Copy":     {`import "example.com/x/Copy"`, "copy"},
		"go.print": {`import "example.com/x/go.print"`, "print"},
	} {
		imp := c[0]
		plain := "func (T) Run(n int) error { return nil }\n"
		guard := "func (T) Run(n int) error {\n\tif n < 0 {\n\t\treturn errBad\n\t}\n\treturn nil\n}\n"
		got := removedInPackage(t, "a.go",
			map[string]string{"a.go": probeA(imp, c[1]+".Run(n)", true, plain)},
			map[string]string{"a.go": probeA(imp, c[1]+".Run(n)", false, guard)})
		if len(got) != 1 {
			t.Errorf("%s: %d removed, want 1: %v", name, len(got), got)
		}
	}
}

// An unrenamed import whose package clause is `package error` is the import for
// error.Run: only error.Error is the predeclared type's method (fifth review, C).
func TestAnUnrenamedImportOfPackageErrorIsStillAnImport(t *testing.T) {
	imp := `import "example.com/x/errs"`
	got := removedInPackage(t, "a.go",
		map[string]string{"a.go": probeA(imp, "error.Run(n)", true, "func (T) Run(n int) error { return nil }\n")},
		map[string]string{"a.go": probeA(imp, "error.Run(n)", false, "func (T) Run(n int) error {\n\tif n < 0 {\n\t\treturn errBad\n\t}\n\treturn nil\n}\n")})
	if len(got) != 1 {
		t.Errorf("package error: %d removed, want 1: %v", len(got), got)
	}
}

// A bare call, a dot-import's too, names a plain function, never a method.
func TestABareCallNeverCreditsAMethod(t *testing.T) {
	fn := "func Check(n int) error { return nil }\n"
	for name, imp := range map[string]string{
		"plain function": `import "example.com/x/conv"`,
		"dot import":     `import . "example.com/x/conv"`,
	} {
		method := probeMethodPlain
		if name == "plain function" {
			method = fn + probeMethodPlain
		}
		guardM := probeMethodGuard
		if name == "plain function" {
			guardM = fn + probeMethodGuard
		}
		got := removedInPackage(t, "a.go",
			map[string]string{"a.go": probeA(imp, "Check(n)", true, method)},
			map[string]string{"a.go": probeA(imp, "Check(n)", false, guardM)})
		if len(got) != 1 {
			t.Errorf("%s: %d removed, want 1: %v", name, len(got), got)
		}
	}
}

const probeLitHead = "package g\n\nimport \"errors\"\n\nvar errBad = errors.New(\"bad\")\n\ntype R struct{ A, B func(int) error }\n\nfunc wrap(f func(int) error) func(int) error { return f }\n\n"

const probeG = "func(n int) error {\n\tif n < 0 {\n\t\treturn errBad\n\t}\n\treturn nil\n}"
const probeP = "func(n int) error { return nil }"

// Inserts and reorders in nested keyed literals and call arguments. Right answer: 0.
func TestNestedInsertsAndReordersRemoveNothing(t *testing.T) {
	cases := map[string][2]string{
		"struct field inserted before": {
			"var h = R{B: " + probeG + "}\n",
			"var h = R{A: " + probeP + ", B: " + probeG + "}\n"},
		"map of struct, entry inserted before": {
			"var h = map[string]R{\"x\": {A: " + probeG + "}}\n",
			"var h = map[string]R{\"w\": {A: " + probeP + "}, \"x\": {A: " + probeG + "}}\n"},
		"wrapped value in map, entry inserted": {
			"var h = map[string]func(int) error{\"x\": wrap(" + probeG + ")}\n",
			"var h = map[string]func(int) error{\"a\": wrap(" + probeP + "), \"x\": wrap(" + probeG + ")}\n"},
		"const-keyed map reordered": {
			"const K1, K2 = 1, 2\nvar h = map[int]func(int) error{K1: " + probeG + ", K2: " + probeP + "}\n",
			"const K1, K2 = 1, 2\nvar h = map[int]func(int) error{K2: " + probeP + ", K1: " + probeG + "}\n"},
	}
	for name, c := range cases {
		if got := removedBetween(t, probeLitHead+c[0], probeLitHead+c[1]); len(got) != 0 {
			t.Errorf("%s: %d removed, want 0: %v", name, len(got), got)
		}
	}
}

// Deletions in nested literals must be seen. Right answer: 1.
func TestNestedDeletionsAreSeen(t *testing.T) {
	cases := map[string][2]string{
		"guard deleted, sibling field keeps the same guard": {
			"var h = R{A: " + probeG + ", B: " + probeG + "}\n",
			"var h = R{A: " + probeP + ", B: " + probeG + "}\n"},
		"guarded entry dropped, guard moved to a pre-existing entry": {
			"var h = map[string]func(int) error{\"a\": " + probeG + ", \"b\": " + probeP + "}\n",
			"var h = map[string]func(int) error{\"b\": " + probeG + "}\n"},
	}
	for name, c := range cases {
		got := removedBetween(t, probeLitHead+c[0], probeLitHead+c[1])
		if len(got) != 1 {
			t.Errorf("%s: %d removed, want 1: %v", name, len(got), got)
		}
	}
}
