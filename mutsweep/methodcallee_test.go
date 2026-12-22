package main

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"
	"testing"
)

// A guard moved UNCHANGED into a new function the old one calls is not a removal;
// these pin what "calls" means when the callee is a method (#88): a selector call
// names the method the type checker resolves it to, and nothing else.
func TestAGuardMovedIntoAMethodIsFollowedOnlyWhereTheCallNamesIt(t *testing.T) {
	const (
		head = "package g\n\nimport (\n\t\"errors\"\n\t\"os\"\n)\n\nvar _ = os.Args\n\ntype S struct{}\n\ntype T struct{}\n\n"
		base = "package g\n\nimport \"errors\"\n\ntype S struct{}\n\nfunc Total(e S, xs []int) (int, error) {\n\tif len(xs) == 0 {\n\t\treturn 0, errors.New(\"empty\")\n\t}\n\treturn len(xs), nil\n}\n"
		// total calls the helper through call and keeps its result.
		total = "func Total(e S, xs []int) (int, error) {\n\tif err := CALL; err != nil {\n\t\treturn 0, err\n\t}\n\treturn len(xs), nil\n}\n\n"
		// the same, the result of the call discarded.
		discarded = "func Total(e S, xs []int) (int, error) {\n\tCALL\n\treturn len(xs), nil\n}\n\n"
		guard     = "{\n\tif len(xs) == 0 {\n\t\treturn errors.New(\"empty\")\n\t}\n\treturn nil\n}\n"
		noGuard   = "{\n\treturn nil\n}\n"
		altered   = "{\n\tif len(xs) > 0 {\n\t\treturn errors.New(\"empty\")\n\t}\n\treturn nil\n}\n"
	)
	const gone = "g.go:Total  if len(xs) == 0"
	call := func(tmpl, c string) string { return strings.ReplaceAll(tmpl, "CALL", c) }
	onT := func(s string) string { return strings.Replace(s, "e S,", "e T,", 1) }
	for _, tc := range []struct {
		name    string
		head    string
		removed []string
	}{
		{
			name: "a guard moved unchanged into a new method, called e.helper()",
			head: head + call(total, "e.helper(xs)") + "func (S) helper(xs []int) error " + guard,
		},
		{
			name: "the same, the method on a pointer receiver",
			head: head + call(total, "e.helper(xs)") + "func (*S) helper(xs []int) error " + guard,
		},
		{
			name:    "the call is on a T, whose method has no guard, and S has a method of that name with it",
			head:    head + onT(call(total, "e.helper(xs)")) + "func (S) helper(xs []int) error " + guard + "\nfunc (T) helper(xs []int) error " + noGuard,
			removed: []string{gone},
		},
		{
			name: "the call is on the S whose method holds it, another type has a method of that name without",
			head: head + call(total, "e.helper(xs)") + "func (S) helper(xs []int) error " + guard + "\nfunc (T) helper(xs []int) error " + noGuard,
		},
		{
			name: "two receivers both hold it, the call is on one: it is that one's",
			head: head + call(total, "e.helper(xs)") + "func (S) helper(xs []int) error " + guard + "\nfunc (T) helper(xs []int) error " + guard,
		},
		{
			name:    "a call on an imported package of the name of the new method",
			head:    head + call(total, "os.helper(xs)") + "func (S) helper(xs []int) error " + guard,
			removed: []string{gone},
		},
		{
			name:    "a call on a method expression of error names no type's method",
			head:    head + call(total, "error.Error(nil)") + "func (S) Error(xs []int) error " + guard,
			removed: []string{gone},
		},
		{
			name:    "a selector call does not name a plain function",
			head:    head + call(total, "e.helper(xs)") + "func helper(xs []int) error " + guard,
			removed: []string{gone},
		},
		{
			name:    "a bare call does not name a method",
			head:    head + call(total, "helper(xs)") + "func (S) helper(xs []int) error " + guard,
			removed: []string{gone},
		},
		{
			name:    "the method drops the condition",
			head:    head + call(total, "e.helper(xs)") + "func (S) helper(xs []int) error " + noGuard,
			removed: []string{gone},
		},
		{
			name:    "the method alters the condition",
			head:    head + call(total, "e.helper(xs)") + "func (S) helper(xs []int) error " + altered,
			removed: []string{gone},
		},
		{
			name:    "a method nothing calls",
			head:    head + "func Total(e S, xs []int) (int, error) {\n\treturn len(xs), nil\n}\n\nfunc (S) helper(xs []int) error " + guard,
			removed: []string{gone},
		},
		{
			name:    "a method value called through a local",
			head:    head + "func Total(e S, xs []int) (int, error) {\n\tf := e.helper\n\tif err := f(xs); err != nil {\n\t\treturn 0, err\n\t}\n\treturn len(xs), nil\n}\n\nfunc (S) helper(xs []int) error " + guard,
			removed: []string{gone},
		},
		{
			name: "a call on a type that embeds the one that holds the method is promoted: not followed",
			head: head + "type W struct{ S }\n\n" + strings.Replace(call(total, "e.helper(xs)"), "e S,", "e W,", 1) + "func (S) helper(xs []int) error " + guard,
			// the promotion is real, and not followed: errs toward refusing.
			removed: []string{gone},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := judged(t, removalRepo(t, map[string]string{"g.go": base}, map[string]string{"g.go": tc.head}))
			if got := removedOf(v); strings.Join(got, "|") != strings.Join(tc.removed, "|") {
				t.Errorf("removed = %q, want %q", got, tc.removed)
			}
		})
	}

	t.Run("a method that existed before answers nothing new", func(t *testing.T) {
		old := base + "\nfunc (S) helper(xs []int) error " + guard
		now := head + call(total, "e.helper(xs)") + "func (S) helper(xs []int) error " + guard
		v := judged(t, removalRepo(t, map[string]string{"g.go": old}, map[string]string{"g.go": now}))
		if got := removedOf(v); strings.Join(got, "|") != gone {
			t.Errorf("removed = %q, want [%s]", got, gone)
		}
	})

	t.Run("an old method with its old guard is not answered for by a new plain function of its name", func(t *testing.T) {
		old := base + "\nfunc (S) helper(xs []int) error " + guard
		now := head + call(total, "e.helper(xs)") + "func (S) helper(xs []int) error " + guard + "\nfunc helper(xs []int) error " + guard
		v := judged(t, removalRepo(t, map[string]string{"g.go": old}, map[string]string{"g.go": now}))
		if got := removedOf(v); strings.Join(got, "|") != gone {
			t.Errorf("removed = %q, want [%s]", got, gone)
		}
	})

	t.Run("an old method of one receiver is not made new by a new method of that name on another", func(t *testing.T) {
		old := base + "\nfunc (S) helper(xs []int) error " + guard + "\nfunc (T) helper(xs []int) error " + noGuard
		now := head + call(total, "e.helper(xs)") + "func (S) helper(xs []int) error " + guard + "\nfunc (T) helper(xs []int) error " + guard
		v := judged(t, removalRepo(t, map[string]string{"g.go": old}, map[string]string{"g.go": now}))
		if got := removedOf(v); strings.Join(got, "|") != gone {
			t.Errorf("removed = %q, want [%s]", got, gone)
		}
	})

	t.Run("a method with a copy per platform is not followed", func(t *testing.T) {
		m := func(tag string) string {
			return tag + "package g\n\nimport \"errors\"\n\nfunc (S) helper(xs []int) error " + guard
		}
		files := map[string]string{
			"g.go":         head + call(total, "e.helper(xs)"),
			"m_a.go":       m("//go:build !windows\n\n"),
			"m_windows.go": m("//go:build windows\n\n"),
		}
		v := judged(t, removalRepo(t, map[string]string{"g.go": base}, files))
		if got := removedOf(v); strings.Join(got, "|") != gone {
			t.Errorf("removed = %q, want [%s]", got, gone)
		}
	})

	t.Run("a package whose checker does not answer follows no method", func(t *testing.T) {
		was := runChecker
		runChecker = func(*types.Config, string, *token.FileSet, []*ast.File, *types.Info) { panic("no answer") }
		defer func() { runChecker = was }()
		h := head + call(total, "e.helper(xs)") + "func (S) helper(xs []int) error " + guard
		v := judged(t, removalRepo(t, map[string]string{"g.go": base}, map[string]string{"g.go": h}))
		if got := removedOf(v); strings.Join(got, "|") != gone {
			t.Errorf("removed = %q, want [%s]", got, gone)
		}
	})

	t.Run("a package with an unrelated type error still resolves what it can", func(t *testing.T) {
		h := head + call(total, "e.helper(xs)") + "func (S) helper(xs []int) error " + guard + "\nvar _ = undefinedName\n"
		v := judged(t, removalRepo(t, map[string]string{"g.go": base}, map[string]string{"g.go": h}))
		if got := removedOf(v); len(got) != 0 {
			t.Errorf("removed = %q, want none", got)
		}
	})

	t.Run("a discarded result is judged as it is for a function", func(t *testing.T) {
		verdict := func(c, decl string) string {
			h := head + call(discarded, c) + decl + " " + guard
			return strings.Join(removedOf(judged(t, removalRepo(t, map[string]string{"g.go": base}, map[string]string{"g.go": h}))), "|")
		}
		fn, m := verdict("helper(xs)", "func helper(xs []int) error"), verdict("e.helper(xs)", "func (S) helper(xs []int) error")
		if fn != m {
			t.Errorf("function: %q, method: %q", fn, m)
		}
		// main lets a discarded call answer for a function; that rule is not widened or narrowed here.
		if fn != "" {
			t.Errorf("a discarded call of a function is a removal now: %q", fn)
		}
	})
}

