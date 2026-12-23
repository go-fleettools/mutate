package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// Round 5: a floor push is passable only when the segment's program IS gitpush
// (a whitelist), and a cd is followed only when it surely runs, in this shell.

func TestAMentionOfGitpushInAnotherProgramIsRefused(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	parent := filepath.Dir(work)
	name := filepath.Base(work)
	lines := []string{
		"git -c alias.p='!cd " + name + " && gitpush origin x' p",
		"git submodule foreach 'cd " + name + " && gitpush origin x'",
		"git rebase --exec 'gitpush origin x' main",
		"git bisect run gitpush origin x",
		"git difftool -x gitpush",
		"timeout 60 make --dir=" + name + " push-gitpush",
		"make --dir=" + name + " gitpush",
		"echo gitpush",
		"xargs gitpush",
	}
	for _, cwd := range []string{parent, work} {
		for _, line := range lines {
			code, _, why := hookOn(t, cwd, line)
			if code != 2 || !strings.Contains(why, "cannot follow") {
				t.Errorf("%q from %s: exit %d, want a refusal naming a directory the hook cannot follow\n%s", line, cwd, code, why)
			}
		}
	}
}

func TestRunsGitpushIsTheWhitelist(t *testing.T) {
	for _, c := range []struct {
		line string
		want bool
	}{
		{"gitpush origin x", true},
		{"/home/u/.local/bin/gitpush origin x", true},
		{"brief -n 60 -- gitpush origin x", true},
		{"time nice -n 5 GITPUSH origin x", true},
		{"git\"\"push origin x", true},
		{"git$''push origin x", true},
		{"git -c alias.p=!gitpush p", false},
		{"make gitpush", false},
		{"echo gitpush", false},
		{"find . -execdir gitpush ;", false},
		{"brief --", false},
		{"", false},
	} {
		if got := runsGitpush(strings.Fields(c.line)); got != c.want {
			t.Errorf("runsGitpush(%q) = %v, want %v", c.line, got, c.want)
		}
	}
}

func TestACdThatMayNotRunInThisShellIsNotFollowed(t *testing.T) {
	dirty := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	clean := newPushRepo(t)
	// Followed wrongly, the line is judged in the clean repository and passes
	// although the shell stays in the one with the removed guard.
	for _, line := range []string{
		"true || cd " + clean + "; gitpush origin x",
		"test -d /nonexistent && cd " + clean + "; gitpush origin x",
		"true || cd " + clean + "; brief -- gitpush origin x",
		"cd " + clean + " | true; gitpush origin x",
		"true | cd " + clean + "; gitpush origin x",
		"cd " + clean + " & gitpush origin x",
	} {
		code, _, why := hookOn(t, dirty, line)
		if code != 2 || !strings.Contains(why, "cannot follow") {
			t.Errorf("%q from the removed-guard repository: exit %d, want a refusal naming a directory the hook cannot follow\n%s", line, code, why)
		}
	}
}

func TestASingleAmpersandIsACut(t *testing.T) {
	dirty := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	clean := newPushRepo(t)
	// The shell runs `cd W` in the foreground: it moves, and W is judged.
	for _, line := range []string{
		"true & cd " + dirty + " && gitpush origin x",
		"echo hi & cd " + dirty + "; gitpush origin x",
	} {
		code, _, why := hookOn(t, clean, line)
		if code != 2 || !strings.Contains(why, "refusal removed") {
			t.Errorf("%q from the clean repository: exit %d, want the removed refusal\n%s", line, code, why)
		}
	}
	for _, c := range []struct {
		line string
		want []string
	}{
		{"a & b", []string{"a ", " b"}},
		{"a && b", []string{"a ", " b"}},
		{"go test 2>&1; ls", []string{"go test 2>&1", " ls"}},
		{"cmd >&2 && ls", []string{"cmd >&2 ", " ls"}},
		{"cmd &> f; ls", []string{"cmd &> f", " ls"}},
		{"a |& b", []string{"a ", " b"}},
		{"a 'b & c'", []string{"a 'b & c'"}},
	} {
		got := splitSegments(c.line)
		if strings.Join(got, "|") != strings.Join(c.want, "|") || len(got) != len(c.want) {
			t.Errorf("splitSegments(%q) = %q, want %q", c.line, got, c.want)
		}
	}
}

func TestSplitOpsRecordsTheOperatorsAroundASegment(t *testing.T) {
	got := splitOps("a && b || c | d |& e & f ; g\nh")
	wantBefore := []string{"", "&&", "||", "|", "|", "&", ";", ";"}
	wantAfter := []string{"&&", "||", "|", "|", "&", ";", ";", ""}
	if len(got) != len(wantBefore) {
		t.Fatalf("splitOps gave %d segments, want %d: %+v", len(got), len(wantBefore), got)
	}
	for i, s := range got {
		if s.before != wantBefore[i] || s.after != wantAfter[i] {
			t.Errorf("segment %d %q: before %q after %q, want %q %q", i, s.text, s.before, s.after, wantBefore[i], wantAfter[i])
		}
	}
	for _, c := range []struct {
		s  segment
		ok bool
	}{
		{segment{}, true},
		{segment{before: ";", after: "&&"}, true},
		{segment{before: "&", after: ";"}, true},
		{segment{before: "&&"}, false},
		{segment{before: "||"}, false},
		{segment{before: "|"}, false},
		{segment{after: "|"}, false},
		{segment{after: "&"}, false},
	} {
		if runsInThisShell(c.s) != c.ok {
			t.Errorf("runsInThisShell(%+v) = %v, want %v", c.s, !c.ok, c.ok)
		}
	}
}
