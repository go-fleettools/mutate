package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Review of go-fleettools/mutate#89, second round: a literal is keyed by what names
// it inside its var, and a selector is foreign when no file of the package declares
// its qualifier.

const tableHead = `package g

import "errors"

var errBad = errors.New("bad")

`

func tableOf(entries ...string) string {
	return tableHead + "var h = map[string]func(int) error{\n" + strings.Join(entries, "") + "}\n"
}

const (
	entA = "\t\"a\": func(n int) error {\n\t\tif n < 0 {\n\t\t\treturn errBad\n\t\t}\n\t\treturn nil\n\t},\n"
	entB = "\t\"b\": func(n int) error {\n\t\tif n > 9 {\n\t\t\treturn errBad\n\t\t}\n\t\treturn nil\n\t},\n"
	entC = "\t\"c\": func(n int) error { return nil },\n"
)

func TestInsertingAndReorderingTableEntriesRemovesNoGuard(t *testing.T) {
	base := tableOf(entA, entB)
	for name, head := range map[string]string{
		"inserted first":  tableOf(entC, entA, entB),
		"inserted middle": tableOf(entA, entC, entB),
		"inserted last":   tableOf(entA, entB, entC),
		"reordered":       tableOf(entB, entA),
	} {
		if got := removedBetween(t, base, head); len(got) != 0 {
			t.Errorf("%s: %d removed, want 0: %v", name, len(got), got)
		}
	}
}

func TestDeletingATableEntryNamesTheGuardThatWentNotASurvivor(t *testing.T) {
	base := tableOf(entA, entB)
	for name, c := range map[string]struct{ head, cond string }{
		"first deleted": {tableOf(entB), "n < 0"},
		"last deleted":  {tableOf(entA), "n > 9"},
	} {
		got := removedBetween(t, base, c.head)
		if len(got) != 1 || got[0].cond != c.cond {
			t.Errorf("%s: %v, want the one removal of `%s`", name, got, c.cond)
		}
	}
	got := removedBetween(t, base, tableOf(entB))
	if len(got) == 1 && got[0].fn != `(package level) h["a"]` {
		t.Errorf("the removal is keyed %q, want the deleted entry's key", got[0].fn)
	}
}

func TestLiteralKeysFollowWhatNamesTheLiteral(t *testing.T) {
	fns, err := funcsOf(".", "g.go", []byte(`package g

var one = func() {}
var table = map[string]func(){"k": func() {}, "dup": func() {}, "dup": func() {}, f(): func() {}}
var rec = []T{{Run: func() {}}, {Run: func() {}}}
var pos = []func(){func() {}, func() {}}
var call = wrap(func() {}, func() {})
var now = func() int { return 1 }()
var a, b = func() {}, func() {}
var notVar = 3
`))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for k := range fns {
		got = append(got, k)
	}
	slices.Sort(got)
	want := []string{
		`(package level)`,
		`(package level) a`,
		`(package level) b`,
		`(package level) call(0)`,
		`(package level) call(1)`,
		`(package level) now()`,
		`(package level) one`,
		`(package level) pos[0]`,
		`(package level) pos[1]`,
		`(package level) rec[0].Run`,
		`(package level) rec[1].Run`,
		`(package level) table["dup"]`,
		`(package level) table["dup"]#1`,
		`(package level) table["k"]`,
		`(package level) table[3]`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("keys\n%q\nwant\n%q", got, want)
	}
}

// A positional slice has no key to hold on to: the ordinal is the fallback, so a
// guard really deleted from it is still seen, and the removal is the right guard.
func TestAPositionalSliceFallsBackToTheOrdinalAndStillSeesADeletion(t *testing.T) {
	const guarded = "func(n int) error {\n\tif n < 0 {\n\t\treturn errBad\n\t}\n\treturn nil\n},\n"
	const plain = "func(n int) error { return nil },\n"
	mk := func(entries ...string) string {
		return tableHead + "var h = []func(int) error{\n" + strings.Join(entries, "") + "}\n"
	}
	if got := removedBetween(t, mk(guarded, plain), mk(plain, plain)); len(got) != 1 || got[0].fn != `(package level) h[0]` {
		t.Errorf("guard deleted from the first: %v, want one removal at h[0]", got)
	}
	if got := removedBetween(t, mk(guarded, plain), mk(guarded, plain, plain)); len(got) != 0 {
		t.Errorf("an entry appended: %v, want none", got)
	}
}

func TestTwoLiteralsOnOneLineAreTwoFunctions(t *testing.T) {
	const base = `package g

var a, b = func(n int) error { if n < 0 { return errBad }; return nil }, func(n int) error { return nil }

func lim(n int) error { return nil }

var errBad error
`
	const head = `package g

var a, b = func(n int) error { return nil }, func(n int) error { return lim(n) }

func lim(n int) error {
	if n < 0 {
		return errBad
	}
	return nil
}

var errBad error
`
	if got := removedBetween(t, base, head); len(got) != 1 {
		t.Errorf("%d removed, want 1: %v", len(got), got)
	}
}

