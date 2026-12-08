package main

// Review of #62 at 13933961e894625b786c054be27bb5bde2e84034 (correctness,
// Opus). Each test below FAILS on that head; each names a shape the recover()
// scan misses, or refuses wrongly. Every "swallows the panic" claim was
// checked with a real `go test`: the output carries no `panic:` line, so
// panic.go reads the red as an assertion kill.

import (
	"os"
	"path/filepath"
	"testing"
)

// R62-1. -run-in <module root> -- go test ./... is the documented way to let
// tests of OTHER packages hold a guard (guards.go -run-in help), but only the
// swept directory's tests are read. A recover() in y/y_test.go that calls into
// x swallows x's mutant panic and the sweep says "caught".
func TestReview62TestOfAnotherPackageIsNotRead(t *testing.T) {
	root := t.TempDir()
	write(t, root, "go.mod", "module m\n\ngo 1.24\n")
	for _, d := range []string{"x", "y"} {
		if err := os.Mkdir(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(root, "x"), "x.go", r3LibM)
	write(t, filepath.Join(root, "y"), "y_test.go", "package y\n\nimport (\n\t\"testing\"\n\n\t\"m/x\"\n)\n\n"+
		"func TestAt(t *testing.T) {\n\tdefer func() {\n\t\tif r := recover(); r != nil {\n\t\t\tt.Errorf(\"panicked: %v\", r)\n\t\t}\n\t}()\n\tx.At(nil, 3)\n}\n")
	c, _, err := recoversIn(filepath.Join(root, "x"))
	if err != nil {
		t.Fatal(err)
	}
	if len(c) == 0 {
		t.Fatal("y/y_test.go:12 recovers a panic of x under `-run-in <root> -- go test ./...`, and the scan of x says clean")
	}
}

const r3LibM = "package x\n\nfunc At(s []int, i int) int { return s[i] }\n"

// R62-2. A deferred call through a local func value: endsGoroutine follows only
// FuncDecl names, and t.FailNow() inside the literal is a call, not a method value.
func TestReview62DeferredLocalFuncThatFailsNow(t *testing.T) {
	c := r3Scan(t, map[string]string{"x_test.go": "package x\n\nimport \"testing\"\n\n" +
		"func TestAt(t *testing.T) {\n\tfail := func() { t.FailNow() }\n\tdefer fail()\n\tAt(nil, 3)\n}\n"})
	if len(c) == 0 {
		t.Fatal("`fail := func() { t.FailNow() }; defer fail()` swallows the panic and is not a site")
	}
}

// R62-3. t.Cleanup runs during the unwinding of a panicking test, and a FailNow
// there swallows the panic exactly like a deferred one; it is not a DeferStmt.
func TestReview62CleanupThatFailsNow(t *testing.T) {
	c := r3Scan(t, map[string]string{"x_test.go": "package x\n\nimport \"testing\"\n\n" +
		"func TestAt(t *testing.T) {\n\tt.Cleanup(func() { t.FailNow() })\n\tAt(nil, 3)\n}\n"})
	if len(c) == 0 {
		t.Fatal("t.Cleanup(func() { t.FailNow() }) swallows the panic and is not a site")
	}
}

// R62-4. testify's require.* call t.FailNow; in a deferred call they stop the
// unwinding the same way t.Fatal does, which the scan does refuse.
func TestReview62DeferredRequireFailsNow(t *testing.T) {
	c := r3Scan(t, map[string]string{"x_test.go": "package x\n\nimport (\n\t\"testing\"\n\n" +
		"\t\"github.com/stretchr/testify/require\"\n)\n\n" +
		"func TestAt(t *testing.T) {\n\tdone := false\n\tdefer func() { require.True(t, done) }()\n\tAt(nil, 3)\n\tdone = true\n}\n"})
	if len(c) == 0 {
		t.Fatal("defer func() { require.True(t, done) }() swallows the panic and is not a site")
	}
}

// R62-5. False refusal: a struct FIELD named Skip (table-driven tests) is not a
// method value, yet `tc.Skip` is marked as a fail-now method value.
func TestReview62SkipFieldIsNotAFailNow(t *testing.T) {
	c := r3Scan(t, map[string]string{"x_test.go": "package x\n\nimport \"testing\"\n\n" +
		"func TestAt(t *testing.T) {\n\tfor _, tc := range []struct{ Skip string }{{}} {\n" +
		"\t\tif tc.Skip != \"\" {\n\t\t\tt.Skip(tc.Skip)\n\t\t}\n\t\t_ = At([]int{1}, 0)\n\t}\n}\n"})
	if len(c) != 0 {
		t.Fatalf("sites %v: a field named Skip is not a fail-now method value", c)
	}
}

// R62-6. Fail-open on a parse error: a non-test file that does not parse is
// skipped, and in a test-helper package the non-test files are the very thing
// scanned. The scan answers "clean" for a file it could not read (realistic
// trigger: the module uses syntax newer than the go/parser mutsweep was built with).
func TestReview62HelperFileThatDoesNotParseIsNotClean(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	write(t, dir, "x.go", r3Lib)
	if err := os.Mkdir(filepath.Join(dir, "testutil"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "testutil"), "h.go", "package testutil\n\nimport \"testing\"\n\n"+
		"func NoPanic(t *testing.T) {\n\tif r := recover(); r != nil {\n\t\tt.Errorf(\"panicked: %v\", r)\n\t}\n}\n\nfunc broken( {\n")
	write(t, dir, "x_test.go", "package x\n\nimport (\n\t\"testing\"\n\n\t\"x/testutil\"\n)\n\n"+
		"func TestAt(t *testing.T) {\n\tdefer testutil.NoPanic(t)\n\tAt(nil, 3)\n}\n")
	c, _, err := recoversIn(dir)
	if err == nil && len(c) == 0 {
		t.Fatal("testutil/h.go does not parse and holds a recover(); the scan skipped it and said clean")
	}
}
