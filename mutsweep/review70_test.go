package main

import (
	"fmt"
	"strings"
	"testing"
)

// Adversarial review of #70 (head 147d089). Each test fails on that head.

// R1. The line the refusal names is the FIRST unswept copy of the condition in
// the helper, which may be a guard the helper already had before the push. The
// session runs the advised `-only` sweep of that line, the count of held copies
// reaches the count gained, and the push goes through while the copy that moved
// was never swept.
func TestReview70NamesTheGainedCopyNotAnOlderOne(t *testing.T) {
	const fast = "\tif val, ok := read(); ok {\n\t\treturn val\n\t}\n"
	// The helper exists in the first commit with a fast path of the same guard.
	helperBefore := rngSig + fast + "\treturn 0\n}\n"
	was := rngInline + "\n" + helperBefore
	// The head moves rndrWord's loop into it, after the fast path.
	head := rngHead + rngCaller + rngSig + fast + rngLoop + "\tpanic(\"halting\")\n}\n"
	old := strings.Count(head[:strings.Index(head, fast)], "\n") + 1
	moved := strings.Count(head[:strings.Index(head, "\tfor i")], "\n") + 2

	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{"rng.go": was})
	ciSweep(t, work, "rng.go", was)
	ciClean(t, "rng.go", was)
	ciCommit(t, work, "rng.go", head)

	got := removedOf(judged(t, work))
	if len(got) != 1 || !strings.Contains(got[0], fmt.Sprintf("line %d,", moved)) {
		t.Errorf("removed %q: want the moved copy (line %d) named, not the fast path that was already there (line %d)", got, moved, old)
	}
	// Follow the advice as printed: sweep the named line alone.
	rngOnly(t, head, []int{old})
	if got := removedOf(judged(t, work)); len(got) == 0 {
		t.Errorf("a sweep of the helper's pre-existing line %d answered the guard moved to line %d, which no sweep holds", old, moved)
	}
}

// R2. The base side and the swept side used to report the same removal once
// (judgeRemoved dedups with slices.Contains on the whole struct). The new
// unswept field makes the two values differ: the push is refused with the same
// guard twice, once as "its returned value or error changed" and once as "a
// guard of this condition is at ...", which contradict each other.
func TestReview70OneRemovalIsSaidOnce(t *testing.T) {
	two := rngHead + "func rndrWord() uint64 {\n\tif val, ok := read_rndr(); ok {\n\t\treturn val\n\t}\n" +
		"\tfor i := 0; i < rndrRetries; i++ {\n\t\tif val, ok := read_rndr(); ok {\n\t\t\treturn val\n\t\t}\n\t}\n\tpanic(\"RNDR failure\")\n}\n"
	// rndrWord keeps the condition with another value; an uncalled helper gains the old body.
	head := rngHead + "func rndrWord() uint64 {\n\tif val, ok := read_rndr(); ok {\n\t\treturn val + 1\n\t}\n\treturn 0\n}\n\n" +
		rngSig + rngLoop + "\tpanic(\"halting\")\n}\n"

	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"rng.go": rngInline}, map[string]string{"rng.go": two})
	ciSweep(t, work, "rng.go", two)
	ciClean(t, "rng.go", two)
	ciCommit(t, work, "rng.go", head)

	v := judged(t, work)
	seen := map[string]int{}
	for _, r := range v.removed {
		seen[r.file+":"+r.fn+" if "+r.cond]++
	}
	for k, n := range seen {
		if n > 1 {
			t.Errorf("%s is refused %d times: %q", k, n, removedOf(v))
		}
	}
}

// R3. The ledger reads no call (movedguard_test.go says so), and #70 now prints,
// for a guard DELETED from rndrWord, a command whose success lets the push
// through: sweep the line of a helper rndrWord does not call.
func TestReview70AnUncalledHelperSweptDoesNotAnswerADeletedGuard(t *testing.T) {
	work := rngRepo(t, rngUncalled)
	line := strings.Count(rngUncalled[:strings.Index(rngUncalled, "\tfor i")], "\n") + 2
	why := ""
	if _, _, w := hookOn(t, work, "MUTSWEEP_SKIP=1 gitpush -u origin feature"); true {
		why = w
	}
	// Contract of opus #3 and sec F2: an uncalled helper is never named.
	if strings.Contains(why, fmt.Sprintf("-only rng.go:%d", line)) {
		t.Fatalf("the refusal advises the sweep of line %d of a helper rndrWord does not call:\n%s", line, why)
	}
	rngOnly(t, rngUncalled, []int{line}) // a test of retryRNDR alone kills its mutants
	if code, _, why := hookOn(t, work, "gitpush -u origin feature"); code == 0 {
		t.Errorf("rndrWord no longer retries (it calls nothing), yet the advised sweep let the push through:\n%s", why)
	}
}
