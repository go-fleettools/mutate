package main

import (
	"path/filepath"
	"testing"
)

// ciCopies holds two copies of one guard (same function, condition and body).
const ciCopies = "package g\n\nfunc Run(f func() error) error {\n\terr := f()\n\tif err != nil {\n\t\treturn err\n\t}\n\terr = f()\n\tif err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n"

// dvSweepCopies files, as a deletion sweep, the verdict v for the copies of
// ciCopies listed by index (a -only or -diff sweep that reached only those).
func dvSweepCopies(t *testing.T, work string, v verdict, which ...int) {
	t.Helper()
	fns, err := funcsOf(".", "n.go", []byte(ciCopies))
	if err != nil {
		t.Fatal(err)
	}
	var rs []result
	for _, fn := range fns {
		if len(fn.refs) == 0 {
			continue // the package level
		}
		if len(fn.refs) != 2 {
			t.Fatalf("want two copies, got %d", len(fn.refs))
		}
		for _, i := range which {
			rs = append(rs, result{guard: guard{file: "n.go", line: fn.refs[i].line, cond: fn.refs[i].cond}, verdict: v})
		}
	}
	if err := noteBranchAs(filepath.Join(work, "n.go"), []byte(ciCopies), rs, true); err != nil {
		t.Fatal(err)
	}
}

func dvCopiesAmendedAway(t *testing.T, work string) verdictOf {
	t.Helper()
	ciCommit(t, work, "n.go", ciCopies)
	ciPut(t, work, "n.go", ciNone)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit n.go")
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	return dvRemoved(rootOf(t, work), base)
}

// ⛔ A later partial sweep (-only, -diff) that caught ONE copy of a guard does not
// replace what an earlier sweep found of another copy that survived (review of #83).
func TestAPartialCaughtSweepOfOneCopyDoesNotLiftAnotherCopysSurvived(t *testing.T) {
	work := ciRepo(t)
	ciPut(t, work, "n.go", ciCopies)
	dvSweepCopies(t, work, survived, 0, 1)
	dvSweepCopies(t, work, caught, 1)
	if got := dvCopiesAmendedAway(t, work); len(got.removed) != 1 {
		t.Fatalf("copy 0 survived, copy 1 caught later: removed %q unread %q failed %q", removedOf(got), got.unread, got.failed)
	}
}

// Control: a sweep that judged EVERY copy and caught them all settles the draft.
func TestASweepOfEveryCopyCaughtStillSettlesItsDraft(t *testing.T) {
	work := ciRepo(t)
	ciPut(t, work, "n.go", ciCopies)
	dvSweepCopies(t, work, survived, 0, 1)
	dvSweepCopies(t, work, caught, 0, 1)
	if got := dvCopiesAmendedAway(t, work); len(got.removed) != 0 {
		t.Fatalf("every copy caught: removed %q", removedOf(got))
	}
}

// A partial sweep that finds a doubt still files it.
func TestAPartialSurvivedSweepStillFilesItsDoubt(t *testing.T) {
	work := ciRepo(t)
	ciPut(t, work, "n.go", ciCopies)
	dvSweepCopies(t, work, caught, 0, 1)
	dvSweepCopies(t, work, survived, 1)
	if got := dvCopiesAmendedAway(t, work); len(got.removed) != 1 {
		t.Fatalf("caught then a copy survived: removed %q unread %q failed %q", removedOf(got), got.unread, got.failed)
	}
}

// ⛔ A caught swept with production code, a helper or go.mod that differs from HEAD
// is filed unread (review of #83): the change can be thrown away afterwards.
func TestACaughtVerdictSweptWithAnUncommittedProductionChangeIsNotCaught(t *testing.T) {
	for name, tc := range map[string]struct {
		committed map[string]string
		then      func(t *testing.T, work string)
	}{
		"a tracked production file edited": {nil, func(t *testing.T, work string) {
			ciPut(t, work, "h.go", "package g\n\nfunc H() int { return 2 }\n")
		}},
		"go.mod edited": {map[string]string{"go.mod": "module g\n\ngo 1.22\n"}, func(t *testing.T, work string) {
			ciPut(t, work, "go.mod", "module g\n\ngo 1.23\n")
		}},
		"a new helper file": {nil, func(t *testing.T, work string) {
			ciPut(t, work, "helper.go", "package g\n\nfunc Helper() {}\n")
		}},
		"a tracked non-Go file edited": {map[string]string{"data.txt": "a\n"}, func(t *testing.T, work string) {
			ciPut(t, work, "data.txt", "b\n")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := drTested(t, tc.committed, tc.then); len(got.removed) != 1 || len(got.unread) != 0 || len(got.failed) != 0 {
				t.Fatalf("removed %q (want 1) unread %q failed %q", removedOf(got), got.unread, got.failed)
			}
		})
	}
}
