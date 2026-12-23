package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A Refusal-Removed trailer answers ONE removal: "<file>:<func>: <condition>:
// <reason>", one line per removed condition.

const (
	tcTwo = `package g

func F(a int) int {
	if a < 0 {
		return 0
	}
	if a > 9 {
		return 9
	}
	return a
}
`
	tcFirstGone = `package g

func F(a int) int {
	if a > 9 {
		return 9
	}
	return a
}
`
	tcNone = `package g

func F(a int) int {
	return a
}
`
	// Two guards whose conditions hold a colon and a raw-string backtick, and a plain one.
	tcColons = "package g\n\nimport \"errors\"\n\nfunc K(s string, m map[string]int) error {\n" +
		"\tif s == `a:b` {\n\t\treturn errors.New(\"x\")\n\t}\n" +
		"\tif m[\"k:v\"] > 0 {\n\t\treturn errors.New(\"y\")\n\t}\n\treturn nil\n}\n"
	tcColonsNone = "package g\n\nfunc K(s string, m map[string]int) error {\n\treturn nil\n}\n"
	tcSame       = `package g

func F(a int) int {
	if a < 0 {
		return 0
	}
	if a < 0 {
		return 1
	}
	return a
}
`
)

// tcCommit writes the files of a later commit on the branch.
func tcCommit(t *testing.T, work, name, body string, args ...string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(work, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "add", "-A")
	gitIn(t, work, append([]string{"commit", "-m", "later"}, args...)...)
}

// tcJudged judges, and turns a panic of the judge into a test error.
func tcJudged(t *testing.T, work string) (v verdictOf) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("the judge panicked: %v", r)
		}
	}()
	return judged(t, work)
}

func TestOneTrailerAnswersOneRemovalNotEveryRemovalOfTheFunction(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": tcTwo}, map[string]string{"g.go": tcNone},
		"-m", "Refusal-Removed: g.go:F: a < 0: callers check")
	v := tcJudged(t, work)
	if got := removedOf(v); len(got) != 1 || !strings.Contains(got[0], "if a > 9") || len(v.allowed) != 1 || !strings.Contains(v.allowed[0], "if a < 0") {
		t.Errorf("removed %q allowed %q, want a > 9 refused and a < 0 allowed", got, v.allowed)
	}
}

func TestAnOldFormTrailerAnswersNothingAndSaysSo(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": tcTwo}, map[string]string{"g.go": tcNone},
		"-m", "Refusal-Removed: g.go:F: callers check")
	v := tcJudged(t, work)
	if len(v.removed) != 2 || len(v.allowed) != 0 || len(v.unmatched) != 1 {
		t.Fatalf("removed %q allowed %q unmatched %q", removedOf(v), v.allowed, v.unmatched)
	}
	code, _, why := hookOn(t, work, "gitpush")
	if code != 2 || !strings.Contains(why, "names no removed condition") {
		t.Errorf("exit %d, the unmatched line is not said:\n%s", code, why)
	}
}

func TestTheRemedyPrintsTheExactLineToWrite(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": tcTwo}, map[string]string{"g.go": tcNone})
	_, _, why := hookOn(t, work, "gitpush")
	for _, want := range []string{"Refusal-Removed: g.go:F: a < 0: <reason>", "Refusal-Removed: g.go:F: a > 9: <reason>"} {
		if !strings.Contains(why, want) {
			t.Errorf("the remedy does not print %q:\n%s", want, why)
		}
	}
}

func TestAConditionWithColonsAndABacktickIsMatchedByPrefix(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": tcColons}, map[string]string{"g.go": tcColonsNone})
	var colon, other string
	for _, r := range tcJudged(t, work).removed {
		if strings.Contains(r.cond, "`") {
			colon = r.cond
		} else {
			other = r.cond
		}
	}
	if !strings.Contains(colon, ":") || !strings.Contains(other, ":") {
		t.Fatalf("control: conditions %q and %q hold no colon", colon, other)
	}
	for _, tc := range []struct{ answered, left string }{{colon, other}, {other, colon}} {
		work := removalRepo(t, map[string]string{"g.go": tcColons}, map[string]string{"g.go": tcColonsNone},
			"-m", "Refusal-Removed: g.go:K: "+tc.answered+": reviewed: see #1")
		v := tcJudged(t, work)
		if got := removedOf(v); len(got) != 1 || !strings.Contains(got[0], tc.left) || len(v.allowed) != 1 || !strings.Contains(v.allowed[0], "reviewed: see #1") {
			t.Errorf("answering %q: removed %q allowed %q", tc.answered, got, v.allowed)
		}
	}
}

func TestTwoRemovalsOfOneConditionNeedTwoLines(t *testing.T) {
	line := "Refusal-Removed: g.go:F: a < 0: callers check"
	one := tcJudged(t, removalRepo(t, map[string]string{"g.go": tcSame}, map[string]string{"g.go": tcNone}, "-m", line))
	if len(one.removed) != 1 || len(one.allowed) != 1 {
		t.Errorf("one line: removed %q allowed %q, want one answered and one refused", removedOf(one), one.allowed)
	}
	two := tcJudged(t, removalRepo(t, map[string]string{"g.go": tcSame}, map[string]string{"g.go": tcNone}, "-m", line+"\n"+line))
	if len(two.removed) != 0 || len(two.allowed) != 2 || len(two.unmatched) != 0 {
		t.Errorf("two lines: removed %q allowed %q unmatched %q", removedOf(two), two.allowed, two.unmatched)
	}
}

func TestALaterCommitRemovingAnotherGuardOfTheFunctionIsNotAnswered(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": tcTwo}, map[string]string{"g.go": tcFirstGone},
		"-m", "Refusal-Removed: g.go:F: a < 0: callers check")
	if v := tcJudged(t, work); len(v.removed) != 0 || len(v.allowed) != 1 {
		t.Fatalf("control: removed %q allowed %q", removedOf(v), v.allowed)
	}
	tcCommit(t, work, "g.go", tcNone)
	v := tcJudged(t, work)
	if got := removedOf(v); len(got) != 1 || !strings.Contains(got[0], "if a > 9") {
		t.Errorf("removed %q allowed %q, want a > 9 refused", got, v.allowed)
	}
}
