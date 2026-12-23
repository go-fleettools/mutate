package main

import "testing"

// go-fleettools/mutate#119: a guard the head gained answers a lost swept guard
// only as an edit in place, under the SAME condition. A gained guard with the
// same body and another condition is another question, however the losses sort.
const (
	sbOne     = "package g\n\nfunc Run(f func() error, x int) error {\n\terr := f()\n\tif err != nil {\n\t\treturn nil\n\t}\n\treturn nil\n}\n"
	sbOther   = "package g\n\nfunc Run(f func() error, x int) error {\n\terr := f()\n\t_ = err\n\tif x < 0 {\n\t\treturn nil\n\t}\n\treturn nil\n}\n"
	sbTwo     = "package g\n\nfunc Run(f func() error, x int) error {\n\terr := f()\n\tif err != nil {\n\t\treturn nil\n\t}\n\tif x < 0 {\n\t\treturn nil\n\t}\n\treturn nil\n}\n"
	sbThird   = "package g\n\nfunc Run(f func() error, x int) error {\n\terr := f()\n\t_ = err\n\tif x > 100 {\n\t\treturn nil\n\t}\n\treturn nil\n}\n"
	sbInPlace = "package g\n\nfunc Run(f func() error, x int) error {\n\terr := f()\n\tprintln(x)\n\tif err != nil {\n\t\treturn nil\n\t}\n\treturn nil\n}\n"
)

func sbPushed(t *testing.T, was, head string) (string, verdictOf) {
	t.Helper()
	work := ciRepo(t)
	ciCommit(t, work, "n.go", was)
	ciSweep(t, work, "n.go", was)
	ciCommit(t, work, "n.go", head)
	ciSweep(t, work, "n.go", head)
	ciClean(t, "n.go", head)
	return work, judged(t, work)
}

func TestAGainedGuardOfAnotherConditionAndTheSameBodyDoesNotAnswerALostOne(t *testing.T) {
	work, v := sbPushed(t, sbOne, sbOther)
	ciWant(t, v, "n.go:Run  if err != nil")
	if code, _, _ := hookOn(t, work, "gitpush"); code == 0 {
		t.Errorf("the push that removed `if err != nil` for an unrelated guard of the same body is allowed")
	}
}

func TestCompetingLossesOfOneBodyAreNotAbsorbedBySortOrderByOneGainedGuard(t *testing.T) {
	work, v := sbPushed(t, sbTwo, sbThird)
	if got := removedOf(v); len(got) != 2 {
		t.Fatalf("removed %q, want both losses", got)
	}
	if code, _, _ := hookOn(t, work, "gitpush"); code == 0 {
		t.Errorf("the push that lost two guards for one of another condition is allowed")
	}
}

// The control: the head MOVES the swept guard (same condition, same body) down
// the same function. Guards are counted, not placed: nothing is reported.
func TestAGuardMovedWithinItsFunctionIsNotReported(t *testing.T) {
	_, v := sbPushed(t, sbOne, sbInPlace)
	ciWant(t, v)
}

// The same condition under another body is an edit in place of the guard, which
// the gate has always judged by the sweep of its new body (unchanged by #119,
// which only binds the CONDITION): it is not reported. Pinned so that a change of
// that rule is a decision, not a side effect.
func TestAGuardOfTheSameConditionWithAnotherBodyIsAnEditInPlaceAsBefore(t *testing.T) {
	changed := "package g\n\nfunc Run(f func() error, x int) error {\n\terr := f()\n\tprintln(x)\n\tif err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n"
	_, v := sbPushed(t, sbOne, changed)
	ciWant(t, v)
}
