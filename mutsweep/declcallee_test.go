package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

// The conditions of one function F are deleted and a call stays that runs a helper
// holding them. These pin which helper a call runs: the one declaration the type
// checker resolves it to, in the file the build includes, in its own package; a copy
// of another file is another declaration, and a function that vanished is not new.
const (
	declGuard = "\tif n < 0 {\n\t\treturn errors.New(\"neg\")\n\t}\n"
	declChk   = "(n int) error {\n" + declGuard + "\treturn nil\n}\n"
	declPlain = "(n int) error {\n\treturn nil\n}\n"
	declTop   = "package g\n\nimport \"errors\"\n\nvar _ = errors.New\n\n"
	declWant  = "g.go:F  if n < 0"
)

func declFile(tag, body string) string {
	if tag != "" {
		tag = "//go:build " + tag + "\n\n"
	}
	return tag + declTop + body
}

// notBuiltHere is the name of a file the build of the host leaves out, by the name
// alone: one for a system that is not the host's (android and ios would be read as
// linux and darwin).
func notBuiltHere() string {
	elsewhere := "plan9"
	if runtime.GOOS == elsewhere {
		elsewhere = "windows"
	}
	return "z_" + elsewhere + ".go"
}

func declVerdict(t *testing.T, base, head map[string]string) string {
	t.Helper()
	v := judged(t, removalRepo(t, base, head))
	return strings.Join(removedOf(v), "|")
}

