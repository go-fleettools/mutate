package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"
)

// #91 review: a guard no mutation of which compiles is NOT JUDGED, a verdict the push
// hook refuses, and a refusal weakened inside such a default cannot slip past.

const (
	notJudgedBase = `package g

func Ok(n int) bool {
	if n < 0 {
		return false
	}
	return true
}
`
	// The refusal moved into the default of a tagless switch, and weakened: -5 is accepted.
	notJudgedHead = `package g

func Ok(n int) bool {
	switch {
	case n >= -5:
		return true
	default:
		return false
	}
}
`
	notJudgedTest = `package g

import "testing"

func TestOk(t *testing.T) {
	if !Ok(1) {
		t.Fatal("1 refused")
	}
}
`
)

// Finding 1: sweep -> hook. A default that returns nil of an interface that is not
// `error` has no non-zero value to spell and cannot be deleted, so the sweep reads it
// NOT JUDGED (exit 1), and the hook refuses the push on that entry. (A bool, a string,
// a number, an error, a slice, a map or a pointer has one: see switchround3_test.go.)
func TestANotJudgedGuardIsRefusedByThePushHookAfterTheSweep(t *testing.T) {
	const head = `package g

type one struct{}

func (one) M() {}

func Ok(n int) interface{ M() } {
	switch {
	case n >= -5:
		v := one{}
		return v
	default:
		return nil
	}
}
`
	const test = `package g

import "testing"

func TestOk(t *testing.T) {
	if Ok(1) == nil {
		t.Fatal("1 refused")
	}
}
`
	work := removalRepo(t, map[string]string{"g.go": "package g\n"},
		map[string]string{"g.go": head, "g_test.go": test})
	bin := buildMutate(t)
	var out, errOut strings.Builder
	if c := run([]string{"-dir", work, "-mutate-bin", bin, "--", "go", "test", "./..."}, &out, &errOut); c != 1 {
		t.Fatalf("the sweep exited %d, want 1:\n%s\n%s", c, out.String(), errOut.String())
	}
	if !strings.Contains(errOut.String(), "NOT JUDGED") {
		t.Fatalf("the sweep did not say NOT JUDGED:\n%s", errOut.String())
	}
	code, _, why := hookOn(t, work, "gitpush -u origin feature")
	if code != 2 || !strings.Contains(why, "NOT JUDGED") {
		t.Fatalf("the hook exited %d, want a refusal naming NOT JUDGED:\n%s", code, why)
	}
}

// Finding 2: the base refuses with an `if`; the head moves the refusal into a default
// that returns the zero values, and weakens it. The only test asserts an accepted
// value. The sweep cannot judge the default, so the hook refuses where the base did.
func TestARefusalMovedIntoAZeroDefaultAndWeakenedIsRefused(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": notJudgedBase, "g_test.go": notJudgedTest},
		map[string]string{"g.go": notJudgedHead})
	bin := buildMutate(t)
	var out, errOut strings.Builder
	if c := run([]string{"-dir", work, "-mutate-bin", bin, "--", "go", "test", "./..."}, &out, &errOut); c != 1 {
		t.Fatalf("the sweep exited %d, want 1:\n%s\n%s", c, out.String(), errOut.String())
	}
	code, _, why := hookOn(t, work, "gitpush -u origin feature")
	if code != 2 {
		t.Fatalf("a weakened refusal in a zero default was allowed (exit %d)", code)
	}
	if !strings.Contains(why, "SURVIVED g.go:") {
		t.Errorf("the refusal does not name the surviving default:\n%s", why)
	}
}

