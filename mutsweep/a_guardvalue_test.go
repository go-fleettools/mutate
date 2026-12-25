package main

// This file sorts FIRST on purpose, before a_panicassert_test.go: see its header.

// The values of the two guards of removed.go that a mutation sweep found nothing
// asserting (#119): carries' first `if` and sameReturns' first `if`.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// rr builds a retRes: toks are the tokens of each result, and a result is a zero
// value when its token is nil or 0.
func rr(toks ...string) retRes {
	r := retRes{toks: toks}
	for _, s := range toks {
		r.zeros = append(r.zeros, s == "nil" || s == "0")
	}
	return r
}

func TestCarriesAnswersTheValueOnBothSidesOfItsGuard(t *testing.T) {
	for _, tc := range []struct {
		name string
		b, h retRes
		want bool
	}{
		// The guard: a return with no result, or a head with fewer results than the
		// base, carries nothing. Without it the first would be "true" (two empty slices
		// are equal) and the second would slice h.zeros at a negative index and panic.
		{"a return with no result carries nothing, even into an empty one", rr(), rr(), false},
		{"a return with no result carries nothing into a return that has some", rr(), rr("nil"), false},
		{"a head with fewer results than the base does not carry it", rr("nil", "err"), rr("err"), false},
		{"a head with no result does not carry one", rr("err"), rr(), false},
		// Past the guard.
		{"the same results are carried", rr("0", "err"), rr("0", "err"), true},
		{"a zero added at the left is carried", rr("err"), rr("nil", "err"), true},
		{"two zeros added at the left are carried", rr("err"), rr("nil", "0", "err"), true},
		{"a value added at the left that is not a zero is not carried", rr("err"), rr("x", "err"), false},
		{"a changed last result is not carried", rr("err"), rr("other"), false},
		{"a changed result with a zero added is not carried", rr("err"), rr("nil", "other"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := func() (ans bool) {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("carries panicked: %v, want %v", r, tc.want)
						ans = !tc.want
					}
				}()
				return carries(tc.b, tc.h)
			}()
			if got != tc.want {
				t.Errorf("carries(%v, %v) = %v, want %v", tc.b.toks, tc.h.toks, got, tc.want)
			}
		})
	}
}

// refOfBody is the ref bodyShape reads of the body of the first `if` of src.
func refOfBody(t *testing.T, body string) ref {
	t.Helper()
	src := "package p\n\nfunc f(err error, x int) (int, error) {\n\tif x < 0 {\n\t\t" + body + "\n\t}\n\treturn 1, nil\n}\n"
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	var ifs *ast.IfStmt
	ast.Inspect(f, func(n ast.Node) bool {
		if s, ok := n.(*ast.IfStmt); ok && ifs == nil {
			ifs = s
		}
		return ifs == nil
	})
	sh := bodyShape(fset, []byte(src), ifs.Body)
	return ref{cond: "x < 0", skel: sh.skel, rets: sh.rets, reassigns: sh.reassigns}
}

func TestSameReturnsAnswersTheValueOnBothSidesOfItsGuard(t *testing.T) {
	for _, tc := range []struct {
		name       string
		base, head string
		want       bool
	}{
		// The guard. A block with no return has nothing to compare: with no guard the
		// loop below is vacuous and a changed panic message would be "the same returns".
		{"a block with no return never answers", `panic("a")`, `panic("b")`, false},
		{"a block with no return never answers even for itself", `panic("a")`, `panic("a")`, false},
		{"a block whose return holds a function literal has no shape and never answers",
			`return 0, func() error { return err }()`, `return 0, func() error { return err }()`, false},
		{"a head with no shape never answers", `return 0, err`, `return 0, func() error { return err }()`, false},
		{"a dropped return is another refusal", `if err != nil { return 0, err }; return 0, nil`, `return 0, err`, false},
		{"an extra return is a path that no longer refuses", `return 0, err`, `if err != nil { return 0, err }; return 0, err`, false},
		{"a reassigned name makes the tokens of the return say nothing", `return 0, err`, `err = nil; return 0, err`, false},
		{"a name incremented or addressed is reassigned too", `return x, err`, `x++; return x, err`, false},
		{"a range value assigned to the name reassigns it", `return 0, err`, `for _, err = range []error{nil} {}; return 0, err`, false},
		{"a name whose address is taken may be written through it", `return 0, err`, `println(&err); return 0, err`, false},
		{"a range with no key nor value reassigns nothing", `return 0, err`, `for range 3 {}; return 0, err`, true},
		// Past the guard.
		{"the same return answers", `return 0, err`, `return 0, err`, true},
		{"a return that gained a zero result at the left answers", `return err`, `return nil, err`, true},
		{"a changed result does not", `return 0, err`, `return 0, nil`, false},
		{"a statement around the same return is for the sweep of the bytes", `return 0, err`, `println(x); return 0, err`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// A guard that is gone may let the loop index past the head's returns: that is
			// a wrong answer, reported as one, not a crash that ends the whole run.
			got := func() (ans bool) {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("sameReturns panicked: %v, want %v", r, tc.want)
						ans = !tc.want
					}
				}()
				return sameReturns(refOfBody(t, tc.base), refOfBody(t, tc.head))
			}()
			if got != tc.want {
				t.Errorf("sameReturns = %v, want %v", got, tc.want)
			}
		})
	}
}
