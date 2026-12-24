package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"
)

// #91 review 3: N1 a terminating `default` that returns zero values is judged by a
// non-zero return; N2 a result type shadowed by a local is read through types; N3 a
// default weakened through a neighbouring clause is the push's own change.

const zeroDefaults = `package g

import "errors"

var errBad = errors.New("bad")

type T struct{}

func Bool(k int) bool {
	switch k {
	case 1, 2:
		return true
	default:
		return false
	}
}

func Str(k int) string {
	switch k {
	case 1:
		return "x"
	default:
		return ""
	}
}

func Int(k int) int {
	switch k {
	case 1:
		return 7
	default:
		return 0
	}
}

func Err(k int) error {
	switch k {
	case 1:
		return errBad
	default:
		return nil
	}
}

func Pair(k int) (bool, error) {
	switch k {
	case 1:
		return true, nil
	default:
		return false, nil
	}
}

func Slice(k int) []int {
	switch k {
	case 1:
		return []int{1}
	default:
		return nil
	}
}

func Ptr(k int) *T {
	switch k {
	case 1:
		return &T{}
	default:
		return nil
	}
}

func Map(k int) map[string]int {
	switch k {
	case 1:
		return map[string]int{"a": 1}
	default:
		return nil
	}
}
`

const zeroDefaultsAccepted = `
func TestAccepted(t *testing.T) {
	if !Bool(1) || Str(1) != "x" || Int(1) != 7 || Err(1) == nil || Slice(1) == nil || Ptr(1) == nil || Map(1) == nil {
		t.Fatal("an accepted value was refused")
	}
	if ok, err := Pair(1); !ok || err != nil {
		t.Fatal("pair")
	}
}
`

const zeroDefaultsRefused = `
func TestRefused(t *testing.T) {
	if Bool(3) || Str(3) != "" || Int(3) != 0 || Err(3) != nil || Slice(3) != nil || Ptr(3) != nil || Map(3) != nil {
		t.Fatal("a refused value was accepted")
	}
	if ok, err := Pair(3); ok || err != nil {
		t.Fatal("pair")
	}
}
`

// N1: v0.24.8 exits 0 on a fully tested terminating switch whose default returns the
// zero values. The default is judged by a non-zero return, so a test CAN clear it, and
// the hook allows what is held.
func TestATestedTerminatingZeroDefaultIsCaughtAndTheHookAllowsIt(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"g.go": "package g\n"},
		map[string]string{"g.go": zeroDefaults, "g_test.go": "package g\n\nimport \"testing\"\n" + zeroDefaultsAccepted + zeroDefaultsRefused})
	bin := buildMutate(t)
	var out, errOut strings.Builder
	if c := run([]string{"-dir", work, "-mutate-bin", bin, "--", "go", "test", "./..."}, &out, &errOut); c != 0 {
		t.Fatalf("the sweep exited %d, want 0:\n%s\n%s", c, out.String(), errOut.String())
	}
	if strings.Contains(out.String()+errOut.String(), "NOT JUDGED") {
		t.Fatalf("a zero default was NOT JUDGED:\n%s\n%s", out.String(), errOut.String())
	}
	if code, _, why := hookOn(t, work, "gitpush -u origin feature"); code != 0 {
		t.Fatalf("the hook exited %d on a fully tested switch:\n%s", code, why)
	}
}

// N1, the other side: tests that only accept never reach a default, which survives,
// for every result type, and the hook refuses it.
func TestAnUntestedTerminatingZeroDefaultSurvivesAndTheHookRefusesIt(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"g.go": "package g\n"},
		map[string]string{"g.go": zeroDefaults, "g_test.go": "package g\n\nimport \"testing\"\n" + zeroDefaultsAccepted})
	bin := buildMutate(t)
	var out, errOut strings.Builder
	if c := run([]string{"-dir", work, "-mutate-bin", bin, "--", "go", "test", "./..."}, &out, &errOut); c != 1 {
		t.Fatalf("the sweep exited %d, want 1:\n%s\n%s", c, out.String(), errOut.String())
	}
	code, _, why := hookOn(t, work, "gitpush -u origin feature")
	if code != 2 || strings.Count(why, "SURVIVED g.go:") != 8 {
		t.Fatalf("the hook exited %d, want a refusal naming the 8 surviving defaults:\n%s", code, why)
	}
}