func TestACallRunsOnlyTheDeclarationTheCheckerResolved(t *testing.T) {
	fS := func(call string, guarded bool) string {
		g := ""
		if guarded {
			g = declGuard
		}
		return "type S struct{}\n\nfunc F(s S, n int) error {\n" + g + "\treturn " + call + "\n}\n"
	}
	base := map[string]string{"g.go": declFile("", fS("s.check(n)", true))}
	for _, tc := range []struct {
		name string
		base map[string]string // nil: the common one
		head map[string]string
		want string
	}{
		{
			name: "a method with a copy per platform, the built copy holds no guard and the other one does",
			head: map[string]string{
				"g.go":   declFile("", fS("s.check(n)", false)),
				"m_a.go": declFile("!mutsweeptag", "func (S) check"+declPlain),
				"m_b.go": declFile("mutsweeptag", "func (S) check"+declChk),
			},
			want: declWant,
		},
		{
			name: "a method with a copy per platform, the built copy holds the guard",
			head: map[string]string{
				"g.go":   declFile("", fS("s.check(n)", false)),
				"m_a.go": declFile("!mutsweeptag", "func (S) check"+declChk),
				"m_b.go": declFile("mutsweeptag", "func (S) check"+declPlain),
			},
			want: declWant, // the platform that builds the other copy runs no guard
		},
		{
			name: "a method with a copy per platform is not followed, though all of them hold the guard",
			head: map[string]string{
				"g.go":   declFile("", fS("s.check(n)", false)),
				"m_a.go": declFile("!mutsweeptag", "func (S) check"+declChk),
				"m_b.go": declFile("mutsweeptag", "func (S) check"+declChk),
			},
			want: declWant, // per-platform method sets are not followed: the call is refused
		},
		{
			name: "the guard sits in a declaration the checker rejects",
			head: map[string]string{
				"g.go": declFile("", fS("s.check(n)", false)+"\nfunc (s []S) check"+declChk),
			},
			want: declWant,
		},
		{
			name: "two declarations of one method in one built file, the one the checker rejects holds the guard",
			head: map[string]string{
				"g.go": declFile("", fS("s.check(n)", false)+"\nfunc (S) check"+declPlain+"\nfunc (s *S) check"+declChk),
			},
			want: declWant,
		},
		{
			name: "two declarations of one method in one built file, the other spelling of the receiver",
			head: map[string]string{
				"g.go": declFile("", fS("s.check(n)", false)+"\nfunc (S) check"+declPlain+"\nfunc (s S[int]) check"+declChk),
			},
			want: declWant,
		},
		{
			name: "two declarations of one method in two built files, the first one holds the guard",
			head: map[string]string{
				"g.go":   declFile("", fS("s.check(n)", false)),
				"m_a.go": declFile("", "func (S) check"+declChk),
				"m_b.go": declFile("", "func (S) check"+declPlain),
			},
			want: declWant,
		},
		{
			name: "two declarations of one method in two built files, the other spelling of the receiver",
			head: map[string]string{
				"g.go":   declFile("", fS("s.check(n)", false)),
				"m_a.go": declFile("", "func (s *S) check"+declChk),
				"m_b.go": declFile("", "func (S) check"+declPlain),
			},
			want: declWant,
		},
		{
			name: "the other platform reaches the method through an alias of its type",
			head: map[string]string{
				"g.go":   declFile("", fS("s.check(n)", false)),
				"m_a.go": declFile("!mutsweeptag", "func (S) check"+declChk),
				"m_b.go": declFile("mutsweeptag", "type T = S\n\nfunc (T) check"+declPlain),
			},
			want: declWant,
		},
		{
			name: "the other platform declares the type itself, the method promoted from a field",
			base: map[string]string{"g.go": declFile("", "func F(s S, n int) error {\n"+declGuard+"\treturn s.check(n)\n}\n")},
			head: map[string]string{
				"g.go":   declFile("", "func F(s S, n int) error {\n\treturn s.check(n)\n}\n"),
				"s_a.go": declFile("!mutsweeptag", "type S struct{}\n\nfunc (S) check"+declChk),
				"s_b.go": declFile("mutsweeptag", "type S struct{ E }\n\ntype E struct{}\n\nfunc (E) check"+declPlain),
			},
			want: declWant,
		},
		{
			name: "the other platform declares the type itself, the name a field",
			base: map[string]string{"g.go": declFile("", "func F(s S, n int) error {\n"+declGuard+"\treturn s.check(n)\n}\n")},
			head: map[string]string{
				"g.go":   declFile("", "func F(s S, n int) error {\n\treturn s.check(n)\n}\n"),
				"s_a.go": declFile("!mutsweeptag", "type S struct{}\n\nfunc (S) check"+declChk),
				"s_b.go": declFile("mutsweeptag", "type S struct{ check func(int) error }\n"),
			},
			want: declWant,
		},
		{
			name: "the other platform declares the name as the field of another type: not shown to be the one that runs",
			head: map[string]string{
				"g.go":   declFile("", fS("s.check(n)", false)),
				"m_a.go": declFile("", "func (S) check"+declChk), // built everywhere: only the name makes the push refused
				"m_b.go": declFile("mutsweeptag", "type U struct{ check func(int) error }\n"),
			},
			want: declWant,
		},
		{
			name: "the other platform declares the name as the method of an interface: not shown to be the one that runs",
			head: map[string]string{
				"g.go":   declFile("", fS("s.check(n)", false)),
				"m_a.go": declFile("", "func (S) check"+declChk), // built everywhere: only the name makes the push refused
				"m_b.go": declFile("mutsweeptag", "type I interface{ check(int) error }\n"),
			},
			want: declWant,
		},
		{
			name: "the guard sits in a file of another package name that the build leaves out",
			head: map[string]string{
				"g.go":    declFile("", fS("s.check(n)", false)+"\nfunc (S) check"+declPlain),
				"main.go": "//go:build ignore\n\npackage main\n\nimport \"errors\"\n\ntype S struct{}\n\nfunc (S) check" + declChk,
			},
			want: declWant,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := tc.base
			if b == nil {
				b = base
			}
			if got := declVerdict(t, b, tc.head); got != tc.want {
				t.Errorf("removed = %q, want %q", got, tc.want)
			}
		})
	}
}

