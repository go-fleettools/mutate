package main

import "testing"

// The kept-guard rule (bodyedit.go) holds a `case` or `default` clause as it holds an
// `if`: a clause that keeps its condition, loses its unconditional return and gains
// inserted conditions is refused unless a sweep of the head's bytes holds each by an
// assertion. Before, the lookups matched `if` statements only: the clause was never
// found and the removal was dropped unjudged.
const (
	bcCaseBase = "package g\n\nfunc F(a, b int) int {\n\tswitch {\n\tcase a < 0:\n\t\treturn 1\n\t}\n\treturn b\n}\n"
	// The clause (line 5) keeps its condition and its return becomes a conditional one (line 6).
	bcCaseHead = "package g\n\nfunc F(a, b int) int {\n\tswitch {\n\tcase a < 0:\n\t\tif b > 0 {\n\t\t\treturn 1\n\t\t}\n\t}\n\treturn b\n}\n"
	// The same edit with the clause's condition edited in place: the clause is gone.
	bcCaseEdited = "package g\n\nfunc F(a, b int) int {\n\tswitch {\n\tcase a < 1:\n\t\tif b > 0 {\n\t\t\treturn 1\n\t\t}\n\t}\n\treturn b\n}\n"
	// Two clauses of F ask the same thing.
	bcCaseTwice = "package g\n\nfunc F(a, b int) int {\n\tswitch {\n\tcase a < 0:\n\t\tif b > 0 {\n\t\t\treturn 1\n\t\t}\n\t}\n\tswitch {\n\tcase a < 0:\n\t\tif b > 1 {\n\t\t\treturn 1\n\t\t}\n\t}\n\treturn b\n}\n"

	bcDefaultBase = "package g\n\nfunc F(a, b int) int {\n\tswitch {\n\tcase a > 5:\n\t\tb++\n\tdefault:\n\t\treturn 1\n\t}\n\treturn b\n}\n"
	// The default (line 7) keeps its condition and gains one (line 8).
	bcDefaultHead = "package g\n\nfunc F(a, b int) int {\n\tswitch {\n\tcase a > 5:\n\t\tb++\n\tdefault:\n\t\tif b > 0 {\n\t\t\treturn 1\n\t\t}\n\t}\n\treturn b\n}\n"

	// A clause that keeps its return and gains a condition: edited in place (finding 2).
	bcCaseInPlace = "package g\n\nfunc F(a, b int) int {\n\tswitch {\n\tcase a < 0:\n\t\tif b > 0 {\n\t\t\treturn 2\n\t\t}\n\t\treturn 1\n\t}\n\treturn b\n}\n"
)

func TestAClauseKeptWithAnInsertedConditionIsRefusedUnlessHeldByAssertion(t *testing.T) {
	for name, tc := range map[string]struct {
		base, head, clause, cond string
		was                      int
		lines                    []int
	}{
		"case":    {bcCaseBase, bcCaseHead, "case", "a < 0", 5, []int{6}},
		"default": {bcDefaultBase, bcDefaultHead, "default", "!(a > 5)", 7, []int{8}},
	} {
		t.Run(name, func(t *testing.T) {
			work := beRepo(t, tc.base, tc.head)
			v := &verdictOf{root: work}
			_, base, err := hookBaseOf(work, "")
			if err != nil {
				t.Fatal(err)
			}
			kept := removal{file: "f.go", fn: "F", cond: tc.cond, clause: tc.clause, changed: true, edit: editSite{was: tc.was, kept: true}}
			if keptGuardHeld(v, base, false, kept) {
				t.Fatal("no sweep of the inserted condition, yet dropped")
			}
			// Caught by PANIC or survived: not held.
			beSweep(t, tc.head, tc.lines, entry{Line: tc.lines[0], Verdict: caughtByPanic})
			if keptGuardHeld(v, base, false, kept) {
				t.Error("an inserted condition caught by PANIC, yet dropped")
			}
			// The rule below keptGuardHeld's first guard, unchanged and pinned. Since
			// #119 answered() marks no removal kept, so no production call gets here.
			beSweep(t, tc.head, tc.lines)
			if !keptGuardHeld(v, base, false, kept) {
				t.Error("an inserted condition held by an assertion is refused")
			}
		})
	}
}

