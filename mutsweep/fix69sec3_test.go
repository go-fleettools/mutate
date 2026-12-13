package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRefspecsOfWideningOptionsAreUnparsable(t *testing.T) {
	for _, opt := range []string{"--all", "--mirror", "--tags", "--prune", "-d", "--delete"} {
		if got := refspecsOf([]string{opt, "origin"}); got != unparsableRefs {
			t.Errorf("refspecsOf(%s origin) = %q, want unparsable: it sends more than the words name", opt, got)
		}
		if got := refspecsOf([]string{"origin", "main", opt}); got != unparsableRefs {
			t.Errorf("refspecsOf(origin main %s) = %q, want unparsable", opt, got)
		}
	}
}

func TestSendsHEADFollowsTheConfiguration(t *testing.T) {
	cfg := func(args ...string) string {
		work := newPushRepo(t)
		if len(args) > 0 {
			gitIn(t, work, append([]string{"config"}, args...)...)
		}
		return work
	}
	for _, tc := range []struct {
		name string
		args []string
		want bool
	}{
		{"unset", nil, true},
		{"simple", []string{"push.default", "simple"}, true},
		{"current", []string{"push.default", "current"}, true},
		{"upstream", []string{"push.default", "upstream"}, true},
		{"tracking", []string{"push.default", "tracking"}, true},
		{"matching", []string{"push.default", "matching"}, false},
		{"nothing", []string{"push.default", "nothing"}, false},
		{"unknown", []string{"push.default", "bogus"}, false},
		{"remote push", []string{"remote.origin.push", "refs/heads/*:refs/heads/*"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sendsHEAD(cfg(tc.args...)); got != tc.want {
				t.Errorf("sendsHEAD = %v, want %v", got, tc.want)
			}
		})
	}
	err := errors.New("git config --get x: exit status 128: fatal")
	if exitedOne(err) || !exitedOne(errors.New("git config --get x: exit status 1: ")) {
		t.Error("exitedOne must read exit status 1 exactly, not 128")
	}
}

// A configuration git fails to read (not "unset", which is exit 1) is not a reading
// that HEAD is sent.
func TestSendsHEADUnreadableConfigurationIsNo(t *testing.T) {
	old := gitOut
	defer func() { gitOut = old }()
	for _, tc := range []struct {
		name  string
		first error
		then  error
	}{
		{"regexp read fails", errors.New("git config: exit status 128: bad"), nil},
		{"push.default read fails", errors.New("git config: exit status 1: "), errors.New("git config: exit status 128: bad")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := 0
			gitOut = func(dir string, args ...string) ([]byte, error) {
				n++
				if n == 1 {
					return nil, tc.first
				}
				if tc.then == nil {
					return []byte("simple\n"), nil // what a guard-less reading would go on to accept
				}
				return nil, tc.then
			}
			if sendsHEAD(t.TempDir()) {
				t.Error("sendsHEAD = true on a configuration that could not be read")
			}
		})
	}
}

func TestSharesPushedCommitsUnrelatedTipIsDropped(t *testing.T) {
	work := newPushRepo(t)
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	head := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	if !sharesPushedCommits(work, base, head) {
		t.Error("HEAD itself shares nothing with HEAD")
	}
	if sharesPushedCommits(work, base, base) {
		t.Error("the base holds no commit the base lacks")
	}
	gitIn(t, work, "checkout", "--orphan", "other")
	gitIn(t, work, "commit", "--allow-empty", "-m", "unrelated")
	other := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	gitIn(t, work, "checkout", "feature")
	if sharesPushedCommits(work, base, other) {
		t.Error("an unrelated history shares nothing with HEAD")
	}
	if !sharesPushedCommits(work, base, "not-a-commit") {
		t.Error("a tip that cannot be compared must be kept, not dropped")
	}
}

func TestTrailerSeparatorsConfigDoesNotChangeTheParse(t *testing.T) {
	work := newPushRepo(t)
	gitIn(t, work, "config", "trailer.separators", "=")
	msg := filepath.Join(t.TempDir(), "m")
	if err := os.WriteFile(msg, []byte("subject\n\nbody\n\nMutant-Equivalent: a:b: c: d\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "commit", "--allow-empty", "-F", msg)
	got, err := gitOut(work, "log", "-1", "--format=%(trailers:key=Mutant-Equivalent,valueonly)")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(got)) != "a:b: c: d" {
		t.Errorf("trailer value = %q with trailer.separators set, want the colon reading", got)
	}
}

// A push whose base cannot be found has no range to compare the tips against: it
// resolves nothing (empty, non-nil), it does not keep every tip.
func TestPushedTipsWithoutABaseKeepsNone(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-b", "main")
	gitIn(t, dir, "commit", "--allow-empty", "-m", "one")
	if tips := pushedTips(dir, "HEAD"); tips == nil || len(tips) != 0 {
		t.Errorf("tips = %#v, want an empty non-nil list: no base, no comparison", tips)
	}
}

func TestGitCmdIgnoresGrafts(t *testing.T) {
	cmd := gitCmd(context.Background(), t.TempDir(), "status")
	var graft, replace, comment bool
	for _, e := range cmd.Env {
		if e == "GIT_GRAFT_FILE="+os.DevNull {
			graft = true
		}
	}
	for _, a := range cmd.Args {
		replace = replace || a == "--no-replace-objects"
		comment = comment || a == "core.commentChar=#"
	}
	if !graft || !replace || !comment {
		t.Errorf("gitCmd graft=%v replace=%v commentChar=%v, want all pinned", graft, replace, comment)
	}
	t.Setenv("GIT_GRAFT_FILE", "/some/where")
	for _, e := range gitCmd(context.Background(), t.TempDir(), "status").Env {
		if e == "GIT_GRAFT_FILE=/some/where" {
			t.Error("the caller's GIT_GRAFT_FILE reached git")
		}
	}
}

func TestGitBudgetRefusesWhenExhausted(t *testing.T) {
	work := newPushRepo(t)
	b := &gitBudget{left: 2}
	for i := 0; i < 2; i++ {
		if _, err := b.git(work, "rev-parse", "HEAD"); err != nil {
			t.Fatalf("read %d refused: %v", i, err)
		}
	}
	if b.out {
		t.Error("out set before the budget ran out")
	}
	if _, err := b.git(work, "rev-parse", "HEAD"); !errors.Is(err, errGitBudget) {
		t.Errorf("third read err = %v, want errGitBudget", err)
	}
	if !b.out || b.left != 0 {
		t.Errorf("out=%v left=%d, want out and 0 left", b.out, b.left)
	}
}