// N2: a local named like the result type; `var z T` named the local, so a tested
// refusal was NOT JUDGED.
func TestAResultTypeShadowedByALocalIsStillJudged(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	const src = `package g

type verdict bool

func allowed(host, deny string) verdict {
	verdict := deny
	switch host {
	case verdict:
		return true
	}
	return false
}
`
	const test = `package g

import "testing"

func TestAllowed(t *testing.T) {
	if !allowed("evil", "evil") || allowed("good", "evil") {
		t.Fatal("wrong")
	}
}
`
	work := removalRepo(t, map[string]string{"g.go": "package g\n"}, map[string]string{"g.go": src, "g_test.go": test})
	bin := buildMutate(t)
	var out, errOut strings.Builder
	if c := run([]string{"-dir", work, "-mutate-bin", bin, "--", "go", "test", "./..."}, &out, &errOut); c != 0 {
		t.Fatalf("the sweep exited %d, want 0:\n%s\n%s", c, out.String(), errOut.String())
	}
	if code, _, why := hookOn(t, work, "gitpush -u origin feature"); code != 0 {
		t.Fatalf("the hook exited %d:\n%s", code, why)
	}
}

// N3: the head weakens only the first clause; the default, whose condition is the
// negation of it, keeps its line. The sweep reads it SURVIVED, so the hook refuses.
func TestADefaultWeakenedThroughANeighbouringClauseIsTheChangedRefusal(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	const base = `package g

import "errors"

var errNeg = errors.New("negative")

func Check(x int) error {
	switch {
	case x >= 0:
		return nil
	default:
		return errNeg
	}
}
`
	head := strings.Replace(base, "x >= 0", "x >= -100", 1)
	const test = `package g

import "testing"

func TestCheck(t *testing.T) {
	if Check(1) != nil {
		t.Fatal("1 refused")
	}
}
`
	work := removalRepo(t, map[string]string{"g.go": base, "g_test.go": test}, map[string]string{"g.go": head})
	bin := buildMutate(t)
	var out, errOut strings.Builder
	if c := run([]string{"-dir", work, "-mutate-bin", bin, "--", "go", "test", "./..."}, &out, &errOut); c != 1 {
		t.Fatalf("the sweep exited %d, want 1:\n%s\n%s", c, out.String(), errOut.String())
	}
	code, _, why := hookOn(t, work, "gitpush -u origin feature")
	if code != 2 || !strings.Contains(why, "SURVIVED g.go:11") {
		t.Fatalf("the hook exited %d, want a refusal naming the default at line 11:\n%s", code, why)
	}
}

// widenDefaults: the default follows a change anywhere in its own switch only.
func TestWidenDefaultsMarksOnlyTheDefaultOfASwitchWhoseClauseChanged(t *testing.T) {
	gs := []guard{
		{line: 5, end: 6, swLine: 3, swEnd: 9},
		{line: 7, end: 8, swLine: 3, swEnd: 9, dflt: true},
		{line: 15, end: 16, swLine: 13, swEnd: 19},
		{line: 17, end: 18, swLine: 13, swEnd: 19, dflt: true},
		{line: 20},
	}
	changed := map[int]bool{6: true, 15: false}
	widenDefaults(gs, changed)
	if !changed[7] || changed[17] || changed[20] || changed[5] {
		t.Errorf("changed %v: want the default at 7 added, nothing else", changed)
	}
}

