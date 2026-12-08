package main

// Tests for the refusals the sweep of recover.go found held by no assertion.
// None of them stops a panic.

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// load refuses a file by the size its listing gives, before it opens it. On
// disk the read checks the size again, so only a source whose read does not
// can show that the listing's bound is there.
func TestR7LoadRefusesByTheSizeOfTheListing(t *testing.T) {
	opened := 0
	src := scanSource{
		list: func(string) ([]goEntry, error) {
			return []goEntry{{name: "big.go", regular: true, size: maxGoFileSize + 1}}, nil
		},
		read: func(string) ([]byte, error) {
			opened++
			return []byte("package x\n"), nil
		},
	}
	pd, err := newScanner(src).load("d")
	if err == nil || !strings.Contains(err.Error(), "more than the") {
		t.Errorf("a file listed over the size bound was accepted: %v", err)
	}
	if opened != 0 {
		t.Errorf("a file listed over the size bound was opened %d time(s)", opened)
	}
	if pd == nil || len(pd.raw) != 0 {
		t.Errorf("load = %+v, want the directory with no file read", pd)
	}
}

// load returns the directory with its error, and keeps both: the next load of
// the same directory answers the same without reading again.
func TestR7LoadReturnsTheDirectoryWithItsError(t *testing.T) {
	boom := errors.New("listing refused")
	lists := 0
	src := scanSource{
		list: func(string) ([]goEntry, error) {
			lists++
			return nil, boom
		},
	}
	s := newScanner(src)
	for i := 1; i <= 2; i++ {
		pd, err := s.load("d")
		if !errors.Is(err, boom) {
			t.Errorf("load %d: err = %v, want the listing's error", i, err)
		}
		if pd == nil || pd.dir != "d" {
			t.Errorf("load %d = %+v, want the directory \"d\"", i, pd)
		}
		if lists != 1 {
			t.Errorf("after load %d the directory was listed %d time(s), want once", i, lists)
		}
	}
}

// A directory of the module that cannot be read refuses the scan of another
// one, whether the swept directory imports it or not: the error is returned,
// and nothing is reported as if the module had been read.
func TestR7ADirectoryThatFailsRefusesTheScanOfAnother(t *testing.T) {
	for name, test := range map[string]string{
		"imported":     "package a\n\nimport (\n\t\"testing\"\n\n\t_ \"m/b\"\n)\n\nfunc TestA(t *testing.T) {}\n",
		"not imported": "package a\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) {}\n",
	} {
		calls, stray, err := scanTree(t, map[string]string{
			"go.mod":      modFile,
			"a/a.go":      "package a\n",
			"a/a_test.go": test,
			"b/b.go":      "package b\n\nfunc {\n",
		}, "a")
		if err == nil || !strings.Contains(err.Error(), "the recover() scan cannot read this file") {
			t.Errorf("%s: scan = %v, %v, %v, want the refusal of b/b.go", name, calls, stray, err)
		}
	}
}

// parse indexes a directory once: the files of the first index are the ones
// every later question gets.
func TestR7ADirectoryIsIndexedOnce(t *testing.T) {
	s, pd := r7Dir(t, "package x\n\nfunc f() {}\n")
	first := pd.files[0]
	s.parse(pd)
	if len(pd.files) != 1 || pd.files[0] != first {
		t.Errorf("the directory was indexed a second time")
	}
}

// r7Dir loads and indexes a directory of one test file with that body.
func r7Dir(t *testing.T, body string) (*recScan, *pkgDir) {
	t.Helper()
	s := newScanner(scanSource{
		list: func(string) ([]goEntry, error) {
			return []goEntry{{name: "x_test.go", regular: true, size: int64(len(body))}}, nil
		},
		read: func(string) ([]byte, error) { return []byte(body), nil },
	})
	pd, err := s.load("d")
	if err != nil {
		t.Fatal(err)
	}
	s.parse(pd)
	if len(pd.files) != 1 {
		t.Fatalf("the directory holds %d file(s), want one", len(pd.files))
	}
	return s, pd
}

