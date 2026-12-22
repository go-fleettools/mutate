package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"
	"time"
)

// Two moves of a guard that go-widgets/painter#58 made and mutsweep refused as removed.

const embedPre = "package g\n\ntype tr struct{ x int }\n\nfunc (tr) shift() {}\n\ntype P struct {\n\tw int\n\ttr\n}\n\nfunc (p *P) box() {}\n\nfunc (p *P) rest() {}\n\n"

const embedBase = embedPre + "func (p *P) Draw(dw, sw int) {\n\tif sw <= 0 {\n\t\treturn\n\t}\n\tif dw < sw {\n\t\tp.box()\n\t\treturn\n\t}\n\tp.rest()\n}\n"

const embedHead = embedPre + "func (p *P) Draw(dw, sw int) {\n\tif sw <= 0 {\n\t\treturn\n\t}\n\tif dw > 1<<20 {\n\t\tp.hard(dw, sw)\n\t\treturn\n\t}\n\tp.route(dw, sw)\n}\n\n" +
	"func (p *P) hard(dw, sw int) {\n\tif sw > 1<<30 {\n\t\treturn\n\t}\n\tp.route(dw, sw)\n}\n\n"

const embedRoute = "func (p *P) route(dw, sw int) {\n\tif dw < sw {\n\t\tp.box()\n\t\treturn\n\t}\n\tp.rest()\n}\n"

// A guard moved into a method of a type that embeds another (the painter embeds its
// translation): the method is declared on the type itself, so nothing promoted from
// the embedded field can stand in for it, and the call is followed.
func TestAGuardMovedIntoAMethodOfATypeThatEmbedsIsNotRemoved(t *testing.T) {
	v := judged(t, removalRepo(t, map[string]string{"g.go": embedBase}, map[string]string{"g.go": embedHead + embedRoute}))
	if got := removedOf(v); len(got) != 0 {
		t.Errorf("removed = %q, want none", got)
	}
}

// embRepo is a branch that wrote P.Draw with its guard in a new file, swept it, and
// then committed head in its place (see rngRepo).
func embRepo(t *testing.T, head string) string {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{"rng.go": embedBase})
	ciSweep(t, work, "rng.go", embedBase)
	ciClean(t, "rng.go", embedBase)
	ciCommit(t, work, "rng.go", head)
	return work
}

// A guard moved into a method of a type that embeds another is accepted as a move, not
// as a guard that needs no sweep: where it is now, a sweep of the head's bytes must
// hold it. Before that sweep the push is refused and names the guard's new place; after
// it, the push removes nothing.
func TestAGuardMovedIntoAMethodOfATypeThatEmbedsIsStillSwept(t *testing.T) {
	head := embedHead + embedRoute
	line := 1 + strings.Count(head[:strings.Index(head, "if dw < sw")], "\n")
	work := embRepo(t, head)
	got := removedOf(judged(t, work))
	if len(got) != 1 || !strings.HasPrefix(got[0], "rng.go:P.Draw  if dw < sw") || !strings.Contains(got[0], fmt.Sprintf("rng.go:P.route, line %d, which no sweep", line)) {
		t.Fatalf("removed = %q, want the guard of Draw, named at P.route line %d, unswept", got, line)
	}
	rngOnly(t, head, []int{line})
	ciWant(t, judged(t, work))
	// A sweep the guard survived, or of other bytes, answers nothing.
	rngOnly(t, head, []int{line}, entry{Line: line, Verdict: survived})
	ciWant(t, judged(t, work), "rng.go:P.Draw  if dw < sw")
}

// The same move with the guard dropped on the way is a removed refusal.
func TestAGuardDroppedByAMoveIntoAMethodOfATypeThatEmbedsIsRemoved(t *testing.T) {
	route := "func (p *P) route(dw, sw int) {\n\tp.rest()\n}\n"
	v := judged(t, removalRepo(t, map[string]string{"g.go": embedBase}, map[string]string{"g.go": embedHead + route}))
	if got := removedOf(v); !slices.Equal(got, []string{"g.go:P.Draw  if dw < sw"}) {
		t.Errorf("removed = %q, want the guard of Draw", got)
	}
}

// A method the caller never calls does not hold the guard for it.
func TestAGuardMovedIntoAMethodNothingCallsIsRemoved(t *testing.T) {
	head := embedPre + "func (p *P) Draw(dw, sw int) {\n\tif sw <= 0 {\n\t\treturn\n\t}\n\tp.rest()\n}\n\n" + embedRoute
	v := judged(t, removalRepo(t, map[string]string{"g.go": embedBase}, map[string]string{"g.go": head}))
	if got := removedOf(v); !slices.Equal(got, []string{"g.go:P.Draw  if dw < sw"}) {
		t.Errorf("removed = %q, want the guard of Draw", got)
	}
}