func TestAClauseWhoseConditionWasEditedInPlaceIsStillJudgedBySweep(t *testing.T) {
	work := beRepo(t, bcCaseBase, bcCaseEdited)
	v := &verdictOf{root: work}
	_, base, err := hookBaseOf(work, "")
	if err != nil {
		t.Fatal(err)
	}
	kept := removal{file: "f.go", fn: "F", cond: "a < 0", clause: "case", changed: true, edit: editSite{was: 5, kept: true}}
	if !keptGuardHeld(v, base, false, kept) {
		t.Error("the clause is gone from the head, yet refused here")
	}
}

func TestAKeptClauseTwoClausesShareStaysRefused(t *testing.T) {
	work := beRepo(t, bcCaseBase, bcCaseTwice)
	v := &verdictOf{root: work}
	_, base, err := hookBaseOf(work, "")
	if err != nil {
		t.Fatal(err)
	}
	kept := removal{file: "f.go", fn: "F", cond: "a < 0", clause: "case", changed: true, edit: editSite{was: 5, kept: true}}
	// Every inserted condition held, yet the clause cannot be told from the other.
	beSweep(t, bcCaseTwice, []int{6, 12})
	if keptGuardHeld(v, base, false, kept) {
		t.Error("an ambiguous clause, yet dropped")
	}
}

// A clause edited in place, return kept, condition inserted, is NOT answered by the
// sweep of the head: caseGuards takes a clause whose body has an `if` that can leave
// it for a branch, not a site (the asymmetry guards.go pins), so its line is never
// swept and bodyEditCaught stays false: refused, which is the safe side. Pinned so a
// change of that rule is seen here.
func TestAClauseEditedInPlaceStaysRefusedForItsLineIsNoSite(t *testing.T) {
	work := beRepo(t, bcCaseBase, bcCaseInPlace)
	v := &verdictOf{root: work}
	_, base, err := hookBaseOf(work, "")
	if err != nil {
		t.Fatal(err)
	}
	r := removal{file: "f.go", fn: "F", cond: "a < 0", clause: "case", changed: true, edit: editSite{was: 5, now: 5}}
	if bodyEditCaught(v, base, false, r) {
		t.Fatal("no sweep, yet answered")
	}
	beSweep(t, bcCaseInPlace, []int{5, 6})
	if bodyEditCaught(v, base, false, r) {
		t.Error("a clause that is no site of the head, yet answered")
	}
}

// A guard re-spelled in another form keeps its condition all the same (guards.go:
// `if C { R }` and `case C: R` are one refusal): the kept guard is looked for in the
// head in ANY form, and its body read in whichever form it has.
const (
	bcIfBase = beBase // if a < 0 { return 1 }, line 4
	// the `if` (line 4) kept, return conditional (line 5)
	bcIfKept = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tif b > 0 {\n\t\t\treturn 1\n\t\t}\n\t}\n\treturn b\n}\n"
	// default of bcDefaultBase re-spelled as an explicit case of the same condition
	bcDefaultAsCaseKept = "package g\n\nfunc F(a, b int) int {\n\tswitch {\n\tcase a > 5:\n\t\tb++\n\tcase !(a > 5):\n\t\tif b > 0 {\n\t\t\treturn 1\n\t\t}\n\t}\n\treturn b\n}\n"
	bcDefaultAsCase     = "package g\n\nfunc F(a, b int) int {\n\tswitch {\n\tcase a > 5:\n\t\tb++\n\tcase !(a > 5):\n\t\treturn 1\n\t}\n\treturn b\n}\n"
	// two clauses of one base line with one condition
	bcCaseSameLine = "package g\n\nfunc F(a, b int) int {\n\tswitch {\n\tcase a < 0: return 1; case a < 0: return 1\n\t}\n\treturn b\n}\n"
	// a head with an `if` and a clause of one condition
	bcMixedHead = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tif b > 0 {\n\t\t\treturn 1\n\t\t}\n\t}\n\tswitch {\n\tcase a < 0:\n\t\tif b > 1 {\n\t\t\treturn 1\n\t\t}\n\t}\n\treturn b\n}\n"
)

