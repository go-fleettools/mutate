package main

import (
	"strings"
	"testing"
)

// Opus re-review of #70 (head 516bda0). Witnesses.

// O2-1. follow() rekeys a function renamed by an earlier commit of the push to
// its FIRST name in every state, head included (ledger.go:949-951). callsOf keys
// the graph by the head's REAL names (ledger.go:880), so graph.fns[g.fn] is nil
// for the renamed function and the call check is skipped (ledger.go:1306): a
// helper it never calls answers for the guard it lost, as R3 forbids.
func TestReview70Opus2ARenamedFunctionStillNeedsToCallTheHelper(t *testing.T) {
	renamed := strings.ReplaceAll(rngInline, "rndrWord", "rndrWordX")
	head := rngHead + "func rndrWordX() uint64 {\n\tv, _ := read_rndr()\n\treturn v\n}\n\n" + rngSig + rngLoop + "\tpanic(\"halting\")\n}\n"
	line := strings.Count(head[:strings.Index(head, "\tfor i")], "\n") + 2

	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{"rng.go": rngInline})
	ciSweep(t, work, "rng.go", rngInline)
	ciClean(t, "rng.go", rngInline)
	ciCommit(t, work, "rng.go", renamed) // a pure rename: follow() files it as rndrWord
	ciCommit(t, work, "rng.go", head)    // the loop leaves for a helper nothing calls

	// Control: refused before the helper is swept.
	if got := removedOf(judged(t, work)); len(got) == 0 {
		t.Fatalf("control: nothing refused before any sweep of the helper")
	}
	rngOnly(t, head, []int{line}) // a test of retryRNDR alone kills its mutants
	if got := removedOf(judged(t, work)); len(got) == 0 {
		t.Errorf("rndrWordX (renamed from rndrWord) calls nothing, yet a sweep of the uncalled helper's line %d answered its lost guard", line)
	}
}

// O2-2. An explicit instantiation is a call the graph does not read:
// calleeName returns "" for an *ast.IndexExpr (removed.go:203-211), so a guard
// moved into a GENERIC helper the function calls is never answered by its sweep.
func TestReview70Opus2AGenericHelperCalledWithItsTypeArgumentIsCalled(t *testing.T) {
	head := rngHead + "func rndrWord() uint64 {\n\treturn retryRNDR[uint64](read_rndr)\n}\n\n" +
		"func retryRNDR[T any](read func() (T, bool)) T {\n" + rngLoop + "\tpanic(\"halting\")\n}\n"
	line := strings.Count(head[:strings.Index(head, "\tfor i")], "\n") + 2
	work := rngRepo(t, head)
	rngOnly(t, head, []int{line})
	if got := removedOf(judged(t, work)); len(got) != 0 {
		t.Errorf("rndrWord calls retryRNDR[uint64], whose line %d is swept, yet: %q", line, got)
	}
}
