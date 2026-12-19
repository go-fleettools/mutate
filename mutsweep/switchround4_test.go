package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// defaultOf is the guard of the `default` of the one switch of src, with the files of
// siblings next to it in its directory.
func defaultOf(t *testing.T, src string, siblings map[string]string) guard {
	t.Helper()
	dir := t.TempDir()
	for name, text := range siblings {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "g.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	gs, err := guardsIn(dir, "g.go", []byte(src), false)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range gs {
		if g.dflt {
			return g
		}
	}
	t.Fatalf("no default guard in %q", src)
	return guard{}
}

// F1 (#91 round 4): a default that returns a zero the spelling hides is a mutant that
// returns another value, whatever the type is called and wherever it is declared.
func TestAZeroDefaultTheSpellingHidesIsGivenAValueThatDiffers(t *testing.T) {
	for _, tt := range []struct {
		name, src string
		siblings  map[string]string
		want      string // the text of the return the mutant holds
	}{
		{"a named constant of a type declared in a sibling file",
			"package g\n\nfunc F(n int) Kind {\n\tswitch {\n\tcase n < 0:\n\t\treturn Small\n\tdefault:\n\t\treturn Unknown\n\t}\n}\n",
			map[string]string{"k.go": "package g\n\ntype Kind int\n\nconst (\n\tUnknown Kind = iota\n\tSmall\n)\n"},
			"return 1"},
		{"a literal zero of a named integer type",
			"package g\n\ntype Level int\n\nfunc F(n int) Level {\n\tswitch {\n\tcase n < 0:\n\t\treturn 2\n\tdefault:\n\t\treturn 0\n\t}\n}\n",
			nil, "return 1"},
		{"a literal zero of an imported type",
			"package g\n\nimport \"time\"\n\nfunc F(n int) time.Duration {\n\tswitch {\n\tcase n < 0:\n\t\treturn 2\n\tdefault:\n\t\treturn 0\n\t}\n}\n",
			nil, "return 1"},
		{"an empty struct literal",
			"package g\n\ntype P struct{ X, Y int }\n\nfunc F(n int) P {\n\tswitch {\n\tcase n < 0:\n\t\treturn P{X: 2}\n\tdefault:\n\t\treturn P{}\n\t}\n}\n",
			nil, "return P{X: 1}"},
		{"an empty string of a string type declared in a sibling",
			"package g\n\nfunc F(n int) Name {\n\tswitch {\n\tcase n < 0:\n\t\treturn \"x\"\n\tdefault:\n\t\treturn \"\"\n\t}\n}\n",
			map[string]string{"n.go": "package g\n\ntype Name string\n"},
			`return "mutsweep"`},
		{"false of a bool type declared in a sibling",
			"package g\n\nfunc F(n int) Verdict {\n\tswitch {\n\tcase n < 0:\n\t\treturn true\n\tdefault:\n\t\treturn false\n\t}\n}\n",
			map[string]string{"v.go": "package g\n\ntype Verdict bool\n"},
			"return 1 == 1"},
		{"a slice that is nil, as one element",
			"package g\n\nfunc F(n int) []int {\n\tswitch {\n\tcase n < 0:\n\t\treturn []int{2}\n\tdefault:\n\t\treturn nil\n\t}\n}\n",
			nil, "return make([]int, 1)"},
		{"a map that is nil, as one entry",
			"package g\n\nfunc F(n int) map[string]int {\n\tswitch {\n\tcase n < 0:\n\t\treturn map[string]int{\"a\": 2}\n\tdefault:\n\t\treturn nil\n\t}\n}\n",
			nil, "return map[string]int{*new(string): *new(int)}"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := defaultOf(t, tt.src, tt.siblings)
			if !g.mustJudge {
				t.Errorf("the default is not one that must be judged: %+v", g)
			}
			if !strings.HasSuffix(g.altTo, tt.want) || !strings.Contains(g.alt, "non-zero") {
				t.Errorf("mutation %q (%s), want one ending in %q", g.altTo, g.alt, tt.want)
			}
		})
	}
}

