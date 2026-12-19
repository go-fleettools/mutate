package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"slices"
	"strings"
	"testing"
	"time"
)

// A judgment that outlasts the hook's budget is REFUSED: a hook the host kills
// ALLOWS. The judgment here is a payload that never ends.
func TestAJudgmentThatOutlastsTheBudgetIsRefused(t *testing.T) {
	old := hookBudget
	hookBudget = 50 * time.Millisecond
	t.Cleanup(func() { hookBudget = old })
	pr, pw := io.Pipe()
	t.Cleanup(func() { pw.Close() })
	var out, errOut bytes.Buffer
	if code := hookMain(pr, &out, &errOut); code != 2 {
		t.Fatalf("exit %d, want 2 (refused)\nstderr %s", code, errOut.String())
	}
	if !strings.Contains(errOut.String(), "refused") || !strings.Contains(errOut.String(), "UNREAD") {
		t.Errorf("the refusal does not say why: %q", errOut.String())
	}
	// The judgment that wakes late writes nothing after the refusal.
	pw.Close()
	time.Sleep(50 * time.Millisecond)
	if out.Len() != 0 {
		t.Errorf("a late judgment wrote %q after the refusal", out.String())
	}
}

// A judgment inside its budget answers as before, and its output is passed on.
func TestAJudgmentInsideTheBudgetAnswersAsBefore(t *testing.T) {
	var out, errOut bytes.Buffer
	code := hookMain(strings.NewReader(`{"tool_name":"Read","tool_input":{}}`), &out, &errOut)
	if code != 0 || errOut.Len() != 0 {
		t.Errorf("exit %d stderr %q, want 0 and nothing", code, errOut.String())
	}
}

// bombSrc nests n calls of a generic function whose result spells its type
// parameter twice: the instance names double at each call.
func bombSrc(n int) string {
	var b strings.Builder
	b.WriteString("package g\n\nfunc p[T any](x T) struct{ l, r T } { var z struct{ l, r T }; return z }\n\nfunc F() {\n\t_ = ")
	call := "0"
	for range n {
		call = "p(" + call + ")"
	}
	b.WriteString(call)
	b.WriteString("\n}\n")
	return b.String()
}

func TestAPackageWhoseTypeNamesDoubleIsNotCheckedAndIsAnError(t *testing.T) {
	start := time.Now()
	_, err := callEdges(map[string][]byte{"g/a.go": []byte(bombSrc(40))})
	if err == nil || !strings.Contains(err.Error(), "twice") {
		t.Fatalf("a bomb of 40 nested calls: err %v, want a refusal that says why", err)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("refusing took %v: the bomb was run", d)
	}
}

// Honest generics are checked, not refused: a result that spells its parameter once,
// a method of a generic type, and a doubling result called from one place.
func TestHonestGenericsAreChecked(t *testing.T) {
	for name, src := range map[string]string{
		"once":   "package g\n\nfunc id[T any](x T) []T { return []T{x} }\n\nfunc A() { _ = id(id(1)) }\nfunc B() { _ = id(2) }\n",
		"one":    "package g\n\nfunc p[T any](x T) struct{ l, r T } { var z struct{ l, r T }; return z }\n\nfunc A() { _ = p(1) }\n",
		"method": "package g\n\ntype L[T any] struct{ v T }\n\nfunc (l L[T]) Get() T { return l.v }\n\nfunc A(l L[int]) { _ = l.Get(); _ = l.Get() }\n",
		"qual":   "package g\n\nimport \"x\"\n\nfunc q[T any](v T) x.T { var z x.T; return z }\n\nfunc A() { _ = q(q(1)) }\n",
	} {
		if _, err := callEdges(map[string][]byte{"g/a.go": []byte(src)}); err != nil {
			t.Errorf("%s: refused: %v", name, err)
		}
	}
}

// A method of a generic type that spells its parameter twice counts like a function.
func TestAGenericMethodThatDoublesIsABomb(t *testing.T) {
	src := "package g\n\ntype L[T any] struct{ v T }\n\nfunc (l L[T]) Two() map[T]T { return nil }\n\nfunc A(l L[int]) { _ = l.Two(); _ = l.Two() }\n"
	if _, err := callEdges(map[string][]byte{"g/a.go": []byte(src)}); err == nil {
		t.Error("a doubling method called twice was checked")
	}
}

// A func type with no results (a nil field list) that spells the parameter twice in
// its parameters is counted, and does not panic.
func TestAResultFuncTypeWithoutResultsStillCounts(t *testing.T) {
	src := "package g\n\nfunc f[T any](x T) func(a, b T) { return nil }\n\nfunc A() { f(1) }\nfunc B() { f(2) }\n"
	if _, err := callEdges(map[string][]byte{"g/a.go": []byte(src)}); err == nil || !strings.Contains(err.Error(), "twice") {
		t.Errorf("func(a, b T) spells T twice and was not counted: err %v", err)
	}
}

