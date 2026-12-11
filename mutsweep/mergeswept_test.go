package main

import (
	"strings"
	"testing"
)

// removed.go mergeSwept: a refusal the base side says and a sweep also vouched for
// is said once, and it carries where the guard went when only the sweep knows.
func TestMergeSweptSaysOneRemovalOnceWithWhereItWent(t *testing.T) {
	plain := removal{file: "a.go", fn: "f", cond: "ok"}
	where := plain
	where.unswept = spot{file: "a.go", fn: "h", line: 7}
	other := spot{file: "a.go", fn: "k", line: 9}

	cases := []struct {
		name        string
		gone, swept []removal
		want        []removal
	}{
		{"the sweep knows where", []removal{plain}, []removal{where}, []removal{where}},
		{"the base side already knows where", []removal{where}, []removal{{file: "a.go", fn: "f", cond: "ok", unswept: other}}, []removal{where}},
		{"the sweep does not know where", []removal{where}, []removal{plain}, []removal{where}},
		{"a refusal only the sweep says", nil, []removal{where}, []removal{where}},
	}
	for _, c := range cases {
		got := mergeSwept(append([]removal(nil), c.gone...), c.swept)
		if len(got) != len(c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: got %v, want %v", c.name, got, c.want)
			}
		}
	}
}

// ledger.go headNames: a function the head no longer has calls nothing, so a
// helper swept in the head does not answer for the guard it lost (fail closed).
func TestAGuardLostByAFunctionTheHeadNoLongerHasIsNotAnsweredByASweptHelper(t *testing.T) {
	head := rngHead + rngSig + rngLoop + "\tpanic(\"halting\")\n}\n"
	line := strings.Count(head[:strings.Index(head, "\tfor i")], "\n") + 2

	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{"rng.go": rngInline})
	ciSweep(t, work, "rng.go", rngInline)
	ciClean(t, "rng.go", rngInline)
	ciCommit(t, work, "rng.go", head)
	rngOnly(t, head, []int{line})
	if got := removedOf(judged(t, work)); len(got) == 0 {
		t.Errorf("rndrWord is gone from the head, yet a sweep of the helper's line %d answered its lost guard", line)
	}
}