// Finding 3: a clause whose value uses the switch's init variable, a zero clause that
// is the last one and is reached by a fallthrough, and a labelled switch, are each
// mutated by a rewrite that compiles, and judged as the `if` twin is.
func TestAZeroClauseOfAnInitSwitchOrAFinalFallthroughOrALabelledSwitchIsJudged(t *testing.T) {
	const test = `package x

import "testing"

func TestRefuses(t *testing.T) {
	t.Setenv("DENY_HOST", "evil")
	if Allowed("evil") {
		t.Fatal("evil allowed")
	}
	if !Allowed("good") {
		t.Fatal("good refused")
	}
}
`
	mutateBin := buildMutate(t)
	for name, src := range map[string]string{
		"a value that uses the init variable": `package x

import "os"

func Allowed(host string) bool {
	switch deny := os.Getenv("DENY_HOST"); host {
	case deny:
		return false
	default:
		return true
	}
}
`,
		"the last clause reached by a fallthrough": `package x

import "os"

func Allowed(host string) bool {
	deny := os.Getenv("DENY_HOST")
	switch host {
	case "":
		fallthrough
	case deny:
		return false
	}
	return true
}
`,
		"a labelled switch with an init": `package x

import "os"

func Allowed(host string) bool {
L:
	switch deny := os.Getenv("DENY_HOST"); host {
	case "x":
		break L
	case deny:
		return false
	}
	return true
}
`,
	} {
		t.Run(name, func(t *testing.T) {
			if got := sweepClause(t, mutateBin, src, test); got.verdict != caught {
				t.Errorf("verdict %q (%s), want caught", got.verdict, got.note)
			}
		})
	}
}

// Finding 4: an `if` and a clause on one line with the same condition text are two
// refusals, and two switches that differ only by their init statement are two keys.
func TestAnIfAndAClauseOnOneLineAreTwoRefusalsAndTheInitIsPartOfTheKey(t *testing.T) {
	const src = "package g\n\nfunc F(s string) int { if s == \"a\" { return 0 }; switch { case s == \"a\": return 0 }; return 1 }\n"
	fns, err := funcsOf(".", "g.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var clauses []string
	for _, fr := range fns {
		for _, r := range fr.refs {
			clauses = append(clauses, r.clause)
		}
	}
	if len(clauses) != 2 || !(clauses[0] == "" && clauses[1] == "case" || clauses[0] == "case" && clauses[1] == "") {
		t.Errorf("clauses %q, want an if and a case", clauses)
	}

	const two = "package g\n\nfunc A(s string) int { switch t := s + \"x\"; t { case \"a\": return 0 }; return 1 }; func B(s string) int { switch t := s; t { case \"a\": return 0 }; return 1 }\n"
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "g.go", two, 0)
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if sw, ok := n.(*ast.SwitchStmt); ok {
			for _, cg := range caseGuards(fset, sw) {
				keys[cg.key()] = true
			}
		}
		return true
	})
	if len(keys) != 2 {
		t.Errorf("keys %v, want two: the init statement tells the switches apart", keys)
	}
}

// takenOutOf is the mutation of the one zero clause of the one switch of src.
func takenOutOf(t *testing.T, src string) string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "g.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	var alt string
	view := &pkgView{load: func() *types.Info { return pkgInfo(".", "g.go", fset, f) }}
	ast.Inspect(f, func(n ast.Node) bool {
		if sw, ok := n.(*ast.SwitchStmt); ok {
			for _, cg := range caseGuards(fset, sw) {
				for _, g := range guardsOfCase(".", "g.go", fset, f, []byte(src), cg, false, view) {
					alt = g.altTo
				}
			}
		}
		return true
	})
	return alt
}

// An init switch's mutation keeps the init in a wrapping block; asserted before
// the no-init one, so a swapped test reads as a failure and not as a panic.
func TestAnInitSwitchTakenOutKeepsItsInitInAWrappingBlock(t *testing.T) {
	alt := takenOutOf(t, "package g\n\nfunc F(s string) int {\n\tswitch t := s; t {\n\tcase \"a\":\n\t\treturn 0\n\t}\n\treturn 0\n}\n")
	if !strings.Contains(alt, "{ t := s; _ = t; if false {") {
		t.Errorf("mutation %q does not keep the init in a wrapping block", alt)
	}
}

func TestAnInitlessSwitchTakenOutIsNotWrapped(t *testing.T) {
	alt := takenOutOf(t, "package g\n\nfunc F(s string) int {\n\tswitch s {\n\tcase \"a\":\n\t\treturn 0\n\t}\n\treturn 0\n}\n")
	if !strings.Contains(alt, "if false {") || strings.Contains(alt, "{ if false") {
		t.Errorf("mutation %q should hold the dead code and no wrapping block", alt)
	}
}
