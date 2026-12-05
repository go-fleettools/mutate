package main

import "testing"

// Every operand of the fast-forward guard matters: with the control returning a
// base, each one alone turns it into "". One test per operand, and the one that
// reaches dests[0] with no destination last: a guard removed must fail an
// assertion here, not crash a later test (the file sorts first on purpose).
func ffWork(t *testing.T) string {
	t.Helper()
	work, _ := orphanDeleted(t)
	if got := fastForwardBase(work, []string{"origin/ob"}, "", "origin ob"); got == "" {
		t.Fatal("control: the push is a fast-forward of origin/ob")
	}
	return work
}

func TestAAFastForwardBaseNeedsReadableWords(t *testing.T) {
	if got := fastForwardBase(ffWork(t), []string{"origin/ob"}, "bad", "origin ob"); got != "" {
		t.Errorf("unreadable words: base %q, want none", got)
	}
}

func TestAAFastForwardBaseNeedsASourceOfHEAD(t *testing.T) {
	if got := fastForwardBase(ffWork(t), []string{"origin/ob"}, "", "origin main:ob"); got != "" {
		t.Errorf("a source that is not HEAD: base %q, want none", got)
	}
}

func TestAAFastForwardBaseNeedsOneDestination(t *testing.T) {
	work := ffWork(t)
	if got := fastForwardBase(work, []string{"origin/ob", "origin/main"}, "", "origin ob"); got != "" {
		t.Errorf("two destinations: base %q, want none", got)
	}
	if got := fastForwardBase(work, nil, "", "origin ob"); got != "" {
		t.Errorf("no destination: base %q, want none", got)
	}
}