// A declaration of the caller's own file runs wherever the caller is built: the
// guard that moves into it, in the file of one platform, is not lost on another.
func TestAGuardMovedIntoAHelperOfThePlatformFile(t *testing.T) {
	file := func(tag string, guardIn string) string {
		f, h := "", ""
		if guardIn == "F" {
			f = declGuard
		} else {
			h = declGuard
		}
		return declFile(tag, "func F(n int) error {\n"+f+"\treturn check(n)\n}\n\nfunc check(n int) error {\n"+h+"\treturn nil\n}\n")
	}
	for _, tc := range []struct{ name, changed, other string }{
		{"the file the build leaves out changes", "mutsweeptag", "!mutsweeptag"},
		{"the file the build includes changes", "!mutsweeptag", "mutsweeptag"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := map[string]string{"x_a.go": file(tc.changed, "F"), "x_b.go": file(tc.other, "F")}
			head := map[string]string{"x_a.go": file(tc.changed, "check"), "x_b.go": file(tc.other, "F")}
			if got := declVerdict(t, base, head); got != "" {
				t.Errorf("removed = %q, want none: the guard moved into the helper of its own file", got)
			}
		})
	}
}

// A selector call is followed to a method only where no platform can make it run
// another: the type of its operand is declared by files every platform builds, and
// it embeds nothing that could stand in for a method one platform does not declare.
// Anything else is followed to nothing, so the push is refused.
func TestASelectorIsFollowedOnlyWhereNoPlatformChangesTheMethod(t *testing.T) {
	const (
		tag  = "mutsweeptag"
		notg = "!mutsweeptag"
		both = "type S struct{}\n\ntype U struct{}\n\nfunc (U) check" + declPlain + "\n"
	)
	// fn is F with a guard or without, and what it takes and calls.
	fn := func(params, call string, guarded bool) string {
		g := ""
		if guarded {
			g = declGuard
		}
		return "func F(" + params + "n int) error {\n" + g + "\treturn " + call + "\n}\n"
	}
	type files = map[string]string
	// promoted: S has its method on one platform, and on the other the one that its
	// embedded type has.
	promoted := func(name, embed, other, params, call string) (string, files, files) {
		file := "m_a.go"
		if other == "" { // no tag: the name of the file is the constraint
			file = "m_" + runtime.GOOS + ".go" // built where the test runs, whichever it is
		}
		decl := "type E struct{}\n\nfunc (E) check" + declPlain + "\ntype I interface{ check(int) error }\n\ntype S struct{ " + embed + " }\n\n"
		b := files{"g.go": declFile("", decl+fn(params, call, true))}
		h := files{"g.go": declFile("", decl+fn(params, call, false)), file: declFile(other, "func (S) check"+declChk)}
		return name, b, h
	}
	// varies: two types have the method, and the type of the operand is one or the
	// other by platform, spelled by a, for the platform without the tag, and by b.
	varies := func(name, a, b, params, call string, sInG bool, extra ...string) (string, files, files) {
		recv := func(chk string) string { return "func (S) check" + chk }
		mk := func(chk string, guarded bool) files {
			g := both + strings.Join(extra, "") + fn(params, call, guarded)
			m := files{"p_a.go": declFile(notg, a), "p_b.go": declFile(tag, b)}
			if strings.HasSuffix(name, "by a file name") { // no tag: the names are the constraint
				// The file named for the host's system is the one it builds; the other is
				// named for a system that is not the host's (android and ios would be
				// read as linux and darwin).
				elsewhere := "plan9"
				if runtime.GOOS == elsewhere {
					elsewhere = "windows"
				}
				m = files{"p_" + runtime.GOOS + ".go": declFile("", a), "p_" + elsewhere + ".go": declFile("", b)}
			}
			if sInG {
				g += "\n" + recv(chk)
			} else {
				m["m.go"] = declFile("", recv(chk))
			}
			m["g.go"] = declFile("", g)
			return m
		}
		return name, mk(declPlain, true), mk(declChk, false)
	}
	var cases []struct {
		name       string
		base, head files
	}
	add := func(name string, b, h files) {
		cases = append(cases, struct {
			name       string
			base, head files
		}{name, b, h})
	}
	add(promoted("the method of the other platform is promoted from an embedded type, by a tag", "E", notg, "s S, ", "s.check(n)"))
	add(promoted("the method of the other platform is promoted from an embedded pointer, by a file name", "*E", "", "s S, ", "s.check(n)"))
	add(promoted("the method of the other platform is promoted from an embedded interface", "I", notg, "s S, ", "s.check(n)"))
	add(promoted("the method of the other platform is promoted, called as a method expression", "E", notg, "s S, ", "S.check(s, n)"))
	add(varies("the operand is of a type that an alias names by platform", "type P = S\n", "type P = U\n", "p P, ", "p.check(n)", false))
	add(varies("the operand is of a type that an alias names by platform, by a file name", "type P = S\n", "type P = U\n", "p P, ", "p.check(n)", false))
	add(varies("the operand is of a type that an alias names by platform, the method in the caller's file", "type P = S\n", "type P = U\n", "p P, ", "p.check(n)", true))
	add(varies("the operand is the result of a function that each platform declares", "func impl() S { return S{} }\n", "func impl() U { return U{} }\n", "", "impl().check(n)", false))
	add(varies("the operand is a variable that each platform declares", "var impl = S{}\n", "var impl = U{}\n", "", "impl.check(n)", false))
	// A variable the always built file declares, whose type the initializer makes.
	add(varies("the operand is a variable whose type comes from a function that each platform declares", "func mk() S { return S{} }\n", "func mk() U { return U{} }\n", "", "implv.check(n)", false, "var implv = mk()\n\n"))
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := declVerdict(t, tc.base, tc.head); got != declWant {
				t.Errorf("removed = %q, want %q", got, declWant)
			}
		})
	}
}

