package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// guardBlockOf is the block of the first `if` of the first function of src, resolved
// as the parser resolves names: a variable declared outside it has an Obj outside it.
func guardBlockOf(t *testing.T, src string) *ast.BlockStmt {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "x.go", "package g\n"+src, 0)
	if err != nil {
		t.Fatal(err)
	}
	var b *ast.BlockStmt
	ast.Inspect(f, func(n ast.Node) bool {
		if s, ok := n.(*ast.IfStmt); ok && b == nil {
			b = s.Body
		}
		return b == nil
	})
	if b == nil {
		t.Fatal("no if in the source")
	}
	return b
}

// A block that writes a variable of the function around it is not carried into a
// function of its own; one that only reads, or writes what it declares, is.
func TestOutlinableWritesToWhatIsOutside(t *testing.T) {
	const pre = "func F(n int, p *int, m map[string]int, xs []int) int {\n\tvar k, v int\n\t_, _ = k, v\n\tif n < 0 {\n\t\t"
	const post = "\n\t}\n\treturn 0\n}\n"
	for name, tc := range map[string]struct {
		stmts string
		want  bool
	}{
		"a plain return":                   {"return 1", true},
		"a read of an outer variable":      {"return n + len(xs)", true},
		"a negation of an outer variable":  {"return -n", true},
		"a deref of an outer pointer":      {"return *p", true},
		"an assignment to an outer one":    {"n = 1\n\t\treturn 1", false},
		"an assignment into a map":         {"m[\"a\"] = 1\n\t\treturn 1", false},
		"an assignment through a pointer":  {"*p = 1\n\t\treturn 1", false},
		"an op-assignment":                 {"n += 1\n\t\treturn 1", false},
		"an increment":                     {"n++\n\t\treturn 1", false},
		"a blank assignment":               {"_ = n\n\t\treturn 1", true},
		"a declaration of its own":         {"x := 1\n\t\tx = 2\n\t\treturn x", true},
		"a range declaring its own":        {"s := 0\n\t\tfor _, e := range xs {\n\t\t\ts += e\n\t\t}\n\t\treturn s", true},
		"a range into an outer key":        {"for k = range xs {\n\t\t}\n\t\treturn 1", false},
		"a range into an outer value":      {"for _, v = range xs {\n\t\t}\n\t\treturn 1", false},
		"the address of an outer variable": {"q := &n\n\t\t_ = q\n\t\treturn 1", false},
		"the address of its own":           {"x := 1\n\t\tq := &x\n\t\t_ = q\n\t\treturn 1", true},
		"a bare return":                    {"return", false},
		"a defer":                          {"defer func() {}()\n\t\treturn 1", false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := outlinable(guardBlockOf(t, pre+tc.stmts+post)); got != tc.want {
				t.Errorf("outlinable = %v, want %v", got, tc.want)
			}
		})
	}
}

// With no checker there is nothing to resolve the call or the receivers with.
func TestCalleeAndAddressWithoutAChecker(t *testing.T) {
	fd := funcOf(t, "func f(t T) int {\n\tt.set()\n\treturn 0\n}\n")
	for name, r := range map[string]*resolver{"no resolver": nil, "no type info": {}} {
		t.Run(name, func(t *testing.T) {
			if r.calleeOf(guardBlockOf(t, "func F(n int) int {\n\tif n < 0 {\n\t\treturn g(n)\n\t}\n\treturn 0\n}\n")) {
				t.Error("calleeOf = true, want false")
			}
			if r.takesParamAddr(fd) {
				t.Error("takesParamAddr = true, want false")
			}
		})
	}
}

// A pointer parameter shares what its method writes with the caller: not a move that
// loses the write, so the guard moved into a function over it is followed.
func TestAGuardMovedIntoAFunctionOverAPointerIsNotRemoved(t *testing.T) {
	const pre = "package g\n\ntype T struct{ n int }\n\nfunc (t *T) set() { t.n = 1 }\n\nfunc F(n int, t *T) int {\n\tif n < 0 {\n\t\t"
	const post = "\n\t}\n\treturn n\n}\n"
	base := pre + "t.set()\n\t\treturn 0" + post
	head := pre + "return mark(n, t)" + post + "\nfunc mark(n int, t *T) int {\n\tt.set()\n\treturn 0\n}\n"
	work := removalRepo(t, map[string]string{"g.go": base}, map[string]string{"g.go": head})
	failOpenBuilds(t, work)
	if got := removedOf(judged(t, work)); len(got) != 0 {
		t.Errorf("removed %v, want none: the guard moved, over a pointer", got)
	}
}

// footOf names the variable at the foot of a chain, through parentheses too, and
// nothing for an expression that is not rooted in a variable.
func TestFootOfAChain(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"x", "x"}, {"x.f", "x"}, {"x[1]", "x"}, {"*x", "x"}, {"(x)", "x"},
		{"(*x).f[2]", "x"}, {"f()", ""}, {"1", ""}, {"[]int{1}", ""},
	} {
		e, err := parser.ParseExpr(c.src)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		if id := footOf(e); id != nil {
			got = id.Name
		}
		if got != c.want {
			t.Errorf("footOf(%s) = %q, want %q", c.src, got, c.want)
		}
	}
}
