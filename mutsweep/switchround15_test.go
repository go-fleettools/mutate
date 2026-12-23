package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
	"time"
)

// F1 of the delta review of 8165877: a default that MAY be the zero is still judged by the
// zero in place of its body, and a test that kills it proves the value. Seven honest,
// fully asserted defaults whose value this tool cannot read (a conversion or a call of an
// import, a local, a field of the receiver, a variable of the package, a parameter of the
// enclosing function) are caught with the hook open; the control is a parameter.
func TestADefaultThatMayBeZeroIsCaughtWhenATestAssertsItsValue(t *testing.T) {
	cases := map[string]map[string]string{
		"E1-imported-call": {"g.go": `package g

import "strconv"

func Name(k int) string {
	switch k {
	case 1:
		return "one"
	default:
		return strconv.Itoa(k)
	}
}
`, "g_test.go": `package g

import "testing"

func TestName(t *testing.T) {
	if Name(1) != "one" || Name(7) != "7" {
		t.Fatal("wrong")
	}
}
`},
		"E2-imported-conversion": {"g.go": `package g

import "time"

func D(k int) time.Duration {
	switch k {
	case 1:
		return time.Second
	default:
		return time.Duration(k)
	}
}
`, "g_test.go": `package g

import (
	"testing"
	"time"
)

func TestD(t *testing.T) {
	if D(1) != time.Second || D(7) != 7 {
		t.Fatal("wrong")
	}
}
`},
		"E3-receiver-field": {"g.go": `package g

type S struct{ name string }

func (s *S) Name(k int) string {
	switch k {
	case 1:
		return "one"
	default:
		return s.name
	}
}
`, "g_test.go": `package g

import "testing"

func TestName(t *testing.T) {
	s := &S{name: "x"}
	if s.Name(1) != "one" || s.Name(7) != "x" {
		t.Fatal("wrong")
	}
}
`},
		"E4-local": {"g.go": `package g

func twice(k int) int { return 2 * k }

func F(k int) int {
	v := twice(k)
	switch {
	case k < 0:
		return -1
	default:
		return v
	}
}
`, "g_test.go": `package g

import "testing"

func TestF(t *testing.T) {
	if F(-3) != -1 || F(4) != 8 {
		t.Fatal("wrong")
	}
}
`},
		"E5-local-error": {"g.go": `package g

import "errors"

var errSkip = errors.New("skip")

func do(k int) error {
	if k == 0 {
		return errSkip
	}
	return errors.New("bad")
}

func F(k int) error {
	err := do(k)
	switch {
	case err == errSkip:
		return nil
	default:
		return err
	}
}
`, "g_test.go": `package g

import "testing"

func TestF(t *testing.T) {
	if F(0) != nil {
		t.Fatal("skip not swallowed")
	}
	if err := F(1); err == nil || err.Error() != "bad" {
		t.Fatal("wrong")
	}
}
`},
		"E6-package-variable": {"g.go": `package g

var fallback = "info"

func Level(k int) string {
	switch k {
	case 1:
		return "debug"
	default:
		return fallback
	}
}
`, "g_test.go": `package g

import "testing"

func TestLevel(t *testing.T) {
	if Level(1) != "debug" || Level(7) != "info" {
		t.Fatal("wrong")
	}
}
`},
		"E7-closure-of-a-parameter": {"g.go": `package g

func Mk(def string) func(int) string {
	return func(k int) string {
		switch k {
		case 1:
			return "one"
		default:
			return def
		}
	}
}
`, "g_test.go": `package g

import "testing"

func TestMk(t *testing.T) {
	f := Mk("d")
	if f(1) != "one" || f(7) != "d" {
		t.Fatal("wrong")
	}
}
`},
		"E8-own-parameter": {"g.go": `package g

func F(k int, def string) string {
	switch k {
	case 1:
		return "one"
	default:
		return def
	}
}
`, "g_test.go": `package g

import "testing"

func TestF(t *testing.T) {
	if F(1, "d") != "one" || F(7, "d") != "d" {
		t.Fatal("wrong")
	}
}
`},
	}
	bin := buildMutate(t)
	for name, head := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv(recordsEnv, t.TempDir())
			work := removalRepo(t, map[string]string{"g.go": "package g\n\nfunc Stub() {}\n"}, head)
			var out, errOut strings.Builder
			if c := run([]string{"-dir", work, "-mutate-bin", bin, "--", "go", "test", "./..."}, &out, &errOut); c != 0 {
				t.Fatalf("the sweep exited %d, want 0:\n%s\n%s", c, out.String(), errOut.String())
			}
			if strings.Contains(out.String()+errOut.String(), "NOT JUDGED") {
				t.Fatalf("the default was NOT JUDGED:\n%s\n%s", out.String(), errOut.String())
			}
			if code, _, why := hookOn(t, work, "gitpush -u origin feature"); code != 0 {
				t.Fatalf("the hook exited %d on an asserted default:\n%s", code, why)
			}
		})
	}
}

