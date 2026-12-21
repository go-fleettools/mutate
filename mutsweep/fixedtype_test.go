package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"
)

// checkedFiles type-checks the files of one package, as the resolver reads them, and
// gives the resolver with the files no platform leaves out.
func checkedFiles(t *testing.T, files map[string]string) (*resolver, *types.Package) {
	t.Helper()
	fset := token.NewFileSet()
	r := &resolver{fset: fset, always: map[string]bool{}, untyped: map[token.Pos]bool{}, specs: map[token.Pos]*ast.TypeSpec{}}
	var parsed []*ast.File
	for name, src := range files {
		f, err := parser.ParseFile(fset, name, src, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		parsed = append(parsed, f)
		r.always[name] = !constrained(name, []byte(src))
		ast.Inspect(f, func(m ast.Node) bool {
			if ts, ok := m.(*ast.TypeSpec); ok {
				r.specs[ts.Name.Pos()] = ts
			}
			return true
		})
	}
	r.info = &types.Info{Uses: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
	pkg, err := (&types.Config{FakeImportC: true}).Check("g", fset, parsed, r.info)
	if err != nil {
		t.Fatal(err)
	}
	return r, pkg
}

func TestATypeIsFixedOnlyWhereEveryPlatformDeclaresItTheSame(t *testing.T) {
	const top = "package g\n\n"
	chain := "type A0 = S\n"
	for i := 1; i <= 20; i++ {
		chain += fmt.Sprintf("type A%d = A%d\n", i, i-1)
	}
	r, pkg := checkedFiles(t, map[string]string{
		"g.go": top + "type S struct{}\ntype E struct{ S }\ntype I interface{ m() }\ntype G[T any] struct{}\n" +
			"var vS S\nvar vP *S\nvar vE E\nvar vI I\nvar vW W\nvar vGS G[S]\nvar vGE G[E]\nvar vGI G[I]\nvar vGW G[W]\nvar vGWP G[*W]\n" + chain,
		"w_windows.go": top + "type W struct{}\n",
	})
	for _, tc := range []struct {
		name string
		top  bool
		want bool
	}{
		{"vS", true, true},
		{"vP", true, true},
		{"vW", true, false},   // declared by a file some platform leaves out
		{"vE", true, false},   // embeds, so a method may be promoted
		{"vI", true, false},   // an interface has methods no declaration shows
		{"vE", false, true},   // a type that is only an argument may embed
		{"vGS", true, true},   // arguments of an always declared type
		{"vGE", true, true},   // the argument embeds, the type looked in does not
		{"vGI", true, true},   // the argument is an interface
		{"vGW", true, false},  // an argument declared where a platform leaves it out
		{"vGWP", true, false}, // the same, behind a pointer
	} {
		var got bool
		obj := pkg.Scope().Lookup(tc.name)
		if obj == nil {
			t.Fatalf("no %s", tc.name)
		}
		got = r.fixedType(obj.Type(), 0, tc.top)
		if got != tc.want {
			t.Errorf("fixedType(%s, top=%v) = %v, want %v", tc.name, tc.top, got, tc.want)
		}
	}
	// A chain of aliases is followed to a bound: 21 of them name S, which is fixed
	// only a few steps away.
	for _, tc := range []struct {
		name string
		want bool
	}{{"A3", true}, {"A20", false}} {
		if got := r.fixedType(pkg.Scope().Lookup(tc.name).Type(), 0, true); got != tc.want {
			t.Errorf("fixedType(%s) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// What a package-level object is made of is read through every composite of its type,
// and a type through its declaration.
func TestAnObjectIsFixedOnlyWhenWhatItIsMadeOfIs(t *testing.T) {
	deep := "int" // a basic leaf: a named one would meet the bound of fixedType first
	for range 20 {
		deep = "[]" + deep
	}
	shallow := "[][]S"
	r, pkg := checkedFiles(t, map[string]string{
		"g.go": "package g\n\ntype S struct{}\ntype L struct{ next *L }\ntype A = []int\n" +
			"var vSt struct{ a S; w W }\nvar vSt1 struct{ a S }\n" +
			"func gw() (S, W) { return S{}, W{} }\nfunc gs() (S, S) { return S{}, S{} }\n" +
			"var vDeep " + deep + "\nvar vShallow " + shallow + "\n",
		"w_windows.go": "package g\n\ntype W struct{}\n",
	})
	for _, tc := range []struct {
		name string
		want bool
	}{
		{"vSt", false},     // the second field is declared where a platform leaves it out
		{"vSt1", true},     // no such field
		{"gw", false},      // the second result is
		{"gs", true},       // both are not
		{"vDeep", false},   // a type literal nested past the bound is not read to its end
		{"vShallow", true}, // within it
		{"L", true},        // a type that names itself is read once
		{"A", true},        // an alias of a type literal is its declaration's
	} {
		obj := pkg.Scope().Lookup(tc.name)
		if got := r.objFixed(obj); got != tc.want {
			t.Errorf("objFixed(%s) = %v, want %v", tc.name, got, tc.want)
		}
	}
	// A type no declaration is known for is not fixed, and is not read as if it were.
	r.specs = map[token.Pos]*ast.TypeSpec{}
	func() {
		defer func() {
			if p := recover(); p != nil {
				t.Errorf("specFixed of a type with no known declaration panicked: %v", p)
			}
		}()
		if r.specFixed(pkg.Scope().Lookup("S")) {
			t.Error("specFixed of a type with no known declaration = true")
		}
	}()
}

func TestAFileIsConstrainedByItsNameItsHeaderOrAFailureToRead(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		want      bool
	}{
		{"a.go", "package g\n", false},
		{"a_linux.go", "package g\n", true},
		{"a_arm64.go", "package g\n", true},
		{"a.go", "//go:build linux\n\npackage g\n", true},
		{"a.go", "// +build linux\n\npackage g\n", true},
		{"a.go", "// a note\n\npackage g\n\n//go:build linux\n", false},  // after the clause it is no constraint
		{"a.go", "package g\n\nimport \"C\"\n", true},                    // cgo is not built with CGO_ENABLED=0
		{"a.go", "package g\n\nimport (\n\t\"fmt\"\n\t\"C\"\n)\n", true}, // in a group too
		{"a.go", "package g\n\nimport \"fmt\"\n", false},
		{"a.go", strings.Repeat("not a package clause ", 2), true},
	} {
		if got := constrained(tc.name, []byte(tc.src)); got != tc.want {
			t.Errorf("constrained(%q, %q) = %v, want %v", tc.name, tc.src, got, tc.want)
		}
	}
}
