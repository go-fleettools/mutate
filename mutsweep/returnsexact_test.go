package main

import (
	"slices"
	"testing"
)

// go-fleettools/mutate#119, review of 3f1d101 (F3-a..f): a guard of the same
// condition answers a lost one only when every return of its block is the return the
// lost one had, byte for byte (but for results a signature gained at the left, zero
// values). Each test below was a push the gate ACCEPTED, and must be refused now.
const (
	rxErr      = "package g\n\nfunc Run(f func() error, x int) error {\n\terr := f()\n\tif err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n"
	rxReassign = "package g\n\nfunc Run(f func() error, x int) error {\n\terr := f()\n\tif err != nil {\n\t\terr = nil\n\t\treturn err\n\t}\n\treturn nil\n}\n"
	rxEarly    = "package g\n\nfunc Run(f func() error, x int) error {\n\terr := f()\n\tif err != nil {\n\t\tif x >= 0 {\n\t\t\treturn nil\n\t\t}\n\t\treturn err\n\t}\n\treturn nil\n}\n"
	rxTwoRets  = "package g\n\nfunc Run(f func() error, x int) error {\n\terr := f()\n\tif err != nil {\n\t\tif x > 0 {\n\t\t\treturn nil\n\t\t}\n\t\treturn err\n\t}\n\treturn nil\n}\n"
	rxInner    = "package g\n\nfunc Run(f func() error, x int) error {\n\terr := f()\n\tif err != nil {\n\t\tif x > 0 {\n\t\t\treturn nil\n\t\t}\n\t}\n\treturn nil\n}\n"
	rxNilOnly  = "package g\n\nfunc Run(f func() error, x int) error {\n\terr := f()\n\tif err != nil {\n\t\treturn nil\n\t}\n\treturn nil\n}\n"
	rxLoop     = "package g\n\nfunc Run(f func() error, x int) error {\n\terr := f()\n\tif err != nil {\n\t\tfor range x {\n\t\t\treturn nil\n\t\t}\n\t\treturn err\n\t}\n\treturn nil\n}\n"
	rxDeny     = "package g\n\nfunc Code(x int) string {\n\tif x < 0 {\n\t\treturn \"deny\"\n\t}\n\treturn \"allow\"\n}\n"
	rxAllow    = "package g\n\nfunc Code(x int) string {\n\tif x < 0 {\n\t\treturn \"allow\"\n\t}\n\treturn \"allow\"\n}\n"
	rxWasBase  = "package g\n\nfunc Run(f, g func() error) error {\n\terr := f()\n\tif err != nil {\n\t\treturn nil\n\t}\n\terr = g()\n\t_ = err\n\treturn nil\n}\n"
	rxWasOne   = "package g\n\nfunc Run(f, g func() error) error {\n\terr := f()\n\tif err != nil {\n\t\treturn nil\n\t}\n\terr = g()\n\tif err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n"
	rxWasTwo   = "package g\n\nfunc Run(f, g func() error) error {\n\terr := f()\n\tif err != nil {\n\t\treturn nil\n\t}\n\terr = g()\n\tif err != nil {\n\t\treturn nil\n\t}\n\treturn nil\n}\n"
)

// What the hook says of a guard whose condition is still asked, by a body no sweep holds.
// rxChain files every guard as a survivor.
const (
	rxChanged    = "  (its returned value or error changed)" + huNotCaught
	rxErrChanged = "n.go:Run  if err != nil" + rxChanged
)

// rxChain commits each form in turn on a repo whose base is forms[0], sweeps every
// one of them, and returns the work tree and the ledger's verdict.
func rxChain(t *testing.T, forms ...string) (string, verdictOf) {
	t.Helper()
	work := ciRepo(t)
	for _, f := range forms {
		ciCommit(t, work, "n.go", f)
		ciSweep(t, work, "n.go", f)
	}
	ciClean(t, "n.go", forms[len(forms)-1])
	return work, judged(t, work)
}

// rxRefused wants the push refused and exactly want named (one per removal).
func rxRefused(t *testing.T, work string, v verdictOf, want ...string) {
	t.Helper()
	got := removedOf(v)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("removed %q, want %q", got, want)
	}
	if code, _, _ := hookOn(t, work, "gitpush"); code != 2 {
		t.Errorf("hook exit %d, want 2: the push is allowed", code)
	}
}

// F3-a: `err = nil; return err` carries the tokens of `return err`, not its value.
func TestAReturnedNameReassignedInTheBlockIsNotTheReturnItWas(t *testing.T) {
	work, v := rxChain(t, rxErr, rxReassign)
	rxRefused(t, work, v, rxErrChanged)
}

// F3-b: an early `return nil` added ahead of the kept `return err` is a path that
// no longer refuses.
func TestAnEarlyZeroReturnAddedToAGuardIsNotTheReturnItWas(t *testing.T) {
	work, v := rxChain(t, rxErr, rxEarly)
	rxRefused(t, work, v, rxErrChanged)
}

// F3-c: a guard that loses its refusing return and keeps a zero one refuses nothing.
func TestAGuardThatKeepsOnlyItsZeroReturnIsNotTheReturnItWas(t *testing.T) {
	work, v := rxChain(t, rxLoop, rxNilOnly)
	rxRefused(t, work, v, rxErrChanged)
}

// F3-f: an outer guard that lost `return err` is named with the inner one it lost
// it with; naming only the inner one let one trailer for it carry the outer loss.
func TestANestedLossNamesTheOuterGuardToo(t *testing.T) {
	work, v := rxChain(t, rxTwoRets, rxNilOnly)
	rxRefused(t, work, v, rxErrChanged, "n.go:Run  if x > 0"+huNotCaught)
	work, v = rxChain(t, rxTwoRets, rxInner)
	// The outer block no longer ends in a return: it is no guard, and is lost outright.
	rxRefused(t, work, v, "n.go:Run  if err != nil"+huNotCaught)
}

// F3-d: the base holding a weak copy of the condition in that function must not
// exempt the guard the branch added and swept from being judged.
func TestABaseCopyOfTheConditionDoesNotExemptASweptGuardRewrittenToIt(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"n.go": rxWasBase}, map[string]string{"h.go": "package g\n"})
	for _, f := range []string{rxWasOne, rxWasTwo} {
		ciCommit(t, work, "n.go", f)
		ciSweep(t, work, "n.go", f)
		ciClean(t, "n.go", f)
	}
	rxRefused(t, work, judged(t, work), rxErrChanged)
}

// F3-e: a returned string is part of the refusal: "deny" made "allow" is another one.
func TestAReturnedStringThatChangesIsNotTheReturnItWas(t *testing.T) {
	work, v := rxChain(t, rxDeny, rxAllow)
	rxRefused(t, work, v, "n.go:Code  if x < 0"+rxChanged)
}
