package main

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestPushSrcsReadsWhatAGitpushNames(t *testing.T) {
	for _, c := range []struct {
		args       string
		srcs       []string
		all, blind bool
	}{
		{"", nil, false, false},
		{"origin", nil, false, false},
		{"origin feature", []string{"feature"}, false, false},
		{"-u origin feature", []string{"feature"}, false, false},
		{"origin +a:b c", []string{"a", "c"}, false, false},
		{"origin :gone", nil, false, false},
		{"origin tag v1", []string{"refs/tags/v1"}, false, false},
		{"origin tag", []string{"tag"}, false, false}, // a branch named tag
		{"--tags origin", nil, true, false},
		{"--all origin", nil, true, false},
		{"--mirror origin", nil, true, false},
		{"origin refs/tags/*:refs/tags/*", nil, true, false},
		{"-o ci.skip origin x", []string{"x"}, false, false},
		{"--push-option ci.skip origin x", []string{"x"}, false, false},
		{"--repo=u x", []string{"x"}, false, false},
		{"--repo u x", []string{"x"}, false, false},
		{"origin $(git rev-parse HEAD):x", []string{"rev-parse"}, false, true}, // the words the shell would have made of it
		{"origin \"x\"", nil, false, true},
		{"origin `git rev-parse HEAD`", []string{"rev-parse"}, false, true},
		{"origin $BRANCH", nil, false, true},
		{"origin {a,b}", nil, false, true},
	} {
		srcs, all, blind := pushSrcs(strings.Fields(c.args))
		if all != c.all || blind != c.blind || !slices.Equal(srcs, c.srcs) && !(len(srcs) == 0 && len(c.srcs) == 0) {
			t.Errorf("%q: srcs %q all %v blind %v, want %q %v %v", c.args, srcs, all, blind, c.srcs, c.all, c.blind)
		}
	}
}

func TestPushesInKeepsWhatFollowsGitpush(t *testing.T) {
	got := pushesIn("cd /a && gitpush -u origin v0 feature && gitpush", "/b")
	if len(got) != 2 || got[0].args != "-u origin v0 feature" || got[1].args != "" {
		t.Errorf("pushes %+v", got)
	}
}

