package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"
	"time"
)

// #90: a `case` or `default` clause that returns a refusal is a guard, keyed like the
// `if` it can be rewritten from, swept like it, and moved to without a removal.

// This test comes first in the file and recovers, so a fallsThrough that no longer
// guards an empty clause fails by an assertion, not by a panic that no test owns.
func TestFallsThroughAnswersFalseForAnEmptyClauseAndTrueOnlyForAFallthrough(t *testing.T) {
	for _, tt := range []struct {
		clause string
		want   bool
	}{
		{"case a:", false},
		{"case a:\n\t\tn++", false},
		{"case a:\n\t\tn++\n\t\tfallthrough", true},
	} {
		src := "package x\n\nvar n int\n\nfunc F(a bool) {\n\tswitch {\n\t" + tt.clause + "\n\t}\n}\n"
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "x.go", src, 0)
		if err != nil {
			t.Fatal(err)
		}
		sw := f.Decls[1].(*ast.FuncDecl).Body.List[0].(*ast.SwitchStmt)
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%q: fallsThrough panicked: %v", tt.clause, r)
				}
			}()
			if got := fallsThrough(sw.Body.List[0].(*ast.CaseClause)); got != tt.want {
				t.Errorf("%q: fallsThrough %v, want %v", tt.clause, got, tt.want)
			}
		}()
	}
}

const switchBase = `package g

import "errors"

var errBad = errors.New("bad")
var errOther = errors.New("other")

func Check(c byte) error {
	if c < 'a' {
		return errBad
	}
	return nil
}
`

func switchHead(clause string) string {
	return `package g

import "errors"

var errBad = errors.New("bad")
var errOther = errors.New("other")

func Check(c byte) error {
	switch {
` + clause + `	}
	return nil
}
`
}

func TestAnIfMovedIntoACaseWithTheSameRefusalIsNotRemoved(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": switchBase},
		map[string]string{"g.go": switchHead("\tcase c < 'a':\n\t\treturn errBad\n")})
	if got := removedOf(judged(t, work)); len(got) != 0 {
		t.Fatalf("a refusal moved from an if to a case was reported: %v", got)
	}
}

func TestAnIfMovedIntoACaseWhoseRefusalChangedIsStillReported(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": switchBase},
		map[string]string{"g.go": switchHead("\tcase c < 'a':\n\t\treturn errOther\n")})
	got := removedOf(judged(t, work))
	if len(got) != 1 || !strings.Contains(got[0], "if c < 'a'") || !strings.Contains(got[0], "returned value or error changed") {
		t.Fatalf("a case that returns another value was not reported as changed: %v", got)
	}
}

func TestADeletedCaseClauseThatRefusedIsReportedAsRemoved(t *testing.T) {
	const withCase = `package g

import "errors"

var errBad = errors.New("bad")

func Check(c byte) error {
	switch {
	case c < 'a':
		return errBad
	}
	return nil
}
`
	const without = `package g

func Check(c byte) error {
	return nil
}
`
	work := removalRepo(t, map[string]string{"g.go": withCase}, map[string]string{"g.go": without})
	got := removedOf(judged(t, work))
	if len(got) != 1 || !strings.Contains(got[0], "g.go:Check  case c < 'a'") {
		t.Fatalf("a deleted refusing case was not reported: %v", got)
	}
}

func TestTwoIfsMergedIntoOneCaseOfTwoValuesAreNotRemoved(t *testing.T) {
	const two = `package g

import "errors"

var errBad = errors.New("bad")

func Check(c byte) error {
	if c < 'a' {
		return errBad
	}
	if c > 'z' {
		return errBad
	}
	return nil
}
`
	const merged = `package g

import "errors"

var errBad = errors.New("bad")

func Check(c byte) error {
	switch {
	case c < 'a', c > 'z':
		return errBad
	}
	return nil
}
`
	work := removalRepo(t, map[string]string{"g.go": two}, map[string]string{"g.go": merged})
	if got := removedOf(judged(t, work)); len(got) != 0 {
		t.Fatalf("two ifs merged into one case were reported: %v", got)
	}
}

