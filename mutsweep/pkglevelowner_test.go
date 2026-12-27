package main

import (
	"strings"
	"testing"
)

// go-fleettools/offload, 2026-12-27 (branch carry-the-git-index). v0.33.2 refused
// its push with
//
//	refusal removed  internal/tree/git.go:(package level)  if err != nil
//
// for a guard that had not moved an inch. What moved was its DECLARATION: a
// package-level `var gitConfig = func(…)` the branch had written for a test seam
// it ended up not needing became `func gitConfig(…)`, body for body.
//
// A file's package level is one bucket, `(package level)`, and funcsIn files it
// whether or not the file has any: that key can never be absent. So the rule that
// already answers this — a base key gone, its refusals answered token for token by
// a declaration new in the head (removedFrom, the `now == nil` branch) — could
// never see it, because at the package level the key stays and the DECLARATION is
// what vanishes. The fix names the declaration a package-level refusal belongs to
// (ref.owner) and lists the ones a file declares (fnRefusals.owners), so the same
// rule reaches the same vanishing. It is one partition completed, not a case added:
// #88's two shapes (a literal that is STILL THERE and whose guard moved into a
// helper it calls, and a method callee) stay open.
//
// Every test here asserts both halves. A rule that only accepts is a fail-open.

const (
	cfgTop = "package g\n\nimport \"errors\"\n\nfunc ask(k string) (string, error) { return k, nil }\n\n"

	// cfgGuard is the body from the parameters on, the same text whatever
	// declaration holds it: `if err != nil` answering with one error.
	cfgGuard = "(k string) (string, error) {\n\tv, err := ask(k)\n\tif err != nil {\n\t\treturn \"\", errors.New(\"load \" + k)\n\t}\n\treturn v, nil\n}\n"

	// The same body with no guard at all.
	cfgBare = "(k string) (string, error) {\n\tv, _ := ask(k)\n\treturn v, nil\n}\n"

	// The guard is declared as a package-level function literal, or as a function.
	cfgLit  = cfgTop + "var load = func" + cfgGuard
	cfgFunc = cfgTop + "func load" + cfgGuard

	// The same two declarations with the guard deleted.
	cfgLitBare  = cfgTop + "var load = func" + cfgBare
	cfgFuncBare = cfgTop + "func load" + cfgBare

	// The declaration became a function and the guard answers something else.
	cfgFuncOtherBody = cfgTop + "func load(k string) (string, error) {\n\tv, err := ask(k)\n\tif err != nil {\n\t\treturn \"\", errors.New(\"ask \" + k)\n\t}\n\treturn v, nil\n}\n"

	// The declaration became a function and the guard asks something else.
	cfgFuncOtherCond = cfgTop + "func load(k string) (string, error) {\n\tv, err := ask(k)\n\tif v == \"\" {\n\t\treturn \"\", errors.New(\"load \" + k)\n\t}\n\treturn v, err\n}\n"

	// What a removal of that guard is called. The base path keys a package-level
	// refusal under the file's one bucket, so the literal's removal is named there;
	// the ledger keys it under the DECLARATION that holds it, so on the swept path
	// both forms are named `load`, which is where the reader has to go looking.
	cfgGoneAtLevel = "cfg.go:(package level)  if err != nil"
	cfgGoneAtFunc  = "cfg.go:load  if err != nil"
)

// wantOneRemoval is the one removal the push is expected to have, named.
func wantOneRemoval(t *testing.T, base, head, want string) {
	t.Helper()
	got := removedOf(judged(t, removalRepo(t, map[string]string{"cfg.go": base}, map[string]string{"cfg.go": head})))
	if len(got) != 1 || !strings.Contains(got[0], want) {
		t.Errorf("removed %q, want one naming %q", got, want)
	}
}

// wantNoRemoval is a push that removes nothing.
func wantNoRemoval(t *testing.T, base, head string) {
	t.Helper()
	if got := removedOf(judged(t, removalRepo(t, map[string]string{"cfg.go": base}, map[string]string{"cfg.go": head}))); len(got) != 0 {
		t.Errorf("removed %q, want nothing", got)
	}
}

// The repro, both ways round: the declaration changes shape and the guard does
// not. A function literal becomes a function, and a function becomes a literal.
func TestAGuardWhosePackageLevelDeclarationBecameAFunctionIsNotRemoved(t *testing.T) {
	t.Run("var f = func -> func f", func(t *testing.T) { wantNoRemoval(t, cfgLit, cfgFunc) })
	t.Run("func f -> var f = func", func(t *testing.T) { wantNoRemoval(t, cfgFunc, cfgLit) })
}

