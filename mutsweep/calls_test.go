package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"testing"
)

func edgesOf(files map[string]string) map[string][]string {
	srcs := map[string][]byte{}
	for n, s := range files {
		srcs[n] = []byte(s)
	}
	edges, err := callEdges(srcs)
	if err != nil {
		panic(err)
	}
	return edges
}

// k is the key of a function of a file in the edges.
func k(file, fn string) string { return file + "\x00" + fn }

// wantEdges checks the targets of one function, exactly.
func wantEdges(t *testing.T, got map[string][]string, from string, want ...string) {
	t.Helper()
	g := got[from]
	if len(want) == 0 {
		want = nil
	}
	if !slices.Equal(g, want) {
		t.Errorf("%q calls %q, want %q", from, g, want)
	}
}

func TestCallEdgesFollowWhatTheCheckerResolves(t *testing.T) {
	const src = `package g

import "os"

type T struct{ fn func() }
type E struct{}

func (E) Promoted() {}

type W struct {
	E
	T
}

func (t *T) M()       {}
func (t T) V()        {}
func Gen[X any](x X)  {}
func Gen2[X, Y any]() {}
func plain()          {}

func A(t *T, w W, n int) {
	plain()
	(plain)()
	t.M()
	t.V()
	Gen[int](n)
	Gen2[int, string]()
	w.Promoted()
	f := t.M
	f()
}

func B(t *T) {
	t.fn()
	_ = os.Getenv("X")
	plain := func() {}
	plain()
}

func C(n int) { Gen(n) }
`
	got := edgesOf(map[string]string{"a.go": src})
	wantEdges(t, got, k("a.go", "A"), k("a.go", "E.Promoted"), k("a.go", "Gen"), k("a.go", "Gen2"), k("a.go", "T.M"), k("a.go", "T.V"), k("a.go", "plain"))
	// a field of function type, another package's function and a local are no calls
	wantEdges(t, got, k("a.go", "B"))
	wantEdges(t, got, k("a.go", "C"), k("a.go", "Gen"))
}

// The checker reads no import, so it types no argument whose type another package
// declares. A variable is no constant all the same: the call is a call. What names no
// variable (an imported constant), or takes one for its type alone (len, cap,
// unsafe.Sizeof), stays a constant: of a type nobody read, it may be one. A function
// of this package that bears one of those names takes its argument for its value.
func TestCallEdgesFollowAnArgumentOfAnImportedType(t *testing.T) {
	const src = `package g

import (
	"go/ast"
	"unsafe"
)

type W struct{ n ast.Node }

func (w *W) text(n ast.Node) string { return "" }
func panics(n ast.Node) bool        { return n == nil }
func size(n int) bool               { return n > 1 }

func Param(n ast.Node) bool         { return panics(n) }
func Field(w *W) bool               { return panics(w.n) }
func Deep(s *ast.IfStmt) bool       { return panics(s.Body) }
func Paren(n ast.Node) bool         { return panics((n)) }
func Method(w *W, n ast.Node) string { return w.text(n) }
func Among(s *ast.IfStmt) bool      { return panics(ast.Unparen(s.Cond)) }

func Imported() bool        { return size(ast.Bad) }
func Nil() bool             { return panics(nil) }
func Len(a [3]ast.Node) bool { return size(len(a)) }
func Cap(a [3]ast.Node) bool { return size((cap)(a)) }
func Size(n ast.Node) bool  { return size(int(unsafe.Sizeof(n))) }
func LenOf(s *ast.BlockStmt) bool { return size(len(s.List)) }
func CapOf(s *ast.BlockStmt) bool { return size(cap(s.List)) }

func Sizeof(n ast.Node) ast.Node { return n }
func Own(n ast.Node) bool        { return panics(ast.Node(Sizeof(n))) }
func Shadow(s *ast.BlockStmt) bool {
	len := func(n ast.Node) ast.Node { return n }
	return panics(len(s))
}
func Word(n ast.Node, unsafe *ast.IfStmt) bool { return panics(unsafe.Body.At(n)) }
`
	got := edgesOf(map[string]string{"a.go": src})
	for _, caller := range []string{"Param", "Field", "Deep", "Paren", "Among", "Shadow", "Word"} {
		wantEdges(t, got, k("a.go", caller), k("a.go", "panics"))
	}
	wantEdges(t, got, k("a.go", "Method"), k("a.go", "W.text"))
	wantEdges(t, got, k("a.go", "Own"), k("a.go", "Sizeof"), k("a.go", "panics"))
	for _, caller := range []string{"Imported", "Nil", "Len", "Cap", "Size", "LenOf", "CapOf"} {
		wantEdges(t, got, k("a.go", caller))
	}
}