// What the push names is logged, resolved; what cannot be named makes everything
// made before it published.
func TestRecordPushLogsWhatTheArgumentsName(t *testing.T) {
	work := sweptNewAs(t, caught)
	common := logBegunLongAgo(t, work)
	gitIn(t, work, "tag", "v0")
	old := strings.TrimSpace(gitIn(t, work, "rev-parse", "v0"))
	commitNew(t, work, newUnguarded, "--amend")
	if err := recordPush(work, []string{"origin", "v0"}, false); err != nil {
		t.Fatal(err)
	}
	since, tips, err := readPushLog(common)
	if err != nil || since != 1 || !slices.Contains(tips, old) {
		t.Errorf("a tag: since %d tips %q err %v, want since 1 and %s", since, tips, err, old)
	}
	// A name git cannot resolve: blind.
	if err := recordPush(work, []string{"origin", "nosuchref"}, false); err != nil {
		t.Fatal(err)
	}
	if since, _, err = readPushLog(common); err != nil || since <= 1 {
		t.Errorf("an unresolvable name: since %d err %v", since, err)
	}
	// A source that would read as an option to git is never handed to it: blind.
	if err := os.WriteFile(pushLogAt(common), []byte("since 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := recordPush(work, []string{"origin", "+--all:x"}, false); err != nil {
		t.Fatal(err)
	}
	if since, _, err = readPushLog(common); err != nil || since <= 1 {
		t.Errorf("an option-like source: since %d err %v", since, err)
	}
	// A word that only the shell can expand: blind too.
	if err := os.WriteFile(pushLogAt(common), []byte("since 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := recordPush(work, []string{"origin", "$X:refs/heads/x"}, false); err != nil {
		t.Fatal(err)
	}
	if since, _, err = readPushLog(common); err != nil || since <= 1 {
		t.Errorf("a shell word: since %d err %v", since, err)
	}
	// A plain push is not blind.
	if err := os.WriteFile(pushLogAt(common), []byte("since 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := recordPush(work, []string{"origin", "feature"}, false); err != nil {
		t.Fatal(err)
	}
	if since, _, err = readPushLog(common); err != nil || since != 1 {
		t.Errorf("a plain push: since %d err %v", since, err)
	}
	// --tags logs every ref, the tag on the amended commit included.
	if err := os.WriteFile(pushLogAt(common), []byte("since 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := recordPush(work, []string{"--tags", "origin"}, false); err != nil {
		t.Fatal(err)
	}
	_, tips, err = readPushLog(common)
	if err != nil || !slices.Contains(tips, old) {
		t.Errorf("--tags: tips %q err %v, want %s", tips, err, old)
	}
}

// A push the log cannot record is refused: its commits would leave no record.
func TestAPushWhoseLogCannotBeWrittenIsRefused(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	bin := buildMutate(t)
	var out, errOut strings.Builder
	if c := run([]string{"-dir", work, "-mutate-bin", bin, "--", "go", "test", "./..."}, &out, &errOut); c != 0 {
		t.Fatalf("sweep exited %d", c)
	}
	common, err := commonDir(work)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(pushLogAt(common)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(pushLogAt(common), 0o755); err != nil { // a log that cannot be opened for writing, whoever runs this
		t.Fatal(err)
	}
	code, _, why := hookOn(t, work, "gitpush -u origin feature")
	if code != 2 || !strings.Contains(why, "push log could not be written") {
		t.Errorf("exit %d, said %q", code, why)
	}
}

// A logged tip git no longer has cannot be told apart from the one that pushed the
// commit: every dropped commit counts as published, the refusal stands.
func TestALoggedTipGitNoLongerHasMakesADroppedCommitPublished(t *testing.T) {
	work := sweptNewAs(t, caught)
	common := logBegunLongAgo(t, work)
	f, err := os.OpenFile(pushLogAt(common), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("tip " + strings.Repeat("c", 40) + "\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	commitNew(t, work, newUnguarded, "--amend")
	if got := removedOf(judged(t, work)); len(got) != 1 {
		t.Errorf("a pruned tip in the log: removed = %q", got)
	}
}

// Two sessions that both found no log each wrote a start line: the log is read as
// begun at the later, not as damaged.
func TestAPushLogBegunTwiceIsReadAsBegunAtTheLater(t *testing.T) {
	dir := t.TempDir()
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	if err := os.WriteFile(pushLogAt(dir), []byte("since 5\ntip "+a+"\nsince 9\ntip "+b+"\nsince 7\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	since, tips, err := readPushLog(dir)
	if err != nil || since != 9 || len(tips) != 2 {
		t.Errorf("since %d tips %q err %v", since, tips, err)
	}
	if err := os.WriteFile(pushLogAt(dir), []byte("since 5\nblind x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readPushLog(dir); err == nil || !strings.Contains(err.Error(), "invalid syntax") {
		t.Errorf("a blind line with no time: %v", err)
	}
}

// Mutate#103, third review: the log records what the push NAMES, not only HEAD and
// the local branches. The gate is a PreToolUse hook: it reads the arguments of the
// `gitpush` in the command, there is no pre-push stdin.

// A tag on a commit that is then amended away, pushed through the gate, is a
// published commit: the log must hold it.
func TestReview103cATagOnAnAmendedCommitIsPublishedByTheGate(t *testing.T) {
	work := sweptNewAs(t, caught)
	logBegunLongAgo(t, work)
	gitIn(t, work, "tag", "v0")
	commitNew(t, work, newUnguarded, "--amend")
	if code, _, why := hookOn(t, work, "gitpush origin v0"); code != 0 {
		t.Fatalf("the push was refused: %d %s", code, why)
	}
	gitIn(t, work, "push", "origin", "v0")
	if got := removedOf(judged(t, work)); len(got) != 1 {
		t.Errorf("a tag pushed through the gate, its commit amended away: removed = %q", got)
	}
}

// A raw commit id pushed to a ref from a single-branch clone leaves no tracking
// ref; only the log holds it.
func TestReview103cACommitIdPushedFromASingleBranchCloneIsPublishedByTheGate(t *testing.T) {
	work := sweptNewAs(t, caught)
	logBegunLongAgo(t, work)
	gitIn(t, work, "config", "remote.origin.fetch", "+refs/heads/main:refs/remotes/origin/main")
	sha := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	commitNew(t, work, newUnguarded, "--amend")
	if code, _, why := hookOn(t, work, "gitpush origin "+sha+":refs/heads/x"); code != 0 {
		t.Fatalf("the push was refused: %d %s", code, why)
	}
	gitIn(t, work, "push", "origin", sha+":refs/heads/x")
	if got := removedOf(judged(t, work)); len(got) != 1 {
		t.Errorf("a commit id pushed through the gate, its commit amended away: removed = %q", got)
	}
}
