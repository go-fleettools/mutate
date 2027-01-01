package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os/exec"
	"path/filepath"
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
	if got.verdict != noVerdict || !strings.HasPrefix(got.note, "NOT JUDGED: spell the zero (the zero value in place of its default gave SURVIVED: ") {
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
	if got.verdict != unread || strings.Contains(got.note, "NOT JUDGED") || got.guard.maybeTo != "maybe-to" || got.mfrom != "maybe-from" {
		t.Errorf("an unread status is not kept: verdict %q, note %q, mutation %q, guard %+v", got.verdict, got.note, got.mfrom, got.guard)
	}
}

// Of the verdicts on the guard only a kill by an assertion is kept: every other one is NOT
// JUDGED with the remedy and the name of the verdict, and a verdict this code does not know
// yet is one of them. A build error is the one answer that goes on to the deletion.
func TestOnlyAKillByAnAssertionIsKeptFromTheZeroOfAMaybeZeroDefault(t *testing.T) {
	g := guard{remedy: "spell the zero"}
	for _, v := range []verdict{survived, caughtByPanic, hung, noVerdict, "a verdict of the future"} {
		got, final := judgeMaybeProbe(g, result{verdict: v, note: "the note"})
		want := "NOT JUDGED: spell the zero (the zero value in place of its default gave " + string(v) + ": the note)"
		if !final || got.verdict != noVerdict || got.note != want {
			t.Errorf("%q: final %v, verdict %q, note %q, want NOT JUDGED %q", v, final, got.verdict, got.note, want)
		}
	}
	// The last four are no verdict on the guard: two stop the sweep and two keep it from
	// filing a record, so they must reach it.
	for _, v := range []verdict{caught, restoreFail, envFail, unread, unrun} {
		if got, final := judgeMaybeProbe(g, result{verdict: v, note: "n"}); !final || got.verdict != v || got.note != "n" {
			t.Errorf("%q is changed: %v %+v", v, final, got)
		}
	}
	if got, final := judgeMaybeProbe(g, result{verdict: noBuild, note: "n"}); final || got.verdict != noBuild {
		t.Errorf("a build error does not go on to the deletion: %v %+v", final, got)
	}
}

// A failure while the zero stands in for a default stops the sweep like any other: the
// next mutant must not run on a file in doubt, nor on a machine that failed.
func TestAFailureDuringTheZeroProbeStopsTheSweep(t *testing.T) {
	for _, tt := range []struct {
		mode string
		want int
	}{
		{"restore-fail-repairable", exitRestore},
		{"apply-fail", exitEnvironment},
	} {
		t.Run(tt.mode, func(t *testing.T) {
			cfg, count := fixture(t, tt.mode)
			gs, _, err := collect(cfg)
			if err != nil || len(gs) != 2 {
				t.Fatalf("collect: %d guards, %v", len(gs), err)
			}
			gs[0].mustJudge, gs[0].remedy = true, "spell the zero"
			// An empty maybeTo is no probe at all.
			gs[0].maybeFrom, gs[0].maybeTo = gs[0].from, "/* zero */"
			var out, errOut strings.Builder
			code := sweep(cfg, gs, []string{"go", "version"}, &out, &errOut)
			if n := calls(t, count); code != tt.want || n != 1 {
				t.Errorf("exit %d after %d runs, want %d after one\nstdout:\n%s\nstderr:\n%s", code, n, tt.want, out.String(), errOut.String())
			}
			if !strings.Contains(errOut.String(), "STOPPED at 1/2") {
				t.Errorf("stderr does not say where it stopped:\n%s", errOut.String())
			}
		})
	}
}

// A probe whose command gave no answer leaves the sweep incomplete, as any other mutant
// does: it answers 5 (1 when mutate could not be started) and files no record.
func TestAZeroProbeWithoutAnAnswerFilesNoRecord(t *testing.T) {
	stub := stubMutate(t)
	for _, tt := range []struct {
		name, exit, out string
		want            int
	}{
		{"unread", "7", "something unexpected\n", exitUnread},
		{"never started", "", "", 1},
		// The control: a survivor of the same probe is NOT JUDGED, and that is on record.
		{"survived", "1", "", 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			records := t.TempDir()
			t.Setenv(recordsEnv, records)
			t.Setenv("STUB_EXIT", tt.exit)
			t.Setenv("STUB_OUT", tt.out)
			dir := t.TempDir()
			write(t, dir, "x.go", oneGuard)
			gs := oneGuardOf(t, dir)
			gs[0].mustJudge, gs[0].remedy = true, "spell the zero"
			gs[0].maybeFrom, gs[0].maybeTo = gs[0].from, "/* zero */"
			cfg := config{dir: dir, timeout: time.Minute, mutate: stub}
			var out, errOut strings.Builder
			var code int
			if tt.exit == "" {
				// A mutate that cannot be started is refused before the first mutant, so the
				// probe's answer is handed to what reads it.
				cfg.mutate = filepath.Join(dir, "no-such-mutate")
				rs := []result{one(cfg, gs[0], []string{"go", "version"})}
				code = report(rs, cfg.timeout, &out, &errOut)
				if err := writeRecords(cfg, rs, &errOut); err == nil {
					t.Error("a record was filed for a probe that never ran")
				}
			} else {
				code = sweep(cfg, gs, []string{"go", "version"}, &out, &errOut)
			}
			if code != tt.want {
				t.Errorf("exit %d, want %d\nstdout:\n%s\nstderr:\n%s", code, tt.want, out.String(), errOut.String())
			}
			filed, err := filepath.Glob(filepath.Join(records, "*.json"))
			if err != nil {
				t.Fatal(err)
			}
			if want := tt.name == "survived"; (len(filed) > 0) != want {
				t.Errorf("records filed: %v, want one: %v\nstderr:\n%s", filed, want, errOut.String())
			}
		})
	}
}

