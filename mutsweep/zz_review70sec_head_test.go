package main

import (
	"strings"
	"testing"
)

// Security review of #70 at 147d089: what only its new text can be asked.

// F2, the part #70 adds. The rule that lets a guard nothing calls answer is
// main's (invariant 4 of #57); #70 is what tells the pusher that the refusal
// "MOVED" and hands over the one command that makes the deletion pass.
func TestReview70ADeletedRefusalIsNotSaidToHaveMoved(t *testing.T) {
	work := removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{"rng.go": r70Inline})
	ciSweep(t, work, "rng.go", r70Inline)
	ciClean(t, "rng.go", r70Inline)
	ciCommit(t, work, "rng.go", r70Dead)
	code, _, why := hookOn(t, work, "gitpush -u origin feature")
	if code != 2 {
		t.Fatalf("exit %d:\n%s", code, why)
	}
	for _, said := range []string{"A refusal that MOVED", "mutsweep -dir . -only rng.go:14"} {
		if strings.Contains(why, said) {
			t.Errorf("rndrWord does not call retryRNDR, yet the refusal says %q:\n%s", said, why)
		}
	}
}

// F3. The command the refusal tells the reader to run is built from a path of the
// pushed tree, unquoted. A directory of that tree is then shell text.
func TestReview70TheSweepCommandDoesNotCarryShellTextOfAPath(t *testing.T) {
	const dir = "a;touch PWNED;b"
	work := removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{dir + "/rng.go": r70Inline})
	ciSweep(t, work, dir+"/rng.go", r70Inline)
	ciClean(t, dir+"/rng.go", r70Inline)
	ciCommit(t, work, dir+"/rng.go", r70Dead)
	code, _, why := hookOn(t, work, "gitpush -u origin feature")
	if code != 2 {
		t.Fatalf("exit %d:\n%s", code, why)
	}
	if !strings.Contains(why, "mutsweep -dir") {
		t.Fatalf("no sweep command printed, nothing asked:\n%s", why)
	}
	if strings.Contains(why, "mutsweep -dir "+dir+" -only") {
		t.Errorf("the command to run holds the directory name as shell text:\n%s", why)
	}
}