const outBase = "package g\n\nimport \"math/bits\"\n\nfunc start(i, n, d int) (q, rem int) {\n" +
	"\thi, lo := bits.Mul64(uint64(i), uint64(n))\n\tif hi != 0 {\n\t\tquo, r := bits.Div64(hi, lo, uint64(d))\n\t\treturn int(quo), int(r)\n\t}\n" +
	"\treturn int(lo / uint64(d)), int(lo % uint64(d))\n}\n"

func outHead(call, callee string) string {
	return "package g\n\nimport \"math/bits\"\n\nfunc start(i, n, d int) (q, rem int) {\n" +
		"\thi, lo := bits.Mul64(uint64(i), uint64(n))\n\tif hi != 0 {\n\t\t" + call + "\n\t}\n" +
		"\treturn int(lo / uint64(d)), int(lo % uint64(d))\n}\n\n" + callee
}

const outWide = "func startWide(hi, lo uint64, d int) (q, rem int) {\n\tquo, r := bits.Div64(hi, lo, uint64(d))\n\treturn int(quo), int(r)\n}\n"

func outRemoved(t *testing.T, head string) []string {
	t.Helper()
	return removedOf(judged(t, removalRepo(t, map[string]string{"g.go": outBase}, map[string]string{"g.go": head})))
}

// A guard that keeps its condition and hands its body, as it was, to a new function
// that takes what the body uses is not a removed refusal.
func TestAnOutlinedGuardBodyIsNotRemoved(t *testing.T) {
	if got := outRemoved(t, outHead("return startWide(hi, lo, d)", outWide)); len(got) != 0 {
		t.Errorf("removed = %q, want none", got)
	}
}