// What cannot be spelled is NOT JUDGED, never read as caught or as equivalent: no
// mutation, and the guard says it must be judged.
func TestAZeroDefaultWithNoValueToSpellHasNoMutation(t *testing.T) {
	for name, src := range map[string]string{
		"nil of an imported pointer": "package g\n\nimport \"time\"\n\nfunc F(n int) *time.Time {\n\tswitch {\n\tcase n < 0:\n\t\treturn nil\n\tdefault:\n\t\treturn nil\n\t}\n}\n",
		"nil of a func":              "package g\n\nfunc F(n int) func() {\n\tswitch {\n\tcase n < 0:\n\t\treturn nil\n\tdefault:\n\t\treturn nil\n\t}\n}\n",
		"an empty struct, no field":  "package g\n\ntype E struct{}\n\nfunc F(n int) E {\n\tswitch {\n\tcase n < 0:\n\t\treturn E{}\n\tdefault:\n\t\treturn E{}\n\t}\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			g := defaultOf(t, src, nil)
			if !g.mustJudge || g.altTo != "" {
				t.Errorf("want a guard that must be judged and has no mutation, got mustJudge %v, mutation %q", g.mustJudge, g.altTo)
			}
		})
	}
}

// F2a: a nil of a function type or of a non-empty interface is given the value another
// clause returns, when the default can spell it.
func TestANilDefaultOfAnInterfaceTakesAValueOfAnotherClause(t *testing.T) {
	const decls = "type Namer interface{ Name() string }\n\ntype impl struct{}\n\nfunc (impl) Name() string { return \"\" }\n\nvar std Namer = impl{}\n\n"
	g := defaultOf(t, "package g\n\n"+decls+"func F(n int) Namer {\n\tswitch {\n\tcase n < 0:\n\t\treturn std\n\tdefault:\n\t\treturn nil\n\t}\n}\n", nil)
	if !g.mustJudge || !strings.HasSuffix(g.altTo, "return std") {
		t.Errorf("mutation %q, want one returning the value of the other clause", g.altTo)
	}
	// Control: a value the other clause builds from what it declares is not spelled.
	c := defaultOf(t, "package g\n\n"+decls+"func F(n int) Namer {\n\tswitch {\n\tcase n < 0:\n\t\tv := std\n\t\treturn v\n\tdefault:\n\t\treturn nil\n\t}\n}\n", nil)
	if !c.mustJudge || c.altTo != "" {
		t.Errorf("mutation %q, want none: the other clause's value uses a local of its own", c.altTo)
	}
	// Control: a nil in the other clause is no other value.
	d := defaultOf(t, "package g\n\n"+decls+"func F(n int) Namer {\n\tswitch {\n\tcase n < 0:\n\t\treturn nil\n\tdefault:\n\t\treturn nil\n\t}\n}\n", nil)
	if !d.mustJudge || d.altTo != "" {
		t.Errorf("mutation %q, want none: the other clause returns nil too", d.altTo)
	}
}

// F2c: with `true` shadowed by a local, the value that replaces false names no local.
func TestTheNonZeroBoolIsNotSpelledWithAShadowableName(t *testing.T) {
	g := defaultOf(t, "package g\n\nfunc F(n int) bool {\n\ttrue := false\n\t_ = true\n\tswitch {\n\tcase n < 0:\n\t\treturn true\n\tdefault:\n\t\treturn false\n\t}\n}\n", nil)
	if !strings.HasSuffix(g.altTo, "return 1 == 1") {
		t.Errorf("mutation %q, want `return 1 == 1`", g.altTo)
	}
}

// A package with an error in it still gives the constants it could read.
func TestADefaultOfAPackageWithAnErrorIsStillDecidedFromItsConstants(t *testing.T) {
	g := defaultOf(t, "package g\n\nfunc F(n int) int {\n\tswitch {\n\tcase n < 0:\n\t\treturn 2\n\tdefault:\n\t\treturn 0\n\t}\n}\n\nvar _ = undefined\n", nil)
	if !g.mustJudge || !strings.HasSuffix(g.altTo, "return 1") {
		t.Errorf("mutation %q, want the spelled zero of an int made 1", g.altTo)
	}
}

