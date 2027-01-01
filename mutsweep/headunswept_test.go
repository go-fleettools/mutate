package main

import (
	"strings"
	"testing"
)

// What a refusal ends with when the lost guard does not count as plainly caught.
const (
	huNotCaught = "  (its sweep does not excuse it: " + neverCaught + ")"
	huNotJudged = "  (its sweep does not excuse it: " + neverJudged + ")"
)

// huJudged commits a draft swept caught, then a head nobody swept, and returns what the
// gate calls removed.
func huJudged(t *testing.T, draft, head string) []string {
	t.Helper()
	work := ciRepo(t)
	ciCommit(t, work, "n.go", draft)
	dvSweep(t, work, "n.go", draft, caught)
	ciCommit(t, work, "n.go", head)
	return removedOf(judged(t, work))
}

// A caught draft guard whose function stays is refused until the head is swept too: the
// refusal names the guards that wait for a sweep, in the order of the file.
func TestADraftRefusalNamesTheHeadGuardsNoSweepHolds(t *testing.T) {
	const lost = "n.go:One  if with == nil  (its sweep does not excuse it: "
	guard := func(cond string) string { return "if " + cond + " {\n\t\treturn none\n\t}" }
	for name, tc := range map[string]struct{ head, want string }{
		"one guard": {
			ciOne(guard("with != nil && *with < 0")),
			"no sweep of the head holds n.go:8 if with != nil && *with < 0)",
		},
		"four guards": {
			ciOne(guard("*with < 4") + "\n\t" + guard("*with < 3") + "\n\t" + guard("*with < 2") + "\n\t" + guard("*with < 1")),
			"no sweep of the head holds n.go:8 if *with < 4, n.go:11 if *with < 3, n.go:14 if *with < 2 and 1 more)",
		},
		"a switch": {
			ciOne("switch {\n\tcase *with < 0:\n\t\treturn none\n\tdefault:\n\t\treturn none\n\t}"),
			"no sweep of the head holds n.go:9 case *with < 0, n.go:11 default (taken when !(*with < 0)))",
		},
		"no guard": {ciNone, noNewGuard + ")"},
	} {
		t.Run(name, func(t *testing.T) {
			got := huJudged(t, ciGuarded, tc.head)
			if len(got) != 1 || got[0] != lost+tc.want {
				t.Fatalf("removed %q, want %q", got, lost+tc.want)
			}
		})
	}
}

// A draft guard that was swept and never plainly caught is refused whatever the head
// holds: the refusal says so, rather than giving no reason at all.
func TestADraftRefusalSaysNoSweepPlainlyCaughtTheGuard(t *testing.T) {
	const want = "n.go:One  if with == nil" + huNotCaught
	for name, v := range map[string]verdict{"by a panic": caughtByPanic, "survived": survived} {
		t.Run(name, func(t *testing.T) {
			work := ciRepo(t)
			ciCommit(t, work, "n.go", ciGuarded)
			dvSweep(t, work, "n.go", ciGuarded, v)
			ciCommit(t, work, "n.go", ciNone)
			if got := removedOf(judged(t, work)); len(got) != 1 || got[0] != want {
				t.Fatalf("removed %q, want %q", got, want)
			}
		})
	}
}

// Sweeps that disagree about the same bytes do not all plainly catch the guard: the
// refusal must not say that none did, on one branch or across two.
func TestADraftRefusalOfSweepsThatDisagreeSaysSo(t *testing.T) {
	const want = "n.go:One  if with == nil" + huNotCaught
	for name, elsewhere := range map[string]bool{"on one branch": false, "on two branches": true} {
		t.Run(name, func(t *testing.T) {
			work := ciRepo(t)
			ciCommit(t, work, "n.go", ciGuarded)
			dvSweep(t, work, "n.go", ciGuarded, caught)
			if elsewhere {
				gitIn(t, work, "switch", "-qc", "other")
			}
			dvSweep(t, work, "n.go", ciGuarded, survived)
			if elsewhere {
				gitIn(t, work, "switch", "-q", "feature")
			}
			ciCommit(t, work, "n.go", ciNone)
			if got := removedOf(judged(t, work)); len(got) != 1 || got[0] != want {
				t.Fatalf("removed %q, want %q", got, want)
			}
		})
	}
}

