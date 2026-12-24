package main

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// The guards of refusalvalue.go, each asked for its exact answer. A guard that is
// gone often shows as a panic in a later test, which says nothing about a value:
// these run first (a_) and turn a panic into a failure that names the function.

func rvNoPanic(t *testing.T, fn string, call func()) {
	t.Helper()
	defer func() {
		if p := recover(); p != nil {
			t.Errorf("%s panicked: %v", fn, p)
		}
	}()
	call()
}

func rvZero(g guardNode) bool {
	return g.fset == nil && g.file == nil && g.list == nil && !g.refuses
}

// rvUnit is the guard `if true` of a function F with the given results.
func rvUnit(t *testing.T, results, body string) guardNode {
	t.Helper()
	src := []byte("package g\n\nimport \"fmt\"\n\nfunc F() " + results + " {\n\tif true {\n\t\t" + body + "\n\t}\n\treturn nil\n}\n")
	g, ok := guardOf("f.go", src, 6, "true", "")
	if !ok {
		t.Fatalf("no guard in %q", body)
	}
	return g
}

func TestGuardOfAnswersNothingWhatItCannotRead(t *testing.T) {
	src := []byte(rvSrc(rvIf(rvOld)))
	at := rvLines(string(src))[0]
	const cond = "time.Now().After(end)"
	if _, ok := guardOf("f.go", src, at, cond, ""); !ok {
		t.Fatal("the control is not read")
	}
	rvNoPanic(t, "guardOf", func() {
		if g, ok := guardOf("f.go", src, 1, cond, ""); ok || !rvZero(g) {
			t.Errorf("guardOf on a line with no guard: ok %v, node %+v", ok, g)
		}
	})

	// A parse that yields a file and an error too is not read.
	parse := parseSource
	t.Cleanup(func() { parseSource = parse })
	parseSource = func(fset *token.FileSet, file string, src any, mode parser.Mode) (*ast.File, error) {
		f, _ := parse(fset, file, src, mode)
		return f, errors.New("no")
	}
	rvNoPanic(t, "guardOf", func() {
		if g, ok := guardOf("f.go", src, at, cond, ""); ok || !rvZero(g) {
			t.Errorf("guardOf on a parse error: ok %v, node %+v", ok, g)
		}
	})
}

func TestRefusalValueChangedStopsAtWhatItCannotReadOfTheBase(t *testing.T) {
	head := rvSrc(rvIf(rvNew))
	work := beRepo(t, rvSrc(rvIf(rvOld)), head)
	rvSweep(t, head, "")
	v := &verdictOf{root: work}
	_, base, err := hookBaseOf(work, "")
	if err != nil {
		t.Fatal(err)
	}
	at := rvLines(head)[0]
	r := removal{file: "f.go", fn: "F", cond: "time.Now().After(end)", changed: true, edit: editSite{was: at, now: at}}
	if !refusalValueChanged(v, base, false, r) {
		t.Fatal("the control is refused")
	}

	read, parse := editRead, parseSource
	t.Cleanup(func() { editRead, parseSource = read, parse })

	// The bytes of the base come with an error: they are not used.
	editRead = func(s source, file string) ([]byte, error) {
		b, err := read(s, file)
		if s.ref == base {
			err = errors.New("no")
		}
		return b, err
	}
	rvNoPanic(t, "refusalValueChanged", func() {
		if refusalValueChanged(v, base, false, r) {
			t.Error("refusalValueChanged used bytes of the base read with an error")
		}
	})
	editRead = read

	// The second parse is the base's guard. When it fails the answer is false
	// with or without the check, since an empty node holds no return: what the
	// check decides is that the head's guard is not parsed after it.
	n := 0
	parseSource = func(fset *token.FileSet, file string, src any, mode parser.Mode) (*ast.File, error) {
		if n++; n == 2 {
			return nil, errors.New("no")
		}
		return parse(fset, file, src, mode)
	}
	rvNoPanic(t, "refusalValueChanged", func() {
		if refusalValueChanged(v, base, false, r) || n != 2 {
			t.Errorf("refusalValueChanged with no base guard: %d parses, want 2 and false", n)
		}
	})
}

func TestRefusalReturnAnswersNothingWithoutAReturn(t *testing.T) {
	for name, g := range map[string]guardNode{
		"no statement":               {},
		"a last statement no return": rvUnit(t, "error", "println()"),
	} {
		rvNoPanic(t, "refusalReturn", func() {
			if ret, fd, ok := refusalReturn("F", g); ret != nil || fd != nil || ok {
				t.Errorf("refusalReturn, %s: %v %v %v", name, ret, fd, ok)
			}
		})
	}
}

func TestOnlyTheErrorChangedRefusesNamedResults(t *testing.T) {
	was := rvUnit(t, "(err error)", `return fmt.Errorf("a")`)
	now := rvUnit(t, "(err error)", `return fmt.Errorf("b")`)
	rvNoPanic(t, "onlyTheErrorChanged", func() {
		if onlyTheErrorChanged("F", was, now) {
			t.Error("onlyTheErrorChanged accepted named results")
		}
	})
}

func TestErrorCallReadsOnlyACallOfASelector(t *testing.T) {
	for name, e := range map[string]ast.Expr{
		"not a call":        ast.NewIdent("nil"),
		"a call of no name": &ast.CallExpr{Fun: ast.NewIdent("wrap")},
	} {
		rvNoPanic(t, "errorCall", func() {
			if call, ok := errorCall(&ast.File{}, e); call != nil || ok {
				t.Errorf("errorCall, %s: %v %v", name, call, ok)
			}
		})
	}
}
