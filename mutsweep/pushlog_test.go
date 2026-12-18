package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Mutate#103, second review: "never pushed" rests on the push log, not on the
// absence of a remote-tracking ref.

// logBegunLongAgo is a clone whose push log was begun before any commit here.
func logBegunLongAgo(t *testing.T, work string) string {
	t.Helper()
	common, err := commonDir(work)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pushLogAt(common), []byte("since 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return common
}

func TestReview103bPublishedThenTrackingRefDeleted(t *testing.T) {
	work := sweptNewAs(t, caught)
	gitIn(t, work, "push", "origin", "feature")
	gitIn(t, work, "branch", "-dr", "origin/feature")
	commitNew(t, work, newUnguarded, "--amend")
	if got := removedOf(judged(t, work)); len(got) != 1 {
		t.Errorf("published guard, tracking ref deleted: removed = %q", got)
	}
}

func TestReview103bPublishedFromASingleBranchClone(t *testing.T) {
	work := sweptNewAs(t, caught)
	gitIn(t, work, "config", "remote.origin.fetch", "+refs/heads/main:refs/remotes/origin/main")
	gitIn(t, work, "push", "origin", "feature")
	commitNew(t, work, newUnguarded, "--amend")
	if got := removedOf(judged(t, work)); len(got) != 1 {
		t.Errorf("published from a single-branch clone: removed = %q", got)
	}
}

func TestReview103bPublishedByURL(t *testing.T) {
	work := sweptNewAs(t, caught)
	gitIn(t, work, "push", filepath.Join(filepath.Dir(work), "origin.git"), "feature")
	commitNew(t, work, newUnguarded, "--amend")
	if got := removedOf(judged(t, work)); len(got) != 1 {
		t.Errorf("published by URL: removed = %q", got)
	}
}

func TestReview103bPublishedThenPruned(t *testing.T) {
	work := sweptNewAs(t, caught)
	gitIn(t, work, "push", "origin", "feature")
	gitIn(t, filepath.Dir(work), "--git-dir", filepath.Join(filepath.Dir(work), "origin.git"), "update-ref", "-d", "refs/heads/feature")
	gitIn(t, work, "fetch", "--prune", "origin")
	commitNew(t, work, newUnguarded, "--amend")
	if got := removedOf(judged(t, work)); len(got) != 1 {
		t.Errorf("published then pruned: removed = %q", got)
	}
}

// The one case that exempts: the log vouches (begun before the commit, no tip
// reaches it).
func TestADraftMadeAfterTheLogBeganAndReachedByNoTipIsNotPublished(t *testing.T) {
	work := sweptNewAs(t, caught)
	logBegunLongAgo(t, work)
	commitNew(t, work, newUnguarded, "--amend")
	if v := judged(t, work); len(v.removed) != 0 {
		t.Errorf("removed %q", removedOf(v))
	}
}

func TestACommitALoggedTipReachesIsPublishedWhateverTheRefsSay(t *testing.T) {
	work := sweptNewAs(t, caught)
	logBegunLongAgo(t, work)
	if err := recordPush(work, nil, false); err != nil {
		t.Fatal(err)
	}
	commitNew(t, work, newUnguarded, "--amend")
	if got := removedOf(judged(t, work)); len(got) != 1 {
		t.Errorf("a logged tip reaches it: removed = %q", got)
	}
}

// The log vouches for the commit, yet a remote-tracking ref reaches it: the
// remote ref still says published.
func TestARemoteRefReachingACommitMakesItPublishedWhateverTheLogSays(t *testing.T) {
	work := sweptNewAs(t, caught)
	logBegunLongAgo(t, work)
	gitIn(t, work, "push", "origin", "feature")
	commitNew(t, work, newUnguarded, "--amend")
	if got := removedOf(judged(t, work)); len(got) != 1 {
		t.Errorf("a remote ref reaches it: removed = %q", got)
	}
}

func TestACommitOlderThanTheLogIsPublished(t *testing.T) {
	work := sweptNewAs(t, caught)
	common, _ := commonDir(work)
	if err := os.WriteFile(pushLogAt(common), []byte("since 99999999999\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	commitNew(t, work, newUnguarded, "--amend")
	if got := removedOf(judged(t, work)); len(got) != 1 {
		t.Errorf("older than the log: removed = %q", got)
	}
}

func TestAMissingOrDamagedPushLogMeansPublished(t *testing.T) {
	for name, body := range map[string]string{
		"missing":   "",
		"no header": "tip " + strings.Repeat("a", 40) + "\n",
		"bad line":  "since 1\nnonsense\n",
		"bad time":  "since soon\n",
	} {
		t.Run(name, func(t *testing.T) {
			work := sweptNewAs(t, caught)
			common := logBegunLongAgo(t, work)
			if body == "" {
				if err := os.Remove(pushLogAt(common)); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(pushLogAt(common), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			commitNew(t, work, newUnguarded, "--amend")
			if got := removedOf(judged(t, work)); len(got) != 1 {
				t.Errorf("removed = %q", got)
			}
		})
	}
}

// LOW 2: the clean catch is keyed on the function too.
func TestACaughtGuardDoesNotExemptAnIdenticalGuardOfAnotherFunction(t *testing.T) {
	work := sweptNewAs(t, caught)
	logBegunLongAgo(t, work)
	two := newGuarded + strings.Replace(newGuarded, "package g\n\nfunc New", "func Other", 1)
	commitNew(t, work, two)
	gitIn(t, work, "reset", "-q", "--hard", "HEAD~1")
	got := removedOf(judged(t, work))
	if len(got) != 1 || !strings.Contains(got[0], "Other") {
		t.Errorf("removed = %q", got)
	}
}

func TestPushLogRoundTrip(t *testing.T) {
	dir := t.TempDir()
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 64)
	if err := appendPushLog(dir, []string{a, b, a}, false); err != nil {
		t.Fatal(err)
	}
	if err := appendPushLog(dir, []string{b}, false); err != nil {
		t.Fatal(err)
	}
	since, tips, err := readPushLog(dir)
	if err != nil || since <= 0 || len(tips) != 2 || tips[0] != a || tips[1] != b {
		t.Errorf("since %d tips %q err %v", since, tips, err)
	}
	// The error is the one the file system gave, not one made up further down.
	if _, _, err := readPushLog(filepath.Join(dir, "none")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing log: %v", err)
	}
	if err := appendPushLog(filepath.Join(dir, "none"), nil, false); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("an unwritable log: %v", err)
	}
}

// Each shape of damage is refused as what it is.
func TestPushLogDamageIsRefused(t *testing.T) {
	good := "tip " + strings.Repeat("a", 40) + "\n"
	for name, c := range map[string]struct{ log, why string }{
		"a bare number is no start time": {"5\n", "does not begin"},
		"no header":                      {good, "does not begin"},
		"junk line":                      {"since 1\njunk\n", "not a tip"},
		"non-hex tip":                    {"since 1\ntip " + strings.Repeat("z", 40) + "\n", "not a tip"},
		"short tip":                      {"since 1\ntip abc\n", "not a tip"},
		"long tip":                       {"since 1\ntip " + strings.Repeat("a", 65) + "\n", "not a tip"},
		"bad time":                       {"since x\n", "invalid syntax"},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(pushLogAt(dir), []byte(c.log), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, _, err := readPushLog(dir); err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s: err %v, want one holding %q", name, err, c.why)
		}
	}
}

func TestPushLogOverTheBoundIsUnread(t *testing.T) {
	dir := t.TempDir()
	var b strings.Builder
	b.WriteString("since 1\n")
	for i := 0; i <= maxPushTips; i++ {
		n := []byte(strings.Repeat("0", 40))
		for j, v := 39, i; v > 0; j, v = j-1, v/10 {
			n[j] = byte('0' + v%10)
		}
		b.WriteString("tip " + string(n) + "\n")
	}
	if err := os.WriteFile(pushLogAt(dir), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readPushLog(dir); err == nil {
		t.Error("an oversized log was read")
	}
}

func TestRecordPushOfAnythingButARepositoryIsAnError(t *testing.T) {
	// The refusal is the one the common-directory lookup gave, not a later one.
	notRepo := t.TempDir()
	_, want := commonDir(notRepo)
	if err := recordPush(notRepo, nil, false); err == nil || want == nil || err.Error() != want.Error() {
		t.Errorf("a directory that is no repository: %v, want %v", err, want)
	}
	empty := t.TempDir()
	gitIn(t, empty, "init", "-b", "main")
	if err := recordPush(empty, nil, false); err == nil {
		t.Error("recorded a push of an unborn HEAD")
	}
}

// The gate logs what it lets through.
func TestAPushTheGateAllowsIsLogged(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	bin := buildMutate(t)
	var out, errOut strings.Builder
	if c := run([]string{"-dir", work, "-mutate-bin", bin, "--", "go", "test", "./..."}, &out, &errOut); c != 0 {
		t.Fatalf("sweep exited %d", c)
	}
	if code, _, why := hookOn(t, work, "gitpush -u origin feature"); code != 0 {
		t.Fatalf("not allowed: %d %s", code, why)
	}
	common, _ := commonDir(work)
	_, tips, err := readPushLog(common)
	head := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	if err != nil || len(tips) == 0 || tips[0] != head {
		t.Errorf("tips %q err %v, head %s", tips, err, head)
	}
}