func TestAGuardRespelledInAnotherFormIsRefusedUnlessItsInsertedConditionIsHeld(t *testing.T) {
	for name, tc := range map[string]struct {
		base, head string
		r          removal
		line       int
	}{
		"clause to if":    {bcCaseBase, bcIfKept, removal{cond: "a < 0", clause: "case", edit: editSite{was: 5}}, 5},
		"if to clause":    {bcIfBase, bcCaseHead, removal{cond: "a < 0", edit: editSite{was: 4}}, 6},
		"default to case": {bcDefaultBase, bcDefaultAsCaseKept, removal{cond: "!(a > 5)", clause: "default", edit: editSite{was: 7}}, 8},
	} {
		t.Run(name, func(t *testing.T) {
			work := beRepo(t, tc.base, tc.head)
			v := &verdictOf{root: work}
			_, base, err := hookBaseOf(work, "")
			if err != nil {
				t.Fatal(err)
			}
			r := tc.r
			r.file, r.fn, r.changed, r.edit.kept = "f.go", "F", true, true
			if keptGuardHeld(v, base, false, r) {
				t.Fatal("no sweep, yet dropped")
			}
			beSweep(t, tc.head, []int{tc.line}, entry{Line: tc.line, Verdict: caughtByPanic})
			if keptGuardHeld(v, base, false, r) {
				t.Error("an inserted condition caught by PANIC, yet dropped")
			}
			beSweep(t, tc.head, []int{tc.line})
			if !keptGuardHeld(v, base, false, r) {
				t.Error("an inserted condition held by an assertion is refused")
			}
		})
	}
}

// Nothing inserted, in another form: the guard is the base's refusal re-spelled. Called
// directly with a kept removal, keptGuardHeld drops it as it always did; since #119
// answered() marks no removal kept, and the re-spelled guard is answered by the
// same-condition rule of answered(), its line a site the sweep judges. Both are pinned:
// the direct call, and the gate through judge() dropping the removal only once the
// head's guard is held.
func TestAGuardRespelledInAnotherFormWithNothingInsertedIsDropped(t *testing.T) {
	for name, tc := range map[string]struct {
		base, head string
		r          removal
		line       int // the head's guard
	}{
		"clause to if":    {bcCaseBase, bcIfBase, removal{cond: "a < 0", clause: "case", edit: editSite{was: 5}}, 4},
		"if to clause":    {bcIfBase, bcCaseBase, removal{cond: "a < 0", edit: editSite{was: 4}}, 5},
		"default to case": {bcDefaultBase, bcDefaultAsCase, removal{cond: "!(a > 5)", clause: "default", edit: editSite{was: 7}}, 7},
	} {
		t.Run(name, func(t *testing.T) {
			work := beRepo(t, tc.base, tc.head)
			_, base, err := hookBaseOf(work, "")
			if err != nil {
				t.Fatal(err)
			}
			r := tc.r
			r.file, r.fn, r.changed, r.edit.kept = "f.go", "F", true, true
			if !keptGuardHeld(&verdictOf{root: work}, base, false, r) {
				t.Error("nothing inserted, yet refused")
			}
			// Unswept, the gate does not pass it: the drop below is the sweep's doing.
			if v := judged(t, work); len(v.removed) == 0 && len(v.refused) == 0 {
				t.Errorf("a changed guard never swept, yet neither removed nor refused: %+v", v)
			}
			beSweep(t, tc.head, []int{tc.line})
			if v := judged(t, work); len(v.removed) != 0 {
				t.Errorf("the same refusal re-spelled and held, yet removed: %v", removedOf(v))
			}
		})
	}
}