// pick gives a name its own value when there is one value per name, and every
// value when one call feeds several names.
func TestR7PickGivesANameItsOwnValue(t *testing.T) {
	a, b := &ast.Ident{Name: "a"}, &ast.Ident{Name: "b"}
	if got := pick([]ast.Expr{a, b}, 1, 2); len(got) != 1 || got[0] != b {
		t.Fatalf("pick of two values for two names = %v, want the second alone", got)
	}
	if got := pick([]ast.Expr{a}, 1, 2); len(got) != 1 || got[0] != a {
		t.Errorf("pick of one value for two names = %v, want that value", got)
	}
}

// A node that was walked is not walked again: the second question about it
// answers no, which is what ends a function value that names itself.
func TestR7ANodeIsWalkedOnce(t *testing.T) {
	s, pd := r7Dir(t, "package x\n\nimport \"testing\"\n\nfunc TestX(t *testing.T) {\n\tf := func() { t.FailNow() }\n\t_ = f\n}\n")
	sf := pd.files[0]
	var top *ast.FuncDecl
	var lit *ast.FuncLit
	ast.Inspect(sf.f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncDecl:
			top = x
		case *ast.FuncLit:
			lit = x
		}
		return true
	})
	if top == nil || lit == nil {
		t.Fatal("the test's source holds no function literal")
	}
	r := &reach{s: s, seen: map[ast.Node]bool{}}
	if !r.run(lit, sf, top, 0) {
		t.Fatal("a literal that calls t.FailNow does not reach a fail-now")
	}
	if r.run(lit, sf, top, 0) {
		t.Errorf("the literal was walked a second time")
	}
}

// The commit is listed once: a source that answered from HEAD keeps answering
// from that commit, so a listing and a read cannot be of two trees.
func TestR7TheCommitIsListedOnce(t *testing.T) {
	work := newPushRepo(t)
	src := gitSource(work)
	before, err := src.list(work)
	if err != nil {
		t.Fatal(err)
	}
	write(t, work, "late.go", "package main\n")
	gitIn(t, work, "add", "late.go")
	gitIn(t, work, "commit", "-m", "a later commit")
	after, err := src.list(work)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Errorf("the source listed %d file(s), then %d: it read a second commit", len(before), len(after))
	}
	if _, err := src.read(filepath.Join(work, "late.go")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a file of a later commit was read: %v", err)
	}
}

// -overlay among the go test words of offload is refused as what it is, not
// as one more flag the allowlist does not know.
func TestR7OffloadRefusesOverlayByName(t *testing.T) {
	const want = "it swaps files after the recover() scan has read them"
	for _, words := range [][]string{
		{"-overlay=o.json", "./..."},
		{"-host", "h", "./...", "--overlay", "o.json"},
	} {
		if got := offloadRefusal(words); !strings.Contains(got, want) {
			t.Errorf("offloadRefusal(%q) = %q, want the -overlay refusal", words, got)
		}
	}
}

// The scan of a directory whose listing fails refuses with that error, and
// not with one met later.
func TestR7AListingErrorRefusesTheScan(t *testing.T) {
	boom := errors.New("listing refused")
	src := scanSource{
		list: func(string) ([]goEntry, error) { return nil, boom },
		read: func(string) ([]byte, error) { return nil, errors.New("read after a listing that failed") },
	}
	if calls, stray, err := newScanner(src).recovers("d", nil); !errors.Is(err, boom) {
		t.Errorf("recovers = %v, %v, %v, want the listing's error", calls, stray, err)
	}
}

// The bindings of a declaration are computed once: the second question gets
// the map of the first.
func TestR7BindingsAreComputedOnce(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "x.go", "package x\n\nfunc f() {\n\ta := 1\n\t_ = a\n}\n", 0)
	if err != nil {
		t.Fatal(err)
	}
	top := f.Decls[0]
	s := newScanner(diskSource)
	first := s.bindings(top)
	if len(first["a"]) != 1 {
		t.Fatalf("bindings = %v, want one value bound to a", first)
	}
	first["probe"] = nil
	if _, held := s.bindings(top)["probe"]; !held {
		t.Errorf("the declaration was walked a second time")
	}
}