// An outlined guard is no guard the gate stops looking at: its condition is still in
// the pushed file, so a sweep of the head's bytes still mutates it, and the push is
// refused until a sweep holds it and again when the sweep finds the mutant alive.
func TestAnOutlinedGuardIsStillSweptWhereItIs(t *testing.T) {
	head := outHead("return startWide(hi, lo, d)", outWide)
	line := 1 + strings.Count(head[:strings.Index(head, "if hi != 0")], "\n")
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{"g.go": outBase})
	ciSweep(t, work, "g.go", outBase)
	ciClean(t, "g.go", outBase)
	ciCommit(t, work, "g.go", head)

	const want = "g.go:start  if hi != 0  (its returned value or error changed)"
	all, err := guardsIn(".", "g.go", []byte(head), false)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, g := range all {
		found = found || (g.line == line && g.cond == "hi != 0")
	}
	if !found {
		t.Fatalf("guards of the head %v lack hi != 0 at line %d", all, line)
	}
	// Unswept: the guard's body is new bytes, the base's sweep does not answer for them.
	ciWant(t, judged(t, work), want)
	// A sweep of the head's bytes that caught every mutant answers.
	ciClean(t, "g.go", head)
	ciWant(t, judged(t, work))
	// One it survived does not.
	if err := storeRecord(record{SHA256: contentKey([]byte(head)), File: "g.go", Guards: len(all), Needed: []entry{{Line: line, Verdict: survived}}, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	ciWant(t, judged(t, work), want)
}

// The body of the base reads a package-level d; the new function takes a parameter of
// that name, so what it reads is no longer the same variable, though it is passed.
func TestAnOutlinedGuardBodyThatPassesAPackageVariableIsRemoved(t *testing.T) {
	const pre = "package g\n\nimport \"math/bits\"\n\nvar d int\n\n"
	base := pre + "func start(i, n int) (q, rem int) {\n" +
		"\thi, lo := bits.Mul64(uint64(i), uint64(n))\n\tif hi != 0 {\n\t\tquo, r := bits.Div64(hi, lo, uint64(d))\n\t\treturn int(quo), int(r)\n\t}\n" +
		"\treturn int(lo / uint64(d)), int(lo % uint64(d))\n}\n"
	head := pre + "func start(i, n int) (q, rem int) {\n" +
		"\thi, lo := bits.Mul64(uint64(i), uint64(n))\n\tif hi != 0 {\n\t\treturn startWide(hi, lo, d)\n\t}\n" +
		"\treturn int(lo / uint64(d)), int(lo % uint64(d))\n}\n\n" + outWide
	got := removedOf(judged(t, removalRepo(t, map[string]string{"g.go": base}, map[string]string{"g.go": head})))
	if len(got) != 1 {
		t.Errorf("removed = %q, want the guard of start", got)
	}
}

func TestAnOutlinedGuardBodyThatIsNotTheSameIsRemoved(t *testing.T) {
	const want = "g.go:start  if hi != 0  (its returned value or error changed)"
	for name, tc := range map[string]struct{ call, callee string }{
		"a callee that changed a statement":                 {"return startWide(hi, lo, d)", "func startWide(hi, lo uint64, d int) (q, rem int) {\n\tquo, r := bits.Div64(hi, lo, uint64(d))\n\treturn int(r), int(quo)\n}\n"},
		"a callee that dropped a statement":                 {"return startWide(hi, lo, d)", "func startWide(hi, lo uint64, d int) (q, rem int) {\n\treturn 0, 0\n}\n"},
		"a callee with the parameters in another order":     {"return startWide(hi, lo, d)", "func startWide(lo, hi uint64, d int) (q, rem int) {\n\tquo, r := bits.Div64(hi, lo, uint64(d))\n\treturn int(quo), int(r)\n}\n"},
		"a call that passes the arguments in another order": {"return startWide(lo, hi, d)", outWide},
		"a call that passes an expression":                  {"return startWide(hi, lo, d+1)", outWide},
		"a call that does not return its result":            {"startWide(hi, lo, d)", outWide},
	} {
		t.Run(name, func(t *testing.T) {
			got := outRemoved(t, outHead(tc.call, tc.callee))
			if !slices.Equal(got, []string{want}) && !slices.Equal(got, []string{"g.go:start  if hi != 0"}) {
				t.Errorf("removed = %q, want the guard of start", got)
			}
		})
	}
}

// A function the base already had is not one the guard was carried into: it is
// followed as a callee, whose refusals are its own.
func TestAnOutlinedGuardBodyIntoAnOldFunctionIsRemoved(t *testing.T) {
	base := outBase + "\n" + outWide
	head := outHead("return startWide(hi, lo, d)", outWide)
	v := judged(t, removalRepo(t, map[string]string{"g.go": base}, map[string]string{"g.go": head}))
	if got := removedOf(v); len(got) == 0 {
		t.Errorf("removed none, want the guard of start: its callee was already there")
	}
}

// A function name that another file of the head declares too (a platform's variant)
// is not one the guard was carried into: which body runs depends on the build.
func TestAnOutlinedGuardBodyIntoAFunctionAnotherFileDeclaresIsRemoved(t *testing.T) {
	head := outHead("return startWide(hi, lo, d)", outWide)
	other := "package g\n\nimport \"math/bits\"\n\n" + outWide
	v := judged(t, removalRepo(t, map[string]string{"g.go": outBase}, map[string]string{"g.go": head, "h.go": other}))
	if got := removedOf(v); len(got) == 0 {
		t.Errorf("removed none, want the guard of start: startWide is declared in two files")
	}
}

// A body that returns the named results of its function, or defers, or jumps, does not
// mean the same in a function of its own.
func TestAnOutlinedGuardBodyThatCannotBeCarriedIsRemoved(t *testing.T) {
	base := "package g\n\nfunc start(i int) (q int) {\n\tif i != 0 {\n\t\tq = i\n\t\treturn\n\t}\n\treturn 1\n}\n"
	head := "package g\n\nfunc start(i int) (q int) {\n\tif i != 0 {\n\t\treturn startWide(i)\n\t}\n\treturn 1\n}\n\nfunc startWide(i int) (q int) {\n\tq = i\n\treturn\n}\n"
	v := judged(t, removalRepo(t, map[string]string{"g.go": base}, map[string]string{"g.go": head}))
	if got := removedOf(v); len(got) == 0 {
		t.Errorf("removed none, want the guard of start: its body returns a named result")
	}
}

// A name of the body that the guard bound to a local of its function and the new
// function binds to a package variable is not the same name: the new function reads
// another variable, though it spells it alike.
func TestAnOutlinedGuardBodyThatReadsAnotherVariableOfTheSameNameIsRemoved(t *testing.T) {
	const pre = "package g\n\nvar scale = 3\n\nfunc start(i int) int {\n\tscale := i * 2\n\tif i != 0 {\n\t\t"
	const post = "\n\t}\n\treturn 0\n}\n\n"
	base := pre + "return scale + 1" + post
	v := judged(t, removalRepo(t, map[string]string{"g.go": base}, map[string]string{"g.go": pre + "return outl(i)" + post + "func outl(i int) int {\n\treturn scale + 1\n}\n"}))
	if got := removedOf(v); len(got) == 0 {
		t.Errorf("removed none, want the guard of start: outl reads the package's scale, the guard its local")
	}
}

// The same move, with the local passed under its name: the callee reads what the guard
// read, and the move is not a removal.
func TestAnOutlinedGuardBodyThatTakesTheLocalItReadsIsNotRemoved(t *testing.T) {
	const pre = "package g\n\nvar scale = 3\n\nfunc start(i int) int {\n\tscale := i * 2\n\tif i != 0 {\n\t\t"
	const post = "\n\t}\n\treturn 0\n}\n\n"
	base := pre + "return scale + 1" + post
	v := judged(t, removalRepo(t, map[string]string{"g.go": base}, map[string]string{"g.go": pre + "return outl(scale)" + post + "func outl(scale int) int {\n\treturn scale + 1\n}\n"}))
	if got := removedOf(v); len(got) != 0 {
		t.Errorf("removed = %q, want none", got)
	}
}

// The same tokens over a parameter of another type: the call compiles because an Ints
// is assignable to a []int, and the body means the same only while it does not care.
func TestAnOutlinedGuardBodyOverAParameterOfAnotherTypeIsRemoved(t *testing.T) {
	base := "package g\n\ntype Ints []int\n\nfunc start(v Ints) int {\n\tif len(v) > 3 {\n\t\treturn len(v)\n\t}\n\treturn 0\n}\n"
	head := "package g\n\ntype Ints []int\n\nfunc start(v Ints) int {\n\tif len(v) > 3 {\n\t\treturn outl(v)\n\t}\n\treturn 0\n}\n\nfunc outl(v []int) int {\n\treturn len(v)\n}\n"
	v := judged(t, removalRepo(t, map[string]string{"g.go": base}, map[string]string{"g.go": head}))
	if got := removedOf(v); len(got) == 0 {
		t.Errorf("removed none, want the guard of start: v is an Ints there and a []int here")
	}
}

// funcOf parses src and gives its first function declaration.
func funcOf(t *testing.T, src string) *ast.FuncDecl {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "x.go", "package g\n"+src, 0)
	if err != nil {
		t.Fatal(err)
	}
	return f.Decls[0].(*ast.FuncDecl)
}

