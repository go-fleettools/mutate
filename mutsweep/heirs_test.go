package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	hrLost  = "n.go:One  if with == nil"
	hrEmpty = "package g\n"
)

// hrJudged commits drafts files, sweeps the guard of n.go caught, commits head
// files, and returns what the gate calls removed.
func hrJudged(t *testing.T, draft, head map[string]string) []string {
	t.Helper()
	work := ciRepo(t)
	for file, src := range draft {
		ciCommit(t, work, file, src)
	}
	ciCommit(t, work, "n.go", dvA)
	dvSweep(t, work, "n.go", dvA, caught)
	for file, src := range head {
		ciCommit(t, work, file, src)
	}
	return removedOf(judged(t, work))
}

// A function is gone only when nothing the head declares could be it.
func TestHeadGoneAFunctionThatMayLiveOnIsNotExcused(t *testing.T) {
	fn := func(name string) string { return "package g\n\nfunc " + name + "() {}\n" }
	for name, tc := range map[string]struct {
		draft, head map[string]string
		// said is what the refusal says stood in the way; "" for an excused removal.
		said string
	}{
		"nothing new":    {nil, map[string]string{"n.go": hrEmpty}, ""},
		"moved":          {nil, map[string]string{"n.go": hrEmpty, "m.go": ciNone}, "may live on as m.go:One"},
		"moved packages": {nil, map[string]string{"n.go": hrEmpty, "sub/m.go": fn("One")}, "may live on as sub/m.go:One"},
		"a receiver":     {nil, map[string]string{"n.go": "package g\n\ntype T struct{}\n\nfunc (*T) One() {}\n"}, "may live on as n.go:T.One"},
		"renamed":        {nil, map[string]string{"n.go": fn("Two")}, "may live on as n.go:Two"},
		"renamed and moved": {nil, map[string]string{"n.go": hrEmpty, "sub/m.go": fn("Two")},
			"may live on as sub/m.go:Two"},
		"a new init":            {nil, map[string]string{"n.go": fn("init")}, "may live on as n.go:init"},
		"a new func variable":   {nil, map[string]string{"n.go": "package g\n\nvar two = func() {}\n"}, "may live on as n.go:two"},
		"a new plain variable":  {nil, map[string]string{"n.go": "package g\n\nvar two = 1\n"}, ""},
		"new in a test file":    {nil, map[string]string{"n.go": hrEmpty, "x_test.go": fn("helper")}, ""},
		"new out of a test":     {nil, map[string]string{"n.go": hrEmpty, "x.go": fn("helper")}, "may live on as x.go:helper"},
		"its name in a test":    {nil, map[string]string{"n.go": hrEmpty, "x_test.go": fn("One")}, "may live on as x_test.go:One"},
		"its name stood beside": {map[string]string{"m.go": "package g\n\ntype T struct{}\n\nfunc (T) One() {}\n"}, map[string]string{"n.go": hrEmpty}, ""},
		"the base's, put back":  {map[string]string{"o.go": hrEmpty}, map[string]string{"n.go": hrEmpty, "o.go": ciBase}, ""},
		"a file not parsed":     {nil, map[string]string{"n.go": hrEmpty, "m.go": "package g\n\nfunc {\n"}, "m.go could not be parsed"},
		"more than are named": {nil, map[string]string{"n.go": "package g\n\nfunc A() {}\n\nfunc B() {}\n\nfunc C() {}\n\nfunc D() {}\n\nfunc E() {}\n"},
			"n.go:A, n.go:B, n.go:C and 2 more"},
	} {
		t.Run(name, func(t *testing.T) {
			got := hrJudged(t, tc.draft, tc.head)
			if tc.said == "" {
				if len(got) != 0 {
					t.Errorf("removed %q, want none", got)
				}
				return
			}
			if len(got) != 1 || !strings.HasPrefix(got[0], hrLost) || !strings.Contains(got[0], tc.said) {
				t.Errorf("removed %q, want %q saying %q", got, hrLost, tc.said)
			}
		})
	}
}

// The work tree is read as a commit is, files git does not track included.
func TestHeadGoneReadsTheWorkTreeForHeirs(t *testing.T) {
	for name, tc := range map[string]struct {
		files map[string]string
		gone  bool
	}{
		"nothing new":        {nil, true},
		"an untracked heir":  {map[string]string{"m.go": "package g\n\nfunc Two() {}\n"}, false},
		"a changed heir":     {map[string]string{"h.go": "package g\n\nfunc H() int { return 1 }\n\nfunc Two() {}\n"}, false},
		"an unreadable file": {map[string]string{"m.go": "package g\n\nfunc {\n"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			work := ciRepo(t)
			ciCommit(t, work, "n.go", dvA)
			dvSweep(t, work, "n.go", dvA, caught)
			ciPut(t, work, "n.go", hrEmpty)
			for file, src := range tc.files {
				ciPut(t, work, file, src)
			}
			got, err := judgeRemovals(work, "")
			if err != nil {
				t.Fatal(err)
			}
			if removed := removedOf(got); (len(removed) == 0) != tc.gone {
				t.Errorf("removed %q", removed)
			}
		})
	}
}

// Code of a test file may move to any test file.
func TestHeadGoneCountsTestFilesForALostTestFunction(t *testing.T) {
	news := []arrival{{"x_test.go", "helper", false}}
	if same, renamed := heirs([]string{"n.go\x00One"}, news); len(same)+len(renamed) != 0 {
		t.Errorf("a lost package function: %v, %v", same, renamed)
	}
	want := []funcRef{{file: "x_test.go", name: "helper"}}
	if same, renamed := heirs([]string{"n_test.go\x00One"}, news); len(same) != 0 || !slices.Equal(renamed, want) {
		t.Errorf("a lost test function: %v, %v, want %v renamed", same, renamed, want)
	}
}

