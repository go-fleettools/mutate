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

func probeLit(cond, tail string) string {
	return "func(n int) error {\n\tif " + cond + " {\n\t\treturn errBad\n\t}\n\t" + tail + "\n\treturn nil\n}"
}

const probeBare = "func(n int) error {\n\tn++\n\treturn nil\n}"

// An operator is part of what a blank var says: `n < 0` and `n > 0` are two
// guards. The inserted sibling's guard must not take the key of the base one and
// read as "the condition edited in place".
func TestABlankVarGuardDifferingByAnOperatorIsNotTheSameKey(t *testing.T) {
	base := blankHead + "var _ = register(" + probeLit("n < 0", "n++") + ")\n"
	head := blankHead + "var _ = register(" + probeLit("n > 0", "n++") + ")\n\nvar _ = register(" + probeBare + ")\n"
	if n := blankRemoved(t, base, head); n != 1 {
		t.Errorf("operator collision: %d removed, want 1", n)
	}
}

// shapeHash tells apart what differs by one token: an operator, a slice bound, a
// statement token.
func TestShapeHashSeesEveryToken(t *testing.T) {
	for _, tc := range [][2]string{
		{"a < b", "a >= b"},
		{"s[n:]", "s[:n]"},
		{"s[1:2]", "s[1:2:3]"},
		{"f(func() { x++ })", "f(func() { x-- })"},
		{"f(func() { x = 1 })", "f(func() { x += 1 })"},
		{"f(!a)", "f(-a)"},
		{"f(func() { for range c {} })", "f(func() { for _ = range c {} })"},
	} {
		if shapeHash(mustExpr(t, tc[0])) == shapeHash(mustExpr(t, tc[1])) {
			t.Errorf("%s and %s hash alike", tc[0], tc[1])
		}
	}
}

// An edited blank var is judged like a named function that kept its name: its
// guard is not answered by an unrelated, uncalled function holding the same one.
func TestAnEditedBlankVarIsNotAnsweredByAnUnrelatedNewFunction(t *testing.T) {
	other := "func other(n int) error {\n\tif n < 0 {\n\t\treturn errBad\n\t}\n\treturn nil\n}\n"
	base := blankHead + "var _ = register(" + probeLit("n < 0", "n++") + ")\n"
	head := blankHead + "var _ = register(" + probeBare + ")\n\n" + other
	if n := blankRemoved(t, base, head); n != 1 {
		t.Errorf("blank var: %d removed, want 1", n)
	}
	baseF := blankHead + "func f" + probeLit("n < 0", "n++")[4:] + "\n"
	headF := blankHead + "func f" + probeBare[4:] + "\n\n" + other
	if n := blankRemoved(t, baseF, headF); n != 1 {
		t.Errorf("named analogue: %d removed, want 1", n)
	}
}

func TestAnEditedBlankVarThatLosesItsGuardAndNothingElseIsARemoval(t *testing.T) {
	base := blankHead + "var _ = register(" + probeLit("n < 0", "n++") + ")\n"
	head := blankHead + "var _ = register(func(n int) error {\n\tn += 2\n\treturn nil\n})\n"
	if n := blankRemoved(t, base, head); n != 1 {
		t.Errorf("%d removed, want 1", n)
	}
}

// The guard moves out of a blank var into a helper that already exists and that
// it now calls: held, as for a named var.
func TestAGuardMovedOutOfABlankVarIntoAnExistingHelperIsHeld(t *testing.T) {
	limBase := "func lim(n int) error { return nil }\n"
	limHead := "func lim(n int) error {\n\tif n < 0 {\n\t\treturn errBad\n\t}\n\treturn nil\n}\n"
	base := blankHead + "var _ = register(" + probeLit("n < 0", "n++") + ")\n\n" + limBase
	head := blankHead + "var _ = register(func(n int) error { return lim(n) })\n\n" + limHead
	if n := blankRemoved(t, base, head); n != 0 {
		t.Errorf("blank: %d removed, want 0", n)
	}
	baseN := blankHead + "var f = " + probeLit("n < 0", "n++") + "\n\n" + limBase
	headN := blankHead + "var f = func(n int) error { return lim(n) }\n\n" + limHead
	if n := blankRemoved(t, baseN, headN); n != 0 {
		t.Errorf("named: %d removed, want 0", n)
	}
}