// Only what a package declares at its scope can mean a name where a file is built: a
// field of a type no declaration names at package scope, or a local, is not the
// function a call in another file runs.
func TestOnlyAPackageScopeDeclarationShadowsAHelper(t *testing.T) {
	call := "func F(n int) error {\n%s\treturn check(n)\n}\n"
	for _, tc := range []struct{ name, other string }{
		{"a field of a type", "type opts struct{ check bool }\n"},
		{"a local variable", "func w() { var check = 1; _ = check }\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := func(g string) string { return declFile("", strings.Replace(call, "%s", g, 1)) }
			base := map[string]string{"g.go": f(declGuard), "h.go": declFile("", "func check"+declPlain)}
			head := map[string]string{"g.go": f(""), "h.go": declFile("", "func check"+declChk), notBuiltHere(): declFile("", tc.other)}
			if got := declVerdict(t, base, head); got != "" {
				t.Errorf("removed = %q, want none: the guard moved into the helper", got)
			}
		})
	}
}

// A variable, a constant or a type that another platform's file names as the helper
// does is what the call means there: the guard may not have moved into the helper.
func TestAHelperNamedByAnotherPlatformAsAValueIsNotFollowed(t *testing.T) {
	call := "func F(n int) error {\n%s\treturn check(n)\n}\n"
	for _, tc := range []struct{ name, other string }{
		{"a variable", "var check = 1\n"},
		{"a constant", "const check = 1\n"},
		{"a type", "type check int\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := func(g string) string { return declFile("", strings.Replace(call, "%s", g, 1)) }
			base := map[string]string{"g.go": f(declGuard), "h.go": declFile("", "func check"+declPlain)}
			head := map[string]string{"g.go": f(""), "h.go": declFile("", "func check"+declChk), notBuiltHere(): declFile("", tc.other)}
			if got := declVerdict(t, base, head); got != declWant {
				t.Errorf("removed = %q, want %q", got, declWant)
			}
		})
	}
}