// F3: a change anywhere in the span of the switch is a change to its default: a
// neighbour that does not return, the tag, the init statement.
func TestADefaultFollowsAChangeAnywhereInItsSwitch(t *testing.T) {
	const src = `package g

func F(x int) int {
	seen := 0
	switch x & 3 {
	case 1:
		seen++
	case 2:
		return 7
	default:
		return 0
	}
	return seen
}
`
	for name, line := range map[string]int{"the tag": 5, "a clause that does not return": 7, "a clause that does": 9, "the default itself": 11} {
		t.Run(name, func(t *testing.T) {
			gs, err := guardsIn(t.TempDir(), "g.go", []byte(src), false)
			if err != nil {
				t.Fatal(err)
			}
			changed := map[int]bool{line: true}
			widenDefaults(gs, changed)
			if !changed[10] {
				t.Errorf("a change at line %d did not make the default at line 10 a changed refusal: %v", line, changed)
			}
		})
	}
	// Controls: a line before the switch and one after it are not its change.
	for name, line := range map[string]int{"before": 4, "after": 13} {
		t.Run(name, func(t *testing.T) {
			gs, err := guardsIn(t.TempDir(), "g.go", []byte(src), false)
			if err != nil {
				t.Fatal(err)
			}
			changed := map[int]bool{line: true}
			widenDefaults(gs, changed)
			if changed[10] {
				t.Errorf("a change at line %d made the default a changed refusal", line)
			}
		})
	}
}

const kindSibling = "package g\n\ntype Kind int\n\nconst (\n\tUnknown Kind = iota\n\tSmall\n)\n"

const kindSwitch = `package g

func Classify(n int) Kind {
	switch {
	case n < 0:
		return Small
	default:
		return Unknown
	}
}
`

// F1 end to end: the default of a named constant of a type in a sibling file, which the
// spelling read as no zero and the sweep read as an equivalent mutant it could not kill.
func TestADefaultReturningANamedZeroConstantIsCaughtByATestOfItsValue(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	const test = `package g

import "testing"

func TestClassify(t *testing.T) {
	if Classify(-1) != Small || Classify(5) != Unknown {
		t.Fatal("wrong")
	}
}
`
	work := removalRepo(t, map[string]string{"g.go": "package g\n"},
		map[string]string{"g.go": kindSwitch, "k.go": kindSibling, "g_test.go": test})
	bin := buildMutate(t)
	var out, errOut strings.Builder
	if c := run([]string{"-dir", work, "-mutate-bin", bin, "--", "go", "test", "./..."}, &out, &errOut); c != 0 {
		t.Fatalf("the sweep exited %d, want 0:\n%s\n%s", c, out.String(), errOut.String())
	}
	if strings.Contains(out.String()+errOut.String(), "NOT JUDGED") {
		t.Fatalf("the default was NOT JUDGED:\n%s\n%s", out.String(), errOut.String())
	}
	if code, _, why := hookOn(t, work, "gitpush -u origin feature"); code != 0 {
		t.Fatalf("the hook exited %d on a tested default:\n%s", code, why)
	}
}

// The control: tests that never reach the default leave it SURVIVED, and the hook refuses.
func TestAnUntestedNamedZeroDefaultSurvivesAndTheHookRefusesIt(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	const test = `package g

import "testing"

func TestClassify(t *testing.T) {
	if Classify(-1) != Small {
		t.Fatal("wrong")
	}
}
`
	work := removalRepo(t, map[string]string{"g.go": "package g\n"},
		map[string]string{"g.go": kindSwitch, "k.go": kindSibling, "g_test.go": test})
	bin := buildMutate(t)
	var out, errOut strings.Builder
	if c := run([]string{"-dir", work, "-mutate-bin", bin, "--", "go", "test", "./..."}, &out, &errOut); c != 1 {
		t.Fatalf("the sweep exited %d, want 1:\n%s\n%s", c, out.String(), errOut.String())
	}
	if code, _, why := hookOn(t, work, "gitpush -u origin feature"); code != 2 || !strings.Contains(why, "SURVIVED g.go:7") {
		t.Fatalf("the hook exited %d, want a refusal naming the default at line 7:\n%s", code, why)
	}
}