// A guard deleted with nothing in its place is not answered by sweeping the guard that
// was beside it all along: the refusal says what is missing first.
func TestADraftRefusalSaysNoNewGuardBesideAnOlderOne(t *testing.T) {
	const kept = "if *with < 0 {\n\t\treturn none\n\t}"
	const want = "n.go:One  if with == nil  (its sweep does not excuse it: " + noNewGuard +
		"; no sweep of the head holds n.go:8 if *with < 0)"
	got := huJudged(t, ciOne("if with == nil {\n\t\treturn none\n\t}\n\t"+kept), ciOne(kept))
	if len(got) != 1 || got[0] != want {
		t.Fatalf("removed %q, want %q", got, want)
	}
}

// Two lost guards of one condition read the same in a refusal: the one line says why
// each is kept, whichever of the two its sweep caught.
func TestTwoLostGuardsOfOneConditionSayBothReasons(t *testing.T) {
	const head = "package g\n\nfunc Run(f, g func() error) error {\n\t_ = f()\n\t_ = g()\n\treturn nil\n}\n"
	const lost = "n.go:Run  if err != nil  (its sweep does not excuse it: "
	for name, line := range map[string]int{"the first survived": 7, "the second survived": 11} {
		t.Run(name, func(t *testing.T) {
			work := ciRepo(t)
			ciCommit(t, work, "n.go", ciTwo)
			dvSweep(t, work, "n.go", ciTwo, survived, line)
			ciCommit(t, work, "n.go", head)
			got := removedOf(judged(t, work))
			if len(got) != 1 || got[0] != lost+neverCaught+"; "+noNewGuard+")" && got[0] != lost+noNewGuard+"; "+neverCaught+")" {
				t.Fatalf("removed %q, want one line with both reasons", got)
			}
		})
	}
}

// Two versions of one lost guard may share a reason: the one line says it once.
func TestTwoLostVersionsOfAGuardSayASharedReasonOnce(t *testing.T) {
	const kept = "if *with < 0 {\n\t\treturn none\n\t}"
	const waits = "no sweep of the head holds n.go:8 if *with < 0"
	first := ciOne("if with == nil {\n\t\treturn errors.New(\"a\")\n\t}")
	second := ciOne("if with == nil {\n\t\treturn none\n\t}\n\t" + kept)
	work := ciRepo(t)
	for _, src := range []string{first, second} {
		ciCommit(t, work, "n.go", src)
		dvSweep(t, work, "n.go", src, caught)
	}
	ciCommit(t, work, "n.go", ciOne(kept))
	got := removedOf(judged(t, work))
	if len(got) != 1 || strings.Count(got[0], waits) != 1 || strings.Count(got[0], noNewGuard) != 1 {
		t.Fatalf("removed %q, want one line that says %q and %q once each", got, waits, noNewGuard)
	}
}

func TestBothReasonsSaysEachOnce(t *testing.T) {
	for _, tc := range [][3]string{
		{"", "", ""},
		{"a", "", "a"},
		{"", "b", "b"},
		{"a", "b", "a; b"},
		{"a", "a", "a"},
		{"a; b", "b", "a; b"},
		{"a; b; c", "b", "a; b; c"},
		{"ab", "b", "ab; b"},
		{"b", "a; b", "b; a"},
		{"a; c", "b; c", "a; c; b"},
	} {
		if got := bothReasons(tc[0], tc[1]); got != tc[2] {
			t.Errorf("bothReasons(%q, %q) = %q, want %q", tc[0], tc[1], got, tc[2])
		}
	}
}