// A checker that does not finish within its budget is an error, not an empty graph.
func TestATypeCheckPastItsBudgetIsAnErrorNotAnEmptyGraph(t *testing.T) {
	old, oldRun := checkBudget, runChecker
	checkBudget = time.Millisecond
	// The checker is held until the test ends, so the budget is spent whatever the
	// resolution of the clock: no tick-dependent race between the checker and the timer.
	release := make(chan struct{})
	runChecker = func(*types.Config, string, *token.FileSet, []*ast.File, *types.Info) { <-release }
	ended := make(chan struct{})
	// The package variables are restored only once the held checker is released and the
	// call under test has returned, so nothing that outlives the test can read them.
	t.Cleanup(func() { close(release); <-ended; checkBudget, runChecker = old, oldRun })
	var b strings.Builder
	b.WriteString("package g\n\n")
	for i := range 3 {
		fmt.Fprintf(&b, "func f%d() { f%d() }\n", i, (i+1)%3)
	}
	got := make(chan error, 1)
	go func() {
		defer close(ended)
		_, err := callEdges(map[string][]byte{"g/a.go": []byte(b.String())})
		got <- err
	}()
	// Without the budget the held checker never returns: that is a failure, not a hang.
	select {
	case err := <-got:
		if err == nil {
			t.Error("a checker past its budget gave a graph")
		}
	case <-time.After(30 * time.Second):
		t.Error("a checker past its budget was waited for")
	}
}

// The refusal reaches the ledger: callsOf returns the error, which the hook says as
// UNREAD, rather than a graph with no edges.
func TestABombedPackageIsAnErrorOfTheLedger(t *testing.T) {
	_, err := callEdges(map[string][]byte{"g/a.go": []byte(bombSrc(30))})
	if err == nil {
		t.Fatal("no error")
	}
}

// liveCalls: what can run, by the syntax and the constants.
func TestLiveCallsSkipsWhatCannotRun(t *testing.T) {
	const src = `package g

const off = false
const on = true

func a() {}
func b() {}

func run(x int, ok bool) int {
	if ok {
		a()
	}
	if off {
		b()
	}
	for off {
		b()
	}
	switch {
	case off:
		b()
	case ok:
		a()
	}
	switch x {
	case 1:
		a()
	case 2:
		a()
	}
	_ = off && b2()
	_ = on || b2()
	_ = !on && b2()
	if on {
		a()
	} else {
		b()
	}
	go b()
	func() { a() }()
	_ = func() { b() }
	return 1
	b()
}

func b2() bool { return true }

func term(ok bool) {
	if ok {
		panic("x")
		b()
	}
	for {
		a()
	}
	b()
}

func sw(x int) {
	switch x {
	case 1:
		return
	default:
		return
	}
	b()
}

func lbl(x int) {
L:
	for {
		for {
			break L
		}
	}
	a()
}

func brk(x int) {
	for {
		if x > 0 {
			break
		}
	}
	a()
	for x > 0 {
		continue
		b()
	}
}

func sel(c chan int) {
	select {
	case <-c:
		return
	}
	b()
}

func fall(x int) {
	switch x {
	case 1:
		fallthrough
	case 2:
		a()
	}
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "a.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{}}
	conf := types.Config{Importer: noImports{}, Error: func(error) {}}
	conf.Check("g", fset, []*ast.File{f}, info)
	live := func(fn string) (out []string) {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Name.Name == fn {
				liveCalls(info, fd.Body, func(c *ast.CallExpr) {
					if id, ok := c.Fun.(*ast.Ident); ok {
						out = append(out, id.Name)
					}
				})
			}
		}
		slices.Sort(out)
		return out
	}
	for fn, want := range map[string][]string{
		// if ok{a}; case ok{a}; switch x {1:a 2:a}; if on{a}; closure called in place a;
		// the right of `off && b2()` and `!on && b2()` is not run, `on || b2()` neither.
		"run":  {"a", "a", "a", "a", "a", "a"},
		"term": {"a", "panic"}, // b() after panic and after for{} are dead
		"sw":   nil,            // b() after a switch that all returns
		"lbl":  {"a"},          // the labelled break leaves the outer for: a is reached
		"brk":  {"a"},          // for{... break}: a is reached; b after continue is dead
		"sel":  nil,            // b() after a select that returns
		"fall": {"a"},          // the fallthrough clause reaches a
	} {
		if got := live(fn); !slices.Equal(got, want) {
			t.Errorf("%s: live calls %q, want %q", fn, got, want)
		}
	}
}

// The edge of a terminating statement: a break that leaves the statement, a clause
// that does not end it, and a break that belongs to a nested statement. "a" is live
// after the statement and "b" is not.
func TestLiveCallsAtTheEdgesOfATerminatingStatement(t *testing.T) {
	const src = `package g

func a() {}
func b() {}

func selBreak(c chan int, y bool) {
	select {
	case <-c:
		if y {
			break
		}
		return
	}
	a()
}

func selOpen(c, d chan int) {
	select {
	case <-c:
		return
	case <-d:
	}
	a()
}

func swBreak(x int, y bool) {
	switch x {
	case 1:
		if y {
			break
		}
		return
	default:
		return
	}
	a()
}

func swOpen(x int) {
	switch x {
	case 1:
		a()
	default:
		return
	}
	a()
}

func forLater(y bool, zs []int) {
	for {
		if y {
			break
		}
		for range zs {
		}
	}
	a()
}

func forInner() {
	for {
		for {
			break
		}
	}
	b()
}

func forInnerSwitch(x int) {
	for {
		switch x {
		default:
			break
		}
	}
	b()
}

func forInnerSelect(c chan int) {
	for {
		select {
		case <-c:
			break
		}
	}
	b()
}

func forInnerRange(zs []int) {
	for {
		for range zs {
			break
		}
	}
	b()
}

func forInnerTypeSwitch(v any) {
	for {
		switch v.(type) {
		default:
			break
		}
	}
	b()
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "a.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{}}
	conf := types.Config{Importer: noImports{}, Error: func(error) {}}
	conf.Check("g", fset, []*ast.File{f}, info)
	live := func(fn string) (out []string) {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Name.Name == fn {
				liveCalls(info, fd.Body, func(c *ast.CallExpr) {
					if id, ok := c.Fun.(*ast.Ident); ok {
						out = append(out, id.Name)
					}
				})
			}
		}
		slices.Sort(out)
		return out
	}
	for fn, want := range map[string][]string{
		"selBreak":           {"a"},
		"selOpen":            {"a"},
		"swBreak":            {"a"},
		"swOpen":             {"a", "a"},
		"forLater":           {"a"},
		"forInner":           nil,
		"forInnerSwitch":     nil,
		"forInnerSelect":     nil,
		"forInnerRange":      nil,
		"forInnerTypeSwitch": nil,
	} {
		if got := live(fn); !slices.Equal(got, want) {
			t.Errorf("%s: live calls %q, want %q", fn, got, want)
		}
	}
}

