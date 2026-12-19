package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"
)

// Survivors of the sweep of the moved-guard change (ledger.go:433, 875, 892 and
// removed.go:119), each asked directly.

// ledger.go:433. Where head holds as many copies as was, nothing is fresh, and
// that is NO list, not an empty one cut out of the copies of another nesting.
func TestNoCopyGainedIsNoFreshCopyEvenWhereTheNestingChanged(t *testing.T) {
	head := []place{{in: "a"}}
	was := []place{{in: "b"}}
	if got := freshOf(head, was); got != nil {
		t.Errorf("the same count of copies gained none, got %+v", got)
	}
}

// ledger.go:875. A file of the head state that cannot be read is an error, not a
// function that calls nothing (which would let a guard stand for a function
// whose calls were never read). A file that is ABSENT is another case: the push
// deletes it (TestAFileThePushDeletesWithATrailerIsAllowed); here the path is there
// and is not a file.
func TestTheCallsOfAFileThatCannotBeReadAreAnError(t *testing.T) {
	tr := &trees{root: t.TempDir(), parsed: map[string]state{}}
	if err := os.Mkdir(filepath.Join(tr.root, "gone.go"), 0o755); err != nil {
		t.Fatal(err)
	}
	head := state{"gone.go\x00f": nil}
	if g, err := tr.callsOf(head, true); err == nil {
		t.Errorf("a head file nobody can read gave a call graph %+v", g)
	}
}

// ledger.go:892. The function asked about may be one the head does not have (a
// split or renamed one): it calls nothing, and that is no crash.
func TestAFunctionTheGraphDoesNotHoldCallsNothing(t *testing.T) {
	g := &callGraph{
		fns:   map[string]*fnRefusals{"p/a.go\x00to": {bare: "to"}},
		reach: map[string]map[string]bool{},
	}
	asked := func(from, to string) (calls bool) {
		defer func() {
			if r := recover(); r != nil {
				t.Errorf("calls(%q, %q) crashed: %v", from, to, r)
			}
		}()
		return g.calls(from, to)
	}
	if asked("p/a.go\x00missing", "p/a.go\x00to") {
		t.Error("a function the graph does not hold calls nothing")
	}
	if asked("p/a.go\x00to", "p/a.go\x00missing") {
		t.Error("nothing calls a function the graph does not hold")
	}
}

// removed.go:119. Leaving a statement pops it: two ifs one after the other sit in
// the same statements, the second not inside the first.
func TestTwoIfsInSequenceSitInTheSameStatements(t *testing.T) {
	src := "package p\nfunc f(a, b bool) {\n\tif a {\n\t\treturn\n\t}\n\tif b {\n\t\treturn\n\t}\n}\n"
	f, err := parser.ParseFile(token.NewFileSet(), "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	fd := f.Decls[0].(*ast.FuncDecl)
	for ifs, in := range nestingsOf(fd) {
		if want := ">*ast.BlockStmt"; in != want {
			t.Errorf("an if of the body sits in %q, want %q (at %v)", in, want, ifs.Pos())
		}
	}
}