// What a function that vanished held is not new in the function that took its place.
func TestWhatAVanishedFunctionHeldIsNotNew(t *testing.T) {
	const (
		callS = "func F(n int) error {\n" + declGuard + "\treturn S{}.check(n)\n}\n"
		callR = "func F(n int) error {\n\treturn R{}.check(n)\n}\n"
	)
	for _, tc := range []struct{ name, base, head string }{
		{
			"a type renamed, its method unchanged",
			"type S struct{}\n\nfunc (S) check" + declChk + "\n" + callS,
			"type R struct{}\n\nfunc (R) check" + declChk + "\n" + callR,
		},
		{
			"a function made a method",
			"type S struct{}\n\nfunc check" + declChk + "\nfunc F(n int) error {\n" + declGuard + "\treturn check(n)\n}\n",
			"type S struct{}\n\nfunc (S) check" + declChk + "\nfunc F(n int) error {\n\treturn S{}.check(n)\n}\n",
		},
		{
			"a method made a function",
			"type S struct{}\n\nfunc (S) check" + declChk + "\n" + callS,
			"type S struct{}\n\nfunc check" + declChk + "\nfunc F(n int) error {\n\treturn check(n)\n}\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := declVerdict(t, map[string]string{"g.go": declFile("", tc.base)}, map[string]string{"g.go": declFile("", tc.head)})
			if got != declWant {
				t.Errorf("removed = %q, want %q", got, declWant)
			}
		})
	}

	t.Run("a function renamed that held one more guard than it did", func(t *testing.T) {
		base := "func check" + declPlain + "\nfunc F(n int) error {\n" + declGuard + "\treturn check(n)\n}\n"
		head := "func verify" + declChk + "\nfunc F(n int) error {\n\treturn verify(n)\n}\n"
		if got := declVerdict(t, map[string]string{"g.go": declFile("", base)}, map[string]string{"g.go": declFile("", head)}); got != "" {
			t.Errorf("removed = %q, want none: the guard moved into the new function", got)
		}
	})
}

// What a function held is netted by condition against the declarations new in the head
// whatever the name they carry, and a call resolved to a file names that file only.
func TestADeclarationIsAnswerableByItsFileAndKeyOnly(t *testing.T) {
	fn := func(file, key string, conds ...string) *fnRefusals {
		f := &fnRefusals{key: key, file: file}
		for _, c := range conds {
			f.refs = append(f.refs, ref{cond: c})
		}
		return f
	}
	head := pkgFuncs{
		"a.go": {"k": fn("a.go", "k")},
		"b.go": {"k": fn("b.go", "k", "c")},
	}
	if got := declOf("\x00a.go\x00k", fn("a.go", "f"), head); got != head["a.go"]["k"] {
		t.Errorf("a call resolved to a.go answered with %v", got)
	}
	fresh := freshConds(pkgFuncs{"a.go": {"k": fn("a.go", "k")}}, head)
	caller := &fnRefusals{file: "a.go", key: "f", calls: []string{"\x00a.go\x00k"}}
	if got := newCallee(caller, head, fresh); len(got) != 0 {
		t.Errorf("a copy of another file answered for %v", got)
	}
	// A vanished function's condition is moved, not added.
	moved := freshConds(pkgFuncs{"a.go": {"old": fn("a.go", "old", "c")}}, pkgFuncs{"a.go": {"new": fn("a.go", "new", "c")}})
	if n := moved["a.go\x00new\x00c"]; n != 0 {
		t.Errorf("a renamed function gained %d, want 0", n)
	}
}

// A call of an element of a local is a call of the local, never of a function.
func TestAnIndexedLocalIsNotACallOfAFunction(t *testing.T) {
	for _, call := range []string{"p[0](n)", "(p[0])(n)", "(p)[0](n)"} {
		t.Run(call, func(t *testing.T) {
			src := "package g\n\nfunc F(p []func(int) error, n int) error {\n\treturn " + call + "\n}\n"
			f, err := parser.ParseFile(token.NewFileSet(), "g.go", src, 0)
			if err != nil {
				t.Fatal(err)
			}
			if got := bodyCalls(f.Decls[0].(*ast.FuncDecl), nil); len(got) != 0 {
				t.Errorf("calls = %q, want none", got)
			}
		})
	}
}

