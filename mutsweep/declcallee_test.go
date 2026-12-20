package main

import (
	"go/ast"
	"go/token"
	"go/types"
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
		},
		{
			name: "a method with a copy per platform, all of them hold the guard",
			head: map[string]string{
				"g.go":   declFile("", fS("s.check(n)", false)),
				"m_a.go": declFile("!mutsweeptag", "func (S) check"+declChk),
				"m_b.go": declFile("mutsweeptag", "func (S) check"+declChk),
			},
		},
		{
			name: "the guard sits in a file of another package name that the build leaves out",
			head: map[string]string{
				"g.go":    declFile("", fS("s.check(n)", false)+"\nfunc (S) check"+declPlain),
				"main.go": "//go:build ignore\n\npackage main\n\nimport \"errors\"\n\ntype S struct{}\n\nfunc (S) check" + declChk,
			},
			want: declWant,
		},
		{
			name: "a plain function with a copy per platform, the built copy holds no guard",
			head: map[string]string{
				"g.go":   declFile("", fS("check(n)", false)),
				"m_a.go": declFile("!mutsweeptag", "func check"+declPlain),
				"m_b.go": declFile("mutsweeptag", "func check"+declChk),
			},
			want: declWant,
		},
		{
			name: "a plain function with a copy per platform, the built copy holds the guard",
			head: map[string]string{
				"g.go":   declFile("", fS("check(n)", false)),
				"m_a.go": declFile("!mutsweeptag", "func check"+declChk),
				"m_b.go": declFile("mutsweeptag", "func check"+declPlain),
			},
		},
		{
			name: "a plain function whose guard sits in a file of another package name",
			head: map[string]string{
				"g.go":    declFile("", fS("check(n)", false)+"\nfunc check"+declPlain),
				"main.go": "//go:build ignore\n\npackage main\n\nimport \"errors\"\n\nfunc check" + declChk,
			},
			want: declWant,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := base
			if strings.Contains(tc.name, "plain function") {
				b = map[string]string{"g.go": declFile("", fS("check(n)", true))}
			}
			if got := declVerdict(t, b, tc.head); got != tc.want {
				t.Errorf("removed = %q, want %q", got, tc.want)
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
		{
			"a function renamed",
			"func check" + declChk + "\nfunc F(n int) error {\n" + declGuard + "\treturn check(n)\n}\n",
			"func verify" + declChk + "\nfunc F(n int) error {\n\treturn verify(n)\n}\n",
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

// A call of an element of a local is a call of the local, never of the function of
// its name.
func TestAnIndexedLocalIsNotTheFunctionOfItsName(t *testing.T) {
	for _, call := range []string{"check[0](n)", "(check[0])(n)", "(check)[0](n)"} {
		t.Run(call, func(t *testing.T) {
			f := func(g string) string {
				return "func F(check []func(int) error, n int) error {\n" + g + "\treturn " + call + "\n}\n"
			}
			base := declFile("", f(declGuard))
			head := declFile("", f("")+"\nfunc check"+declChk)
			if got := declVerdict(t, map[string]string{"g.go": base}, map[string]string{"g.go": head}); got != declWant {
				t.Errorf("removed = %q, want %q", got, declWant)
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
