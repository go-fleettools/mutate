package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Where the push log (#103) meets the fresh base (#104): the remote the base is
// read from is the one the push goes to, and a push the gate refuses leaves nothing
// in the log.

// A redirection is the shell's: it is neither the remote nor an option of the push,
// so the remote the base is read from is the same word the log skips.
func TestPushesInReadsTheRemoteThroughRedirections(t *testing.T) {
	for command, want := range map[string]string{
		"gitpush -u fork feature </dev/null":    "fork",
		"gitpush </dev/null fork feature":       "fork",
		"gitpush 2>&1 -u fork feature":          "fork",
		"gitpush > out.log fork feature":        "fork",
		"gitpush feature":                       "feature",
		"gitpush -f --repo=fork 2>&1":           "fork",
		"gitpush -u fork feature && echo 2>&1 ": "fork",
	} {
		ps := pushesIn(command, t.TempDir())
		if len(ps) != 1 || ps[0].remoteErr != nil || ps[0].remote != want {
			t.Errorf("%q: pushes %+v, want remote %q", command, ps, want)
		}
	}
}

// A push to a second remote is judged against THAT remote and logged by what it
// names: the log holds the commit, and the push went.
func TestAPushToAnotherRemoteIsJudgedThereAndLogged(t *testing.T) {
	work := sweptNewAs(t, caught)
	common := logBegunLongAgo(t, work)
	origin := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	fork := filepath.Join(t.TempDir(), "fork.git")
	gitIn(t, work, "clone", "--bare", origin, fork)
	gitIn(t, work, "remote", "add", "fork", fork)
	gitIn(t, work, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone.git"))
	commitNew(t, work, newUnguarded, "--amend")
	head := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	if code, _, why := hookOn(t, work, "gitpush -u fork feature </dev/null"); code != 0 {
		t.Fatalf("a push to a readable second remote was refused: %d %s", code, why)
	}
	_, tips, err := readPushLog(common)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(tips, head) {
		t.Errorf("the push to fork left %q in the log, want %s", tips, head)
	}
}

// A push whose remote cannot be read is refused, and a refused push is not a sent
// one: its commits do not enter the log, so a later removal of their guard is not
// excused as "published".
func TestARefusedPushLeavesNoTipInTheLog(t *testing.T) {
	work := sweptNewAs(t, caught)
	common := logBegunLongAgo(t, work)
	head := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	gitIn(t, work, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone.git"))
	if code, _, _ := hookOn(t, work, "gitpush origin feature"); code != 2 {
		t.Fatalf("a push whose remote cannot be read: code %d, want 2", code)
	}
	_, tips, err := readPushLog(common)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(tips, head) {
		t.Errorf("a refused push logged its tip %s: %q", head, tips)
	}
	if len(tips) != 0 {
		t.Errorf("a refused push logged %q, want none", tips)
	}
}