func TestAKeptGuardTheBaseOrTheHeadCannotTellApartStaysRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		base, head string
		r          removal
		lines      []int
	}{
		"two clauses on one base line":                {bcCaseSameLine, bcCaseHead, removal{cond: "a < 0", clause: "case", edit: editSite{was: 5}}, []int{6}},
		"an if and a clause in the head, base an if":  {bcIfBase, bcMixedHead, removal{cond: "a < 0", edit: editSite{was: 4}}, []int{5, 11}},
		"an if and a clause in the head, base a case": {bcCaseBase, bcMixedHead, removal{cond: "a < 0", clause: "case", edit: editSite{was: 5}}, []int{5, 11}},
	} {
		t.Run(name, func(t *testing.T) {
			work := beRepo(t, tc.base, tc.head)
			_, base, err := hookBaseOf(work, "")
			if err != nil {
				t.Fatal(err)
			}
			r := tc.r
			r.file, r.fn, r.changed, r.edit.kept = "f.go", "F", true, true
			beSweep(t, tc.head, tc.lines)
			if keptGuardHeld(&verdictOf{root: work}, base, false, r) {
				t.Error("an ambiguous guard, yet dropped")
			}
		})
	}
}

// A guard the head cannot tell apart from another of the same condition ACROSS
// declarations (one line holds F's guard and G's) is not found in F alone, but the
// whole file is ambiguous at that line: the removal stays refused. The control puts
// the two on separate lines, where the guard is found and its inner gate, held by a
// PANIC only, is refused too.
func TestAKeptGuardAmbiguousAcrossDeclarationsInTheHeadStaysRefused(t *testing.T) {
	const base = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\treturn 1\n\t}\n\treturn b\n}\n"
	for name, tc := range map[string]struct {
		head  string
		lines []int
	}{
		"one line for both guards": {"package g\n\nfunc F(a, b int) int { if a < 0 { if b > 0 { return 1 } }; return b }; func G(a int) int { if a < 0 { a++ }; return a }\n", []int{3}},
		"separate lines":           {"package g\n\nfunc G(a int) int { if a < 0 { a++ }; return a }\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tif b > 0 {\n\t\t\treturn 1\n\t\t}\n\t}\n\treturn b\n}\n", []int{6}},
	} {
		t.Run(name, func(t *testing.T) {
			work := beRepo(t, base, tc.head)
			_, b, err := hookBaseOf(work, "")
			if err != nil {
				t.Fatal(err)
			}
			r := removal{file: "f.go", fn: "F", cond: "a < 0", changed: true, edit: editSite{was: 4, kept: true}}
			beSweep(t, tc.head, nil, entry{Line: tc.lines[0], Verdict: caughtByPanic})
			if keptGuardHeld(&verdictOf{root: work}, b, false, r) {
				t.Error("an ambiguous or unheld kept guard, yet dropped")
			}
		})
	}
}

// A condition inserted into a kept guard as a nested switch clause is an inserted
// condition like an `if`: judged through judge(), a PANIC-only sweep of it leaves the
// removal reported (or the clause refused). #119 flip (R3): a full by-value sweep no
// longer drops it either. The nested-case heads return b = 0 at a=-1, b=0, and
// ifDefault returns 2 at a=-1, b=1 (b++ then return b), where the base returned 1:
// the refusal narrowed, reported. In ifDefault the sibling `case b > 0: b++` is also
// a clause no assertion holds.
func TestAConditionInsertedAsASwitchClauseIsHeldByAssertionLikeAnIf(t *testing.T) {
	const (
		ifBase    = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\treturn 1\n\t}\n\treturn b\n}\n"
		caseBase  = "package g\n\nfunc F(a, b int) int {\n\tswitch {\n\tcase a < 0:\n\t\treturn 1\n\t}\n\treturn b\n}\n"
		ifCase    = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tswitch {\n\t\tcase b > 0:\n\t\t\treturn 1\n\t\t}\n\t}\n\treturn b\n}\n"
		caseCase  = "package g\n\nfunc F(a, b int) int {\n\tswitch {\n\tcase a < 0:\n\t\tswitch {\n\t\tcase b > 0:\n\t\t\treturn 1\n\t\t}\n\t}\n\treturn b\n}\n"
		ifDefault = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tswitch {\n\t\tcase b > 0:\n\t\t\tb++\n\t\tdefault:\n\t\t\treturn 1\n\t\t}\n\t}\n\treturn b\n}\n"
	)
	for name, tc := range map[string]struct {
		base, head string
		line       int
	}{
		"if to a nested case":    {ifBase, ifCase, 6},
		"case to a nested case":  {caseBase, caseCase, 7},
		"if to a nested default": {ifBase, ifDefault, 8},
	} {
		t.Run(name+", PANIC only", func(t *testing.T) {
			work := beRepo(t, tc.base, tc.head)
			beSweep(t, tc.head, nil, entry{Line: tc.line, Verdict: caughtByPanic})
			v := judged(t, work)
			if len(v.removed) == 0 && len(v.refused) == 0 {
				t.Errorf("a clause caught by PANIC only, yet nothing removed or refused: %+v", v)
			}
		})
		t.Run(name+", full sweep", func(t *testing.T) {
			work := beRepo(t, tc.base, tc.head)
			beSweep(t, tc.head, nil)
			v := judged(t, work)
			if len(v.removed) == 0 {
				t.Errorf("the refusal narrowed, yet nothing removed: %+v", v)
			}
		})
	}
}

