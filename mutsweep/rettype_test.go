package main

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"
)

// liveCallees parses src, optionally type-checks it (without the parser's name
// resolution, so only the types can say what a name stands for), and returns the
// callee names liveCalls reports for the function H.
func liveCallees(t *testing.T, src string, typed bool) []string {
	t.Helper()
	fset := token.NewFileSet()
	mode := parser.Mode(0)
	if typed {
		mode = parser.SkipObjectResolution
	}
	f, err := parser.ParseFile(fset, "g.go", src, mode)
	if err != nil {
		t.Fatal(err)
	}
	var info *types.Info
	if typed {
		info = &types.Info{Uses: map[*ast.Ident]types.Object{}, Defs: map[*ast.Ident]types.Object{}}
		conf := types.Config{Importer: importer.Default(), Error: func(error) {}}
		if _, err := conf.Check("g", fset, []*ast.File{f}, info); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Name.Name == "H" {
			liveCalls(info, fd.Body, func(c *ast.CallExpr) { got = append(got, calleeName(c.Fun)) })
		}
	}
	return got
}

func TestAVariableIsNotHandedOnInCodeThereIsNone(t *testing.T) {
	id := ast.NewIdent("f")
	id.Obj = ast.NewObj(ast.Var, "f") //nolint:staticcheck // the resolution the parser would have done
	if (walker{}).handedOn(id) {
		t.Error("a variable was found handed on in no code at all")
	}
}

func TestLiveCallsReadsAVariableHandedOnByTypesOrByParserResolution(t *testing.T) {
	const decls = "package g\n\nfunc run() {}\nfunc use(f func()) {}\nfunc other() {}\n\n"
	for name, tc := range map[string]struct {
		body  string
		typed bool
		live  bool
	}{
		"typed, passed":                      {"f := func() { run() }\n\tuse(f)", true, true},
		"parsed, passed":                     {"f := func() { run() }\n\tuse(f)", false, true},
		"passed, then another call":          {"f := func() { run() }\n\tuse(f)\n\tother()", false, true},
		"passed, then another call, typed":   {"f := func() { run() }\n\tuse(f)\n\tother()", true, true},
		"stored in an unkeyed composite":     {"f := func() { run() }\n\t_ = []func(){f}", false, true},
		"stored in a keyed composite":        {"f := func() { run() }\n\t_ = struct{ F func() }{F: f}", false, true},
		"stored in a field":                  {"f := func() { run() }\n\tvar s struct{ F func() }\n\ts.F = f", false, true},
		"stored in a map entry, typed":       {"f := func() { run() }\n\tm := map[string]func(){}\n\tm[\"a\"] = f", true, true},
		"assigned to a plain variable":       {"f := func() { run() }\n\tvar g func()\n\tg = f", false, false},
		"unresolved name is not a match":     {"f = func() { run() }\n\tprintln(1)", false, false},
		"count mismatch does not panic":      {"a := func() { run() }, func() {}\n\t_ = a", false, false},
		"another variable is not the lambda": {"f := func() { run() }\n\tg := other\n\tuse(g)", false, false},
	} {
		t.Run(name, func(t *testing.T) {
			got := liveCallees(t, decls+"func H() {\n\t"+tc.body+"\n}\n", tc.typed)
			if has := strings.Contains(strings.Join(got, " "), "run"); has != tc.live {
				t.Errorf("run live = %v, want %v (callees %q)", has, tc.live, got)
			}
		})
	}
}

// #94: a function whose RESULT TYPE changed, with the same number of results and
// the guards untouched, still has its guards. The hook read the push of
// fleettools#584 (`gitSource.Added` returning another type) as a removal.

func retTypeSrc(recv, result, guard string) string {
	return "package g\n\ntype S struct{}\n\nfunc (s " + recv + ") Added(a int) " + result + " {\n\tif a < 0 {\n\t\t" + guard + "\n\t}\n\treturn nil, nil\n}\n"
}

