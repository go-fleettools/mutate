package main

import (
	"errors"
	"maps"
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
		"its name stood beside": {map[string]string{"m.go": "package g\n\ntype T struct{}\n\nfunc (T) One() {}\n"}, map[string]string{"n.go": hrEmpty}, "m.go still names One"},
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
	news := []arrival{{file: "x_test.go", name: "helper"}}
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
	// The function's own file unread is the reason given, and nothing is listed
	// beside it: what is new elsewhere is not looked for.
	ciPut(t, work, "m.go", moved)
	ciPut(t, work, "n.go", "package g\n\nfunc {\n")
	if s := at(); s.unread != "n.go could not be read" || len(s.sameName)+len(s.renamed) != 0 || s.gone() {
		t.Errorf("its own file unreadable: %+v", s)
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
		}, []string{hrLost + "  (its sweep does not excuse it: " + newGuardNotCaught + ")"}},
		"a doubtful exit status": {func(r *record, _ guard) { r.Caught = []int{71} },
			[]string{hrLost + "  (its sweep does not excuse it: " + newGuardNotCaught + ")"}},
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

// A declaration the head builds on more platforms than the draft's tree did is
// new on those: it may be the lost function.
func TestHeadGoneAFunctionBuiltOnMorePlatformsIsNotExcused(t *testing.T) {
	const (
		tagged = "//go:build !linux\n\n" + ciNone
		two    = "package g\n\nfunc Two() {}\n"
		broken = "//go:build !linux &&\n\n"
		lost   = "f_linux.go:One  if with == nil"
	)
	for name, tc := range map[string]struct {
		base, draft, head map[string]string // a head of "" deletes the file
		// said is what the refusal says stood in the way; "" for an excused removal.
		said string
	}{
		"its build line gone":     {nil, map[string]string{"f_other.go": tagged}, map[string]string{"f_other.go": ciNone}, "may live on as f_other.go:One"},
		"its build line wider":    {nil, map[string]string{"f_other.go": tagged}, map[string]string{"f_other.go": "//go:build !plan9\n\n" + ciNone}, "may live on as f_other.go:One"},
		"its name suffix gone":    {nil, map[string]string{"f_windows.go": ciNone}, map[string]string{"f_windows.go": "", "f.go": ciNone}, "may live on as f.go:One"},
		"under another name":      {nil, map[string]string{"f_other.go": "//go:build !linux\n\n" + two}, map[string]string{"f_other.go": two}, "may live on as f_other.go:Two"},
		"the base's, on fewer":    {map[string]string{"f_other.go": "//go:build !linux\n\n" + two}, nil, map[string]string{"f_other.go": two}, "may live on as f_other.go:Two"},
		"left as it was":          {nil, map[string]string{"f_other.go": tagged}, nil, ""},
		"its build line narrower": {nil, map[string]string{"f_other.go": tagged}, map[string]string{"f_other.go": "//go:build windows\n\n" + ciNone}, ""},
		"a draft's line not read": {nil, map[string]string{"f_other.go": broken + ciNone}, map[string]string{"f_other.go": ciNone}, "constraint of f_other.go of the draft"},
		"a head's line not read":  {nil, map[string]string{"f_other.go": tagged}, map[string]string{"f_other.go": broken + ciNone}, "constraint of f_other.go could not be read"},
		"a base's line not read": {map[string]string{"f_other.go": broken + two}, map[string]string{"f_other.go": "//go:build !linux\n\n" + two},
			map[string]string{"f_other.go": two}, "constraint of f_other.go of the base"},
	} {
		t.Run(name, func(t *testing.T) {
			base := map[string]string{"o.go": ciBase}
			maps.Copy(base, tc.base)
			work := removalRepo(t, base, map[string]string{"h.go": "package g\n\nfunc H() int { return 1 }\n"})
			for file, src := range tc.draft {
				ciCommit(t, work, file, src)
			}
			ciCommit(t, work, "f_linux.go", dvA)
			dvSweep(t, work, "f_linux.go", dvA, caught)
			drop := func(file string) {
				gitIn(t, work, "rm", "-q", file)
				gitIn(t, work, "commit", "-qm", "drop")
			}
			drop("f_linux.go")
			for file, src := range tc.head {
				if src == "" {
					drop(file)
				} else {
					ciCommit(t, work, file, src)
				}
			}
			got := removedOf(judged(t, work))
			if tc.said == "" {
				if len(got) != 0 {
					t.Errorf("removed %q, want none", got)
				}
				return
			}
			if len(got) != 1 || !strings.HasPrefix(got[0], lost) || !strings.Contains(got[0], tc.said) {
				t.Errorf("removed %q, want %q saying %q", got, lost, tc.said)
			}
		})
	}
}