// The values a zero return becomes where the default cannot be deleted.
func TestNonZeroResultsSpellsAValueForEachTypeItCan(t *testing.T) {
	for _, tt := range []struct {
		name, decls, sig, ret string
		want                  string // "" is nil: nothing to spell
	}{
		{"bool", "", "bool", "false", "1 == 1"},
		{"string", "", "string", `""`, `"mutsweep"`},
		{"int", "", "int", "0", "1"},
		{"float", "", "float64", "0", "1"},
		{"named bool", "type verdict bool", "verdict", "false", "1 == 1"},
		{"error", "", "error", "nil", "struct{ error }{}"},
		{"slice", "", "[]string", "nil", "make([]string, 1)"},
		{"map", "", "map[string]int", "nil", "map[string]int{*new(string): *new(int)}"},
		{"named slice", "type L []int", "L", "nil", "make(L, 1)"},
		{"named map", "type M map[string]bool", "M", "nil", "M{*new(string): *new(bool)}"},
		{"map of named types", "type K string\ntype V struct{}", "map[K]V", "nil", "map[K]V{*new(K): *new(V)}"},
		{"unresolved import, a map of it", "", "map[string]time.Duration", "nil", ""},
		{"bool that is no constant", "", "bool", "*new(bool)", "1 == 1"},
		{"struct with a field", "type P struct{ X, Y int }", "P", "P{}", "P{X: 1}"},
		{"array", "", "[2]string", "[2]string{}", `[2]string{"mutsweep"}`},
		{"pointer", "type T struct{}", "*T", "nil", "new(T)"},
		{"named pointer has no elem to spell", "type T struct{}\ntype P *T", "P", "nil", ""},
		{"empty interface", "", "any", "nil", "struct{}{}"},
		{"other interface", "", "interface{ M() }", "nil", ""},
		{"struct", "type S struct{}", "S", "S{}", ""},
		{"channel", "", "chan int", "nil", ""},
		{"a pair", "", "(bool, error)", "false, nil", "1 == 1, struct{ error }{}"},
		{"one spellable of two", "", "(int, chan int)", "0, nil", "1, nil"},
		{"named results", "", "(ok bool, err error)", "false, nil", "1 == 1, struct{ error }{}"},
		{"unresolved import, a zero constant", "", "time.Duration", "0", "1"},
		{"unresolved import, nil", "", "*time.Time", "nil", ""},
		{"a type parameter", "", "T", "*new(T)", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tp := ""
			if tt.name == "a type parameter" {
				tp = "[T any]"
			}
			imp := ""
			if strings.HasPrefix(tt.name, "unresolved import") {
				imp = "import \"time\"\n"
			}
			src := "package x\n\n" + imp + tt.decls + "\n\nfunc F" + tp + "() " + tt.sig + " {\n\treturn " + tt.ret + "\n}\n"
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, "x.go", src, 0)
			if err != nil {
				t.Fatal(err)
			}
			var fn *ast.FuncDecl
			for _, d := range f.Decls {
				if fd, ok := d.(*ast.FuncDecl); ok {
					fn = fd
				}
			}
			ret := fn.Body.List[0].(*ast.ReturnStmt)
			vals := nonZeroResults(fset, f, []byte(src), fn.Type.Results, ret)
			if got := strings.Join(vals, ", "); got != tt.want || (tt.want == "") != (vals == nil) {
				t.Errorf("values %q (nil %v), want %q", got, vals == nil, tt.want)
			}
		})
	}
}

// The zero literal of a result is read from its type; where it cannot be spelled the
// caller falls back to the type's text.
func TestZeroLiteralIsReadFromTheType(t *testing.T) {
	for _, tt := range []struct{ decls, sig, want string }{
		{"type verdict bool", "verdict", "false"},
		{"type name string", "name", `""`},
		{"", "uint8", "0"},
		{"", "complex128", "0"},
		{"", "*int", "nil"},
		{"", "[]int", "nil"},
		{"", "map[int]int", "nil"},
		{"", "chan int", "nil"},
		{"", "func()", "nil"},
		{"", "error", "nil"},
		{"type S struct{}", "S", ""},
		{"", "[2]int", ""},
		{"", "unresolved.T", ""},
	} {
		src := "package x\n\n" + tt.decls + "\n\nfunc F() " + tt.sig + " { panic(0) }\n"
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "x.go", src, 0)
		if err != nil {
			t.Fatal(err)
		}
		fn := f.Decls[len(f.Decls)-1].(*ast.FuncDecl)
		rs := resultsOf(fset, f, fn.Type.Results)
		if len(rs) != 1 {
			t.Fatalf("%s: %d results", tt.sig, len(rs))
		}
		if got := zeroLiteral(rs[0].typ); got != tt.want {
			t.Errorf("%s: zero %q, want %q", tt.sig, got, tt.want)
		}
	}
	if zeroLiteral(types.Typ[types.Invalid]) != "" {
		t.Error("an unresolved type has a zero literal")
	}
}

// A type checker that fails is no type: the results come back unresolved and the
// caller spells the type's text, as before.
func TestResultsOfWithAFailedCheckerResolvesNothing(t *testing.T) {
	old := runChecker
	runChecker = func(*types.Config, string, *token.FileSet, []*ast.File, *types.Info) { panic("checker down") }
	t.Cleanup(func() { runChecker = old })
	src := "package x\n\nfunc F() (bool, error) { return false, nil }\n"
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	rs := resultsOf(fset, f, f.Decls[0].(*ast.FuncDecl).Type.Results)
	if len(rs) != 2 || rs[0].typ != types.Typ[types.Invalid] || rs[1].typ != types.Typ[types.Invalid] {
		t.Errorf("results %v, want two unresolved", rs)
	}
	if resultsOf(fset, f, nil) != nil {
		t.Error("a function without results has some")
	}
}