// Each of these drops the guard of F and leaves a call that does NOT run the method
// that arrives with the push; every one is a removal, and none may be answered.
func TestACallThatResolvesElsewhereAnswersForNoNewMethod(t *testing.T) {
	const (
		g     = "\tif n < 0 {\n\t\treturn errors.New(\"neg\")\n\t}\n"
		chk   = "(n int) error {\n" + g + "\treturn nil\n}\n"
		plain = "(n int) error {\n\treturn nil\n}\n"
	)
	for _, tc := range []struct{ name, imports, sig, pre, call, add string }{
		{"a method of an imported type", "\"errors\"\n\t\"bytes\"", "b *bytes.Buffer, n int", "", "b.Truncate(n)", "type U struct{}\n\nfunc (U) Truncate" + chk},
		{"a method of a variable of an imported package", "\"errors\"\n\t\"os\"", "n int", "", "os.Stdout.Sync()", "type U struct{ n int }\n\nfunc (u U) Sync() error {\n\tn := u.n\n" + g + "\treturn nil\n}\n"},
		{"an interface method", "\"errors\"", "i I, n int", "type I interface{ check(int) error }\n\n", "i.check(n)", "type U struct{}\n\nfunc (U) check" + chk},
		{"a func field of another type", "\"errors\"", "s S, n int", "type S struct{ check func(int) error }\n\n", "s.check(n)", "type U struct{}\n\nfunc (U) check" + chk},
		{"a func field, indexed", "\"errors\"", "s S, n int", "type S struct{ check []func(int) error }\n\n", "s.check[0](n)", "type U struct{}\n\nfunc (U) check" + chk},
		{"a method promoted from an embedded imported type", "\"errors\"\n\t\"bytes\"", "s *S, n int", "type S struct{ bytes.Buffer }\n\n", "s.Truncate(n)", "type U struct{}\n\nfunc (U) Truncate" + chk},
		{"a method expression of an alias of an imported type", "\"errors\"\n\t\"bytes\"", "b *bytes.Buffer, n int", "type B = bytes.Buffer\n\n", "(*B).Truncate(b, n)", "type U struct{}\n\nfunc (U) Truncate" + chk},
		{"a local that shadows an import", "\"errors\"\n\t\"bytes\"\n\t\"os\"", "b *bytes.Buffer, n int", "var _ = os.Args\n\n", "os := b\n\tos.Truncate(n)", "type U struct{}\n\nfunc (U) Truncate" + chk},
		{"a deferred call", "\"errors\"\n\t\"bytes\"", "b *bytes.Buffer, n int", "", "defer b.Truncate(n)", "type U struct{}\n\nfunc (U) Truncate" + chk},
		{"a generic receiver that is not the callee's", "\"errors\"\n\t\"bytes\"", "b *bytes.Buffer, n int", "", "b.Truncate(n)", "type U[T any] struct{}\n\nfunc (U[T]) Truncate" + chk},
		{"a function of an imported package", "\"errors\"\n\t\"os\"", "n int", "", "os.Getpid()", "type U struct{}\n\nfunc (U) Getpid" + chk},
		{"a method value", "\"errors\"\n\t\"bytes\"", "b *bytes.Buffer, n int", "", "f := b.Truncate\n\tf(n)", "type U struct{}\n\nfunc (U) Truncate" + chk},
		{"a call in a literal never run", "\"errors\"\n\t\"bytes\"", "b *bytes.Buffer, n int", "", "_ = func() { b.Truncate(n) }", "type U struct{}\n\nfunc (U) Truncate" + chk},
		{"a call after a return", "\"errors\"\n\t\"bytes\"", "b *bytes.Buffer, n int", "", "if true {\n\t\treturn nil\n\t}\n\treturn nil\n\tb.Truncate(n)", "type U struct{}\n\nfunc (U) Truncate" + chk},
		{"two methods of one name on other types", "\"errors\"\n\t\"bytes\"", "b *bytes.Buffer, n int", "", "b.Truncate(n)", "type U struct{}\n\nfunc (U) Truncate" + chk + "\ntype V struct{}\n\nfunc (V) Truncate" + plain},
		{"an old method with its old guard and a new plain function of its name", "\"errors\"", "s S, n int", "type S struct{}\n\nfunc (S) check" + chk + "\n", "s.check(n)", "func check" + chk},
	} {
		t.Run(tc.name, func(t *testing.T) {
			top := "package g\n\nimport (\n\t" + tc.imports + "\n)\n\nvar _ = errors.New\n\n" + tc.pre
			base := map[string]string{"g.go": top + "func F(" + tc.sig + ") error {\n" + g + "\t" + tc.call + "\n\treturn nil\n}\n"}
			head := map[string]string{"g.go": top + "func F(" + tc.sig + ") error {\n\t" + tc.call + "\n\treturn nil\n}\n\n" + tc.add}
			v := judged(t, removalRepo(t, base, head))
			if got := strings.Join(removedOf(v), "|"); got != "g.go:F  if n < 0" {
				t.Errorf("removed = %q (failed %q broken %q unread %q), want exactly [g.go:F  if n < 0]", got, v.failed, v.broken, v.unread)
			}
		})
	}

	// The ordinary accident: the caller's error check is deleted, and an unrelated type
	// with a Close method arrives in another file of the package.
	t.Run("an unrelated Close method does not answer for the Close of a file", func(t *testing.T) {
		save := func(check string) string {
			return "package g\n\nimport \"os\"\n\nfunc Save(f *os.File, b []byte) error {\n\t_, err := f.Write(b)\n" + check + "\treturn f.Close()\n}\n"
		}
		base := map[string]string{"g.go": save("\tif err != nil {\n\t\treturn err\n\t}\n")}
		head := map[string]string{"g.go": save("\t_ = err\n"), "pool.go": "package g\n\ntype Pool struct{ stop func() error }\n\nfunc (p *Pool) Close() error {\n\terr := p.stop()\n\tif err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n"}
		v := judged(t, removalRepo(t, base, head))
		if got := strings.Join(removedOf(v), "|"); got != "g.go:Save  if err != nil" {
			t.Errorf("removed = %q (failed %q), want exactly [g.go:Save  if err != nil]", got, v.failed)
		}
	})
}