func TestAFunctionWhoseResultTypeChangedKeepsItsGuardsInTheHook(t *testing.T) {
	for _, tc := range []struct {
		name       string
		base, head string
		removed    []string
	}{
		{"a method returns another type, the guard is byte for byte the same",
			retTypeSrc("S", "([]string, error)", "return nil, err"),
			retTypeSrc("S", "(map[string]bool, error)", "return nil, err"), nil},
		{"a pointer-receiver method, the same guard",
			retTypeSrc("*S", "([]string, error)", "return nil, err"),
			retTypeSrc("*S", "(*Added, error)", "return nil, err"), nil},
		{"a plain function, the same guard",
			strings.Replace(retTypeSrc("S", "([]string, error)", "return nil, err"), "(s S) ", "", 1),
			strings.Replace(retTypeSrc("S", "(Set, error)", "return nil, err"), "(s S) ", "", 1), nil},
		// The control: the result type changed AND the guard's body was deleted.
		{"the guard's body is gone with the type",
			retTypeSrc("S", "([]string, error)", "return nil, err"),
			retTypeSrc("S", "(map[string]bool, error)", "_ = a"),
			[]string{"g.go:S.Added  if a < 0"}},
		// The control: the result type changed AND the guard now returns another error.
		{"the guard returns another error with the type",
			retTypeSrc("S", "([]string, error)", "return nil, ErrA"),
			retTypeSrc("S", "(map[string]bool, error)", "return nil, ErrB"),
			[]string{"g.go:S.Added  if a < 0  (its returned value or error changed)"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := judged(t, removalRepo(t, map[string]string{"g.go": tc.base}, map[string]string{"g.go": tc.head}))
			if got := removedOf(v); strings.Join(got, "|") != strings.Join(tc.removed, "|") {
				t.Errorf("removed = %q, want %q", got, tc.removed)
			}
		})
	}
}

// A guard that moved out of a function into a helper its function literal calls
// is moved, not removed, when the literal ESCAPES: stored in a field, passed,
// returned, called, deferred or started with go. A literal that is discarded is
// dead code, so the guard is still removed. Shape of fleettools#619 RootCmd.
const escPrelude = "package g\n\ntype C struct{ RunE func() error }\n\nfunc confirm() error { return nil }\nfunc use(f func() error) {}\n\n"

func escRepo(t *testing.T, body string) []string {
	t.Helper()
	base := escPrelude + "func run() error { return nil }\n\nfunc Host() any {\n\tif err := confirm(); err != nil {\n\t\treturn nil\n\t}\n\treturn nil\n}\n"
	head := escPrelude + "func run() error {\n\tif err := confirm(); err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n\nfunc Host() any {\n\t" + body + "\n}\n"
	return removedOf(judged(t, removalRepo(t, map[string]string{"g.go": base}, map[string]string{"g.go": head})))
}

func TestAGuardMovedIntoAHelperAnEscapingLiteralCallsIsMoved(t *testing.T) {
	lit := "func() error { return run() }"
	for name, body := range map[string]string{
		"composite field": "return &C{RunE: " + lit + "}",
		"field assigned":  "c := &C{}\n\tc.RunE = " + lit + "\n\treturn c",
		"variable called": "f := " + lit + "\n\treturn f()",
		"variable passed": "f := " + lit + "\n\tuse(f)\n\treturn nil",
		"variable return": "f := " + lit + "\n\treturn f",
		"argument":        "use(" + lit + ")\n\treturn nil",
		"returned":        "return " + lit,
		"go":              "go func() { _ = run() }()\n\treturn nil",
		"defer":           "defer func() { _ = run() }()\n\treturn nil",
	} {
		t.Run(name, func(t *testing.T) {
			if got := escRepo(t, body); len(got) != 0 {
				t.Errorf("a guard moved into a helper an escaping literal calls was read as removed: %q", got)
			}
		})
	}
}

func TestAGuardMovedIntoAHelperADeadLiteralCallsIsStillRemoved(t *testing.T) {
	lit := "func() error { return run() }"
	for name, body := range map[string]string{
		"discarded":       "_ = " + lit + "\n\treturn nil",
		"variable unused": "f := " + lit + "\n\t_ = f\n\treturn nil",
		"never calls run": "return &C{RunE: func() error { return nil }}",
		"shadowed name":   "f := " + lit + "\n\t{\n\t\tf := func() {}\n\t\tf()\n\t}\n\t_ = f\n\treturn nil",
	} {
		t.Run(name, func(t *testing.T) {
			got := escRepo(t, body)
			if len(got) != 1 || !strings.Contains(got[0], "g.go:Host") {
				t.Errorf("a guard moved into dead code must stay removed, got %q", got)
			}
		})
	}
}