// F3 end to end: the head weakens a neighbour that does not return; the default keeps
// its line and the tests never reach it. The sweep reads it SURVIVED; the hook refuses.
func TestADefaultWeakenedThroughANeighbourThatDoesNotReturnIsRefused(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	const base = `package g

import "errors"

var errNeg = errors.New("negative")

func Check(x int) error {
	seen := 0
	switch {
	case x >= 0:
		seen++
	default:
		return errNeg
	}
	_ = seen
	return nil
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
	if code, _, why := hookOn(t, work, "gitpush -u origin feature"); code != 2 || !strings.Contains(why, "SURVIVED g.go:12") {
		t.Fatalf("the hook exited %d, want a refusal naming the default at line 12:\n%s", code, why)
	}
}

// A sibling over the size bound is not read: what it declares stays unresolved, so the
// default is no zero the types show (and the control, the same sibling small, is).
func TestASiblingOverTheSizeBoundIsNotRead(t *testing.T) {
	const src = "package g\n\nfunc F(n int) Kind {\n\tswitch {\n\tcase n < 0:\n\t\treturn Small\n\tdefault:\n\t\treturn Unknown\n\t}\n}\n"
	if g := defaultOf(t, src, map[string]string{"k.go": kindSibling}); !strings.HasSuffix(g.altTo, "return 1") {
		t.Fatalf("control: mutation %q, want `return 1`", g.altTo)
	}
	big := kindSibling + "// " + strings.Repeat("x", siblingBytes) + "\n"
	if g := defaultOf(t, src, map[string]string{"k.go": big}); strings.HasSuffix(g.altTo, "return 1") {
		t.Errorf("mutation %q from a sibling over %d bytes", g.altTo, siblingBytes)
	}
}

// A value another clause returns is used only when it can be spelled where the default is.
func TestTheValueOfAnotherClauseIsTakenOnlyWhereItCanBeSpelled(t *testing.T) {
	const decls = "package g\n\ntype Namer interface{ Name() string }\n\ntype impl struct{}\n\nfunc (impl) Name() string { return \"\" }\n\nvar std Namer = impl{}\n\n"
	// A clause that does not return a value is passed over.
	g := defaultOf(t, decls+"func F(n int) (r Namer) {\n\tswitch {\n\tcase n < 0:\n\t\tr = nil\n\tcase n == 1:\n\t\treturn\n\tcase n == 2:\n\t\treturn std\n\tdefault:\n\t\treturn nil\n\t}\n\treturn r\n}\n", nil)
	if !strings.HasSuffix(g.altTo, "return std") {
		t.Errorf("mutation %q, want the value of the clause that returns one", g.altTo)
	}
	// A function literal is not carried to another clause.
	h := defaultOf(t, "package g\n\nfunc F(n int) func() {\n\tswitch {\n\tcase n < 0:\n\t\treturn func() {}\n\tdefault:\n\t\treturn nil\n\t}\n}\n", nil)
	if !h.mustJudge || h.altTo != "" {
		t.Errorf("mutation %q, want none for a function literal", h.altTo)
	}
}

// Without the checker's view nothing is read from types: no zero, no alternative, no
// value of a neighbour.
func TestWithoutATypeViewNothingIsDecidedFromTypes(t *testing.T) {
	const src = "package g\n\nfunc F(n int) int {\n\tswitch {\n\tcase n < 0:\n\t\treturn 2\n\tcase n == 0:\n\t\tn++\n\t\treturn 1\n\tcase n == 1:\n\t\treturn 1, 2\n\tdefault:\n\t\treturn 0\n\t}\n}\n"
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "g.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	sw := f.Decls[0].(*ast.FuncDecl).Body.List[0].(*ast.SwitchStmt)
	cls := func(i int) *ast.CaseClause { return sw.Body.List[i].(*ast.CaseClause) }
	ret := func(i int) *ast.ReturnStmt { b := cls(i).Body; return b[len(b)-1].(*ast.ReturnStmt) }
	r := fnResult{typ: types.Typ[types.Int]}
	if staticZero(ret(3).Results[0], r, nil) || constAlt(ret(3).Results[0], nil) != "" {
		t.Error("a zero was read with no type view")
	}
	if got := siblingValue([]byte(src), func(p token.Pos) int { return fset.Position(p).Offset },
		caseGuard{stmt: sw, clause: cls(3)}, 0, 1, "0", nil); got != "" {
		t.Errorf("a neighbour's value %q with no type view", got)
	}
	info := checkedInfo("g", fset, []*ast.File{f})
	if info == nil {
		// The source has a wrong return of two values: the checker says no, which is no answer.
		info = &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{}}
	}
	rs := []fnResult{r}
	// A clause of two statements, and one of the wrong arity, are no return of zeros.
	if typedZero(cls(1), rs, info) || typedZero(cls(2), rs, info) {
		t.Error("a clause that is not a single return of one zero was read as one")
	}
	if typedZero(&ast.CaseClause{Body: []ast.Stmt{&ast.ExprStmt{X: ast.NewIdent("f")}}}, rs, info) {
		t.Error("a clause that is no return was read as one")
	}
}