// What a helper gained is counted per function, a method and a plain function of one
// name apart.
func TestFreshConditionsAreCountedPerFunction(t *testing.T) {
	one := func(cond string) []ref { return []ref{{cond: cond}} }
	fn := func(key string, refs []ref) *fnRefusals { return &fnRefusals{key: key, file: "g.go", refs: refs} }
	base := pkgFuncs{"g.go": {"a": fn("a", one("c"))}}
	head := pkgFuncs{"g.go": {"a": fn("a", one("c")), "T.a": fn("T.a", one("c"))}}
	got := freshConds(base, head)
	if n := got["g.go\x00a\x00c"]; n != 0 {
		t.Errorf("the function that was there gained %d, want 0", n)
	}
	if n := got["g.go\x00T.a\x00c"]; n != 1 {
		t.Errorf("the new method gained %d, want 1", n)
	}
}

// Of the copies a call may run, only what every one of them gained counts, as many
// times as the one that gained the least, and it is taken out of what is left.
func TestOnlyWhatEveryCopyGainedIsCommonToThem(t *testing.T) {
	a := &fnRefusals{key: "k", file: "a.go", refs: []ref{{cond: "c"}, {cond: "c"}}}
	b := &fnRefusals{key: "k", file: "b.go", refs: []ref{{cond: "c"}, {cond: "d"}}}
	left := map[string]int{"a.go\x00k\x00c": 2, "b.go\x00k\x00c": 1, "b.go\x00k\x00d": 1}
	got := commonFresh([]*fnRefusals{a, b}, left)
	if len(got) != 1 || got["c"] != 1 {
		t.Errorf("common = %v, want map[c:1]", got)
	}
	if left["a.go\x00k\x00c"] != 1 || left["b.go\x00k\x00c"] != 0 || left["b.go\x00k\x00d"] != 1 {
		t.Errorf("left = %v, want a.go c 1, b.go c 0, b.go d 1", left)
	}
}

// The type of anything but a variable or a function is the invalid type: no name is
// found in it. No call reaches this with a method that was found (alwaysDeclared
// refuses anything else first), so it is pinned here.
func TestTheTypeOfAnythingButAVariableOrAFunctionIsInvalid(t *testing.T) {
	c := types.NewConst(token.NoPos, nil, "c", types.Typ[types.Int], nil)
	for name, o := range map[string]types.Object{"nil": nil, "a constant": c} {
		if got := objType(o); got != types.Typ[types.Invalid] {
			t.Errorf("objType(%s) = %v, want invalid", name, got)
		}
	}
	v := types.NewVar(token.NoPos, nil, "v", types.Typ[types.Int])
	if got := objType(v); got != types.Typ[types.Int] {
		t.Errorf("objType(variable) = %v, want int", got)
	}
}
