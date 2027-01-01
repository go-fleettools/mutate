package main

import (
	"slices"
	"strings"
	"testing"
)

// #119, the review of 0790875: a gained guard answers a lost one only when it holds
// the same condition, in the same function, doing what the lost one did (the rule of
// the base path, sameBody); every pairing of a chain of commits holds to the same.

const (
	cbNoGuard = "package g\n\nfunc Run(f func() error, x int) error {\n\terr := f()\n\t_ = err\n\treturn nil\n}\n"
	cbNewBody = "package g\n\nimport \"errors\"\n\nfunc Run(f func() error, x int) error {\n\terr := f()\n\t_ = err\n\tif x < 0 {\n\t\treturn errors.New(\"neg\")\n\t}\n\treturn nil\n}\n"
	cbHelper  = "package g\n\nfunc Run(f func() error, x int) error {\n\terr := f()\n\t_ = err\n\treturn check(x)\n}\n\nfunc check(x int) error {\n\tif x < 0 {\n\t\treturn nil\n\t}\n\treturn nil\n}\n"
	cbZ1      = "package g\n\nfunc Z(y int) error {\n\tif y > 3 {\n\t\treturn nil\n\t}\n\treturn nil\n}\n"
	cbZ2      = "package g\n\nimport \"errors\"\n\nfunc Z(y int) error {\n\tif y > 3 {\n\t\treturn errors.New(\"big\")\n\t}\n\treturn nil\n}\n"
	cbZC1     = "package g\n\nfunc Z(g func() error) error {\n\terr := g()\n\tif err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n"
	cbZC2     = "package g\n\nimport \"errors\"\n\nfunc Z(g func() error) error {\n\terr := g()\n\tif err != nil {\n\t\treturn errors.New(\"z\")\n\t}\n\treturn nil\n}\n"
	cbRetErr  = "package g\n\nfunc Run(f func() error, x int) error {\n\terr := f()\n\tif err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n"
	cbLogged  = "package g\n\nfunc Run(f func() error, x int) error {\n\terr := f()\n\tif err != nil {\n\t\tprintln(\"f failed\")\n\t\treturn err\n\t}\n\treturn nil\n}\n"
	cbSwallow = "package g\n\nfunc Run(f func() error, x int) error {\n\terr := f()\n\tif err != nil {\n\t\tprintln(\"f failed\")\n\t\treturn nil\n\t}\n\treturn nil\n}\n"
	cbNoRet   = "package g\n\nfunc Run(f func() error, x int) error {\n\terr := f()\n\tif err != nil {\n\t\tprintln(\"f failed\")\n\t}\n\treturn nil\n}\n"
	cbOtherFn = "package g\n\nfunc Run(f func() error, x int) error {\n\t_ = f()\n\treturn other(x)\n}\n\nfunc other(x int) error {\n\terr := probe(x)\n\tif err != nil {\n\t\treturn nil\n\t}\n\treturn nil\n}\n\nfunc probe(int) error { return nil }\n"
)

// cbPush commits each step on a fresh repo, sweeping every file that holds a refusal
// and recording a clean sweep of it, then judges the push and runs the hook.
func cbPush(t *testing.T, steps ...map[string]string) (removed []string, code int) {
	t.Helper()
	return cbSay(t, cbRepo(t, steps...))
}

// cbRepo is the repo cbPush judges.
func cbRepo(t *testing.T, steps ...map[string]string) string {
	t.Helper()
	work := ciRepo(t)
	for _, files := range steps {
		last := ""
		for _, name := range slices.Sorted(mapKeys(files)) {
			ciPut(t, work, name, files[name])
			last = name
		}
		ciCommit(t, work, last, files[last])
		for name, src := range files {
			if strings.Contains(src, "\tif ") {
				ciSweep(t, work, name, src)
				ciClean(t, name, src)
			}
		}
	}
	return work
}

func cbSay(t *testing.T, work string) ([]string, int) {
	t.Helper()
	v := judged(t, work)
	code, _, _ := hookOn(t, work, "gitpush")
	return removedOf(v), code
}

func mapKeys(m map[string]string) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

func cbRefused(t *testing.T, removed []string, code int, want string) {
	t.Helper()
	if code != 2 || !slices.ContainsFunc(removed, func(r string) bool { return strings.Contains(r, want) }) {
		t.Fatalf("removed=%q hook-exit=%d, want a refusal naming %q (exit 2)", removed, code, want)
	}
}

