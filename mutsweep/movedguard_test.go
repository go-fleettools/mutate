package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// tamago, 2026-12-07 (reported by another session; branch v4-new at 6cf3a27).
// v0.24.0 refused its push with
//
//	refusal removed  arm64/rng.go:rndrWord  if ok  (its returned value or error changed)
//
// for a retry loop the branch had moved, as it was, from rndrWord into a helper
// rndrWord now calls (retryRNDR, the reader passed as a parameter). Nothing it
// returns had changed. What was true: rndrWord's guard had been swept on this
// branch, and no sweep of arm64/rng.go AS COMMITTED held the helper's (invariant 4
// of ledger.go). The sweep of that one line, twenty minutes later, is what let the
// push through; the text had sent the session looking for a changed return value.
//
// The rule is unchanged: a moved guard answers only once a sweep of the head's
// bytes holds it. What changed is that the refusal says so, and where.

const (
	rngHead = "package g\n\nconst rndrRetries = 10\n\nfunc read_rndr() (uint64, bool) { return 0, true }\n\n"

	// The guard in rndrWord, as the branch first wrote and swept it.
	rngInline = rngHead + "func rndrWord() uint64 {\n\tfor i := 0; i < rndrRetries; i++ {\n\t\tif val, ok := read_rndr(); ok {\n\t\t\treturn val\n\t\t}\n\t}\n\tpanic(\"RNDR failure\")\n}\n"

	rngCaller = "func rndrWord() uint64 {\n\treturn retryRNDR(read_rndr)\n}\n\n"
	rngLoop   = "\tfor i := 0; i < rndrRetries; i++ {\n\t\tif val, ok := read(); ok {\n\t\t\treturn val\n\t\t}\n\t}\n"
	rngSig    = "func retryRNDR(read func() (uint64, bool)) uint64 {\n"

	// The same guard in a helper rndrWord calls, at line 13, under another message.
	rngHelper = rngHead + rngCaller + rngSig + rngLoop + "\tpanic(\"arm64: FEAT_RNG RNDR failed after retries, halting\")\n}\n"

	// The helper is there with the guard, and rndrWord does not call it.
	rngUncalled = rngHead + "func rndrWord() uint64 {\n\tv, _ := read_rndr()\n\treturn v\n}\n\n" + rngSig + rngLoop + "\tpanic(\"halting\")\n}\n"

	// The helper asks another question.
	rngOtherCond = rngHead + rngCaller + rngSig + "\tfor i := 0; i < rndrRetries; i++ {\n\t\tif val, bad := read(); !bad {\n\t\t\treturn val\n\t\t}\n\t}\n\tpanic(\"halting\")\n}\n"

	// The helper asks the same question and answers something else.
	rngOtherBody = rngHead + rngCaller + rngSig + "\tfor i := 0; i < rndrRetries; i++ {\n\t\tif val, ok := read(); ok {\n\t\t\treturn val + 1\n\t\t}\n\t}\n\tpanic(\"halting\")\n}\n"

	// The guard stays in rndrWord and answers something else.
	rngEdited = rngHead + "func rndrWord() uint64 {\n\tfor i := 0; i < rndrRetries; i++ {\n\t\tif val, ok := read_rndr(); ok {\n\t\t\treturn val + 1\n\t\t}\n\t}\n\tpanic(\"RNDR failure\")\n}\n"

	rngGone    = "rng.go:rndrWord  if ok"
	rngMovedTo = rngGone + "  (a guard of this condition is at rng.go:retryRNDR, line 13, which no sweep of rng.go as committed holds)"
)

// rngRepo is a branch that wrote rndrWord with its guard in a new file, swept it,
// and then committed head in its place.
func rngRepo(t *testing.T, head string) string {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{"rng.go": rngInline})
	ciSweep(t, work, "rng.go", rngInline)
	ciClean(t, "rng.go", rngInline)
	ciCommit(t, work, "rng.go", head)
	return work
}