// A clause the base had too is a condition of the kept guard like any other: the guard
// falls through in the head, so the removal stays refused (it used to be dropped on
// the ground that the base had it). #119 (R1/R3): the head simply dropped `return 1`;
// for a < 0 it now returns b where the base returned 1. A removed return with nothing
// in its place is a removal: refused with no sweep, a PANIC sweep or a full one.
func TestAClauseTheBaseHadIsRefusedLikeAnyOtherInAKeptGuard(t *testing.T) {
	const (
		base = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tswitch {\n\t\tcase b > 0:\n\t\t\tb++\n\t\t}\n\t\treturn 1\n\t}\n\treturn b\n}\n"
		head = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tswitch {\n\t\tcase b > 0:\n\t\t\tb++\n\t\t}\n\t}\n\treturn b\n}\n"
	)
	work := beRepo(t, base, head)
	_, b, err := hookBaseOf(work, "")
	if err != nil {
		t.Fatal(err)
	}
	r := removal{cond: "a < 0", file: "f.go", fn: "F", changed: true, edit: editSite{was: 4, kept: true}}
	if keptGuardHeld(&verdictOf{root: work}, b, false, r) {
		t.Error("the return removed, yet dropped")
	}
	beSweep(t, head, nil, entry{Line: 6, Verdict: caughtByPanic})
	if keptGuardHeld(&verdictOf{root: work}, b, false, r) {
		t.Error("a clause caught by PANIC only, yet dropped")
	}
	// A clause with no return is no site, so no sweep holds it: the intended
	// over-refusal of "every clause counts as an `if` does" (see the nested default).
	beSweep(t, head, []int{6})
	if keptGuardHeld(&verdictOf{root: work}, b, false, r) {
		t.Error("a clause no assertion can hold, yet dropped on a full sweep")
	}
}

// A clause gating the guard's way out is an inserted condition whatever its body: a
// goto, a flag, a tagged switch with an init statement, a labelled break or a panic
// leave nothing for an assertion to hold, and the removal stays reported on a full
// sweep, as it does for the same gate written as an `if`.
func TestAClauseWithoutAReturnInsertedIntoAKeptGuardKeepsTheRemoval(t *testing.T) {
	const ifBase = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\treturn 1\n\t}\n\treturn b\n}\n"
	for name, head := range map[string]string{
		"goto":                "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tswitch {\n\t\tcase b > 0:\n\t\t\tgoto out\n\t\tcase b <= 0:\n\t\t\treturn 1\n\t\t}\n\t}\n\treturn b\nout:\n\treturn 1\n}\n",
		"flag assignment":     "package g\n\nfunc F(a, b int) int {\n\tr := b\n\tif a < 0 {\n\t\tswitch {\n\t\tcase b > 0:\n\t\t\tr = 1\n\t\tcase b <= 0:\n\t\t\treturn 1\n\t\t}\n\t}\n\treturn r\n}\n",
		"tagged switch, init": "package g\n\nfunc F(a, b int) int {\n\tr := b\n\tif a < 0 {\n\t\tswitch x := b; x {\n\t\tcase 1:\n\t\t\tr = 1\n\t\tcase 2:\n\t\t\treturn 1\n\t\t}\n\t}\n\treturn r\n}\n",
		"labelled break":      "package g\n\nfunc F(a, b int) int {\n\tr := b\n\tif a < 0 {\n\tL:\n\t\tfor {\n\t\t\tswitch {\n\t\t\tcase b > 0:\n\t\t\t\tbreak L\n\t\t\tcase b <= 0:\n\t\t\t\treturn 1\n\t\t\t}\n\t\t\tr = 1\n\t\t\tbreak\n\t\t}\n\t}\n\treturn r\n}\n",
		"panic in the clause": "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tswitch {\n\t\tcase b > 0:\n\t\t\tpanic(\"x\")\n\t\tcase b <= 0:\n\t\t\treturn 1\n\t\t}\n\t}\n\treturn b\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			work := beRepo(t, ifBase, head)
			beSweep(t, head, nil)
			v := judged(t, work)
			if len(v.removed) == 0 {
				t.Errorf("a gate no assertion holds, yet the removal is dropped: %+v", v)
			}
		})
	}
}