// A default whose zero only makes a test that asserts nothing panic (a nil pointer, a nil
// func, a nil interface method) proves no value: NOT JUDGED, the hook refuses.
func TestAZeroThatOnlyMakesAWeakTestPanicDoesNotJudgeTheDefault(t *testing.T) {
	cases := map[string]map[string]string{
		"nil-pointer-dereference": {"g.go": `package g

type T struct{ n int }

var defT = &T{n: 5}

func Get(k int) *T {
	switch k {
	case 1:
		return &T{n: 1}
	default:
		return defT
	}
}
`, "g_test.go": `package g

import "testing"

func TestGet(t *testing.T) {
	if Get(1).n != 1 {
		t.Fatal("wrong")
	}
	_ = Get(7).n
}
`},
		"nil-func-call": {"g.go": `package g

func mk() func() int { return func() int { return 1 } }

func F(k int) func() int {
	h := mk()
	switch k {
	case 1:
		return func() int { return 2 }
	default:
		return h
	}
}
`, "g_test.go": `package g

import "testing"

func TestF(t *testing.T) {
	if F(1)() != 2 {
		t.Fatal("wrong")
	}
	_ = F(3)()
}
`},
		"nil-interface-method": {"g.go": `package g

type I interface{ N() int }

type impl struct{}

func (impl) N() int { return 1 }

func mkI() I { return impl{} }

func G(k int) I {
	v := mkI()
	switch k {
	case 1:
		return impl{}
	default:
		return v
	}
}
`, "g_test.go": `package g

import "testing"

func TestG(t *testing.T) {
	if G(1).N() != 1 {
		t.Fatal("wrong")
	}
	_ = G(3).N()
}
`},
	}
	bin := buildMutate(t)
	for name, head := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv(recordsEnv, t.TempDir())
			work := removalRepo(t, map[string]string{"g.go": "package g\n\nfunc Stub() {}\n"}, head)
			var out, errOut strings.Builder
			// The sweep's report does not hold what the red suite printed, which is what
			// was read: a failure here says nothing without it.
			defer func() {
				if t.Failed() {
					t.Logf("the zero in place of the default, run alone:\n%s", zeroProbeOutput(t, bin, work, head["g.go"]))
				}
			}()
			if c := run([]string{"-dir", work, "-mutate-bin", bin, "--", "go", "test", "./..."}, &out, &errOut); c == 0 {
				t.Fatalf("the sweep accepted a default only a panic holds:\n%s\n%s", out.String(), errOut.String())
			}
			if !strings.Contains(out.String()+errOut.String(), "NOT JUDGED") {
				t.Fatalf("want NOT JUDGED:\n%s\n%s", out.String(), errOut.String())
			}
			if code, _, why := hookOn(t, work, "gitpush -u origin feature"); code != 2 {
				t.Fatalf("the hook exited %d, want a refusal:\n%s", code, why)
			}
		})
	}
}

// zeroProbeOutput is what the suite of work prints with the zero in place of each default
// of g.go that may be one: the mutation the sweep judges first, and the output it reads.
func zeroProbeOutput(t *testing.T, bin, work, src string) string {
	t.Helper()
	gs, err := guardsIn(work, "g.go", []byte(src), false)
	if err != nil {
		return "guardsIn: " + err.Error()
	}
	var b strings.Builder
	for _, g := range gs {
		fmt.Fprintf(&b, "%s: from %q to %q, may be zero: from %q to %q\n", g.cond, g.from, g.to, g.maybeFrom, g.maybeTo)
		if g.maybeTo == "" {
			continue
		}
		c := exec.Command(bin, "-echo", "-file", "g.go", "-from", g.maybeFrom, "-to", g.maybeTo, "--", "go", "test", "./...")
		c.Dir = work
		out, err := c.CombinedOutput()
		v, _ := classify(out, false)
		fmt.Fprintf(&b, "exit: %v, read as %s\n%s\n", err, v, out)
	}
	return b.String()
}

// The diagnostic above is only read on a red run, so it is held here on a green one: it
// names the default, runs its zero and shows the panic.
func TestTheZeroProbeOutputShowsThePanic(t *testing.T) {
	head := map[string]string{"g.go": `package g

func mk() func() int { return func() int { return 1 } }

func F(k int) func() int {
	h := mk()
	switch k {
	case 1:
		return nil
	default:
		return h
	}
}
`, "g_test.go": `package g

import "testing"

func TestF(t *testing.T) { _ = F(3)() }
`}
	work := removalRepo(t, map[string]string{"g.go": "package g\n\nfunc Stub() {}\n"}, head)
	got := zeroProbeOutput(t, buildMutate(t), work, head["g.go"])
	for _, want := range []string{"!(k == 1)", "read as " + string(caughtByPanic), "goroutine "} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	// Some Windows runners throw "exception dispatched below goroutine stack bottom"
	// where the others panic (runtime/signal_windows.go, sigtrampgo).
	if !strings.Contains(got, "panic: ") && !strings.Contains(got, "fatal error: ") {
		t.Errorf("no crash in:\n%s", got)
	}
}

// A function with no parameter at all: its closure's default still reads the enclosing
// function's (here none) without a nil list to trip on.
func TestAFunctionWithNoParametersHasNoInputsToReadAtItsDefault(t *testing.T) {
	const src = `package g

func M() func() string {
	return func() string {
		switch {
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
	if got := paramsAt(f, pos, info); len(got) != 0 {
		t.Errorf("a function with no parameters and no receiver has inputs: %v", got)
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