// Comments and parentheses outside the guard move the key and keep the guard.
func TestCommentsAndParenthesesInABlankVarKeepItsGuard(t *testing.T) {
	base := blankHead + "var _ = register(" + probeLit("n < 0", "n++") + ")\n"
	head := blankHead + "// c\nvar _ = register( // c\n" + probeLit("n < 0", "(n)++") + ")\n"
	if n := blankRemoved(t, base, head); n != 0 {
		t.Errorf("%d removed, want 0", n)
	}
}

// Deleting one of two identical blank vars, guard and all, is a removal: the twins
// are two functions (#N), not one.
func TestDeletingOneOfTwoIdenticalBlankVarsIsARemoval(t *testing.T) {
	two := "var (\n\t_ = register(" + blankGuarded + ")\n\t_ = register(" + blankGuarded + ")\n)\n"
	one := "var (\n\t_ = register(" + blankGuarded + ")\n)\n"
	if n := blankRemoved(t, blankHead+two, blankHead+one); n != 1 {
		t.Errorf("%d removed, want 1", n)
	}
}

// Of two identical blank vars, the second one hands its guard to a helper: held,
// because the twin is a function of its own (#N) that calls the helper. Were the
// twins one key, the survivor would answer for both and call nothing.
func TestOneOfTwoIdenticalBlankVarsHandingItsGuardToAHelperIsHeld(t *testing.T) {
	two := "var (\n\t_ = register(" + blankGuarded + ")\n\t_ = register(" + blankGuarded + ")\n)\n"
	one := "var (\n\t_ = register(" + blankGuarded + ")\n\t_ = register(func(n int) error { return lim(n) })\n)\n"
	limBase := "func lim(n int) error { return nil }\n"
	limHead := "func lim(n int) error {\n\tif n < 0 {\n\t\treturn errBad\n\t}\n\treturn nil\n}\n"
	if n := blankRemoved(t, blankHead+two+limBase, blankHead+one+limHead); n != 0 {
		t.Errorf("%d removed, want 0", n)
	}
}

// A guard held by an edited blank var is that var's own: it must not also answer
// for a deleted function that carried the same guard.
func TestAPairedBlankVarsGuardDoesNotAnswerForADeletedFunction(t *testing.T) {
	fn := "func gone(n int) error {\n\t" + "if n < 0 {\n\t\treturn errBad\n\t}\n\treturn nil\n}\n"
	base := blankHead + "var _ = register(" + blankGuarded + ")\n" + fn
	head := blankHead + "var _ = register(func(n int) error {\n\tif n < 0 {\n\t\treturn errBad\n\t}\n\tn++\n\treturn nil\n})\n"
	if n := blankRemoved(t, base, head); n != 1 {
		t.Errorf("%d removed, want 1", n)
	}
}

const otherFn = "func other(n int) error {\n\tif n < 0 {\n\t\treturn errBad\n\t}\n\treturn nil\n}\n"

// An edited literal that drops its guard and gains another is still that literal:
// no new function, called by nobody, answers for the guard it lost.
func TestAnEditedBlankVarGainingAnotherGuardIsNotAnsweredByTheDropOfAnotherFunction(t *testing.T) {
	big := "func(n int) error {\n\tif n > 100 {\n\t\treturn errors.New(\"big\")\n\t}\n\tn++\n\treturn nil\n}"
	base := blankHead + "var _ = register(" + probeLit("n < 0", "n++") + ")\n"
	head := blankHead + "var _ = register(" + big + ")\n\n" + otherFn
	if n := blankRemoved(t, base, head); n != 1 {
		t.Errorf("blank var: %d removed, want 1", n)
	}
	baseF := blankHead + "func f" + probeLit("n < 0", "n++")[4:] + "\n"
	headF := blankHead + "func f" + big[4:] + "\n\n" + otherFn
	if n := blankRemoved(t, baseF, headF); n != 1 {
		t.Errorf("named analogue: %d removed, want 1", n)
	}
}