// A block is an outlined call only when it is exactly one returned call of a plain
// function name on plain identifiers.
func TestOutCallOf(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		fn   string
		args []string
	}{
		"one returned call":            {"return f(a, b)", "f", []string{"a", "b"}},
		"no argument":                  {"return f()", "f", nil},
		"two statements":               {"return f(a)\nreturn g(a)", "", nil},
		"a statement before the call":  {"x := 1\nreturn f(a)", "", nil},
		"no statement":                 {"", "", nil},
		"a call that is not returned":  {"f(a)", "", nil},
		"two results":                  {"return f(a), 1", "", nil},
		"a result that is no call":     {"return a", "", nil},
		"a spread call":                {"return f(a...)", "", nil},
		"a method call":                {"return x.f(a)", "", nil},
		"an argument that is no name":  {"return f(a + 1)", "", nil},
		"a blank argument":             {"return f(_)", "", nil},
		"a blank argument, after one":  {"return f(a, _)", "", nil},
		"a function value as callee":   {"return f()(a)", "", nil},
		"a parenthesised call":         {"return (f(a))", "", nil},
		"a selector argument":          {"return f(a.b)", "", nil},
		"a literal argument":           {"return f(1)", "", nil},
		"a call with a named argument": {"return f(a)", "f", []string{"a"}},
	} {
		t.Run(name, func(t *testing.T) {
			fd := funcOf(t, "func s(a, b int) int {\nif a != 0 {\n"+tc.body+"\n}\nreturn 0\n}\n")
			blk := fd.Body.List[0].(*ast.IfStmt).Body
			fn, args := outCallOf(blk)
			if fn != tc.fn || !slices.Equal(args, tc.args) {
				t.Errorf("outCallOf = %q %q, want %q %q", fn, args, tc.fn, tc.args)
			}
		})
	}
}

