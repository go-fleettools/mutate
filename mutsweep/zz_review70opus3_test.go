package main

import "testing"

const (
	rngTail = rngSig + rngLoop + "\tpanic(\"halting\")\n}\n"
	// rndrWord returns before it calls the helper: the call can never run. Guard at line 15.
	rngDeadCall = rngHead + "func rndrWord() uint64 {\n\tv, _ := read_rndr()\n\treturn v\n\treturn retryRNDR(read_rndr)\n}\n\n" + rngTail
	// rndrWord calls a LOCAL closure named like the helper. Guard at line 13.
	rngShadow = rngHead + "func rndrWord() uint64 {\n\tretryRNDR := func(r func() (uint64, bool)) uint64 { v, _ := r(); return v }\n\treturn retryRNDR(read_rndr)\n}\n\n" + rngTail
	// rndrWord renamed AND edited (follow cannot tie it); helper uncalled. Guard at line 14.
	rngRenamed = rngHead + "func rndrWordV2() uint64 {\n\tv, _ := read_rndr()\n\treturn v\n}\n\n" + rngTail
)

// W1, ledger path: a call after `return` is counted as a call that can run.
func TestReview70Opus3DeadCallAnswersARemovedGuard(t *testing.T) {
	work := rngRepo(t, rngDeadCall)
	rngOnly(t, rngDeadCall, []int{15})
	if got := removedOf(judged(t, work)); len(got) == 0 {
		t.Errorf("a helper rndrWord can never reach answered its deleted guard: removed %q", got)
	}
}

// Control for W1 and W4: without the helper's sweep both pushes are refused, so it
// is the sweep of an unreachable/uncalled helper that lets them through.
func TestReview70Opus3Control(t *testing.T) {
	for name, head := range map[string]string{"dead": rngDeadCall, "renamed": rngRenamed,
		"renamed, no helper": rngHead + "func rndrWordV2() uint64 {\n\tv, _ := read_rndr()\n\treturn v\n}\n"} {
		if got := removedOf(judged(t, rngRepo(t, head))); len(got) == 0 {
			t.Errorf("%s: control not refused", name)
		}
	}
}

// W5: renamed+edited caller, uncalled helper, NO sweep at all: the hook itself.
func TestReview70Opus3RenamedNoSweepHook(t *testing.T) {
	work := rngRepo(t, rngRenamed)
	if code, _, why := hookOn(t, work, "MUTSWEEP_SKIP=1 gitpush -u origin feature"); code != 2 {
		t.Errorf("no sweep, uncalled helper, renamed caller: exit %d\n%s", code, why)
	}
}

// W2, ledger path: a shadowing local closure is NOT the helper (calls.go resolves by type).
func TestReview70Opus3ShadowLedger(t *testing.T) {
	work := rngRepo(t, rngShadow)
	rngOnly(t, rngShadow, []int{13})
	if got := removedOf(judged(t, work)); len(got) == 0 {
		t.Errorf("ledger: shadowed helper answered: removed %q", got)
	}
}

// W3, base path: same shadow, guard in the BASE, no sweep at all.
func TestReview70Opus3ShadowBasePath(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	for name, head := range map[string]string{"shadow": rngShadow, "dead call": rngDeadCall} {
		v := judged(t, removalRepo(t, map[string]string{"rng.go": rngInline}, map[string]string{"rng.go": head}))
		if got := removedOf(v); len(got) != 1 || got[0] != rngGone {
			t.Errorf("base path, %s: removed %q, want [%q]", name, got, rngGone)
		}
	}
}

// W4, ledger path: the function that lost the guard is renamed and edited; an
// uncalled helper holding a swept copy answers for it (ledger.go:1353 len(from)>0).
func TestReview70Opus3RenamedCallerUncalledHelper(t *testing.T) {
	work := rngRepo(t, rngRenamed)
	rngOnly(t, rngRenamed, []int{14})
	if got := removedOf(judged(t, work)); len(got) == 0 {
		t.Errorf("an uncalled helper answered for a renamed function's guard: removed %q", got)
	}
}