// The same across files: an err != nil check dropped, another file's new function has one.
func TestAnErrCheckDroppedFromABlankVarIsNotAnsweredFromAnotherFile(t *testing.T) {
	hdr := "package g\n\nimport \"errors\"\n\nfunc register(f func(int) error) bool { return true }\n\nfunc load(n int) error { return nil }\n\n"
	baseLit := "func(n int) error {\n\terr := load(n)\n\tif err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}"
	headLit := "func(n int) error {\n\t_ = load(n)\n\tif n > 100 {\n\t\treturn errors.New(\"big\")\n\t}\n\treturn nil\n}"
	other := "package g\n\nfunc unrelated(f func() error) error {\n\terr := f()\n\tif err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n"
	base := map[string]string{"a.go": hdr + "var _ = register(" + baseLit + ")\n", "b.go": "package g\n"}
	head := map[string]string{"a.go": hdr + "var _ = register(" + headLit + ")\n", "b.go": other}
	if n := len(removedInPackage(t, "a.go", base, head)); n != 1 {
		t.Errorf("%d removed, want 1", n)
	}
}

// An edited literal that loses its guard and moves past an unchanged blank var is
// not answered by an unrelated new function either.
func TestAnEditedBlankVarMovedPastAnAnchorIsNotAnsweredByAnUnrelatedFunction(t *testing.T) {
	anchor := "var _ = register(func(n int) error { return nil })\n\n"
	base := blankHead + anchor + "var _ = register(" + probeLit("n < 0", "n++") + ")\n"
	head := blankHead + "var _ = register(" + probeBare + ")\n\n" + anchor + otherFn
	if n := blankRemoved(t, base, head); n != 1 {
		t.Errorf("%d removed, want 1", n)
	}
}

// Two edited literals share a condition; one keeps the guard and the other drops it.
func TestPairingTwoEditedBlankVarsWithOneConditionStillFindsTheDrop(t *testing.T) {
	a := probeLit("n < 0", "n++")
	b := probeLit("n < 0", "n *= 2")
	base := blankHead + "var _ = register(" + a + ")\n\nvar _ = register(" + b + ")\n"
	head := blankHead + "var _ = register(" + probeLit("n < 0", "n += 3") + ")\n\nvar _ = register(func(n int) error {\n\tn *= 4\n\treturn nil\n})\n"
	if n := blankRemoved(t, base, head); n != 1 {
		t.Errorf("%d removed, want 1", n)
	}
}

// A new blank var holding the guard an edited one dropped does not answer for it,
// whether it sits after or before (a NEW registration is not the edited one).
func TestANewBlankVarHoldingTheDroppedGuardDoesNotAnswerForTheEditedOne(t *testing.T) {
	base := blankHead + "var _ = register(" + probeLit("n < 0", "n++") + ")\n"
	head := blankHead + "var _ = register(" + probeBare + ")\n\nvar _ = register(" + probeLit("n < 0", "n *= 7") + ")\n"
	if n := blankRemoved(t, base, head); n != 1 {
		t.Errorf("new blank var after: %d removed, want 1", n)
	}
	head = blankHead + "var _ = register(" + probeLit("n < 0", "n *= 7") + ")\n\nvar _ = register(" + probeBare + ")\n"
	if n := blankRemoved(t, base, head); n != 1 {
		t.Errorf("new blank var before: %d removed, want 1", n)
	}
}

// A guard that hops from one blank var to a sibling that had none is a removal,
// as it is for two named functions.
func TestAGuardHoppingToASiblingBlankVarIsRemoved(t *testing.T) {
	plain := func(op string) string {
		return "var _ = register(func(n int) error {\n\t" + op + "\n\treturn nil\n})\n"
	}
	base := blankHead + "var _ = register(" + probeLit("n < 0", "n++") + ")\n\n" + plain("n *= 2")
	head := blankHead + plain("n += 3") + "\nvar _ = register(" + probeLit("n < 0", "n *= 4") + ")\n"
	if n := blankRemoved(t, base, head); n != 1 {
		t.Errorf("blank vars: %d removed, want 1", n)
	}
	baseF := blankHead + "func f" + probeLit("n < 0", "n++")[4:] + "\n\nfunc g(n int) error {\n\tn *= 2\n\treturn nil\n}\n"
	headF := blankHead + "func f(n int) error {\n\tn += 3\n\treturn nil\n}\n\nfunc g" + probeLit("n < 0", "n *= 4")[4:] + "\n"
	if n := blankRemoved(t, baseF, headF); n != 1 {
		t.Errorf("named functions: %d removed, want 1", n)
	}
}
