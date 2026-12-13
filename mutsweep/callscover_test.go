package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"testing"
)

// The receiver of a method of a generic type with several parameters names them all.
func TestTypeParamsOfAReceiverWithSeveralParameters(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "a.go", `package g

type P[A, B any] struct{}

func (p *P[X, Y]) M() {}

func (p P[X]) N() {}

func G[Z any]() {}
`, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok {
			got[fd.Name.Name] = typeParamsOf(fd)
		}
	}
	for fn, want := range map[string][]string{"M": {"X", "Y"}, "N": {"X"}, "G": {"Z"}} {
		if !slices.Equal(got[fn], want) {
			t.Errorf("%s: type parameters %q, want %q", fn, got[fn], want)
		}
	}
}

// What the walk reads in the clauses of a type switch, the init of a switch, and what
// it does not read after a statement that ends the flow.
func TestLiveCallsOfSwitchInitTypeSwitchGotoAndLoops(t *testing.T) {
	const src = `package g

func a() {}
func b() {}
func c() int { return 1 }

func typeSwitch(x any) {
	switch x.(type) {
	case int:
		a()
	default:
		c()
	}
}

func switchInit() {
	switch y := c(); y {
	case 1:
		a()
	}
}

func gotoEnds(p bool) {
	if p {
		goto end
	} else {
		goto end
	}
	b()
end:
}

func loopWithLiteral() {
	for {
		h := func() { b() }
		_ = h
	}
	b()
}

func bothHalvesTrue(p, q bool) {
	if (p || true) && (q || true) {
		a()
	} else {
		b()
	}
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "a.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{}}
	conf := types.Config{Importer: noImports{}, Error: func(error) {}}
	conf.Check("g", fset, []*ast.File{f}, info)
	for fn, want := range map[string][]string{
		"typeSwitch":      {"a", "c"},
		"switchInit":      {"c", "a"},
		"gotoEnds":        nil,
		"loopWithLiteral": nil,
		"bothHalvesTrue":  {"a"},
	} {
		if got := liveNames(info, f, fn); !slices.Equal(got, want) {
			t.Errorf("%s: live calls %q, want %q", fn, got, want)
		}
	}
}

// A function declared without a body (its body is in assembly) has no refusals and
// does not hide those of the functions after it.
func TestFuncsOfAFunctionWithoutABody(t *testing.T) {
	fns, err := funcsOf(".", "a.go", []byte(`package g

import "errors"

func asm(x int) int

func G(x int) error {
	if x < 0 {
		return errors.New("negative")
	}
	return nil
}
`))
	if err != nil {
		t.Fatal(err)
	}
	if fr := fns["asm"]; fr == nil || len(fr.refs) != 0 {
		t.Errorf("asm: %+v, want a record with no refusal", fr)
	}
	if fr := fns["G"]; fr == nil || len(fr.refs) != 1 {
		t.Errorf("G: %+v, want its one refusal", fr)
	}
}
