package main

import (
	"strings"
	"testing"
)

// A push the gate does not SEE is a push it allows in silence. 2026-12-13: a
// commit that added a refusal line went out through `gitpush` with no sweep at its
// bytes, and the hook run by hand over the same state refused it -- so the judging
// was sound and the reading of the command line was the hole. guard-bash itself
// tells an agent to wrap a command in `brief -n N -- <cmd>`, a form pushesIn read
// as a command named `brief`.
func TestPushesInSeesAGitpushBehindAWrapper(t *testing.T) {
	for _, cmd := range []string{
		"brief -n 20 -- gitpush origin x",
		"brief -n 20 --head -- gitpush origin x",
		"env FOO=1 gitpush origin x",
		"env -i FOO=1 gitpush origin x",
		"time gitpush origin x",
		"command gitpush origin x",
		"nohup gitpush origin x",
		"exec gitpush origin x",
		"timeout 60 gitpush origin x",
		"timeout -k 5 60 gitpush origin x",
		"nice -n 5 gitpush origin x",
		"(gitpush origin x)",
		"( gitpush origin x )",
		"{ gitpush origin x; }",
		"if true; then gitpush origin x; fi",
		"for b in x; do gitpush origin $b; done",
		"! gitpush origin x",
		"bash -c 'gitpush origin x'",
		`sh -c "cd /r && gitpush origin x"`,
		"brief -n 5 -- env FOO=1 gitpush origin x",
	} {
		if got := pushesIn(cmd, "/a"); len(got) != 1 {
			t.Errorf("%q: %d pushes %+v, want 1: the gate would not see it", cmd, len(got), got)
		}
	}
}

// What a wrapper carries is read as it is without one: the waiver, where the shell
// runs, and a HEAD that moved earlier on the line.
func TestAWrappedPushKeepsItsWaiverItsDirectoryAndItsMove(t *testing.T) {
	for _, tc := range []struct {
		cmd  string
		want push
	}{
		{"MUTSWEEP_SKIP=1 brief -n 9 -- gitpush origin x", push{dir: "/a", skip: true}},
		{"env MUTSWEEP_SKIP=1 gitpush origin x", push{dir: "/a", skip: true}},
		{"MUTSWEEP_SKIP=0 brief -- gitpush origin x", push{dir: "/a"}},
		{"git commit -qm x && brief -- gitpush origin x", push{dir: "/a", moved: "git commit"}},
		{"bash -c 'git commit -qm x && gitpush origin x'", push{dir: "/a", moved: "git commit"}},
	} {
		got := pushesIn(tc.cmd, "/a")
		if len(got) != 1 || got[0] != tc.want {
			t.Errorf("%q: %+v, want [%+v]", tc.cmd, got, tc.want)
		}
	}
}

// Words that merely CONTAIN the program's name, or a wrapper with nothing to
// wrap, are not pushes: the reading must not turn into a search for the word.
func TestAWrapperAroundSomethingElseIsNotAPush(t *testing.T) {
	for _, cmd := range []string{
		"brief -n 5 -- git status",
		"brief -n 5 -- echo gitpush",
		"env FOO=1 ls",
		"time grep gitpush notes.txt",
		"bash -c 'echo gitpush'",
		"bash script.sh gitpush",
		"timeout 60",
		"env",
		"brief",
		"(echo gitpush)",
	} {
		if got := pushesIn(cmd, "/a"); len(got) != 0 {
			t.Errorf("%q: %d pushes %+v, want none", cmd, len(got), got)
		}
	}
}

// End to end, with the real gate: the refusal a bare `gitpush` earns is earned
// behind a wrapper too.
func TestAWrappedPushIsRefusedLikeABareOne(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	bare, _, bareWhy := hookOn(t, work, "gitpush")
	if bare != 2 {
		t.Fatalf("the fixture's bare push is not refused (exit %d): the comparison below means nothing:\n%s", bare, bareWhy)
	}
	for _, cmd := range []string{"brief -n 20 -- gitpush", "(gitpush)", "bash -c 'gitpush'"} {
		code, _, why := hookOn(t, work, cmd)
		if code != 2 || !strings.Contains(why, "never swept as committed") {
			t.Errorf("%q: exit %d, want the refusal the bare push earns:\n%s", cmd, code, why)
		}
	}
}