// Only code is counted: a constant may mention a function literal and hold none.
func TestCodeDeclsCountsNoConstantNorType(t *testing.T) {
	src := "package g\n\nimport \"unsafe\"\n\ntype T struct{}\n\n" +
		"const c = unsafe.Sizeof(func() {})\n\nvar v = func() {}\n"
	got, plain, _, err := codeDecls("m.go", []byte(src))
	if want := map[string]int{"v": 1}; err != nil || !maps.Equal(got, want) {
		t.Errorf("counted %v (%v), want %v", got, err, want)
	}
	if want := map[string]int{"T": 1, "c": 1}; !maps.Equal(plain, want) {
		t.Errorf("plain names %v, want %v", plain, want)
	}
}

// The head that is asked about is the commit named: the work tree has no say in
// it, neither a file it changed nor one git does not track.
func TestChangedSinceACommitLeavesTheWorkTreeAlone(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "m.go", "package g\n")
	rev := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	ciCommit(t, work, "m.go", "package g\n\nfunc Two() {}\n")
	ref := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	held := strings.TrimSpace(gitIn(t, work, "rev-parse", ref+":m.go"))
	ciPut(t, work, "m.go", "package g\n\nfunc Three() {}\n")
	ciPut(t, work, "new.go", "package g\n")
	got, err := (&trees{root: work}).changedSince(rev, ref)
	if len(got) != 1 || err != nil || got[0].file != "m.go" || got[0].head != held {
		t.Errorf("changed %+v (%v), want m.go as %s", got, err, held)
	}
}

// A file the head has no more is listed as gone, with what the draft had in it.
func TestChangedSinceListsWhatIsGone(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "m.go", "package g\n")
	rev := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	held := strings.TrimSpace(gitIn(t, work, "rev-parse", rev+":m.go"))
	evCommit(t, work, map[string]string{"m.go": "", "n.go": "package g\n\nfunc One() {}\n"})
	for _, ref := range []string{"HEAD", ""} {
		got, err := (&trees{root: work}).changedSince(rev, ref)
		if err != nil || !slices.Contains(got, changedGo{file: "m.go", draft: held, gone: true}) {
			t.Errorf("changed %+v (%v), want m.go gone, as %s in the draft", got, err, held)
		}
	}
}

// A git answer that cannot be read is unread, never a head with nothing new.
func TestChangedSinceAnAnswerNotReadIsAnError(t *testing.T) {
	t.Run("a line of another shape", func(t *testing.T) {
		work := ciRepo(t)
		fakeGit(t, `a b c d e f\0m.go\0`)
		if got, err := (&trees{root: work}).changedSince("HEAD", ""); err == nil {
			t.Errorf("changed %+v, want an error", got)
		}
	})
	t.Run("the untracked files not listed", func(t *testing.T) {
		work := ciRepo(t)
		ciPut(t, work, "new.go", "package g\n")
		// One git read is left: the diff is answered, the listing is not.
		got, err := (&trees{root: work, work: maxWork - 1}).changedSince("HEAD", "")
		if err == nil {
			t.Errorf("changed %+v, want an error", got)
		}
	})
}

// A list of arrivals that could not be completed is an error naming what could
// not be read, never a shorter list.
func TestHeadGoneArrivalsNotReadSaysWhatWasNot(t *testing.T) {
	const two = "package g\n\nfunc Two() {}\n"
	// during runs between the listing of the changed files and their reading.
	during := func(t *testing.T, act func(), with error) {
		t.Helper()
		real := gitBlobs
		t.Cleanup(func() { gitBlobs = real })
		gitBlobs = func(dir string, ids []string) ([][]byte, error) {
			act()
			blobs, err := real(dir, ids)
			if err != nil {
				return nil, err
			}
			return blobs, with
		}
	}
	want := func(t *testing.T, work, rev, base, said string) {
		t.Helper()
		got, err := (&trees{root: work}).arrivals(rev, "", base)
		if err == nil || !strings.HasPrefix(err.Error(), said) {
			t.Errorf("arrivals %+v (%v), want an error saying %q", got, err, said)
		}
	}
	repo := func(t *testing.T) string {
		work := ciRepo(t)
		ciCommit(t, work, "m.go", "package g\n")
		ciPut(t, work, "m.go", two)
		return work
	}
	t.Run("the draft's commit", func(t *testing.T) {
		want(t, repo(t), "", "HEAD", "the draft's commit is not known")
	})
	t.Run("the base", func(t *testing.T) {
		want(t, repo(t), "HEAD", "no-such-base", "the base could not be read: ")
	})
	t.Run("the blobs", func(t *testing.T) {
		work := repo(t)
		during(t, func() {}, errors.New("no answer"))
		want(t, work, "HEAD", "HEAD", "a file changed since the draft could not be read: no answer")
	})
	t.Run("a listed file", func(t *testing.T) {
		work := repo(t)
		during(t, func() {
			if err := os.Remove(filepath.Join(work, "m.go")); err != nil {
				t.Fatal(err)
			}
		}, nil)
		want(t, work, "HEAD", "HEAD", "m.go could not be read: ")
	})
}