// A condition inserted into a kept guard whose text the base body already spelled:
// which copy is the new one cannot be told, so every line with that text must be held
// by an assertion (bodyedit.go, insertedConds). #119 flip (R3): even every line held
// is no answer now. In each head the guard's `return b` moved under `b > 0` (or
// `b > 1`), so at a=-1, b=-5 the head returns 0 where the base returned b = -5:
// the refusal narrowed, and every case is reported.
const (
	dupIfBase     = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tif b > 0 {\n\t\t\tb++\n\t\t}\n\t\treturn b\n\t}\n\treturn 0\n}\n"
	dupIfHead     = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tif b > 0 {\n\t\t\tif b > 0 {\n\t\t\t\tb++\n\t\t\t}\n\t\t\treturn b\n\t\t}\n\t}\n\treturn 0\n}\n"
	dupClauseBase = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tswitch {\n\t\tcase b > 0:\n\t\t\treturn 2\n\t\t}\n\t\treturn b\n\t}\n\treturn 0\n}\n"
	dupClauseHead = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tswitch {\n\t\tcase b > 0:\n\t\t\tswitch {\n\t\t\tcase b > 0:\n\t\t\t\treturn 2\n\t\t\t}\n\t\t\treturn b\n\t\t}\n\t}\n\treturn 0\n}\n"
	newClauseHead = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tswitch {\n\t\tcase b > 1:\n\t\t\tswitch {\n\t\t\tcase b > 0:\n\t\t\t\treturn 2\n\t\t\t}\n\t\t\treturn b\n\t\t}\n\t}\n\treturn 0\n}\n"
)

func TestADuplicatedConditionTextInsertedIntoAKeptGuardIsHeldOnEveryCopy(t *testing.T) {
	for _, tc := range []struct {
		name, base, head string
		panicLine        int // 0: every line held by an assertion
		dropped          bool
	}{
		{"if form, outer copy unheld", dupIfBase, dupIfHead, 5, false},
		{"if form, inner copy unheld", dupIfBase, dupIfHead, 6, false},
		{"clause form, outer copy unheld", dupClauseBase, dupClauseHead, 6, false},
		{"clause form, inner copy unheld", dupClauseBase, dupClauseHead, 8, false},
		{"if form, every copy held", dupIfBase, dupIfHead, 0, false},
		{"clause form, every copy held", dupClauseBase, dupClauseHead, 0, false},
		{"clause form, new text, gate unheld", dupClauseBase, newClauseHead, 6, false},
		{"clause form, new text, every line held", dupClauseBase, newClauseHead, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := beRepo(t, tc.base, tc.head)
			var needed []entry
			if tc.panicLine != 0 {
				needed = append(needed, entry{Line: tc.panicLine, Verdict: caughtByPanic})
			}
			beSweep(t, tc.head, []int{4, 5, 6, 7, 8, 9}, needed...)
			v := judged(t, work)
			if got := len(v.removed) == 0; got != tc.dropped {
				t.Errorf("removal dropped = %v, want %v: %+v", got, tc.dropped, v)
			}
		})
	}
}
