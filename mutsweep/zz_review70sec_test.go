package main

import (
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Security review of #70 at 147d089. This file uses nothing #70 added, so the
// same bytes run on main (b4e9651) as the control.

// r70Bulk is F and H of one file: F holds `inF` copies of one guard, H holds
// `inH` copies of the same guard.
func r70Bulk(inF, inH int) string {
	guard := "\tif x < 0 {\n\t\treturn errors.New(\"neg\")\n\t}\n"
	return "package g\n\nimport \"errors\"\n\nfunc F(x int) error {\n" + strings.Repeat(guard, inF) +
		"\t_ = errors.New\n\treturn nil\n}\n\nfunc H(x int) error {\n" + strings.Repeat(guard, inH) + "\treturn nil\n}\n"
}

// r70Judge is the heap allocations of one judgment of a push that swept n copies
// of a guard in F and then committed F without them, beside a helper that holds
// n/2 copies a sweep of the committed bytes holds. n/2 copies are answered by
// nothing: the push is refused, and the question is what the refusal costs.
func r70Judge(t *testing.T, n int) (mallocs uint64, took time.Duration) {
	t.Helper()
	was, head := r70Bulk(n, 0), r70Bulk(0, n/2)
	work := removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{"big.go": was})
	ciSweep(t, work, "big.go", was)
	ciClean(t, "big.go", was)
	ciCommit(t, work, "big.go", head)
	ciClean(t, "big.go", head)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	start := time.Now()
	v := judged(t, work)
	took = time.Since(start)
	runtime.ReadMemStats(&after)
	// The n/2 removals are one line: they are the same refusal of the same function.
	if len(v.removed) != 1 || len(v.unread) != 0 || len(v.failed) != 0 {
		t.Fatalf("n=%d: removed %q (unread %q, failed %q), want the one refusal of F", n, removedOf(v), v.unread, v.failed)
	}
	return after.Mallocs - before.Mallocs, took
}

// F1. The hook is killed, and so ALLOWS, at thirty seconds (ledger.go:548), and
// the README promises a push over a bound is UNREAD, "never left to the hook's
// timeout". The work of a judgment must therefore grow with the push, not with
// its square: twice the guards must not cost four times the record reads. Heap
// allocations are counted, not seconds, so the verdict holds on a loaded machine
// (every record read allocates; a git process allocates nothing here).
func TestReview70TwiceTheRemovedGuardsIsNotFourTimesTheRecordReads(t *testing.T) {
	small, _ := r70Judge(t, 200)
	large, took := r70Judge(t, 400)
	ratio := float64(large) / float64(small)
	t.Logf("allocations: %d for 200 removed guards, %d for 400 (x%.2f); the larger judgment took %v", small, large, ratio, took)
	if ratio > 3 {
		t.Errorf("twice the guards cost %.2f times the allocations: the judgment is quadratic in what the push holds, and nothing bounds it", ratio)
	}
}

// The same shape at a size a hostile push can hold in one file, timed. A wall
// time is NOT a verdict on a loaded machine; it is printed, never asserted.
func TestReview70PrintsWhatALargeJudgmentTakes(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	for _, n := range []int{400, 800} {
		m, took := r70Judge(t, n)
		t.Logf("n=%d: %d allocations, %v", n, m, took)
	}
}

// r70Spread is n functions F<i> and half as many H<j>; the F hold one guard each
// when inF, the H when not. One guard per function: no function is long.
func r70Spread(n int, inF bool) string {
	var b strings.Builder
	b.WriteString("package g\n\nimport \"errors\"\n\nvar _ = errors.New\n")
	one := func(name string, guarded bool) {
		b.WriteString("\nfunc " + name + "(x int) error {\n")
		if guarded {
			b.WriteString("\tif x < 0 {\n\t\treturn errors.New(\"neg\")\n\t}\n")
		}
		b.WriteString("\treturn nil\n}\n")
	}
	for i := range n {
		one("F"+strconv.Itoa(i), inF)
	}
	for j := range n / 2 {
		one("H"+strconv.Itoa(j), !inF)
	}
	return b.String()
}

// The same question with the guards one per function, where nothing else in the
// judgment is more than linear: n functions lose their guard, n/2 others hold it
// swept. Counted, and timed for the record only.
func TestReview70PrintsWhatAJudgmentOfManySmallFunctionsTakes(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	for _, n := range []int{400, 800, 1600} {
		was, head := r70Spread(n, true), r70Spread(n, false)
		work := removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{"big.go": was})
		ciSweep(t, work, "big.go", was)
		ciClean(t, "big.go", was)
		ciCommit(t, work, "big.go", head)
		ciClean(t, "big.go", head)
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		start := time.Now()
		v := judged(t, work)
		took := time.Since(start)
		runtime.ReadMemStats(&after)
		t.Logf("n=%d: %d removed (unread %q), %d allocations, %v", n, len(v.removed), v.unread, after.Mallocs-before.Mallocs, took)
	}
}

const (
	r70Head = "package g\n\nconst rndrRetries = 10\n\nfunc read_rndr() (uint64, bool) { return 0, true }\n\n"
	// rndrWord retries, and refuses (panics) when every read failed.
	r70Inline = r70Head + "func rndrWord() uint64 {\n\tfor i := 0; i < rndrRetries; i++ {\n\t\tif val, ok := read_rndr(); ok {\n\t\t\treturn val\n\t\t}\n\t}\n\tpanic(\"RNDR failure\")\n}\n"
	// rndrWord no longer checks anything: it returns whatever the failed read left.
	// A function NOTHING calls holds a guard of the same condition, at line 14.
	r70Dead = r70Head + "func rndrWord() uint64 {\n\tv, _ := read_rndr()\n\treturn v\n}\n\n" +
		"func retryRNDR(read func() (uint64, bool)) uint64 {\n\tfor i := 0; i < rndrRetries; i++ {\n\t\tif val, ok := read(); ok {\n\t\t\treturn val\n\t\t}\n\t}\n\tpanic(\"halting\")\n}\n"
)

// F2. rndrWord lost its refusal: it now returns the value of a FAILED read. The
// branch keeps a function nothing calls that holds a guard of that condition.
// One `-only` sweep of that dead function's line -- the very command the refusal
// of #70 prints -- and the push that deleted a refusal passes, with no trailer.
func TestReview70ADeletedRefusalIsNotAnsweredByAGuardNothingCalls(t *testing.T) {
	work := removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{"rng.go": r70Inline})
	ciSweep(t, work, "rng.go", r70Inline)
	ciClean(t, "rng.go", r70Inline)
	ciCommit(t, work, "rng.go", r70Dead)
	if code, _, why := hookOn(t, work, "gitpush -u origin feature"); code != 2 || !strings.Contains(why, "refusal removed  rng.go:rndrWord  if ok") {
		t.Fatalf("before any sweep: exit %d:\n%s", code, why)
	}
	if err := storeRecord(record{SHA256: contentKey([]byte(r70Dead)), File: "rng.go", Lines: []int{14}, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	code, _, why := hookOn(t, work, "gitpush -u origin feature")
	if code != 2 || !strings.Contains(why, "refusal removed") {
		t.Errorf("rndrWord no longer refuses a failed read, and a sweep of a function it does not call let the push through (exit %d):\n%s", code, why)
	}
}