// paramsOf names the parameters of a plain function only: no receiver, no type
// parameter, no variadic, no parameter without a name, no blank.
func TestParamsOf(t *testing.T) {
	for name, tc := range map[string]struct {
		decl string
		want []string
	}{
		"plain":                   {"func f(a, b int, c string) {}", []string{"a", "b", "c"}},
		"none":                    {"func f() {}", nil},
		"a method":                {"func (t T) f(a int) {}", nil},
		"a method, no parameter":  {"func (t T) f() {}", nil},
		"a generic function":      {"func f[X any](a int) {}", nil},
		"a generic, no parameter": {"func f[X any]() {}", nil},
		"a variadic":              {"func f(a int, b ...int) {}", nil},
		"an unnamed parameter":    {"func f(int) {}", nil},
		"a blank parameter":       {"func f(a int, _ int) {}", nil},
		"a blank first":           {"func f(_ int) {}", nil},
	} {
		t.Run(name, func(t *testing.T) {
			if got := paramsOf(funcOf(t, tc.decl)); !slices.Equal(got, tc.want) {
				t.Errorf("paramsOf = %q, want %q", got, tc.want)
			}
		})
	}
}

// outlined needs, all at once, the same condition, a block that is one plain call, and
// a plain base block; each missing one is a refusal removed.
func TestOutlinedNeedsEachOfItsParts(t *testing.T) {
	mk := func() (ref, ref, pkgFuncs, pkgFuncs) {
		b := ref{cond: "c", plain: true, body: "x", bind: []string{"f:a"}}
		h := ref{cond: "c", outCall: "g", outArgs: []string{"a"}, argKeys: []string{"l:a:int"}, callee: true}
		head := pkgFuncs{"f.go": {"g": &fnRefusals{body: "x", params: []string{"a"}, bind: []string{"f:a"}, paramKeys: []string{"l:a:int"}, typed: true}}}
		return b, h, pkgFuncs{"f.go": {}}, head
	}
	if b, h, base, head := mk(); !outlined("f.go", b, h, base, head) {
		t.Fatal("outlined = false for a body carried as it was, want true")
	}
	for name, edit := range map[string]func(b, h *ref, c *fnRefusals){
		"another condition":                       func(b, h *ref, c *fnRefusals) { h.cond = "d" },
		"a block with no call":                    func(b, h *ref, c *fnRefusals) { h.outCall = "" },
		"a base block not plain":                  func(b, h *ref, c *fnRefusals) { b.plain = false },
		"a callee the name alone points at":       func(b, h *ref, c *fnRefusals) { h.callee = false },
		"no checker for the callee's file":        func(b, h *ref, c *fnRefusals) { c.typed = false },
		"a body that takes a parameter's address": func(b, h *ref, c *fnRefusals) { c.addr = true },
	} {
		t.Run(name, func(t *testing.T) {
			b, h, base, head := mk()
			edit(&b, &h, head["f.go"]["g"])
			if outlined("f.go", b, h, base, head) {
				t.Error("outlined = true, want false")
			}
		})
	}
}

func TestArgsMatch(t *testing.T) {
	for name, tc := range map[string]struct {
		args, params []string
		want         bool
	}{
		"the same name and type":                     {[]string{"l:a:int"}, []string{"l:a:int"}, true},
		"another type":                               {[]string{"l:a:g.Ints"}, []string{"l:a:[]int"}, false},
		"another name":                               {[]string{"l:a:int"}, []string{"l:b:int"}, false},
		"another count":                              {[]string{"l:a:int"}, nil, false},
		"fewer arguments than parameters":            {nil, []string{"l:a:int"}, false},
		"two known basic types that differ":          {[]string{"l:a:int"}, []string{"l:a:string"}, false},
		"none at all":                                {nil, nil, true},
		"an argument that is no local":               {[]string{"!a"}, []string{"l:a:int"}, false},
		"a parameter that is no local":               {[]string{"l:a:int"}, []string{"!a"}, false},
		"a type the checker could not give, a basic": {[]string{"l:a:invalid type"}, []string{"l:a:uint64"}, true},
		"a type the checker could not give, a named": {[]string{"l:a:invalid type"}, []string{"l:a:error"}, false},
		"a type the checker could not give, another": {[]string{"l:a:invalid type"}, []string{"l:a:*g.T"}, false},
		"neither type known":                         {[]string{"l:a:invalid type"}, []string{"l:a:invalid type"}, false},
		"a known type, the parameter's not":          {[]string{"l:a:int"}, []string{"l:a:invalid type"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := argsMatch(tc.args, tc.params); got != tc.want {
				t.Errorf("argsMatch(%q, %q) = %v, want %v", tc.args, tc.params, got, tc.want)
			}
		})
	}
}