func TestCallEdgesSkipWhatNeverRuns(t *testing.T) {
	const src = `package g

func a() {}
func b() {}
func c() {}
func d() {}
func e() {}
func f() {}
func g() {}
func h() {}
func i() {}

func T() {
	if true {
		a()
	} else {
		b()
	}
	if false {
		c()
	} else {
		d()
	}
	if x := e; x != nil {
		f()
	}
	func() { g() }()
	_ = func() { h() }
	if false {
	}
	defer func() { i() }()
}

func V() {
	if e(); false {
	}
}
`
	got := edgesOf(map[string]string{"a.go": src})
	wantEdges(t, got, k("a.go", "T"), k("a.go", "a"), k("a.go", "d"), k("a.go", "f"), k("a.go", "g"), k("a.go", "i"))
	wantEdges(t, got, k("a.go", "V"), k("a.go", "e"))
}

func TestCallEdgesNameEveryPlatformCopy(t *testing.T) {
	got := edgesOf(map[string]string{
		"a.go":         "package g\n\nfunc A() { h() }\n",
		"h_linux.go":   "package g\n\nfunc h() {}\n",
		"h_windows.go": "package g\n\nfunc h() {}\n",
	})
	wantEdges(t, got, k("a.go", "A"), k("h_linux.go", "h"), k("h_windows.go", "h"))
}

func TestCallEdgesKeepPackagesApartAndSkipWhatDoesNotParse(t *testing.T) {
	got := edgesOf(map[string]string{
		"a.go":      "package g\n\nfunc A() { h() }\nfunc h() {}\n",
		"a_test.go": "package g_test\n\nfunc A() { h() }\nfunc h() {}\n",
		"bad.go":    "package g\n\nfunc (",
	})
	wantEdges(t, got, k("a.go", "A"), k("a.go", "h"))
	wantEdges(t, got, k("a_test.go", "A"), k("a_test.go", "h"))
	if _, ok := got[k("bad.go", "A")]; ok {
		t.Errorf("a file that does not parse has edges: %q", got)
	}
}

func TestCallEdgesOfADeclarationWithoutABodyAreNone(t *testing.T) {
	got := edgesOf(map[string]string{"a.go": "package g\n\nfunc h()\nfunc A() { h() }\n"})
	wantEdges(t, got, k("a.go", "h"))
	wantEdges(t, got, k("a.go", "A"), k("a.go", "h"))
}

func graphOf(on map[string][]bool, edges map[string][]string, fns ...string) *callGraph {
	g := &callGraph{fns: map[string]*fnRefusals{}, edges: edges, on: on, reach: map[string]map[string]bool{}}
	for _, f := range fns {
		g.fns[f] = &fnRefusals{}
	}
	return g
}

func TestCallGraphFollowsCallsOnlyWhereTheCallerIsBuilt(t *testing.T) {
	all := builtOn("a.go", []byte("package g\n"))
	win := builtOn("w_windows.go", []byte("package g\n"))
	a, b, c, w := k("a.go", "A"), k("b.go", "B"), k("c.go", "C"), k("w_windows.go", "W")
	edges := map[string][]string{a: {b, w}, b: {c}}
	on := map[string][]bool{"a.go": all, "b.go": all, "c.go": all, "w_windows.go": win}
	g := graphOf(on, edges, a, b, c, w)
	if !g.calls(a, b) || !g.calls(a, c) {
		t.Errorf("a call, direct or through another function, is not followed")
	}
	if g.calls(a, w) {
		t.Errorf("a function only windows builds answers for a caller every platform builds")
	}
	if g.calls(b, a) || g.calls(c, b) {
		t.Errorf("a call is followed backwards")
	}
	if g.calls(a, a) {
		t.Errorf("a function that does not call itself reaches itself")
	}
	// the windows caller reaches the windows helper
	g = graphOf(on, map[string][]string{w: {b}, b: {w}}, b, w)
	if !g.calls(w, b) {
		t.Errorf("a windows caller does not reach a function every platform builds")
	}
	if g.calls(b, w) {
		t.Errorf("a function every platform builds reaches one only windows builds")
	}
}

