package main

import (
	"go/token"
	"strings"
	"testing"
)

// #87, item 2: a signature that inserts a result anywhere (go-tex/engine#1059:
// `return nil, nil, false` made `return nil, nil, "", false`) keeps its guard.

// firstRef is the first refusal of the function f of src.
func firstRef(t *testing.T, src string) ref {
	t.Helper()
	fns, err := funcsOf(".", "a.go", []byte("package g\n"+src))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"f", packageLevel} {
		if fn := fns[key]; fn != nil && len(fn.refs) > 0 {
			return fn.refs[0]
		}
	}
	t.Fatalf("no refusal in %s", src)
	return ref{}
}

// fnSrc is a function of the given results whose one guard returns ret.
func fnSrc(results, ret string) string {
	return "func f(n int, err error) " + results + " {\n\tif err != nil {\n\t\treturn " + ret + "\n\t}\n\tpanic(n)\n}\n"
}

func TestInsertedResultsKeepTheGuard(t *testing.T) {
	type side struct{ results, ret string }
	toks := side{"([]int, []int, bool)", "nil, nil, false"}
	for _, tc := range []struct {
		name       string
		base, head side
		want       bool
	}{
		// First, so that no later case can stop the run before these two are read.
		{"more values than the signature has", side{"(int, error)", "n, err"}, side{"(int, error, bool)", "n, err, false, n"}, false},
		{"nothing to carry", side{"", ""}, side{"bool", "false"}, false},
		{"a string inserted before the bool", toks, side{"([]int, []int, string, bool)", `nil, nil, "", false`}, true},
		{"a raw empty string", toks, side{"([]int, []int, string, bool)", "nil, nil, ``, false"}, true},
		{"inserted on the right", side{"(int, error)", "n, err"}, side{"(int, error, bool)", "n, err, false"}, true},
		{"a number on the right", side{"error", "err"}, side{"(error, float64)", "err, 0.0"}, true},
		{"in the middle and on the right", side{"(int, error)", "n, err"}, side{"(int, string, error, *int)", `n, "", err, nil`}, true},
		{"named results of one type count one each", side{"(a int, e error)", "n, err"}, side{"(a int, b, c string, e error)", `n, "", "", err`}, true},
		{"a reorder", side{"(int, error)", "n, err"}, side{"(error, int, bool)", "err, n, false"}, false},
		{"a reorder with the old order of values", side{"(int, error)", "n, err"}, side{"(error, int, bool)", "n, err, false"}, false},
		{"a retyped result", side{"(int, error)", "0, err"}, side{"(int64, error, bool)", "0, err, false"}, false},
		{"an inserted non-zero", toks, side{"([]int, []int, string, bool)", `nil, nil, "x", false`}, false},
		{"an inserted named local", toks, side{"([]int, []int, string, bool)", `nil, nil, s, false`}, false},
		{"a mapped result changed", toks, side{"([]int, []int, string, bool)", `nil, nil, "", true`}, false},
		{"a zero literal that is not zero in an interface", side{"error", "err"}, side{"(error, any)", "err, 0"}, false},
		{"false into an interface", side{"error", "err"}, side{"(error, any)", "err, false"}, false},
		{"a string into an interface", side{"error", "err"}, side{"(error, any)", `err, ""`}, false},
		{"a number of a named type is not read", side{"error", "err"}, side{"(error, mode)", "err, 0"}, false},
		{"nil into an interface", side{"error", "err"}, side{"(error, any)", "err, nil"}, true},
		// Ambiguous: int, int, error lays (int, error) two ways.
		{"ambiguous, every layout holds", side{"(int, error)", "0, err"}, side{"(int, int, error)", "0, 0, err"}, true},
		{"ambiguous on the right, every layout holds", side{"(int, bool)", "0, false"}, side{"(int, bool, bool)", "0, false, false"}, true},
		{"ambiguous, one layout fails", side{"(int, error)", "n, err"}, side{"(int, int, error)", "n, 0, err"}, false},
		{"ambiguous, the other layout fails", side{"(error, int)", "err, n"}, side{"(error, int, int)", "err, 0, n"}, false},
		{"a multi-value call", side{"(int, error)", "g()"}, side{"(int, error, bool)", "g(), false"}, false}, {"a head return short of its signature", side{"(int, error)", "n, err"}, side{"(int, string, error)", "n, err, err, err"}, false},
		{"more results than are read", side{"error", "err"}, side{"(error" + strings.Repeat(", bool", maxArity) + ")", "err" + strings.Repeat(", false", maxArity)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := firstRef(t, fnSrc(tc.base.results, tc.base.ret))
			head := firstRef(t, fnSrc(tc.head.results, tc.head.ret))
			if got := sameBody(base, head); got != tc.want {
				t.Errorf("sameBody = %v, want %v", got, tc.want)
			}
			if got := sameReturns(base, head); got != tc.want {
				t.Errorf("sameReturns = %v, want %v", got, tc.want)
			}
		})
	}
}

// The signature read is that of the innermost function, a literal's its own.
func TestInsertedResultsOfALiteral(t *testing.T) {
	lit := func(results, ret string) string {
		return "func f(err error) {\n\tg := func() " + results + " {\n\t\tif err != nil {\n\t\t\treturn " + ret +
			"\n\t\t}\n\t\tpanic(1)\n\t}\n\t_ = g\n}\n"
	}
	base, head := firstRef(t, lit("(int, error)", "0, err")), firstRef(t, lit("(int, error, bool)", "0, err, false"))
	if !sameBody(base, head) {
		t.Errorf("a literal's insert is not read: %v -> %v", base.results, head.results)
	}
	if level := firstRef(t, "var v = func() (int, error) {\n\tif x {\n\t\treturn 0, e\n\t}\n\tpanic(1)\n}\n"); len(level.results) != 2 {
		t.Errorf("results of a package-level literal = %v", level.results)
	}
}

// Over removedFrom, the road the hook takes.
func TestInsertedResultIsNoRemoval(t *testing.T) {
	read := func(results, ret string) pkgFuncs {
		fns, err := funcsOf(".", "a.go", []byte("package g\n"+fnSrc(results, ret)))
		if err != nil {
			t.Fatal(err)
		}
		return pkgFuncs{"a.go": fns}
	}
	base := read("([]int, []int, bool)", "nil, nil, false")
	if gone := removedFrom("a.go", base, read("([]int, []int, string, bool)", `nil, nil, "", false`), nil); len(gone) != 0 {
		t.Errorf("the insert is a removal: %v", gone)
	}
	if gone := removedFrom("a.go", base, read("([]int, []int, string, bool)", `nil, nil, "x", false`), nil); len(gone) != 1 {
		t.Errorf("a non-zero insert is no removal: %v", gone)
	}
}

// A position that no function holds has no result types to identify an insert.
func TestInsertedResultsOutsideEveryFunction(t *testing.T) {
	in := signatures{{pos: 10, end: 20, results: []string{"int"}}}
	for _, p := range []token.Pos{9, 20} {
		if got := in.resultsAt(p); got != nil {
			t.Errorf("resultsAt(%d) = %v, want none", p, got)
		}
	}
	if got := in.resultsAt(10); len(got) != 1 {
		t.Errorf("resultsAt(10) = %v, want the function's one result", got)
	}
}