// A -> C -> D in one function: the guard of the first commit is replaced by another
// condition (same body), which a third commit gives another body. The chain is not
// one refusal the last commit answers: its body changed.
func TestAChainOfSameBodyThenSameConditionOtherBodyIsAnEdit(t *testing.T) {
	removed, code := cbPush(t, map[string]string{"n.go": sbOne}, map[string]string{"n.go": sbOther}, map[string]string{"n.go": cbNewBody})
	cbRefused(t, removed, code, "n.go:Run")
}

// The same, the last commit moving the guard of C into a helper that returns it.
func TestAChainOfSameBodyThenAHelperIsRefused(t *testing.T) {
	removed, code := cbPush(t, map[string]string{"n.go": sbOne}, map[string]string{"n.go": sbOther}, map[string]string{"n.go": cbHelper})
	cbRefused(t, removed, code, "n.go:Run")
}

// Another file, answered by the same BODY in another function of the push.
func TestAChainAcrossFilesByBodyIsRefused(t *testing.T) {
	removed, code := cbPush(t, map[string]string{"n.go": sbOne},
		map[string]string{"n.go": cbNoGuard, "z.go": cbZ1},
		map[string]string{"z.go": cbZ2})
	cbRefused(t, removed, code, "n.go:Run")
}

// Another file, the same condition TEXT about another value.
func TestAChainAcrossFilesByConditionIsRefused(t *testing.T) {
	removed, code := cbPush(t, map[string]string{"n.go": sbOne},
		map[string]string{"n.go": cbNoGuard, "z.go": cbZC1},
		map[string]string{"z.go": cbZC2})
	cbRefused(t, removed, code, "n.go:Run")
}

// A -> A' -> nothing in one function: the second commit keeps the condition and the
// returns of the first (sameReturns) around a new statement, the third drops it. The
// copy of the first commit is taken over by the second: the ledger finds ONE
// refusal gone, not two copies of it (the verdict prints a removal once per text,
// which would hide the second; the ledger is asked directly).
func TestAChainOfTheSameReturnsIsOneRemoval(t *testing.T) {
	work := cbRepo(t, map[string]string{"n.go": cbRetErr}, map[string]string{"n.go": cbLogged}, map[string]string{"n.go": cbNoGuard})
	root, base, err := hookBaseOf(work, "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := sweptRemovals(root, base, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].String() != "n.go:Run  if err != nil"+huNotCaught {
		t.Fatalf("ledger removals = %v, want the one refusal the chain ends in", got)
	}
	removed, code := cbSay(t, work)
	cbRefused(t, removed, code, "n.go:Run")
}

// A guard of the same condition whose body now swallows the error it returned.
func TestAGuardOfTheSameConditionThatSwallowsWhatItReturnedIsRefused(t *testing.T) {
	removed, code := cbPush(t, map[string]string{"n.go": cbRetErr}, map[string]string{"n.go": cbSwallow})
	cbRefused(t, removed, code, "n.go:Run")
}

// The base path judges that very edit the same way (the two agree).
func TestTheBasePathAndTheLedgerJudgeASwallowedErrorAlike(t *testing.T) {
	work := removalRepo(t, map[string]string{"n.go": cbRetErr}, map[string]string{"n.go": cbSwallow})
	ciSweep(t, work, "n.go", cbSwallow)
	ciClean(t, "n.go", cbSwallow)
	removed, code := cbSay(t, work)
	cbRefused(t, removed, code, "n.go:Run")
}

// A guard of the same condition that lost its return altogether.
func TestAGuardOfTheSameConditionThatLostItsReturnIsRefused(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", cbRetErr)
	ciSweep(t, work, "n.go", cbRetErr)
	ciCommit(t, work, "n.go", cbNoRet)
	ciClean(t, "n.go", cbNoRet)
	removed, code := cbSay(t, work)
	cbRefused(t, removed, code, "n.go:Run")
}

// The same condition text about another value, in a callee, returning another value.
func TestTheSameConditionTextInACalleeDoesNotAnswerForTheGuardOfItsCaller(t *testing.T) {
	removed, code := cbPush(t, map[string]string{"n.go": cbRetErr}, map[string]string{"n.go": cbOtherFn})
	cbRefused(t, removed, code, "n.go:Run")
}