// Nothing to walk is nothing live, and no panic.
func TestLiveCallsOfNothingVisitsNothing(t *testing.T) {
	n := 0
	liveCalls(nil, nil, func(*ast.CallExpr) { n++ })
	if n != 0 {
		t.Errorf("%d calls visited in nothing", n)
	}
}

// A statement list that ends in a receive (an expression that is not a call) does
// not end the flow: the call after the if/else stays live.
func TestAReceiveStatementDoesNotTerminate(t *testing.T) {
	src := `package g

func a() {}
func b() {}

func recvEnds(c chan int, x bool) {
	if x {
		return
	} else {
		<-c
	}
	b()
}

func panicEnds(x bool) {
	if x {
		return
	} else {
		panic("p")
	}
	b()
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "a.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{}}
	conf := types.Config{Importer: noImports{}, Error: func(error) {}}
	conf.Check("g", fset, []*ast.File{f}, info)
	live := func(fn string) (out []string) {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Name.Name == fn {
				liveCalls(info, fd.Body, func(c *ast.CallExpr) {
					if id, ok := c.Fun.(*ast.Ident); ok {
						out = append(out, id.Name)
					}
				})
			}
		}
		return out
	}
	if got := live("recvEnds"); !slices.Equal(got, []string{"b"}) {
		t.Errorf("recvEnds: live calls %q, want [b]", got)
	}
	if got := live("panicEnds"); !slices.Equal(got, []string{"panic"}) {
		t.Errorf("panicEnds: live calls %q, want only the panic", got)
	}
}

func liveNames(info *types.Info, f *ast.File, fn string) (out []string) {
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Name.Name == fn {
			liveCalls(info, fd.Body, func(c *ast.CallExpr) {
				if id, ok := c.Fun.(*ast.Ident); ok {
					out = append(out, id.Name)
				}
			})
		}
	}
	return out
}

// A default clause is always reached, a case after a fallthrough is reached
// whatever its value, and a case whose constant differs from a constant tag is not.
func TestSwitchClausesReachedByDefaultAndByFallthrough(t *testing.T) {
	src := `package g

func a() {}
func b() {}
func c() {}

func def() {
	switch 1 {
	case 2:
		b()
	default:
		a()
	}
}

func fell() {
	switch 1 {
	case 1:
		fallthrough
	case 2:
		a()
	case 3:
		b()
	}
}

func tagless() {
	switch {
	case false:
		b()
	default:
		a()
	}
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "a.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{}}
	conf := types.Config{Importer: noImports{}, Error: func(error) {}}
	conf.Check("g", fset, []*ast.File{f}, info)
	for fn, want := range map[string][]string{
		"def":     {"a"},
		"fell":    {"a"},
		"tagless": {"a"},
	} {
		if got := liveNames(info, f, fn); !slices.Equal(got, want) {
			t.Errorf("%s: live calls %q, want %q", fn, got, want)
		}
	}
}

// Without type information a literal false or true still decides a branch.
func TestLiteralConditionsDecideWithoutTypes(t *testing.T) {
	src := `package g

func a() {}
func b() {}
func c() {}

func f() {
	if false {
		a()
	}
	b()
}

func t() {
	if true {
		a()
	} else {
		c()
	}
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "a.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	if got := liveNames(nil, f, "f"); !slices.Equal(got, []string{"b"}) {
		t.Errorf("f: live calls %q, want [b]", got)
	}
	if got := liveNames(nil, f, "t"); !slices.Equal(got, []string{"a"}) {
		t.Errorf("t: live calls %q, want [a]", got)
	}
}

// A checker that panics is an error that says so, not a graph.
func TestACheckerThatPanicsIsAnErrorNotAGraph(t *testing.T) {
	fset := token.NewFileSet()
	// A var spec with no names makes the checker index out of range: a panic the
	// runtime raises in software. An empty *ast.File would make it dereference nil,
	// a hardware fault that crashes the Go 1.27.5 runtime on windows under -race
	// ("exception dispatched below goroutine stack bottom").
	bad := &ast.File{Name: ast.NewIdent("g"), Decls: []ast.Decl{
		&ast.GenDecl{Tok: token.VAR, Specs: []ast.Spec{&ast.ValueSpec{}}},
	}}
	err := checked("g", fset, []*ast.File{bad}, &types.Info{})
	if err == nil || !strings.Contains(err.Error(), "type checker failed") {
		t.Fatalf("a file the checker cannot read: err %v, want it to say the checker failed", err)
	}
}

// A helper whose result is dropped, given only constants, or run by `go`, does not
// answer for its caller; used, it does.
func TestACallThatCannotDecideTheGuardDoesNotCount(t *testing.T) {
	const pre = "package g\n\nfunc check(n int) error { if n < 0 { return nil }; return nil }\nfunc halt(n int) { if n < 0 { panic(1) } }\n\n"
	for name, c := range map[string]struct {
		body string
		want bool
	}{
		"used":        {"func A(n int) error { return check(n) }\n", true},
		"assigned":    {"func A(n int) error { err := check(n); return err }\n", true},
		"statement":   {"func A(n int) { check(n) }\n", false},
		"blank":       {"func A(n int) { _ = check(n) }\n", false},
		"unused var":  {"func A(n int) { err := check(n); _ = 1 }\n", false},
		"constant":    {"func A(n int) error { return check(0) }\n", false},
		"go":          {"func A(n int) { go check(n) }\n", false},
		"defer":       {"func A(n int) { defer check(n) }\n", false},
		"void":        {"func A(n int) { halt(n) }\n", true},
		"void defer":  {"func A(n int) { defer halt(n) }\n", true},
		"void const":  {"func A(n int) { halt(1) }\n", false},
		"var decl":    {"func A(n int) { var _ = check(n) }\n", false},
		"var decl ok": {"func A(n int) error { var e = check(n); return e }\n", true},
	} {
		edges := edgesOf(map[string]string{"g/a.go": pre + c.body})
		got := len(edges[k("g/a.go", "A")]) > 0
		if got != c.want {
			t.Errorf("%s: counts %v, want %v", name, got, c.want)
		}
	}
}

// A local closure named like a package function is not that function, without types.
func TestLocalNamesAreNotThePackagesFunctions(t *testing.T) {
	src := "package g\n\nfunc h() {}\n\nfunc A() {\n\th := func() {}\n\th()\n}\n\nfunc B(h func()) { h() }\n\nfunc C() { h() }\n\nfunc D() {\n\tfor _, h := range hs {\n\t\th()\n\t}\n}\n\nvar hs []func()\n"
	fns, err := funcsOf("g", "a.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]int{"A": 0, "B": 0, "C": 1, "D": 0} {
		if got := len(fns[name].calls); got != want {
			t.Errorf("%s: %d calls recorded, want %d", name, got, want)
		}
	}
}