// And the other half, in the same shapes: what the head does NOT hold is refused,
// whichever side declared the guard how.
func TestAPackageLevelDeclarationChangingShapeAnswersNothingElse(t *testing.T) {
	for _, tc := range []struct{ name, base, head, want string }{
		// The guard is gone and so is the literal: a vanished declaration answers
		// its own refusals, never a refusal nothing in the head holds.
		{"the literal became a function without the guard", cfgLit, cfgFuncBare, cfgGoneAtLevel},
		{"the function became a literal without the guard", cfgFunc, cfgLitBare, cfgGoneAtFunc},
		// The declaration is still a literal, so nothing vanished: a guard deleted
		// at the package level is a removal, as it always was.
		{"the literal stays and loses the guard", cfgLit, cfgLitBare, cfgGoneAtLevel},
		// The declaration vanished and the head asks or answers something else:
		// identical token for token is the whole of the match.
		{"the new function answers something else", cfgLit, cfgFuncOtherBody, cfgGoneAtLevel},
		{"the new function asks something else", cfgLit, cfgFuncOtherCond, cfgGoneAtLevel},
	} {
		t.Run(tc.name, func(t *testing.T) { wantOneRemoval(t, tc.base, tc.head, tc.want) })
	}
}

// Two literals, one file, one bucket: the one that became a function keeps its
// guard and the one that stayed loses its own. Exactly one removal, and it is the
// deleted guard's — a bucket per file must not let one declaration answer for
// another.
func TestOneDeclarationDoesNotAnswerForAnotherAtTheSamePackageLevel(t *testing.T) {
	const (
		size     = "\nvar size = func(n int) (int, error) {\n\tif n < 0 {\n\t\treturn 0, errors.New(\"size\")\n\t}\n\treturn n, nil\n}\n"
		sizeBare = "\nvar size = func(n int) (int, error) {\n\treturn n, nil\n}\n"
	)
	got := removedOf(judged(t, removalRepo(t,
		map[string]string{"cfg.go": cfgLit + size},
		map[string]string{"cfg.go": cfgFunc + sizeBare})))
	if len(got) != 1 || !strings.Contains(got[0], "cfg.go:(package level)  if n < 0") {
		t.Errorf("removed %q, want one naming the guard that was deleted", got)
	}
}

// A guard inside a function literal that is no package-level declaration's value
// has no owner to vanish: it is the package level's, and deleting it is a removal.
// (`var _ = func…` declares no name; the guards of an init-time call chain sit in
// no declaration a later head can be said to have kept.)
func TestAGuardInAnUnnamedPackageLevelLiteralIsStillRefusedWhenDeleted(t *testing.T) {
	const (
		blank     = cfgTop + "var _ = func(k string) (string, error) {\n\tv, err := ask(k)\n\tif err != nil {\n\t\treturn \"\", errors.New(\"load \" + k)\n\t}\n\treturn v, nil\n}\n"
		blankBare = cfgTop + "var _ = func(k string) (string, error) {\n\tv, _ := ask(k)\n\treturn v, nil\n}\n"
	)
	wantOneRemoval(t, blank, blankBare, cfgGoneAtLevel)
	// A guard that STAYS at the package level needs none of this: the bucket holds
	// it on both sides and the plain match answers it, whichever declaration it
	// sits in. Owners decide only what a VANISHED declaration can be answered by.
	wantNoRemoval(t, cfgLit, blank)
}

// The other half of the same hole, and the one the offload push actually hit: the
// branch SWEPT the guard inside `var load = func…`, so the ledger holds it at
// cfg.go:(package level), and then committed it as `func load…`. The base never
// had the guard at all, so the base-against-head comparator above has nothing to
// say; the refusal came from the ledger (sweptRemovals), where a guard the head
// holds under another key must pass a call check. The package-level bucket calls
// nothing, so that check can never pass — a guard that left it for a function of
// its own name was refused whatever any sweep held. guardsOf now keys a guard
// held by a NAMED package-level value under that declaration, so the literal and
// the function are ONE key: there is no other key to judge, and no rule that
// judges one has to be lifted.
//
// What a sweep holds still decides, and every rule still reads what it read,
// which is why the shapes below are refused.

// cfgSwept is a branch that wrote load's guard in a package-level literal, swept
// it, and then committed head in its place. sweepHead files the full clean sweep
// of head's own bytes.
func cfgSwept(t *testing.T, head string, sweepHead bool) string {
	t.Helper()
	return cfgSweptFrom(t, cfgLit, head, sweepHead)
}

// cfgSweptFrom is the same with the swept bytes named: the declaration the sweep
// knew is not always the literal.
func cfgSweptFrom(t *testing.T, swept, head string, sweepHead bool) string {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{"cfg.go": swept})
	ciSweep(t, work, "cfg.go", swept)
	ciClean(t, "cfg.go", swept)
	ciCommit(t, work, "cfg.go", head)
	if sweepHead {
		ciClean(t, "cfg.go", head)
	}
	return work
}

