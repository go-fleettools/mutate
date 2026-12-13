package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// A refspec whose source is `:/<text>` starts with ':' yet is not a deletion:
// git splits at the LAST colon and reads `:/<text>` as a revision (the youngest
// commit whose message matches), so the push carries commits.
func TestColonSlashSourcePushesCommits(t *testing.T) {
	work, commitA := removalRepoFor(t)
	realHostRules(t)
	bare := filepath.Join(t.TempDir(), "r.git")
	gitIn(t, work, "init", "-q", "--bare", bare)
	gitIn(t, work, "push", bare, ":/drop:refs/heads/x")
	if got := strings.TrimSpace(gitIn(t, bare, "rev-parse", "refs/heads/x")); got != commitA {
		t.Fatalf("remote x = %s, want commit A %s", got, commitA)
	}
	for _, line := range []string{
		"gitpush origin :/drop:feat3",
		"gitpush origin :/H0:feat3",
	} {
		code, msg, why := hookOn(t, work, line)
		if code != 2 {
			t.Errorf("%s: exit %d, want the removal refused\nstdout: %s\nstderr: %s", line, code, msg, why)
		}
	}
}

func TestDeleteRefspecMustBeOneColonAndAPlainName(t *testing.T) {
	work, _ := removalRepoFor(t)
	gitIn(t, work, "remote", "add", "known", filepath.Join(t.TempDir(), "x.git"))
	for _, ok := range []string{"known :x", "known :feat/x"} {
		if !deletesOnly(work, ok) {
			t.Errorf("%q must stay delete-only", ok)
		}
	}
	for _, bad := range []string{
		"known :/drop:feat3", "known :a:b", "known :x^", "known :x~1", "known :x@{1}",
		"known :", "known : x", "known :-x", "known :x..y", "known :refs/heads/x y",
	} {
		if deletesOnly(work, bad) {
			t.Errorf("%q must be judged", bad)
		}
	}
}