const switchShapes = `package x

import "errors"

var errBad = errors.New("bad")

func F(c byte, n int) error {
	switch {
	case c < 'a':
		return errBad
	case c > 'z', c == '_':
		return errBad
	case c == '0':
		n++
	case c == '1':
	case c == '2':
		n++
		n++
		n++
		return nil
	}
	switch n {
	case 1:
		return errBad
	default:
		return errBad
	}
}

func G(n int) error {
	switch {
	default:
		return errBad
	}
}

func H(v any) error {
	switch v.(type) {
	case int:
		return errBad
	}
	return nil
}
`

func TestTheRefusingClausesOfASwitchAreGuardsKeyedLikeTheirIf(t *testing.T) {
	gs, err := guardsIn("x", "x.go", []byte(switchShapes), false)
	if err != nil {
		t.Fatal(err)
	}
	var conds []string
	for _, g := range gs {
		conds = append(conds, g.cond)
	}
	want := []string{"c < 'a'", "c > 'z' || c == '_'", "n == 1", "!(n == 1)", "true"}
	if !slices.Equal(conds, want) {
		t.Fatalf("conditions %q, want %q", conds, want)
	}
	if gs[0].altTo != "false && (c < 'a')" || gs[0].altFrom != "c < 'a'" {
		t.Errorf("a tagless clause is not disabled by false && (C): %q -> %q", gs[0].altFrom, gs[0].altTo)
	}
	if gs[1].altTo != "false && (c > 'z'), false && (c == '_')" {
		t.Errorf("every value of a clause must be disabled: %q", gs[1].altTo)
	}
	for _, i := range []int{2, 3, 4} {
		if gs[i].altFrom == "" || !strings.Contains(gs[i].altTo, "if false {") || !strings.Contains(gs[i].altTo, "; return ") || gs[i].alt == "" {
			t.Errorf("guard %q has no disabling fallback: %q -> %q", gs[i].cond, gs[i].altFrom, gs[i].altTo)
		}
	}
	if !strings.Contains(gs[0].from, "case c < 'a':") || !strings.HasPrefix(gs[0].to, gs[0].from[:strings.Index(gs[0].from, "case")]) {
		t.Errorf("the mutation does not delete the clause: %q", gs[0].from)
	}
}

func TestTheComparisonsOfACaseAreMovedInBoundaryMode(t *testing.T) {
	gs, err := guardsIn("x", "x.go", []byte(switchShapes), true)
	if err != nil {
		t.Fatal(err)
	}
	var lt, def bool
	for _, g := range gs {
		lt = lt || strings.HasPrefix(g.cond, "c < 'a'  [")
		def = def || strings.HasPrefix(g.cond, "true") || strings.HasPrefix(g.cond, "!(")
	}
	if !lt || def {
		t.Fatalf("boundary guards of a case: comparison found %v, default mutated %v", lt, def)
	}
}

