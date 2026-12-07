package main

import (
	"strings"
	"testing"
)

// R4 reviewer probe (not pushed): the branch reset onto its base, then a
// checkout away and back, so HEAD's reflog ends on the checkout and the branch
// is merged into the base. Only the append of the checked-out branch's reflog
// reads the commit that held the swept guard.
func TestZZR4ResetToBaseAfterCheckoutAwayAndBack(t *testing.T) {
	work, root, base := cuHeld(t)
	gitIn(t, work, "reset", "-q", "--hard", base)
	gitIn(t, work, "checkout", "-q", "-b", "away")
	ciCommit(t, work, "z.go", "package g\n\nfunc Z() int { return 1 }\n")
	gitIn(t, work, "checkout", "-q", "feature")
	if h := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD")); h != base {
		t.Fatalf("HEAD %s base %s", h, base)
	}
	ciWant(t, rfJudge(root, base), "n.go:One  if with == nil")
}
