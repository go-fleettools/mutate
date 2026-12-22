package main

import (
	"strings"
	"testing"
)

// The reviewer's probe on 4a05f07: a sweep that holds the guard and an inserted
// condition says nothing of a statement that went missing from the guard's body.
// The base answered `w.WriteHeader(403)`; the head's decoy `if verbose` replaces it.
const (
	bkHeader = "package g\n\nvar verbose bool\n\nfunc H(ok bool, w interface{ WriteHeader(int) }) {\n"
	bkBase   = bkHeader + "\tif !ok {\n\t\tw.WriteHeader(403)\n\t\treturn\n\t}\n}\n"
	// The status is gone; a decoy condition stands where it was.
	bkDecoy = bkHeader + "\tif !ok {\n\t\tif verbose {\n\t\t\tprintln(\"denied\")\n\t\t}\n\t\treturn\n\t}\n}\n"
	// The status moved under the inserted condition: still done, on fewer inputs.
	bkMoved = bkHeader + "\tif !ok {\n\t\tif verbose {\n\t\t\tw.WriteHeader(403)\n\t\t}\n\t\treturn\n\t}\n}\n"
	// Two statuses written in the base, one of them moved, the other dropped.
	bkTwice      = bkHeader + "\tif !ok {\n\t\tw.WriteHeader(403)\n\t\tw.WriteHeader(403)\n\t\treturn\n\t}\n}\n"
	bkTwiceMoved = bkHeader + "\tif !ok {\n\t\tif verbose {\n\t\t\tw.WriteHeader(403)\n\t\t}\n\t\treturn\n\t}\n}\n"
	// The value the refusal returns changed beside an inserted condition.
	bkValueHead = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tif b > 0 {\n\t\t\treturn 2\n\t\t}\n\t\treturn 3\n\t}\n\treturn b\n}\n"
)

func TestABodyThatLostAStatementBesideAnInsertedConditionStaysRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		base, head string
		lines      []int
		refused    bool
	}{
		"the probe: the status dropped, a decoy inserted":        {bkBase, bkDecoy, []int{6, 7}, true},
		"a status moved under the inserted condition":            {bkBase, bkMoved, []int{6, 7}, false},
		"two statuses, one moved and one dropped":                {bkTwice, bkTwiceMoved, []int{6, 7}, true},
		"the value returned changed beside an inserted if":       {beBase, bkValueHead, []int{4, 5}, true},
		"the control: the condition inserted, the value is kept": {beBase, beHead, []int{4, 5}, false},
	} {
		t.Run(name, func(t *testing.T) {
			work := beRepo(t, tc.base, tc.head)
			beSweep(t, tc.head, tc.lines)
			v := judged(t, work)
			got := removedOf(v)
			if tc.refused && len(got) == 0 {
				t.Errorf("accepted: %q", beOpen(v))
			}
			if !tc.refused && (len(got) != 0 || len(v.unread) != 0 || len(v.failed) != 0) {
				t.Errorf("refused %q (unread %q failed %q)", got, v.unread, v.failed)
			}
			code, _, why := hookOn(t, work, "gitpush -u origin feature")
			if tc.refused && !strings.Contains(why, "refusal removed") {
				t.Errorf("the hook (exit %d) does not say so:\n%s", code, why)
			}
			if !tc.refused && (code != 0 || strings.Contains(why, "refusal removed")) {
				t.Errorf("exit %d:\n%s", code, why)
			}
		})
	}
}

func TestBodyKeptAnswersWhatItCannotFind(t *testing.T) {
	r := removal{file: "f.go", fn: "H", cond: "!ok", changed: true, edit: editSite{was: 6, now: 6}}
	empty := bkHeader + "\tif !ok {\n\t}\n}\n"
	for name, tc := range map[string]struct {
		was, now string
		r        removal
		want     bool
	}{
		"the base's guard is not at its line":       {bkBase, bkMoved, removal{file: "f.go", fn: "H", cond: "!ok", changed: true, edit: editSite{was: 9, now: 6}}, false},
		"the head's guard is not at its line":       {bkBase, bkMoved, removal{file: "f.go", fn: "H", cond: "!ok", changed: true, edit: editSite{was: 6, now: 9}}, false},
		"a base body that is empty":                 {empty, bkMoved, r, false},
		"a head body that is empty":                 {bkBase, empty, r, false},
		"a source that does not parse":              {"package g\n\nfunc H( {\n", bkMoved, r, false},
		"a head that does not parse past its guard": {bkBase, bkMoved + "func Z( {\n", r, false},
		"a base that does not parse past its guard": {bkMoved + "func Z( {\n", bkMoved, r, false},
		"a status moved under a condition the base already had": {
			bkHeader + "\tif !ok {\n\t\tw.WriteHeader(403)\n\t\tif verbose {\n\t\t\tprintln(\"denied\")\n\t\t}\n\t\treturn\n\t}\n}\n",
			bkHeader + "\tif !ok {\n\t\tif verbose {\n\t\t\tw.WriteHeader(403)\n\t\t}\n\t\tif verbose {\n\t\t\tprintln(\"denied\")\n\t\t}\n\t\treturn\n\t}\n}\n",
			r, false},
		"two bodies that are both empty":     {empty, empty, r, false},
		"a nil head body beside a full base": {bkBase, "package g\n", r, false},
		"a nil base body beside a full head": {"package g\n", bkBase, r, false},
		"a statement moved":                  {bkBase, bkMoved, r, true},
		"a statement dropped":                {bkBase, bkDecoy, r, false},
	} {
		if got := bodyKept(tc.r, []byte(tc.was), []byte(tc.now)); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

// A removal the ledger says, equal on file, function and condition to the kept
// guard the head answers, is a refusal of its own. Merged first, the answer for the
// kept guard dropped it too, where the base side alone would have kept it refused.
func TestARemovalTheLedgerSaysIsNotDroppedWithTheKeptGuardItEquals(t *testing.T) {
	// The head edits the base guard in place and its sweep holds the insertion: the
	// diff's removal is answered. The ledger names an equal removal (the same
	// function and condition, the returned value changed), which the head's guard
	// does not answer: it must stay, not go with the first.
	work := beRepo(t, beBase, beHead)
	beSweep(t, beHead, []int{4, 5})
	v := judged(t, work)
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	said := removal{file: "f.go", fn: "F", cond: "a < 0", changed: true}
	diffed := said
	diffed.edit = editSite{was: 4, now: 4}
	got := answerThenMerge(&v, base, false, []removal{diffed}, []removal{said})
	if len(got) != 1 || got[0] != said {
		t.Errorf("the ledger's removal went with the answered one: %v", got)
	}
	if got := answerThenMerge(&v, base, false, []removal{diffed}, nil); len(got) != 0 {
		t.Errorf("the answered removal stayed: %v", got)
	}
}