func TestACaseGuardAndADefaultGuardAreSweptAndCaught(t *testing.T) {
	mutateBin := buildMutate(t)
	for _, tt := range []struct{ name, source, test string }{
		{"a case", `package x

import "errors"

var errNegative = errors.New("negative")

func Check(n int) error {
	switch {
	case n < 0:
		return errNegative
	}
	return nil
}
`, `package x

import "testing"

func TestRefuses(t *testing.T) {
	if Check(-1) == nil {
		t.Fatal("a negative was accepted")
	}
}
`},
		{"a default", `package x

import "errors"

var errUnknown = errors.New("unknown")

func Kind(s string) (int, error) {
	n := 0
	switch s {
	case "a":
		n = 1
	default:
		return 0, errUnknown
	}
	return n, nil
}
`, `package x

import "testing"

func TestRefuses(t *testing.T) {
	if _, err := Kind("zz"); err == nil {
		t.Fatal("an unknown kind was accepted")
	}
}
`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
			write(t, dir, "x.go", tt.source)
			write(t, dir, "x_test.go", tt.test)
			guards, _, err := collect(config{dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			if len(guards) != 1 {
				t.Fatalf("expected one guard, found %d", len(guards))
			}
			got := one(config{dir: dir, timeout: 2 * time.Minute, mutate: mutateBin}, guards[0],
				[]string{"go", "test", "-count", "1", "./..."})
			if got.verdict != caught {
				t.Fatalf("verdict %q (%s), want %q", got.verdict, got.note, caught)
			}
		})
	}
}

// sweepClause sweeps the last guard of source against a test, and returns its result.
func sweepClause(t *testing.T, mutateBin, source, test string) result {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	write(t, dir, "x.go", source)
	write(t, dir, "x_test.go", test)
	guards, _, err := collect(config{dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if len(guards) == 0 {
		t.Fatal("no guard found")
	}
	return one(config{dir: dir, timeout: 2 * time.Minute, mutate: mutateBin}, guards[len(guards)-1],
		[]string{"go", "test", "-count", "1", "./..."})
}

// A clause whose deletion does not compile is DISABLED, never negated and never
// "not a mutant": a test that only accepts must read as not holding the refusal.
func TestAClauseThatCannotBeDeletedIsDisabledSoATestOfTheAcceptingPathSurvives(t *testing.T) {
	mutateBin := buildMutate(t)
	const tagless = `package x

import "errors"

var errNegative = errors.New("negative")

func Check(n int) error {
	switch v := n * 2; {
	case v < 0:
		return errNegative
	}
	return nil
}
`
	const defaultEnds = `package x

import "errors"

var errUnknown = errors.New("unknown")

func Kind(s string) (int, error) {
	switch s {
	case "a":
		return 1, nil
	default:
		return 0, errUnknown
	}
}
`
	const accepts = `package x

import "testing"

func TestAccepts(t *testing.T) {
	if err := Check(1); err != nil {
		t.Fatal(err)
	}
}
`
	const kindAccepts = `package x

import "testing"

func TestAccepts(t *testing.T) {
	if n, err := Kind("a"); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}
`
	for _, tt := range []struct {
		name, source, test string
		want               verdict
	}{
		{"tagless, accepting test", tagless, accepts, survived},
		{"tagless, refusing test", tagless, `package x

import "testing"

func TestRefuses(t *testing.T) {
	if Check(-1) == nil {
		t.Fatal("accepted")
	}
}
`, caught},
		{"default ending the function, accepting test", defaultEnds, kindAccepts, survived},
		{"default ending the function, refusing test", defaultEnds, `package x

import "testing"

func TestRefuses(t *testing.T) {
	if _, err := Kind("zz"); err == nil {
		t.Fatal("accepted")
	}
}
`, caught},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := sweepClause(t, mutateBin, tt.source, tt.test)
			if got.verdict != tt.want {
				t.Fatalf("verdict %q (%s), want %q", got.verdict, got.note, tt.want)
			}
			if got.verdict == survived && !strings.Contains(got.note, "false && (") && !strings.Contains(got.note, "zero value") {
				t.Errorf("the note does not name the mutation applied: %q", got.note)
			}
		})
	}
}

func TestTheZeroResultsOfTheFallbackFollowTheFunctionThatHoldsTheClause(t *testing.T) {
	const src = `package x

import "errors"

var errBad = errors.New("bad")

func Named(s string) (a, b int, err error) {
	switch s {
	default:
		return 0, 0, errBad
	}
}

var lit = func(s string) (int, error) {
	switch s {
	default:
		return 0, errBad
	}
}

func Bare(s string) {
	switch s {
	default:
		return
	}
}

func Gen[T any](s string) (T, error) {
	switch s {
	default:
		return *new(T), errBad
	}
}
`
	gs, err := guardsIn("x", "x.go", []byte(src), false)
	if err != nil {
		t.Fatal(err)
	}
	var alts []string
	for _, g := range gs {
		alts = append(alts, g.altTo)
	}
	for _, want := range []string{
		"if false { return 0, 0, errBad }; return 0, 0, nil",
		"if false { return 0, errBad }; return 0, nil",
		"var mutsweepZero0 T; return mutsweepZero0, nil",
	} {
		found := false
		for _, a := range alts {
			found = found || strings.Contains(a, want)
		}
		if !found {
			t.Errorf("no fallback contains %q in %q", want, alts)
		}
	}
	for _, a := range alts {
		if strings.Contains(a, "if false { return }; return") {
			return
		}
	}
	// a bare return is no refusal; either way no fallback may name a result it lacks
	for _, a := range alts {
		if strings.Contains(a, "mutsweepZero0 ") && strings.Contains(a, "return }") {
			t.Errorf("a function without results was given one: %q", a)
		}
	}
}

// A default that already returns the zero values is the same code when disabled, and
// cannot be deleted where the switch ends the function: it is mutated to return a
// non-nil error, which a test that reaches it catches (#91 review 3, N1).
func TestADefaultThatAlreadyReturnsTheZeroValuesIsJudgedByANonZeroReturn(t *testing.T) {
	mutateBin := buildMutate(t)
	const src = `package x

import "errors"

var errBad = errors.New("bad")

func Valid(s string) error {
	switch s {
	case "a":
		return errBad
	default:
		return nil
	}
}
`
	const test = `package x

import "testing"

func TestValid(t *testing.T) {
	if Valid("a") == nil {
		t.Fatal("a accepted")
	}
	if Valid("b") != nil {
		t.Fatal("b refused")
	}
}
`
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	write(t, dir, "x.go", src)
	write(t, dir, "x_test.go", test)
	guards, _, err := collect(config{dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if len(guards) != 2 {
		t.Fatalf("guards %v, want the case and the default", guards)
	}
	// The default's edit is a return of a non-nil error: zeros would be the code itself,
	// and a break in its place would compile in a function with code after the switch.
	if !strings.Contains(guards[1].altTo, "return struct{ error }{}") || guards[0].altTo == "" {
		t.Errorf("edits: case %q, default %q; the default returns a non-nil error", guards[0].altTo, guards[1].altTo)
	}
	for i, want := range []verdict{caught, caught} {
		got := one(config{dir: dir, timeout: 2 * time.Minute, mutate: mutateBin}, guards[i],
			[]string{"go", "test", "-count", "1", "./..."})
		if got.verdict != want {
			t.Errorf("guard %d (%s): verdict %q (%s), want %q", i, guards[i].cond, got.verdict, got.note, want)
		}
	}
}

func TestZeroReturnIsTrueOnlyForABodyOfZeroValuesOfEveryResult(t *testing.T) {
	for _, tt := range []struct {
		name, sig, body string
		want            bool
	}{
		{"nil error", "error", "return nil", true},
		{"false and nil", "(bool, error)", "return false, nil", true},
		{"zeros of basic types", "(int, string)", `return 0, ""`, true},
		{"no results", "", "return", true},
		{"bare return of named results", "(err error)", "return", false},
		{"a value", "error", "return errBad", false},
		{"fewer values than results", "(int, error)", "return f()", false},
		{"a literal for an interface", "any", "return 0", false},
		{"a literal for a named type", "T", "return 0", false},
		// The first statement is a return on purpose: without the one-statement rule
		// this answers true, where a leading `n++` would only panic the whole run.
		{"more than one statement", "error", "return nil\n\t\tn++", false},
		{"one value for two results", "(bool, error)", "return false", false},
		{"two values for one result", "int", "return 0, 0", false},
		{"a nonzero literal", "int", "return 1", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := "package x\n\nvar n int\n\nfunc F(a bool) " + tt.sig + " {\n\tswitch {\n\tcase a:\n\t\t" + tt.body + "\n\t}\n\treturn\n}\n"
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, "x.go", src, 0)
			if err != nil {
				t.Fatal(err)
			}
			fd := f.Decls[1].(*ast.FuncDecl)
			cc := fd.Body.List[0].(*ast.SwitchStmt).Body.List[0].(*ast.CaseClause)
			if got := zeroReturn(cc, fd.Type.Results); got != tt.want {
				t.Errorf("zeroReturn %v, want %v", got, tt.want)
			}
		})
	}
}

// Pinned asymmetry (#90 review): a clause whose body holds control flow of its own
// is declined, a branch that only carries its nested `if` to a return, while the
// same code written as an `if` is a guard, for guardsOfIf has no such rule. This
// asserts today's behaviour; it goes red if the clause rule is dropped.
func TestAClauseWithControlFlowInItsBodyIsNoGuardWhereItsIfIsOne(t *testing.T) {
	const src = `package x

import "errors"

var errBad = errors.New("bad")

func Switch(a, b bool) error {
L:
	switch {
	case a:
		if b {
			break L
		}
		return errBad
	}
	return nil
}

func If(a, b bool) error {
L:
	for {
		if a {
			if b {
				break L
			}
			return errBad
		}
		return nil
	}
	return nil
}
`
	gs, err := guardsIn("x", "x.go", []byte(src), false)
	if err != nil {
		t.Fatal(err)
	}
	var conds []string
	for _, g := range gs {
		conds = append(conds, g.cond)
	}
	if !slices.Equal(conds, []string{"a"}) {
		t.Fatalf("guard conditions %q: only the if of If is one, the clause of Switch is declined", conds)
	}
}

// An `if` before the return that does not itself leave (a log line) declines nothing:
// the clause refuses as unconditionally as its `if` twin does (#91 review 3).
func TestAClauseWithALoggingIfBeforeItsRefusalIsAGuardAsItsIfIs(t *testing.T) {
	const src = `package x

import "errors"

var errNegative = errors.New("negative")
var verbose bool

func Switch(n int) error {
	switch {
	case n < 0:
		if verbose {
			println("negative")
		}
		return errNegative
	}
	return nil
}

func If(n int) error {
	if n < 0 {
		if verbose {
			println("negative")
		}
		return errNegative
	}
	return nil
}
`
	gs, err := guardsIn("x", "x.go", []byte(src), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(gs) != 2 {
		t.Fatalf("guards %v, want the clause of Switch and the if of If", gs)
	}
}

// A tagged clause that refuses with a zero value cannot fall back to the zero value of
// its results: deleting it may not compile (its value is a local used nowhere else),
// and "not a mutant" would hide a clause no test reads. Its `if` twin is swept, so it
// is: the body is replaced by a break and the verdict is the twin's (#91 review 3).
func TestATaggedClauseThatReturnsZeroValuesIsSweptAsItsIfIs(t *testing.T) {
	const src = `package x

import "os"

func Allowed(host string) bool {
	deny := os.Getenv("DENY_HOST")
	switch host {
	case deny:
		return false
	}
	return true
}
`
	const twin = `package x

import "os"

func Allowed(host string) bool {
	deny := os.Getenv("DENY_HOST")
	if host == deny {
		return false
	}
	return true
}
`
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
	gs, err := guardsIn("x", "x.go", []byte(src), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(gs) != 1 || strings.Contains(gs[0].altTo, "break") || !strings.Contains(gs[0].altTo, "_ = []any{deny}") {
		t.Fatalf("guards %v, want one whose edit keeps the value in dead code and no break", gs)
	}
	mutateBin := buildMutate(t)
	sw := sweepClause(t, mutateBin, src, test)
	ifr := sweepClause(t, mutateBin, twin, test)
	if sw.verdict != caught || ifr.verdict != caught {
		t.Errorf("switch %q (%s), if %q (%s): both want caught", sw.verdict, sw.note, ifr.verdict, ifr.note)
	}
}

// A zero-return clause of a switch that ENDS the function: a break in its place leaves
// "missing return", and the deletion leaves a local undeclared-use, so neither compiled
// and the guard read "not a mutant", unjudged, while its `if` twin was caught
// (#91 review 4). With a default, without one, and reached by a fallthrough, the edit
// compiles and the verdict is the twin's; a type switch has no guards at all.
func TestAZeroClauseOfASwitchThatEndsTheFunctionIsJudgedLikeItsIfTwin(t *testing.T) {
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
	const twin = `package x

import "os"

func Allowed(host string) bool {
	deny := os.Getenv("DENY_HOST")
	if host == deny {
		return false
	}
	return true
}
`
	mutateBin := buildMutate(t)
	ifr := sweepClause(t, mutateBin, twin, test)
	if ifr.verdict != caught {
		t.Fatalf("if twin %q (%s), want caught", ifr.verdict, ifr.note)
	}
	for name, src := range map[string]string{
		"with a default": `package x

import "os"

func Allowed(host string) bool {
	deny := os.Getenv("DENY_HOST")
	switch host {
	case deny:
		return false
	default:
		return true
	}
}
`,
		"reached by a fallthrough": `package x

import "os"

func Allowed(host string) bool {
	deny := os.Getenv("DENY_HOST")
	switch host {
	case "":
		fallthrough
	case deny:
		return false
	default:
		return true
	}
}
`,
	} {
		t.Run(name, func(t *testing.T) {
			gs, err := guardsIn("x", "x.go", []byte(src), false)
			if err != nil {
				t.Fatal(err)
			}
			if len(gs) == 0 {
				t.Fatal("no guard")
			}
			if got := sweepClause(t, mutateBin, src, test); got.verdict != caught {
				t.Errorf("verdict %q (%s), want caught as the twin is", got.verdict, got.note)
			}
		})
	}
}

// A type switch has no condition to refuse on, so it has no guard to leave unjudged.
func TestATypeSwitchHasNoCaseGuard(t *testing.T) {
	const src = `package x

func F(v any) bool {
	switch v.(type) {
	case int:
		return false
	default:
		return true
	}
}
`
	gs, err := guardsIn("x", "x.go", []byte(src), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(gs) != 0 {
		t.Fatalf("guards %v, want none", gs)
	}
}

// A guard none of whose mutations compiles is not a clean zero: the gate names it.
func TestReportNamesAGuardNoMutationOfWhichCompiles(t *testing.T) {
	var out, errOut bytes.Buffer
	code := report([]result{{verdict: noVerdict, file: "x.go", line: 7, note: "neither the deletion nor false && (C) compiles: boom"}},
		time.Minute, &out, &errOut)
	if code != 1 || !strings.Contains(errOut.String(), "::error::x.go:7 is NOT JUDGED") ||
		!strings.Contains(errOut.String(), "NOT JUDGED       x.go:7") {
		t.Fatalf("code %d, stderr %q, want 1, the error and the listing", code, errOut.String())
	}
	// Beside a survivor it is listed with it and the status is the same.
	errOut.Reset()
	code = report([]result{
		{verdict: noVerdict, file: "x.go", line: 7, note: "neither the deletion nor false && (C) compiles: boom"},
		{verdict: survived, file: "x.go", line: 9},
	}, time.Minute, &out, &errOut)
	if code != 1 || !strings.Contains(errOut.String(), "NOT JUDGED       x.go:7") {
		t.Fatalf("code %d, stderr %q, want 1 and both listed", code, errOut.String())
	}
	// With a survivor the advice on survivors follows; with only a NOT JUDGED guard
	// it does not.
	if !strings.Contains(errOut.String(), "A NOT JUDGED guard has no verdict") || !strings.Contains(errOut.String(), "A survivor is not yet a defect") {
		t.Fatalf("stderr %q, want both pieces of advice beside a survivor", errOut.String())
	}
	errOut.Reset()
	report([]result{{verdict: noVerdict, file: "x.go", line: 7, note: "neither the deletion nor false && (C) compiles: boom"}}, time.Minute, &out, &errOut)
	if !strings.Contains(errOut.String(), "A NOT JUDGED guard has no verdict") || strings.Contains(errOut.String(), "A survivor is not yet a defect") {
		t.Fatalf("stderr %q, want the NOT JUDGED advice alone", errOut.String())
	}
	errOut.Reset()
	report([]result{{verdict: noBuild, file: "x.go", line: 7, note: "other"}}, time.Minute, &out, &errOut)
	if strings.Contains(errOut.String(), "NOT JUDGED") {
		t.Fatalf("stderr %q: a plain not-a-mutant must not warn", errOut.String())
	}
}

// A refusing clause a `fallthrough` reaches is a guard too, keyed by its own values:
// its body can still be disabled, and it is not left unswept (#91 review 3).
func TestARefusingClauseReachedByFallthroughIsSweptThroughItsBody(t *testing.T) {
	const src = `package x

import "errors"

var errBad = errors.New("bad")
var n int

func Falls(a, b bool) error {
	switch {
	case a:
		n++
		fallthrough
	case b:
		return errBad
	}
	return nil
}
`
	const test = `package x

import "testing"

func TestFalls(t *testing.T) {
	if Falls(true, false) == nil || Falls(false, true) == nil {
		t.Fatal("accepted")
	}
	if Falls(false, false) != nil {
		t.Fatal("refused")
	}
}
`
	gs, err := guardsIn("x", "x.go", []byte(src), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(gs) != 1 || gs[0].cond != "b" {
		t.Fatalf("guards %v, want the clause b", gs)
	}
	if got := sweepClause(t, buildMutate(t), src, test); got.verdict != caught {
		t.Errorf("verdict %q (%s), want caught", got.verdict, got.note)
	}
}

// A refusal of a switch case a dropped commit held is said as a case, not as the
// bare condition of an if (#91 review 3, ledger.go).
func TestALedgerRemovalOfASwitchClauseNamesItAsACase(t *testing.T) {
	const base = "package g\n\nfunc O(x int) (int, error) {\n\treturn x, nil\n}\n"
	const clause = "package g\n\nimport \"errors\"\n\nfunc O(x int) (int, error) {\n\tswitch {\n\tcase x < 0:\n\t\treturn 0, errors.New(\"neg\")\n\t}\n\treturn x, nil\n}\n"
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"o.go": base}, map[string]string{"h.go": "package g\n"})
	ciPut(t, work, "o.go", clause)
	ciSweep(t, work, "o.go", clause)
	ciCommit(t, work, "o.go", clause)
	ciCommit(t, work, "o.go", base)
	ciWant(t, judged(t, work), "o.go:O  case x < 0")
}

// The same for a default, which is named by what it is taken for.
func TestALedgerRemovalOfADefaultNamesItAsADefault(t *testing.T) {
	const base = "package g\n\nfunc O(x int) (int, error) {\n\treturn x, nil\n}\n"
	const clause = "package g\n\nimport \"errors\"\n\nfunc O(x int) (int, error) {\n\tswitch x {\n\tcase 1:\n\t\treturn 1, nil\n\tdefault:\n\t\treturn 0, errors.New(\"bad\")\n\t}\n}\n"
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"o.go": base}, map[string]string{"h.go": "package g\n"})
	ciPut(t, work, "o.go", clause)
	ciSweep(t, work, "o.go", clause)
	ciCommit(t, work, "o.go", clause)
	ciCommit(t, work, "o.go", base)
	ciWant(t, judged(t, work), "o.go:O  default (taken when !(x == 1))", "o.go:O  case x == 1")
}

// A function literal's own return or break leaves nothing of the clause: an `if`
// that holds only one is no way out of it.
func TestAFunctionLiteralInAnIfOfAClauseDoesNotDeclineIt(t *testing.T) {
	const src = `package x

import "errors"

var errBad = errors.New("bad")

func Switch(a bool, f func(func() int) bool) error {
	switch {
	case a:
		if f(func() int { return 1 }) {
			println("seen")
		}
		return errBad
	}
	return nil
}

func Early(a, b bool) error {
	switch {
	case a:
		if b {
			return nil
		}
		return errBad
	}
	return nil
}
`
	gs, err := guardsIn("x", "x.go", []byte(src), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(gs) != 2 || gs[0].cond != "a" || gs[1].cond != "b" {
		t.Fatalf("guards %v, want the clause of Switch and the nested if of Early: its early return declines the clause", gs)
	}
}

// A default a `fallthrough` reaches is a guard keyed by its own values, which is the
// base's own: only the base's case, whose body now falls through, is reported.
func TestAFallthroughIntoARefusingDefaultReportsOnlyTheCaseRemoved(t *testing.T) {
	const base = `package g

import "errors"

var errBad = errors.New("bad")

func Kind(s string) (int, error) {
	switch s {
	case "a":
		return 1, nil
	default:
		return 0, errBad
	}
}
`
	const head = `package g

import "errors"

var errBad = errors.New("bad")
var n int

func Kind(s string) (int, error) {
	switch s {
	case "a":
		n++
		fallthrough
	default:
		return 0, errBad
	}
}
`
	work := removalRepo(t, map[string]string{"g.go": base}, map[string]string{"g.go": head})
	got := removedOf(judged(t, work))
	want := `g.go:Kind  case s == "a"`
	if len(got) != 1 || got[0] != want {
		t.Fatalf("removals %q, want %q", got, want)
	}
}

func TestAClauseReachedByFallthroughIsAGuardAndSoIsTheOneAnEmptyClauseDoesNotFallInto(t *testing.T) {
	const src = `package x

import "errors"

var errBad = errors.New("bad")
var n int

func Falls(a, b bool) error {
	switch {
	case a:
		n++
		fallthrough
	case b:
		return errBad
	}
	return nil
}

func Empty(a, b bool) error {
	switch {
	case a:
	case b:
		return errBad
	}
	return nil
}
`
	gs, err := guardsIn("x", "x.go", []byte(src), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(gs) != 2 || gs[0].cond != "b" || gs[1].cond != "b" || gs[0].line >= 18 || gs[1].line < 18 {
		t.Fatalf("guards %v: the clause b of Falls and the one of Empty", gs)
	}
}

func TestACaseGuardIsAttributedToItsFunctionWithItsNestingAndAClauseThatNeverFiresIsNone(t *testing.T) {
	const src = `package x

import "errors"

var errBad = errors.New("bad")

func A(c int) error {
	for i := 0; i < c; i++ {
		switch {
		case i > 3:
			return errBad
		}
	}
	switch {
	case c < 0:
		return errBad
	case false:
		return errBad
	}
	return nil
}

func B(c int) error {
	switch c {
	case 1:
		return errBad
	default:
		return errBad
	}
}

func C(c int) error {
	switch {
	case false, c < 0:
		return errBad
	}
	return nil
}
`
	fns, err := funcsOf("x", "x.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]*fnRefusals{}
	for _, fn := range fns {
		byName[fn.bare] = fn
	}
	if got := byName[packageLevel]; got == nil || len(got.refs) != 0 {
		t.Fatalf("a clause was attributed to the package level: %v", got)
	}
	a := byName["A"]
	if a == nil || len(a.refs) != 2 {
		t.Fatalf("A holds %v, want its loop clause and `c < 0` (case false refuses nothing)", a)
	}
	if a.refs[0].cond != "i > 3" || !strings.Contains(a.refs[0].in, "ForStmt") || strings.Contains(a.refs[1].in, "ForStmt") || a.refs[1].in == "" {
		t.Errorf("the nesting of a clause is lost: %+v", a.refs)
	}
	if b := byName["B"]; b == nil || len(b.refs) != 2 {
		t.Errorf("a tagged clause and a default are both refusals: %v", b)
	}
	if c := byName["C"]; c == nil || len(c.refs) != 1 {
		t.Errorf("a clause with one live value fires: %v", c)
	}
}