// The control: the same shapes whose default no test reaches are NOT JUDGED, never accepted.
func TestADefaultThatMayBeZeroAndIsNeverAssertedIsNotJudged(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	head := map[string]string{"g.go": `package g

import "strconv"

func Name(k int) string {
	switch k {
	case 1:
		return "one"
	default:
		return strconv.Itoa(k)
	}
}
`, "g_test.go": `package g

import "testing"

func TestName(t *testing.T) {
	if Name(1) != "one" {
		t.Fatal("wrong")
	}
}
`}
	work := removalRepo(t, map[string]string{"g.go": "package g\n\nfunc Stub() {}\n"}, head)
	bin := buildMutate(t)
	var out, errOut strings.Builder
	if c := run([]string{"-dir", work, "-mutate-bin", bin, "--", "go", "test", "./..."}, &out, &errOut); c == 0 {
		t.Fatalf("the sweep accepted a default no test asserts:\n%s\n%s", out.String(), errOut.String())
	}
	if !strings.Contains(out.String()+errOut.String(), "NOT JUDGED") {
		t.Fatalf("want NOT JUDGED:\n%s\n%s", out.String(), errOut.String())
	}
	if code, _, why := hookOn(t, work, "gitpush -u origin feature"); code != 2 {
		t.Fatalf("the hook exited %d, want a refusal:\n%s", code, why)
	}
}

// What one() does with the zero in place of a default that may be the zero: a survivor is
// NOT JUDGED with the remedy (never SURVIVED), a build error goes on to the deletion, and
// any other answer stands.
func TestTheZeroInPlaceOfAMaybeZeroDefaultIsJudgedBeforeTheDeletion(t *testing.T) {
	bin := stubMutate(t)
	dir := t.TempDir()
	write(t, dir, "x.go", oneGuard)
	g := oneGuardOf(t, dir)[0]
	g.mustJudge, g.remedy, g.altFrom, g.altTo = true, "spell the zero", "", ""
	g.maybeFrom, g.maybeTo = "maybe-from", "maybe-to"
	cfg := config{dir: dir, timeout: time.Minute, mutate: bin}

	t.Setenv("STUB_EXIT", "1")
	t.Setenv("STUB_OUT", "")
	got := one(cfg, g, []string{"true"})
	if got.verdict != noVerdict || !strings.HasPrefix(got.note, "NOT JUDGED: spell the zero (the zero value in place of its default survived: ") {
		t.Errorf("a survivor: verdict %q, note %q", got.verdict, got.note)
	}
	if got.guard.maybeTo != "maybe-to" || got.mfrom != "maybe-from" || got.mto != "maybe-to" {
		t.Errorf("the result does not name the guard and the mutation it ran: %+v", got)
	}

	t.Setenv("STUB_EXIT", "2")
	t.Setenv("STUB_OUT", "DID NOT COMPILE\nx.go:3:1: broken\n")
	got = one(cfg, g, []string{"true"})
	want := "NOT JUDGED: spell the zero (its only mutation did not build: x.go:3:1: broken)"
	if got.verdict != noVerdict || got.note != want || got.mfrom == "maybe-from" {
		t.Errorf("a build error: verdict %q, note %q, want %q from the deletion", got.verdict, got.note, want)
	}

	t.Setenv("STUB_EXIT", "7")
	t.Setenv("STUB_OUT", "something unexpected\n")
	got = one(cfg, g, []string{"true"})
	if got.verdict != unread || got.guard.maybeTo != "maybe-to" || got.mfrom != "maybe-from" {
		t.Errorf("another answer stands: verdict %q, mutation %q, guard %+v", got.verdict, got.mfrom, got.guard)
	}
}

// The receiver and the parameters of the functions around a default are what callers
// choose, not only the innermost function's own.
func TestTheReceiverAndTheParametersOfEnclosingFunctionsAreInputs(t *testing.T) {
	const src = `package g

type S struct{ name string }

func (s S) M(a int) func(b int) string {
	return func(c int) string {
		switch c {
		default:
			return ""
		}
	}
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	info := checkedInfo("g", fset, []*ast.File{f})
	pos := fset.File(f.Pos()).Pos(strings.Index(src, "default:"))
	got := paramsAt(f, pos, info)
	names := map[string]bool{}
	for obj := range got {
		names[obj.Name()] = true
	}
	for _, want := range []string{"s", "a", "c"} {
		if !names[want] {
			t.Errorf("%q is not read as an input: %v", want, names)
		}
	}
	if names["b"] {
		t.Errorf("a parameter of the result type, not of a function around the default, is read as an input: %v", names)
	}
}
