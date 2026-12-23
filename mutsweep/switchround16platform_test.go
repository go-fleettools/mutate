package main

import (
	"go/ast"
	"os"
	"path/filepath"
	"testing"
)

// pkgInfo reads the siblings of a file whose text is not the one on disk (buildPackage
// is the cache path, held by TestACachedPackageGivesTheSameUsesAndDefsAFileAloneDoes).
// A sibling read for one platform only, by its build constraint or by the GOOS or GOARCH
// its name ends in, is left out: it declares Size before the others (the checker keeps
// the first of two declarations), and read with them it would give V the type string
// instead of Kind.
func TestPkgInfoLeavesOutASiblingReadForOnePlatformOnly(t *testing.T) {
	const src = "package g\n\nvar V = Size\n"
	for _, tt := range []struct{ name, file, text string }{
		{"a name", "a_plan9.go", "package g\n\nconst Size = \"x\"\n"},
		{"a constraint", "a.go", "//go:build plan9 && windows\n\npackage g\n\nconst Size = \"x\"\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, text := range map[string]string{
				"k.go":  "package g\n\ntype Kind int\n\nconst Size Kind = 5\n",
				tt.file: tt.text,
			} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			fset, f := parsed(t, src)
			info := pkgInfo(dir, "g.go", fset, f)
			if info == nil {
				t.Fatalf("no type information: the platform sibling %s was read with the package", tt.file)
			}
			id := f.Decls[0].(*ast.GenDecl).Specs[0].(*ast.ValueSpec).Names[0]
			obj := info.Defs[id]
			if obj == nil {
				t.Fatalf("V is declared by no object")
			}
			if got := obj.Type().String(); got != "g.Kind" {
				t.Fatalf("V has the type %q, want %q", got, "g.Kind")
			}
		})
	}
}