// rngOnly files the record of a `-only` sweep of rng.go as head has it, asked
// about these lines and no other.
func rngOnly(t *testing.T, head string, lines []int, needed ...entry) {
	t.Helper()
	if err := storeRecord(record{SHA256: contentKey([]byte(head)), File: "rng.go", Lines: lines, Needed: needed, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
}

// The repro. Before the sweep the push is refused, and the refusal names the
// helper's guard and what is missing; after it the push removes nothing.
func TestASweptGuardMovedIntoAHelperSaysWhereItIsAndWhatItLacks(t *testing.T) {
	work := rngRepo(t, rngHelper)
	ciWant(t, judged(t, work), rngMovedTo)
	code, _, why := hookOn(t, work, "MUTSWEEP_SKIP=1 gitpush -u origin feature")
	if code != 2 {
		t.Fatalf("an unswept helper let the push through (exit %d):\n%s", code, why)
	}
	for _, want := range []string{
		"refusal removed  " + rngMovedTo,
		"A refusal that MOVED is answered by a sweep",
		"rng.go:13",
		trailerKey + ": rng.go:rndrWord: ok: <reason>",
	} {
		if !strings.Contains(why, want) {
			t.Errorf("the refusal does not say %q:\n%s", want, why)
		}
	}
	if strings.Contains(why, "returned value or error changed") {
		t.Errorf("a guard moved as it was is said to return something else:\n%s", why)
	}

	// The sweep the refusal asks for, of that line alone, as the tamago session ran it.
	rngOnly(t, rngHelper, []int{13})
	ciWant(t, judged(t, work))
	if code, _, why := hookOn(t, work, "gitpush -u origin feature"); code != 0 || strings.Contains(why, "refusal removed") {
		t.Errorf("the helper is swept as committed, yet exit %d:\n%s", code, why)
	}
}

// Naming the helper's guard gives it no credit. Whatever a sweep does NOT hold of
// it leaves the push refused.
func TestNamingAMovedGuardAnswersNothing(t *testing.T) {
	for name, record := range map[string]func(t *testing.T){
		"no sweep at all":                     func(t *testing.T) {},
		"a sweep of another line of the file": func(t *testing.T) { rngOnly(t, rngHelper, []int{8}) },
		"a sweep of other bytes":              func(t *testing.T) { rngOnly(t, rngHelper+"\n", []int{13}) },
		"a sweep the guard survived":          func(t *testing.T) { rngOnly(t, rngHelper, []int{13}, entry{Line: 13, Verdict: survived}) },
		"a sweep that hung on the guard":      func(t *testing.T) { rngOnly(t, rngHelper, []int{13}, entry{Line: 13, Verdict: hung}) },
	} {
		t.Run(name, func(t *testing.T) {
			work := rngRepo(t, rngHelper)
			record(t)
			ciWant(t, judged(t, work), rngMovedTo)
			if code, _, why := hookOn(t, work, "MUTSWEEP_SKIP=1 gitpush -u origin feature"); code != 2 || !strings.Contains(why, "refusal removed  "+rngMovedTo) {
				t.Errorf("exit %d:\n%s", code, why)
			}
		})
	}
}

// What the head holds in place of the guard decides what the refusal says, never
// whether there is one.
func TestWhatARemovalSaysOfTheGuardThatReplacedIt(t *testing.T) {
	for _, tc := range []struct {
		name, head, want string
	}{
		// A guard in a function the one that lost its own does not call is not
		// where it went: it is not named, and it answers nothing.
		{"the helper is not called", rngUncalled, rngGone},
		{"the helper asks another question", rngOtherCond, rngGone},
		{"the helper answers something else", rngOtherBody, rngMovedTo},
		{"the guard is edited where it was", rngEdited, rngGone + "  (its returned value or error changed)"},
		{"the guard is deleted", rngHead + "func rndrWord() uint64 {\n\tv, _ := read_rndr()\n\treturn v\n}\n", rngGone},
	} {
		// rngRepo's sweep of the draft files a survivor: that is said last.
		tc.want += huNotCaught
		t.Run(tc.name, func(t *testing.T) {
			work := rngRepo(t, tc.head)
			v := judged(t, work)
			ciWant(t, v, tc.want)
			if got := removedOf(v); got[0] != tc.want {
				t.Errorf("removed %q, want %q", got, tc.want)
			}
			if code, _, why := hookOn(t, work, "MUTSWEEP_SKIP=1 gitpush -u origin feature"); code != 2 || !strings.Contains(why, "refusal removed  "+tc.want) {
				t.Errorf("exit %d:\n%s", code, why)
			}
		})
	}
}

// Of two unswept guards of the condition, the one that answers the same thing is
// the one named: it is the guard that moved.
func TestTheGuardNamedIsTheOneThatAnswersTheSame(t *testing.T) {
	other := "func aaaRNDR(read func() (uint64, bool)) uint64 {\n\tif val, ok := read(); ok {\n\t\treturn val + 1\n\t}\n\treturn 0\n}\n\n"
	last := "\nfunc zzzRNDR(read func() (uint64, bool)) uint64 {\n\tif val, ok := read(); ok {\n\t\treturn val + 2\n\t}\n\treturn 0\n}\n"
	head := rngHead + other + rngCaller + rngSig + rngLoop + "\tpanic(\"halting\")\n}\n" + last
	work := rngRepo(t, head)
	got := removedOf(judged(t, work))
	if len(got) != 1 || !strings.Contains(got[0], "is at rng.go:retryRNDR, line 20,") {
		t.Errorf("removed %q", got)
	}
}

// The other road to the same shape: the BASE holds the guard and the push moves it
// into a helper the function calls. The callee gained the condition, whatever its
// parameter is called and whatever it panics with: nothing is removed.
func TestABaseGuardMovedIntoAHelperCalledWithItsReaderRemovesNothing(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	moved := judged(t, removalRepo(t, map[string]string{"rng.go": rngInline}, map[string]string{"rng.go": rngHelper}))
	if len(moved.removed) != 0 {
		t.Errorf("removed %q", removedOf(moved))
	}
	// And its other sides, which this path does read the calls for.
	for name, head := range map[string]string{
		"the helper is not called":         rngUncalled,
		"the helper asks another question": rngOtherCond,
	} {
		v := judged(t, removalRepo(t, map[string]string{"rng.go": rngInline}, map[string]string{"rng.go": head}))
		if got := removedOf(v); len(got) != 1 || got[0] != rngGone {
			t.Errorf("%s: removed %q", name, got)
		}
	}
}

// Of two copies of the guard in the helper, the one a sweep holds is not the one
// that lacks its sweep: two guards moved, the held copy answers one of them, and
// the refusal of the other names the copy that is NOT held.
func TestAMovedGuardNamesTheCopyNoSweepHolds(t *testing.T) {
	second := strings.Replace(rngInline, "rndrWord", "rndrWord2", 1)
	was := rngInline + "\n" + second[strings.Index(second, "func rndrWord2"):]
	head := rngHead + rngCaller + "func rndrWord2() uint64 {\n\treturn retryRNDR(read_rndr)\n}\n\n" +
		rngSig + rngLoop + rngLoop + "\tpanic(\"halting\")\n}\n"
	first := strings.Count(head[:strings.Index(head, "\tfor i")], "\n") + 2 // the if under the for
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{"rng.go": was})
	ciSweep(t, work, "rng.go", was)
	ciClean(t, "rng.go", was)
	ciCommit(t, work, "rng.go", head)
	rngOnly(t, head, []int{first})
	got := removedOf(judged(t, work))
	if len(got) != 1 || !strings.Contains(got[0], fmt.Sprintf("is at rng.go:retryRNDR, line %d,", first+5)) {
		t.Errorf("removed %q, want the copy at line %d named", got, first+5)
	}
}