// A selector whose qualifier names nothing the checker can show answers for no method.
func TestASelectorOfAnUnknownQualifierFollowsNothing(t *testing.T) {
	for _, tc := range []struct{ name, imports, call, decl string }{
		{"an undeclared qualifier", "", "zz.check(n)", "type U struct{}\n\nfunc (U) check" + declChk},
		{"an aliased import", "bb \"bytes\"", "bb.Compare(n)", "type U struct{}\n\nfunc (U) Compare" + declChk},
	} {
		t.Run(tc.name, func(t *testing.T) {
			top := declTop
			if tc.imports != "" {
				top = strings.Replace(declTop, "import \"errors\"", "import (\n\t\"errors\"\n\t"+tc.imports+"\n)", 1)
			}
			f := func(g string) string {
				return top + "func F(n int) error {\n" + g + "\t_ = " + tc.call + "\n\treturn nil\n}\n"
			}
			base := f(declGuard)
			head := f("") + "\n" + tc.decl
			if got := declVerdict(t, map[string]string{"g.go": base}, map[string]string{"g.go": head}); got != declWant {
				t.Errorf("removed = %q, want %q", got, declWant)
			}
		})
	}
}

// Only the side that is pushed has its calls read: the base side is read for what it
// holds, never type-checked.
func TestTheBaseSideIsNotTypeChecked(t *testing.T) {
	var runs atomic.Int32
	was := runChecker
	runChecker = func(c *types.Config, name string, fset *token.FileSet, files []*ast.File, info *types.Info) {
		runs.Add(1)
		was(c, name, fset, files, info)
	}
	defer func() { runChecker = was }()
	f := func(g string) string { return "func F(n int) error {\n" + g + "\treturn nil\n}\n" }
	v := judged(t, removalRepo(t, map[string]string{"g.go": declFile("", f(declGuard))}, map[string]string{"g.go": declFile("", f(""))}))
	if got := strings.Join(removedOf(v), "|"); got != declWant {
		t.Fatalf("removed = %q, want %q", got, declWant)
	}
	if n := runs.Load(); n != 1 {
		t.Errorf("the checker ran %d times, want 1 (the pushed side)", n)
	}
}

// A key is never read as the name of a call that runs no function (".name"), whatever
// the text of the receiver, and a call that runs no function has no key.
func TestAKeyIsNeverTheSpellingOfNoFunction(t *testing.T) {
	for _, recv := range []string{"[]T", "(*[]T)", "[3]T", "*T", "T", "G[int]"} {
		src := "package g\n\nfunc (s " + recv + ") m() {}\n"
		f, err := parser.ParseFile(token.NewFileSet(), "g.go", src, 0)
		if err != nil {
			continue // not a declaration the parser takes: nothing to key
		}
		key := funcKey(f.Decls[0].(*ast.FuncDecl))
		if strings.HasPrefix(key, ".") || !strings.HasSuffix(key, ".m") {
			t.Errorf("funcKey of receiver %q = %q", recv, key)
		}
	}
	f, err := parser.ParseFile(token.NewFileSet(), "g.go", "package g\n\nfunc (s []T) m() {}\n", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := funcKey(f.Decls[0].(*ast.FuncDecl)); got != "_.m" {
		t.Errorf("funcKey = %q, want _.m", got)
	}
}

// It pins only that a call the checker records nothing for has no key (a guard of the
// code under test: without it the lookup would dereference nil).
func TestACallOfNoFunctionHasNoKey(t *testing.T) {
	e, err := parser.ParseExpr("g(1)")
	if err != nil {
		t.Fatal(err)
	}
	r := &resolver{info: &types.Info{Uses: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}, keys: map[token.Pos]string{}}
	if got := r.callee(e.(*ast.CallExpr), nil); got != "" {
		t.Errorf("callee = %q, want none", got)
	}
}
