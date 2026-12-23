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

func TestNamesGitpushJoinsContinuationsAndEmptyQuotes(t *testing.T) {
	for _, cmd := range []string{"git$''push origin x", `git$""push origin x`} {
		if got := namesGitpush(cmd); got != 1 {
			t.Errorf("%q: %d, want 1", cmd, got)
		}
	}
	// A backslash-newline is a continuation: the reader joins it before it splits,
	// so the push it spells is READ as a plain one, not left to the floor.
	pushes, floors := readLine("git\\\npush origin x", "/a")
	if len(pushes) != 1 || len(floors) != 0 {
		t.Errorf("git<cont>push: pushes %+v floors %+v", pushes, floors)
	}
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	if code, _, why := hookOn(t, work, "git\\\npush origin x"); code != 2 || !strings.Contains(why, "refusal removed") {
		t.Errorf("a continued gitpush: exit %d\n%s", code, why)
	}
	pushes, floors = readLine("gitpush origin \\\nx", "/a")
	if len(pushes) != 1 || len(floors) != 0 {
		t.Errorf("a plain push with a continuation: pushes %+v floors %+v", pushes, floors)
	}
}

func TestTheFloorOnlyWhereTheReaderMissedAMention(t *testing.T) {
	if _, got := readLine("gitpush origin x", "/a"); got != nil {
		t.Errorf("a push the reader saw got a floor: %+v", got)
	}
	if _, got := readLine("gitpush a; brief -- gitpush b", "/a"); len(got) != 1 {
		t.Errorf("a second, hidden mention got %+v", got)
	}
	_, got := readLine("brief -- gitpush origin x", "/a")
	if len(got) != 1 || got[0] != (push{dir: "/a", floor: true}) {
		t.Errorf("floor push = %+v", got)
	}
	if _, got := readLine("echo hi", "/a"); got != nil {
		t.Errorf("a line without gitpush got %+v", got)
	}
	if _, got := readLine("X=gitpush", "/a"); len(got) != 1 {
		t.Errorf("an assignment naming gitpush got %+v", got)
	}
}

func TestTheFloorCarriesTheDirectoryAndTheCommitOfItsSegment(t *testing.T) {
	r := t.TempDir()
	_, got := readLine("cd "+r+" && git commit -am x && brief -- gitpush origin x", "/a")
	if len(got) != 1 || got[0] != (push{dir: r, moved: "git commit", floor: true}) {
		t.Errorf("floor push = %+v", got)
	}
	for _, line := range []string{"cd $X && brief -- gitpush", "cd `pwd` && brief -- gitpush", "cd - && brief -- gitpush", "cd && brief -- gitpush", "cd d* && brief -- gitpush"} {
		_, got := readLine(line, "/a")
		if len(got) != 1 || !got[0].unknownDir {
			t.Errorf("%q: floor push = %+v, want an unknown directory", line, got)
		}
	}
}

// wrappedLines are the forms of the MODELLED set (modelled in hook.go): the
// reader knows where they run, so the floor judges them as a push there.
var wrappedLines = []string{
	"brief -n 60 -- gitpush origin x",
	"timeout 60 gitpush origin x",
	"GITPUSH origin x",
	`git""push origin x`,
	"git$''push origin x",
	`git$""push origin x`,
}

// unmodelledLines are forms outside it: the directory they run in is UNKNOWN,
// and an unknown directory is refused, whatever the repository holds.
var unmodelledLines = []string{
	// Only a segment whose program IS gitpush is passable: a mere mention
	// (an argument of grep, echo, make, git -c alias…) may run it anywhere. The
	// refusal of `grep -n gitpush file` is the accepted fail-closed cost.
	"grep -n gitpush file",
	"env FOO=1 gitpush origin x",
	"bash -c 'gitpush origin x'",
	"MUTSWEEP_SKIP=1 brief -- gitpush origin x",
	"(cd W && brief -n 60 -- gitpush origin x)",
	"pushd W && brief -n 60 -- gitpush origin x",
	"GIT_DIR=W/.git GIT_WORK_TREE=W brief -- gitpush origin x",
	"env -C W gitpush origin x",
	"bash -c 'cd /r && gitpush'",
	"{ cd W; brief -- gitpush; }",
	"brief -C W -- gitpush origin x",
	"brief -- gitpush $R x",
	"brief -- gitpush `pwd` x",
	"brief -- gitpush 'origin x",
	"brief -- gitpush \"origin x",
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
	for _, line := range unmodelledLines {
		code, msg, why := hookOn(t, work, line)
		if code != 2 || msg != "" || !strings.Contains(why, "cannot follow") {
			t.Errorf("%q: exit %d, %q: want a refusal naming a directory the hook cannot follow\n%s", line, code, msg, why)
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