// The words themselves: the other tests compare with the constants.
func TestTheReasonsReadAsWritten(t *testing.T) {
	for got, want := range map[string]string{
		neverCaught:       "its sweeps do not all plainly catch it: a survivor, a PANIC or an unread answer excuses nothing",
		neverJudged:       "no sweep has a verdict for it: the same condition and body were swept in another function or file, or by a mutsweep too old to say which copy",
		noNewGuard:        "the function stays and no new guard stands in its place",
		newGuardNarrower:  "a new guard stands in its place, and is built on fewer platforms",
		newGuardNotCaught: "a new guard stands in its place, and its sweep does not plainly catch it",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// "Its sweeps do not all plainly catch it" is said only of a guard a sweep judged: a
// verdict for the same condition and body elsewhere, or none at all, is no verdict
// about this guard.
func TestNotCaughtTellsAGuardSweptFromOneNoSweepJudged(t *testing.T) {
	one := []place{{file: "n.go", fn: "One", line: 9}}
	asked := func(file, fn, cond, body string) map[draftCopy]bool {
		return map[draftCopy]bool{{file: file, fn: fn, cond: cond, body: body}: true}
	}
	for name, tc := range map[string]struct {
		verdicts map[draftCopy]bool
		copies   []place
		want     string
	}{
		"this guard":        {asked("n.go", "One", "a", "return"), one, neverCaught},
		"another function":  {asked("n.go", "Two", "a", "return"), one, neverJudged},
		"another file":      {asked("m.go", "One", "a", "return"), one, neverJudged},
		"another condition": {asked("n.go", "One", "b", "return"), one, neverJudged},
		"another body":      {asked("n.go", "One", "a", "return nil"), one, neverJudged},
		"no verdict":        {nil, one, neverJudged},
		"no copy":           {asked("n.go", "One", "a", "return"), nil, neverJudged},
		"the second copy": {
			asked("n.go", "One", "a", "return"),
			[]place{{file: "m.go", fn: "One", line: 3}, {file: "n.go", fn: "One", line: 9}},
			neverCaught,
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := notCaught(tc.verdicts, tc.copies, "a", "return"); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// What stands in the way of a function that is not where it was is said first, and the
// guards of the head that wait for a sweep complete it: neither hides the other.
func TestTheHeadGuardsNoSweepHoldsCompleteAnotherReason(t *testing.T) {
	head := state{"n.go:One": {
		"b\x00return": {{file: "n.go", line: 20}, {file: "n.go", line: 9}},
		"a\x00return": {{file: "n.go", line: 12}},
	}, "n.go:Switch": {
		"c\x00return": {{file: "n.go", line: 31, clause: "case"}},
		"d\x00return": {{file: "n.go", line: 33, clause: "default"}},
	}}
	none := func(place) bool { return false }
	all := func(place) bool { return true }
	for name, tc := range map[string]struct {
		why, fn string
		holds   func(place) bool
		want    string
	}{
		"both":                      {"it may live on", "n.go:One", none, "it may live on; no sweep of the head holds n.go:9 if b, n.go:12 if a, n.go:20 if b"},
		"alone":                     {"", "n.go:One", none, "no sweep of the head holds n.go:9 if b, n.go:12 if a, n.go:20 if b"},
		"only those that wait":      {"", "n.go:One", func(p place) bool { return p.line != 12 }, "no sweep of the head holds n.go:12 if a"},
		"the clauses of a switch":   {"", "n.go:Switch", none, "no sweep of the head holds n.go:31 case c, n.go:33 default (taken when d)"},
		"a function with no guard":  {"", "n.go:Two", none, noNewGuard},
		"a function that is absent": {"it may live on", "n.go:Two", none, "it may live on"},
		"everything held":           {"it may live on", "n.go:One", all, "it may live on"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := headUnswept(tc.why, head, tc.fn, tc.holds); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
	if strings.Contains(noNewGuard, "sweep") {
		t.Errorf("a function that holds no guard waits for no sweep: %q", noNewGuard)
	}
}
