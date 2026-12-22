package main

import (
	"fmt"
	"go/ast"
	"os"
	"path/filepath"
	"testing"
)

// writePackage writes n files of package g, each with a switch whose default returns
// the zero of its result, beside the file that declares the type.
func writePackage(t *testing.T, n int) (string, map[string]string) {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{"kind.go": kindSibling}
	for i := range n {
		files[fmt.Sprintf("f%03d.go", i)] = fmt.Sprintf("package g\n\nfunc F%d(n int) Kind {\n\tswitch n {\n\tcase 1:\n\t\treturn Small\n\tdefault:\n\t\treturn Unknown\n\t}\n}\n", i)
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir, files
}

// A package of N files is read and checked ONCE for all of them, not once for each
// (#91 N3): the push hook asks about every file, and a run for each is quadratic.
func TestAPackageIsReadAndCheckedOnceForAllItsFiles(t *testing.T) {
	const n = 40
	dir, files := writePackage(t, n)
	before := pkgInfoRuns.Load()
	asked := 0
	for name, text := range files {
		if name == "kind.go" {
			continue
		}
		gs, err := guardsIn(dir, name, []byte(text), false)
		if err != nil {
			t.Fatal(err)
		}
		if len(gs) == 0 {
			t.Fatalf("%s: no guard, the default is the clause that asks for the types", name)
		}
		asked++
	}
	if runs := pkgInfoRuns.Load() - before; runs != 1 {
		t.Errorf("%d files of one package read and checked the package %d times, want once", asked, runs)
	}
}

// What the cache gives a file is what a read of that file alone gives: the guards
// are the same, and a default whose zero is a constant of a sibling is still a zero.
func TestACachedPackageGivesTheGuardsAFileAloneDoes(t *testing.T) {
	dir, files := writePackage(t, 3)
	for name, text := range files {
		if name == "kind.go" {
			continue
		}
		fset, f := parsed(t, text)
		alone := pkgInfo(dir, name, fset, f)
		got := typedInfo(dir, name, fset, f, []byte(text))
		if alone == nil || got == nil {
			t.Fatalf("%s: no type information (alone %v, cached %v)", name, alone != nil, got != nil)
		}
		seen := 0
		ast.Inspect(f, func(n ast.Node) bool {
			e, ok := n.(ast.Expr)
			if !ok {
				return true
			}
			a, inAlone := alone.Types[e]
			c, inCache := got.Types[e]
			if inAlone != inCache || (inAlone && (a.Type.String() != c.Type.String() || a.IsNil() != c.IsNil() ||
				(a.Value == nil) != (c.Value == nil))) {
				t.Errorf("%s: expression at %v is %v alone and %v from the cache", name, fset.Position(e.Pos()), a, c)
			}
			if inCache {
				seen++
			}
			return true
		})
		if seen == 0 {
			t.Errorf("%s: the cache recorded nothing for the file's own expressions", name)
		}
	}
}

// The removal check reads the conditions and the lines of the guards, never the
// types: it must not read the package at all, for either side.
func TestTheRemovalCheckNeverReadsThePackage(t *testing.T) {
	dir, files := writePackage(t, 25)
	before := pkgInfoRuns.Load()
	for name, text := range files {
		if _, err := funcsOf(dir, name, []byte(text)); err != nil {
			t.Fatal(err)
		}
		if _, err := guardsInUntyped(dir, name, []byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if runs := pkgInfoRuns.Load() - before; runs != 0 {
		t.Errorf("the package was read and checked %d times for walks that do not use the types", runs)
	}
}

// A source that is not what the directory holds under that name (another revision
// of the file) is never typed against the cached siblings of the one on disk: it is
// read for itself.
func TestASourceThatIsNotTheFileOnDiskIsNotGivenTheCachedCheck(t *testing.T) {
	dir, files := writePackage(t, 2)
	text := files["f000.go"]
	other := text + "\nfunc Extra() int { return 1 }\n"
	if _, err := guardsIn(dir, "f000.go", []byte(text), false); err != nil {
		t.Fatal(err)
	}
	before := pkgInfoRuns.Load()
	if _, err := guardsIn(dir, "f000.go", []byte(other), false); err != nil {
		t.Fatal(err)
	}
	if runs := pkgInfoRuns.Load() - before; runs != 1 {
		t.Errorf("another revision of the file ran the package check %d times, want one run for itself", runs)
	}
}
