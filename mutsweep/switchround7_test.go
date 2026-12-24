package main

import (
	"go/ast"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A sibling that is a link is not read, whatever its target holds: the directory is
// untrusted, and a link leads out of it. The control is the same content as a file.
func TestASiblingThatIsALinkIsNotRead(t *testing.T) {
	const src = "package g\n\nfunc F(n int) Kind {\n\tswitch {\n\tcase n < 0:\n\t\treturn Small\n\tdefault:\n\t\treturn Unknown\n\t}\n}\n"
	if g := defaultOf(t, src, map[string]string{"k.go": kindSibling}); !strings.HasSuffix(g.altTo, "return 1") {
		t.Fatalf("control: mutation %q, want `return 1`", g.altTo)
	}
	target := filepath.Join(t.TempDir(), "kind.txt")
	if err := os.WriteFile(target, []byte(kindSibling), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Symlink(target, filepath.Join(dir, "k.go")); err != nil {
		t.Skipf("no links here: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "g.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	gs, err := guardsIn(dir, "g.go", []byte(src), false)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range gs {
		if g.dflt && strings.HasSuffix(g.altTo, "return 1") {
			t.Errorf("mutation %q from a sibling that is a link", g.altTo)
		}
	}
}

// What is read of a sibling is its content, bounded as it is read: the same bytes
// as the file holds, and none past the bound.
func TestReadSiblingReturnsTheContentOfARegularFileWithinTheBound(t *testing.T) {
	dir := t.TempDir()
	at := func(name string, n int) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(strings.Repeat("x", n)), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if got := readSibling(at("exact.go", siblingBytes)); len(got) != siblingBytes {
		t.Errorf("a file of exactly %d bytes read as %d bytes", siblingBytes, len(got))
	}
	if got := readSibling(at("over.go", siblingBytes+1)); got != nil {
		t.Errorf("a file of %d bytes read as %d bytes", siblingBytes+1, len(got))
	}
	if got := readSibling(filepath.Join(dir, "missing.go")); got != nil {
		t.Errorf("a file that is not there read as %d bytes", len(got))
	}
}

// The package is read and checked once for a file, however many clauses ask what the
// checker says: three clauses that refuse, one run.
func TestThePackageIsReadOnceForAFileWhateverItsClauses(t *testing.T) {
	const src = "package g\n\nfunc F(n int) Kind {\n\tswitch n {\n\tcase 1:\n\t\treturn Small\n\tcase 2:\n\t\treturn Small\n\tdefault:\n\t\treturn Unknown\n\t}\n}\n"
	dir := t.TempDir()
	for name, text := range map[string]string{"k.go": kindSibling, "g.go": src} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	before := pkgInfoRuns.Load()
	gs, err := guardsIn(dir, "g.go", []byte(src), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(gs) < 3 {
		t.Fatalf("%d guards, want one for each of the three clauses", len(gs))
	}
	if runs := pkgInfoRuns.Load() - before; runs != 1 {
		t.Errorf("the package was read and checked %d times for %d guards, want once", runs, len(gs))
	}
}

// An empty literal of a struct is the zero of a result of that struct, and none of a
// result that is an interface: `MyErr{}` as an `error` is a value that is not nil.
func TestAnEmptyLiteralIsNoZeroOfAnInterfaceResult(t *testing.T) {
	for _, tt := range []struct {
		name, result, value string
		want                bool
	}{
		{"a struct result", "MyErr", "MyErr{}", true},
		{"an error result", "error", "MyErr{}", false},
		{"an empty interface result", "any", "MyErr{}", false},
		{"a constant of an empty interface result", "any", "0", false},
		{"a constant of an int result", "int", "0", true},
	} {
		fset, f := parsed(t, "package g\n\ntype MyErr struct{}\n\nfunc (MyErr) Error() string { return \"\" }\n\nfunc F() "+tt.result+" { return "+tt.value+" }\n")
		info := checkedInfo("g", fset, []*ast.File{f})
		fd := f.Decls[2].(*ast.FuncDecl)
		rs := resultsIn(fd.Type.Results, info)
		if got := staticZero(fd.Body.List[0].(*ast.ReturnStmt).Results[0], rs[0], info); got != tt.want {
			t.Errorf("%s: staticZero = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// A file that exists but cannot be opened has no content to read: nil, not a panic.
func TestReadSiblingOfAFileThatCannotBeOpenedIsNil(t *testing.T) {
	p := filepath.Join(t.TempDir(), "locked.go")
	if err := os.WriteFile(p, []byte("package g\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0); err != nil {
		t.Skipf("no modes here: %v", err)
	}
	if fh, err := os.Open(p); err == nil {
		fh.Close()
		t.Skip("the file opens anyway (root?)")
	}
	if got := readSibling(p); got != nil {
		t.Errorf("an unreadable file read as %d bytes", len(got))
	}
}