// removedInPackage judges file in two packages, each given as name -> source.
func removedInPackage(t *testing.T, file string, base, head map[string]string) []removal {
	t.Helper()
	write := func(files map[string]string) source {
		dir := t.TempDir()
		for n, src := range files {
			if err := os.WriteFile(filepath.Join(dir, n), []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return source{root: dir}
	}
	gone, broken, err := removalsIn(write(base), write(head), file)
	if err != nil || broken {
		t.Fatalf("removalsIn: %v (broken %v)", err, broken)
	}
	return gone
}

// The qualifier is foreign when no file declares it, whatever the imported package
// calls itself: its name is not guessed from the path.
func TestAForeignQualifierIsRecognisedWhateverThePackageCallsItself(t *testing.T) {
	const method = `
func (T) Itoa(n int) string {
	if n < 0 {
		return ""
	}
	return ""
}
`
	const plain = "func (T) Itoa(n int) string { return \"\" }\n"
	cases := []struct {
		name, imp, param, call string
		gone                   int
	}{
		{"k8s layout, package v1 at core/v1", `import "example.com/api/core/v1"`, "n int", "v1.Itoa(n)", 1},
		{"package name unlike its path", `import "example.com/x/conv"`, "n int", "cv.Itoa(n)", 1},
		{"a .go path element", `import "example.com/x/conv.go"`, "n int", "conv.Itoa(n)", 1},
		{"-go suffix", `import "example.com/x/conv-go"`, "n int", "conv.Itoa(n)", 1},
		{"package unlike its go- path", `import "example.com/x/goconv"`, "n int", "conv.Itoa(n)", 1},
		{"dot and blank imports beside it", "import (\n\t. \"example.com/x/dot\"\n\t_ \"example.com/x/blank\"\n\t\"strconv\"\n)", "n int", "strconv.Itoa(n)", 1},
		// A local the file declares is a value of a local type, not the import.
		{"shadowed by :=", `import "example.com/x/conv"`, "n int", "func() string { conv := T{}; return conv.Itoa(n) }()", 0},
		{"shadowed by a parameter", `import "example.com/x/conv"`, "n int, conv T", "conv.Itoa(n)", 0},
		// The predeclared types are no import.
		{"a predeclared type", `import "example.com/x/conv"`, "n int", "error.Itoa(n)", 0},
	}
	for _, c := range cases {
		a := func(m string) string {
			return "package g\n\n" + c.imp + "\n\ntype T struct{}\n\n" + m + "\nfunc F(" + c.param + ") string {\n" + map[bool]string{
				true:  "\tif n < 0 {\n\t\treturn \"\"\n\t}\n",
				false: "",
			}[m == plain] + "\treturn " + c.call + "\n}\n"
		}
		if got := removedInPackage(t, "a.go", map[string]string{"a.go": a(plain)}, map[string]string{"a.go": a(method)}); len(got) != c.gone {
			t.Errorf("%s: %d removed, want %d: %v", c.name, len(got), c.gone, got)
		}
	}
}

// A qualifier a SIBLING file declares at package level is no import (the spec keeps
// the two blocks apart), even where a guessed name for the import would have matched.
func TestAQualifierASiblingFileDeclaresIsNotForeign(t *testing.T) {
	const sibling = "package g\n\ntype T struct{}\n\nvar conv T\n"
	const a = `package g

import "example.com/x/go-conv"

func F(n int) error {
	if n < 0 {
		return errBad
	}
	return conv.Check(n)
}

var errBad error
`
	const head = `package g

import "example.com/x/go-conv"

func F(n int) error {
	return conv.Check(n)
}

var errBad error

func (T) Check(n int) error {
	if n < 0 {
		return errBad
	}
	return nil
}
`
	got := removedInPackage(t, "a.go",
		map[string]string{"a.go": a, "b.go": sibling},
		map[string]string{"a.go": head, "b.go": sibling})
	if len(got) != 0 {
		t.Errorf("conv is a var of b.go and Check its method: %d removed, want 0: %v", len(got), got)
	}
}

// A file that does not parse names nothing, and does not stop the others being read.
func TestAnUnparsableSiblingNamesNothing(t *testing.T) {
	const a = "package g\n\nfunc F() {}\n"
	got := removedInPackage(t, "a.go",
		map[string]string{"a.go": a, "b.go": "//go:build ignore\n\npackage g\nfunc ("},
		map[string]string{"a.go": a, "b.go": "//go:build ignore\n\npackage g\nfunc ("})
	if len(got) != 0 {
		t.Errorf("%v", got)
	}
}
