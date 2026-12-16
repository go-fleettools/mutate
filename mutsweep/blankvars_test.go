package main

import (
	"go/ast"
	"go/parser"
	"testing"
)

func mustExpr(t *testing.T, src string) ast.Expr {
	t.Helper()
	e, err := parser.ParseExpr(src)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// A `var _ = f(func...)` is named by nothing, so litKeys keys it by what it says
// (a shape hash) -- not by `_` (separate declarations would share one key and
// their calls merge) and not by its place (an entry inserted before it would
// shift its key, and a guard it still has would read as gone).

const blankHead = "package g\n\nimport \"errors\"\n\nvar errBad = errors.New(\"bad\")\n\nfunc register(f func(int) error) bool { return true }\n\n"

const blankGuarded = "func(n int) error {\n\tif n < 0 {\n\t\treturn errBad\n\t}\n\treturn nil\n}"

func blankRemoved(t *testing.T, base, head string) int {
	t.Helper()
	return len(removedInPackage(t, "a.go", map[string]string{"a.go": base}, map[string]string{"a.go": head}))
}

// Two separate decls: a's guard is deleted, b (a sibling) now calls lim, which
// gained the guard. a never calls lim, so the guard is gone.
func TestSeparateBlankVarsAreNotOneFunction(t *testing.T) {
	base := blankHead +
		"var _ = register(" + blankGuarded + ")\n\n" +
		"var _ = register(func(n int) error { return nil })\n\n" +
		"func lim(n int) error { return nil }\n"
	head := blankHead +
		"var _ = register(func(n int) error { return nil })\n\n" +
		"var _ = register(func(n int) error { return lim(n) })\n\n" +
		"func lim(n int) error {\n\tif n < 0 {\n\t\treturn errBad\n\t}\n\treturn nil\n}\n"
	if n := blankRemoved(t, base, head); n != 1 {
		t.Errorf("separate var _ decls: %d removed, want 1", n)
	}
}

// An entry inserted before a guarded blank var of one block moves nothing.
func TestAnEntryInsertedBeforeABlankVarOfABlockMovesNothing(t *testing.T) {
	base := blankHead + "var (\n\t_ = register(" + blankGuarded + ")\n)\n"
	head := blankHead + "var (\n\t_ = register(func(n int) error { return nil })\n\t_ = register(" + blankGuarded + ")\n)\n"
	if n := blankRemoved(t, base, head); n != 0 {
		t.Errorf("insert before a blank var in a block: %d removed, want 0", n)
	}
}

func TestADeclarationInsertedBeforeABlankVarMovesNothing(t *testing.T) {
	base := blankHead + "var _ = register(" + blankGuarded + ")\n"
	head := blankHead + "var _ = register(func(n int) error { return nil })\n\nvar _ = register(" + blankGuarded + ")\n"
	if n := blankRemoved(t, base, head); n != 0 {
		t.Errorf("insert a separate blank var: %d removed, want 0", n)
	}
}

// Identical blank vars are told apart by a #N, so deleting the guard of one of
// two is still a removal, and one the other is not.
func TestOneOfTwoIdenticalBlankVarsLosingItsGuardIsARemoval(t *testing.T) {
	two := "var (\n\t_ = register(" + blankGuarded + ")\n\t_ = register(" + blankGuarded + ")\n)\n"
	if n := blankRemoved(t, blankHead+two, blankHead+two); n != 0 {
		t.Errorf("unchanged twins: %d removed, want 0", n)
	}
	head := "var (\n\t_ = register(" + blankGuarded + ")\n\t_ = register(func(n int) error { return nil })\n)\n"
	if n := blankRemoved(t, blankHead+two, blankHead+head); n != 1 {
		t.Errorf("one twin loses its guard: %d removed, want 1", n)
	}
}

// Editing the body of a guarded blank var (the guard kept) changes its shape, so
// its key; the guard is still there and is not a removal.
func TestEditingTheBodyOfABlankVarKeepingItsGuardIsNotARemoval(t *testing.T) {
	base := blankHead + "var _ = register(" + blankGuarded + ")\n"
	head := blankHead + "var _ = register(func(n int) error {\n\tif n < 0 {\n\t\treturn errBad\n\t}\n\tn++\n\treturn nil\n})\n"
	if n := blankRemoved(t, base, head); n != 0 {
		t.Errorf("a guarded blank var edited below its guard: %d removed, want 0", n)
	}
}

// What shapeHash says depends on the content, never on the place.
func TestShapeHashIsAboutContentNotPlace(t *testing.T) {
	a := mustExpr(t, "register(func(n int) error { return nil })")
	b := mustExpr(t, "\n\n   register(func(n int) error { return nil })")
	c := mustExpr(t, "register(func(n int) error { return nil; })")
	d := mustExpr(t, "register(func(n int) error { return errBad })")
	if shapeHash(a) != shapeHash(b) || shapeHash(a) != shapeHash(c) {
		t.Error("the same expression hashes differently by where it sits")
	}
	if shapeHash(a) == shapeHash(d) {
		t.Error("different expressions hash alike")
	}
}
