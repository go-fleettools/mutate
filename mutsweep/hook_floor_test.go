package main

import (
	"strings"
	"testing"
)

func TestNamesGitpushReadsEverySpelling(t *testing.T) {
	for _, tc := range []struct {
		cmd  string
		want int
	}{
		{"gitpush origin x", 1},
		{"GITPUSH origin x", 1},
		{`git""push origin x`, 1},
		{`git''push origin x`, 1},
		{`\gitpush origin x`, 1},
		{"brief -n 60 -- gitpush origin x", 1},
		{"gitpush a; gitpush b", 2},
		{"git push origin x", 0},
		{"", 0},
	} {
		if got := namesGitpush(tc.cmd); got != tc.want {
			t.Errorf("%q: %d, want %d", tc.cmd, got, tc.want)
		}
	}
}

func TestFloorPushOnlyWhenTheReaderMissedAMention(t *testing.T) {
	if got := floorPush("gitpush origin x", "/a", 1); got != nil {
		t.Errorf("a push the reader saw got a floor: %+v", got)
	}
	if got := floorPush("gitpush a; brief -- gitpush b", "/a", 1); len(got) != 1 {
		t.Errorf("a second, hidden mention got %+v", got)
	}
	got := floorPush("brief -- gitpush origin x", "/a", 0)
	if len(got) != 1 || got[0] != (push{dir: "/a", floor: true}) {
		t.Errorf("floor push = %+v", got)
	}
	if got := floorPush("echo hi", "/a", 0); got != nil {
		t.Errorf("a line without gitpush got %+v", got)
	}
}

var wrappedLines = []string{
	"brief -n 60 -- gitpush origin x",
	"env FOO=1 gitpush origin x",
	"timeout 60 gitpush origin x",
	"bash -c 'gitpush origin x'",
	"GITPUSH origin x",
	`git""push origin x`,
	"MUTSWEEP_SKIP=1 brief -- gitpush origin x",
	"grep -n gitpush file",
}

func TestTheFloorRefusesAWrappedPushWithARemovedGuard(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	// The plain push is refused the same way: the floor judges what a visible push gets.
	if code, _, why := hookOn(t, work, "gitpush origin x"); code != 2 || !strings.Contains(why, "refusal removed") {
		t.Fatalf("plain gitpush: exit %d\n%s", code, why)
	}
	for _, line := range wrappedLines {
		code, msg, why := hookOn(t, work, line)
		if code != 2 || msg != "" {
			t.Errorf("%q: exit %d, %q, want 2", line, code, msg)
		}
		for _, want := range []string{"refusal removed", "names gitpush through a form the hook does not parse", "judged as a push"} {
			if !strings.Contains(why, want) {
				t.Errorf("%q: refusal does not say %q:\n%s", line, want, why)
			}
		}
	}
}

func TestAPlainPushIsNotTheFloor(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	_, _, why := hookOn(t, work, "gitpush origin x")
	if strings.Contains(why, "does not parse") {
		t.Errorf("a plain push was said to be unparsed:\n%s", why)
	}
}

func TestTheFloorPassesWhereNothingIsUnjudged(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalGuarded + "\n// edited\n"})
	for _, line := range wrappedLines {
		if code, msg, why := hookOn(t, work, line); code != 0 || msg != "" || why != "" {
			t.Errorf("%q in a clean repository: exit %d, %q, %q", line, code, msg, why)
		}
	}
}

func TestTheFloorPassesWhereThereIsNothingToJudge(t *testing.T) {
	dir := t.TempDir() // not a repository
	for _, line := range wrappedLines {
		if code, msg, why := hookOn(t, dir, line); code != 0 || msg != "" || why != "" {
			t.Errorf("%q outside a repository: exit %d, %q, %q", line, code, msg, why)
		}
	}
}
