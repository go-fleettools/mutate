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
	r := &resolver{fset: fset, always: map[string]bool{}, declared: map[string]bool{}, specs: map[token.Pos]*ast.TypeSpec{}}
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
		got = r.fixedType(obj.Type(), 0, tc.top, false)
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
		if got := r.fixedType(pkg.Scope().Lookup(tc.name).Type(), 0, true, false); got != tc.want {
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
		got := false
		if _, isType := obj.(*types.TypeName); isType {
			got = r.alwaysDeclared(obj) && r.specFixed(obj)
		} else {
			got = r.typeFixed(obj.Type(), 0)
		}
		if got != tc.want {
			t.Errorf("fixed(%s) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A type declared through another that a platform declares otherwise is not fixed,
// however many declarations lie between, and a type is looked up in its declaration
// whichever file it is in: every one that alwaysDeclared accepts has one.
func TestATypeDeclaredThroughAnotherThatAPlatformDeclaresOtherwiseIsNotFixed(t *testing.T) {
	const top = "package g\n\n"
	r, pkg := checkedFiles(t, map[string]string{
		"g.go": top + "type S T0\ntype T0 T1\ntype D T1\ntype K struct{}\ntype Q K\ntype Q2 Q\n" +
			"var vS S\nvar vD D\nvar vQ Q2\n",
		"w_windows.go": top + "type T1 struct{}\n",
	})
	for _, tc := range []struct {
		name string
		want bool
	}{
		{"vS", false}, // S names T0, which is always declared, which names T1, which is not
		{"vD", false}, // D names T1, which is not
		{"vQ", true},  // a chain whose every link is
	} {
		if got := r.fixedType(pkg.Scope().Lookup(tc.name).Type(), 0, true, false); got != tc.want {
			t.Errorf("fixedType(%s) = %v, want %v", tc.name, got, tc.want)
		}
	}
	if r.specFixed(pkg.Scope().Lookup("S")) {
		t.Error("specFixed(S) = true: its declaration reaches T1 through T0")
	}
	if !r.specFixed(pkg.Scope().Lookup("Q2")) {
		t.Error("specFixed(Q2) = false")
	}
	for _, name := range pkg.Scope().Names() {
		if obj, isType := pkg.Scope().Lookup(name).(*types.TypeName); isType && r.alwaysDeclared(obj) && r.specs[obj.Pos()] == nil {
			t.Errorf("no declaration is known for %s, which is declared in a file of always", name)
		}
	}
}

// A type of the universe is the same on every platform, as a type on the path to a
// method, unless some file declares its name; it is never the type a method is looked
// up in.
func TestAPredeclaredTypeIsFixedUnlessAFileDeclaresItsName(t *testing.T) {
	r, pkg := checkedFiles(t, map[string]string{
		"g.go": "package g\n\nvar vE error\nvar vA []any\ntype S struct{ e error }\nvar vS S\nvar vI int\n",
	})
	for _, tc := range []struct {
		name string
		top  bool
		want bool
	}{
		{"vE", false, true},
		{"vE", true, false}, // the type a method is looked up in: an interface has methods no declaration shows
		{"vS", true, true},
	} {
		if got := r.fixedType(pkg.Scope().Lookup(tc.name).Type(), 0, tc.top, false); got != tc.want {
			t.Errorf("fixedType(%s, top=%v) = %v, want %v", tc.name, tc.top, got, tc.want)
		}
	}
	for _, v := range []string{"vE", "vA", "vI"} {
		if !r.typeFixed(pkg.Scope().Lookup(v).Type(), 0) {
			t.Errorf("typeFixed(%s) = false", v)
		}
	}
	r.declared = declaredNames(nil)
	for _, name := range []string{"error", "any"} {
		r.declared[name] = true
		for _, v := range []string{"vE", "vA", "vS"} {
			if r.typeFixed(pkg.Scope().Lookup(v).Type(), 0) != ((v == "vA") == (name == "error")) {
				t.Errorf("with %s declared by a file, typeFixed(%s) is the other answer", name, v)
			}
		}
		delete(r.declared, name)
	}
}

func TestTheNamesAFileDeclaresAtPackageScopeAreTheDeclaredOnes(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "g.go", "package g\n\nimport e \"errors\"\nimport _ \"os\"\nimport \"io\"\n\n"+
		"type T int\nvar v, w int\nconst c = 1\nfunc f() {}\nfunc (T) m() {}\n", 0)
	if err != nil {
		t.Fatal(err)
	}
	got := declaredNames([]*ast.File{f})
	for _, name := range []string{"e", "_", "T", "v", "w", "c", "f"} {
		if !got[name] {
			t.Errorf("%s is not declared", name)
		}
	}
	for _, name := range []string{"m", "io", "errors", "os"} {
		if got[name] {
			t.Errorf("%s is declared", name)
		}
	}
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
