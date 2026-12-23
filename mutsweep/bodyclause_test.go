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