// The repro of the push that was refused: the guard is swept where the literal
// declared it, the head declares it as a function, and a sweep of the head's bytes
// holds it. Nothing was removed and the gate says so.
func TestASweptGuardWhosePackageLevelDeclarationBecameAFunctionPassesTheGate(t *testing.T) {
	work := cfgSwept(t, cfgFunc, true)
	ciWant(t, judged(t, work))
	if code, _, why := hookOn(t, work, "gitpush -u origin feature"); code != 0 || strings.Contains(why, "refusal removed") {
		t.Errorf("a declaration that only changed shape is refused (exit %d):\n%s", code, why)
	}
}

// And the half that must stay refused. Each of these is the same move with one
// thing missing, so none of them may ride on the rule that answers the move.
func TestTheSweptPathStillRefusesWhatNoSweepOfTheHeadAnswers(t *testing.T) {
	for _, tc := range []struct {
		name, head string
		sweepHead  bool
		want       string
	}{
		// The declaration is still the literal, so nothing vanished and nothing
		// moved: a guard deleted from it is a removal, swept or not.
		{"the literal stays and loses the guard", cfgLitBare, true, cfgGoneAtFunc},
		// The declaration vanished and what the head holds is not the same guard.
		{"the new function answers something else", cfgFuncOtherBody, true, cfgGoneAtFunc},
		{"the new function asks something else", cfgFuncOtherCond, true, cfgGoneAtFunc},
		// The declaration vanished with the guard: there is no second form of it.
		{"the declaration is gone with the guard", cfgFuncBare, true, cfgGoneAtFunc},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := cfgSwept(t, tc.head, tc.sweepHead)
			if code, _, why := hookOn(t, work, "MUTSWEEP_SKIP=1 gitpush -u origin feature"); code != 2 || !strings.Contains(why, "refusal removed  "+tc.want) {
				t.Errorf("exit %d, want 2 naming %q:\n%s", code, tc.want, why)
			}
		})
	}
}

// The control for the row that table no longer has, and the measurement that
// settles what an unswept head is owed. An unswept guard is refused either way --
// nothing is let through -- but by WHICH check matters: a guard that stayed in
// its declaration is a COVERAGE matter, answered by sweeping the line, and never
// a removal. Both halves below are an unswept head whose guard never left: in one
// the declaration did not change at all, in the other it only changed shape. The
// gate must say the same thing of both, or it would be calling of the shape change
// a DELETION it calls of no other untouched guard -- which is the defect itself.
func TestAnUnsweptHeadIsACoverageMatterNotARemoval(t *testing.T) {
	for _, tc := range []struct{ name, swept, head string }{
		{"the declaration did not change", cfgFunc, cfgFunc + "\nvar unrelated = 1\n"},
		{"the declaration only changed shape", cfgLit, cfgFunc},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := cfgSweptFrom(t, tc.swept, tc.head, false)
			code, _, why := hookOn(t, work, "gitpush -u origin feature")
			if code != 2 || strings.Contains(why, "refusal removed") {
				t.Errorf("want the coverage refusal and no removal (exit %d):\n%s", code, why)
			}
			if !strings.Contains(why, "never swept as committed") {
				t.Errorf("the unswept guard is not named:\n%s", why)
			}
		})
	}
}

// One bucket per file must not let the declaration that changed shape answer for
// the one that lost its guard, on the swept path either.
func TestOnTheSweptPathOneDeclarationDoesNotAnswerForAnother(t *testing.T) {
	const (
		size     = "\nvar size = func(n int) (int, error) {\n\tif n < 0 {\n\t\treturn 0, errors.New(\"size\")\n\t}\n\treturn n, nil\n}\n"
		sizeBare = "\nvar size = func(n int) (int, error) {\n\treturn n, nil\n}\n"
	)
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{"cfg.go": cfgLit + size})
	ciSweep(t, work, "cfg.go", cfgLit+size)
	ciClean(t, "cfg.go", cfgLit+size)
	head := cfgFunc + sizeBare
	ciCommit(t, work, "cfg.go", head)
	ciClean(t, "cfg.go", head)
	code, _, why := hookOn(t, work, "MUTSWEEP_SKIP=1 gitpush -u origin feature")
	if code != 2 || !strings.Contains(why, "refusal removed  cfg.go:size  if n < 0") {
		t.Errorf("exit %d, want 2 naming the deleted guard:\n%s", code, why)
	}
	if strings.Contains(why, "if err != nil") {
		t.Errorf("the declaration that only changed shape is refused too:\n%s", why)
	}
}