// Each reason a function may not be gone is told apart.
func TestHeadGoneTellsItsReasonsApart(t *testing.T) {
	const moved = "package g\n\ntype T struct{}\n\nfunc (*T) One() {}\n\nfunc Two() {}\n"
	work := ciRepo(t)
	ciCommit(t, work, "n.go", dvA)
	rev := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	at := func() survival {
		return (&trees{root: work}).funcGone(newHeadRead("", base), rev, nil, "n.go\x00One")
	}
	one := []funcRef{{file: "n.go", name: "One"}}
	if s := at(); !s.inPlace || !slices.Equal(s.sameName, one) || len(s.renamed) != 0 || s.unread != "" || s.gone() {
		t.Errorf("in place: %+v", s)
	}
	ciPut(t, work, "n.go", hrEmpty)
	if s := at(); !s.gone() || s.inPlace {
		t.Errorf("deleted: %+v", s)
	}
	ciPut(t, work, "m.go", moved)
	method, two := []funcRef{{"m.go", "T", "One"}}, []funcRef{{file: "m.go", name: "Two"}}
	if s := at(); s.inPlace || !slices.Equal(s.sameName, method) || !slices.Equal(s.renamed, two) || s.unread != "" || s.gone() {
		t.Errorf("moved: %+v", s)
	}
	ciPut(t, work, "m.go", "package g\n\nfunc {\n")
	if s := at(); s.unread == "" || s.gone() {
		t.Errorf("unreadable: %+v", s)
	}
}

// What git cannot answer is not an absence.
func TestHeadGoneAnswersNoWhenTheDraftIsNotKnown(t *testing.T) {
	work := ciRepo(t)
	tr := &trees{root: work}
	for name, rev := range map[string]string{"no commit": "", "no such commit": "0123456789012345678901234567890123456789"} {
		if gone, why := tr.headGone(newHeadRead("HEAD", "HEAD"), rev, nil, "zz.go\x00One"); gone || why == "" {
			t.Errorf("%s: gone = %v, why %q", name, gone, why)
		}
	}
}

// hrRecord files a record of a full sweep of src, changed by with.
func hrRecord(t *testing.T, src string, with func(r *record, at guard)) {
	t.Helper()
	all, err := guardsIn(".", "n.go", []byte(src), false)
	if err != nil {
		t.Fatal(err)
	}
	r := record{Version: recordVersion, SHA256: contentKey([]byte(src)), File: "n.go", Guards: len(all), At: time.Now()}
	with(&r, all[0])
	if err := storeRecord(r); err != nil {
		t.Fatal(err)
	}
}

// A guard replaces another only when a sweep plainly caught it.
func TestTwinReplacementNeedsAPlainlyCaughtGuard(t *testing.T) {
	for name, tc := range map[string]struct {
		with func(r *record, at guard)
		want []string
	}{
		"caught": {func(*record, guard) {}, nil},
		"caught by PANIC": {func(r *record, at guard) {
			r.Needed = []entry{{Line: at.line, Cond: at.cond, Verdict: caughtByPanic}}
		}, []string{hrLost}},
		"a doubtful exit status": {func(r *record, _ guard) { r.Caught = []int{71} }, []string{hrLost}},
	} {
		t.Run(name, func(t *testing.T) {
			work := ciRepo(t)
			ciCommit(t, work, "n.go", dvA)
			dvSweep(t, work, "n.go", dvA, caught)
			ciCommit(t, work, "n.go", dvB)
			dvSweep(t, work, "n.go", dvB, caught)
			hrRecord(t, dvB, tc.with)
			got := removedOf(judged(t, work))
			if len(got) != len(tc.want) || len(got) == 1 && !strings.HasPrefix(got[0], tc.want[0]) {
				t.Errorf("removed %q, want %q", got, tc.want)
			}
		})
	}
}

// A "caught" read under a doubtful exit status excuses nothing, whether the
// record of the swept bytes said so before the verdict was filed or says so now.
func TestCaughtVerdictOfADistrustedRecordExcusesNothing(t *testing.T) {
	doubtful := func(r *record, _ guard) { r.Caught = []int{71} }
	newer := func(r *record, _ guard) { r.Version = recordVersion + 1 }
	for name, tc := range map[string]struct {
		before, after func(r *record, at guard)
		reformatted   bool
	}{
		"filed under it":              {before: doubtful},
		"filed under it, reformatted": {before: doubtful, reformatted: true},
		"filed by a newer mutsweep":   {before: newer, reformatted: true},
		"said so since":               {after: doubtful},
	} {
		t.Run(name, func(t *testing.T) {
			work := ciRepo(t)
			committed := dvA
			if tc.reformatted {
				committed = strings.Replace(dvA, "\n\nfunc One", "\n\n\nfunc One", 1)
				if committed == dvA {
					t.Fatal("not reformatted")
				}
			}
			ciCommit(t, work, "n.go", committed)
			if tc.before != nil {
				hrRecord(t, dvA, tc.before)
			}
			if err := os.WriteFile(filepath.Join(work, "n.go"), []byte(dvA), 0o644); err != nil {
				t.Fatal(err)
			}
			dvSweep(t, work, "n.go", dvA, caught)
			if tc.after != nil {
				hrRecord(t, dvA, tc.after)
			}
			ciCommit(t, work, "n.go", dvB)
			dvSweep(t, work, "n.go", dvB, caught)
			ciClean(t, "n.go", dvB)
			ciWant(t, judged(t, work), hrLost)
		})
	}
}