func TestCallGraphOfAFileNoPlatformBuildsReachesNothing(t *testing.T) {
	all := builtOn("a.go", []byte("package g\n"))
	a, b := k("n.go", "A"), k("b.go", "B")
	g := graphOf(map[string][]bool{"b.go": all}, map[string][]string{a: {b}}, a, b)
	if g.calls(a, b) {
		t.Errorf("a caller no platform builds calls")
	}
	g = graphOf(map[string][]bool{"n.go": all}, map[string][]string{a: {b}}, a, b)
	if g.calls(a, b) {
		t.Errorf("a callee no platform builds is called")
	}
}

func TestCallGraphOfFunctionsItDoesNotHoldAnswersNo(t *testing.T) {
	all := builtOn("a.go", []byte("package g\n"))
	a, b := k("a.go", "A"), k("a.go", "B")
	on := map[string][]bool{"a.go": all}
	if graphOf(on, map[string][]string{a: {b}}, a).calls(a, b) {
		t.Errorf("a callee the graph does not hold is called")
	}
	if graphOf(on, map[string][]string{a: {b}}, b).calls(a, b) {
		t.Errorf("a caller the graph does not hold calls")
	}
}

func TestCallGraphWorkIsBoundedAndWorkPastTheBoundProvesNothing(t *testing.T) {
	was := maxCallSteps
	t.Cleanup(func() { maxCallSteps = was })
	all := builtOn("a.go", []byte("package g\n"))
	a, b, c, d := k("a.go", "A"), k("a.go", "B"), k("a.go", "C"), k("a.go", "D")
	edges := map[string][]string{a: {b}, b: {c}, c: {d}}
	on := map[string][]bool{"a.go": all}

	maxCallSteps = 3 // exactly what the walk takes: allowed
	g := graphOf(on, edges, a, b, c, d)
	if !g.calls(a, d) {
		t.Errorf("a walk of exactly the bound is refused")
	}
	if g.steps != 3 {
		t.Errorf("the walk took %d steps, want 3", g.steps)
	}

	maxCallSteps = 2 // one more than allowed
	g = graphOf(on, edges, a, b, c, d)
	if g.calls(a, b) || g.calls(a, d) {
		t.Errorf("a walk past the bound proved a call")
	}
	if len(g.reach[a]) != 0 {
		t.Errorf("the reach of a walk past the bound is kept: %v", g.reach[a])
	}

	// the steps are counted over every function asked about, not for each
	maxCallSteps = 4
	g = graphOf(on, edges, a, b, c, d)
	if !g.calls(a, b) { // a: 3 steps (b, c, d are reached: edges of a, b, c)
		t.Errorf("a walk within the bound is refused")
	}
	if g.calls(b, c) { // b: 2 more steps, 5 in all
		t.Errorf("the steps of an earlier walk are not counted")
	}
	g.calls(b, c)
	if g.steps != 5 {
		t.Errorf("steps after two walks: %d, want 5", g.steps)
	}
}

func TestCallGraphRemembersTheReachOfAFunction(t *testing.T) {
	all := builtOn("a.go", []byte("package g\n"))
	a, b := k("a.go", "A"), k("a.go", "B")
	g := graphOf(map[string][]bool{"a.go": all}, map[string][]string{a: {b}}, a, b)
	g.calls(a, b)
	steps := g.steps
	g.calls(a, b)
	g.calls(a, a)
	if g.steps != steps {
		t.Errorf("the walk of a function is done again: %d steps, then %d", steps, g.steps)
	}
}

func TestFileOfAFunctionKey(t *testing.T) {
	if got := fileOf(k("d/a.go", "T.M")); got != "d/a.go" {
		t.Errorf("fileOf = %q", got)
	}
}

// calleeOf of a call that runs no function of the package is nil, and says so
// without a panic: a local, a field of function type, another package's function.
func TestCalleeOfACallOfNoFunctionIsNilNotAPanic(t *testing.T) {
	const src = `package g

import "os"

type T struct{ fn func() }

func real() {}

func A(t T, p func()) {
	local := func() {}
	local()
	t.fn()
	p()
	_ = os.Getenv("X")
	real()
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "a.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Uses: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
	conf := types.Config{Importer: noImports{}, Error: func(error) {}, DisableUnusedImportCheck: true}
	conf.Check("g", fset, []*ast.File{f}, info)
	var got []string
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Name.Name == "A" {
			liveCalls(info, fd.Body, func(c *ast.CallExpr) {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("calleeOf panicked: %v", r)
					}
				}()
				if fn := calleeOf(info, c); fn != nil {
					got = append(got, fn.Name())
				}
			})
		}
	}
	if !slices.Equal(got, []string{"real"}) {
		t.Errorf("functions resolved: %q, want only real", got)
	}
}
