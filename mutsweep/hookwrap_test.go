package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// Each wrapper spelling must reach the push: v0.21.3 judged NOTHING for these
// (a reviewer of #53 found `brief -n 40 -- gitpush …` going through).
func TestWrappedPushesAreFound(t *testing.T) {
	for _, cmd := range []string{
		"brief -n 40 -- gitpush origin x </dev/null",
		"brief -- gitpush origin x",
		"env FOO=1 gitpush origin x",
		"env -i -u A FOO=1 gitpush origin x",
		"timeout 60 gitpush origin x",
		"timeout -s KILL -k 5 60 gitpush origin x",
		"nice -n 5 gitpush origin x",
		"nice -5 gitpush origin x",
		"nohup gitpush origin x",
		"command gitpush origin x",
		"command -p gitpush origin x",
		"exec gitpush origin x",
		"exec -a n gitpush origin x",
		"time gitpush origin x",
		"time -p gitpush origin x",
		"stdbuf -oL gitpush origin x",
		"stdbuf -o L -- gitpush origin x",
		"/abs/path/gitpush origin x",
		"brief -n 3 -- env A=1 timeout 9 nice nohup /abs/gitpush x",
	} {
		got := pushesIn(cmd, "/a")
		if len(got) != 1 || got[0].dir != "/a" {
			t.Errorf("%q: pushes %+v, want one in /a", cmd, got)
		}
		if u := unreadPushes(cmd); len(u) != 0 {
			t.Errorf("%q: also reported unreadable %q", cmd, u)
		}
	}
	// The waiver survives a wrapper, and a wrapped git commit still moves HEAD.
	if got := pushesIn("env MUTSWEEP_SKIP=1 gitpush", "/a"); len(got) != 1 || !got[0].skip {
		t.Errorf("waiver lost behind env: %+v", got)
	}
	if got := pushesIn("brief -- git commit -m x && gitpush", "/a"); len(got) != 1 || got[0].moved != "git commit" {
		t.Errorf("wrapped commit not seen: %+v", got)
	}
}

// Fail closed: a push the argv reading cannot reach is reported, not allowed.
func TestUnreadablePushesAreReported(t *testing.T) {
	for _, cmd := range []string{
		`sh -c "gitpush origin x"`,
		`bash -c 'cd /r && gitpush origin x'`,
		`xargs gitpush`,
		`eval gitpush origin x`,
		`eval "git push origin x"`,
		`brief -n 40 gitpush origin x`, // no `--`: the command cannot be found
		`nice -n gitpush`,              // option eating the word: nothing readable
		`cp x ~/.local/bin/gitpush`,    // a word with the basename: refused, said
		`find . -exec gitpush {} +`,
	} {
		if u := unreadPushes(cmd); len(u) == 0 {
			t.Errorf("%q: allowed, want refused", cmd)
		}
	}
}

// A word that merely contains the name, a message about it, or a command that
// never runs its arguments, stays allowed.
func TestFalsePositivesStayAllowed(t *testing.T) {
	for _, cmd := range []string{
		"cat gitpush.md",
		"ls ~/.local/bin",
		"ls ~/.local/bin/gitpush",
		"go test ./... -run TestGitpush",
		"go run ./cmd/gitpush",
		"echo gitpush",
		"grep -n gitpush notes.txt",
		"git push origin x",
		`git commit -m "document gitpush"`,
		"command -v gitpush",
		"vim gitpush-notes.txt",
		"vim x_gitpush",
		"echo legit push",
		"cd /x/gitpush && ls",
		"ls",
		"",
	} {
		if u := unreadPushes(cmd); len(u) != 0 {
			t.Errorf("%q: refused %q, want allowed", cmd, u)
		}
		if got := pushesIn(cmd, "/a"); len(got) != 0 {
			t.Errorf("%q: seen as a push %+v", cmd, got)
		}
	}
}

func TestHasToken(t *testing.T) {
	for _, tc := range []struct {
		s, tok string
		want   bool
	}{
		{"gitpush", "gitpush", true},
		{"x gitpush.md gitpush", "gitpush", true}, // the second one counts
		{"gitpush.md", "gitpush", false},
		{"agitpush", "gitpush", false},
		{"/bin/gitpush x", "gitpush", true},
		{"legit push", "git push", false},
		{`sh -c "git push"`, "git push", true},
	} {
		if got := hasToken(tc.s, tc.tok); got != tc.want {
			t.Errorf("hasToken(%q, %q) = %v", tc.s, tc.tok, got)
		}
	}
}

func TestSkipFlagsOptionMissingItsValue(t *testing.T) {
	if got := skipFlags([]string{"-n"}, "-n"); len(got) != 0 {
		t.Errorf("got %q, want nothing", got)
	}
	// `--` ends the options: what follows is the operand, even when it looks like a flag.
	if got := skipFlags([]string{"--", "-x"}); len(got) != 1 || got[0] != "-x" {
		t.Errorf("got %q, want [-x]", got)
	}
	// The wrappers on nothing at all, and the exact words they leave.
	for name, w := range wrappers {
		if got := w(nil); len(got) != 0 && name != "command" {
			t.Errorf("%s on nothing: %q", name, got)
		}
	}
	if got := wrappers["env"]([]string{"A=1", "-i", "B=2", "x"}); len(got) != 1 || got[0] != "x" {
		t.Errorf("env: %q", got)
	}
	if got := wrappers["timeout"]([]string{"-s", "KILL", "9", "x", "y"}); len(got) != 2 || got[0] != "x" {
		t.Errorf("timeout: %q", got)
	}
	if got := wrappers["nice"]([]string{"-n", "5", "x"}); len(got) != 1 || got[0] != "x" {
		t.Errorf("nice: %q", got)
	}
	if got, skip, _ := unwrap([]string{"env", "MUTSWEEP_SKIP=1"}); len(got) != 0 || !skip {
		t.Errorf("unwrap env with nothing to run: %q %v", got, skip)
	}
	if got := skipFlags([]string{"-", "x"}); len(got) != 2 {
		t.Errorf("a lone dash is an operand, got %q", got)
	}
	if got := wrappers["timeout"]([]string{"-s"}); len(got) != 0 {
		t.Errorf("timeout without a duration: %q", got)
	}
}

// End to end: the hook exits 2 on an unreadable push, with the phrase and the
// command, even with the waiver; and stays silent on a plain command.
func TestTheHookRefusesAPushItCannotRead(t *testing.T) {
	for _, cmd := range []string{
		`sh -c "gitpush origin x"`,
		`MUTSWEEP_SKIP=1 sh -c "gitpush origin x"`,
		`ls && xargs gitpush`,
	} {
		b, _ := json.Marshal(map[string]any{"tool_name": "Bash", "cwd": "/",
			"tool_input": map[string]string{"command": cmd}})
		var out, errOut bytes.Buffer
		code := hookMain(bytes.NewReader(b), &out, &errOut)
		if code != 2 || !strings.Contains(errOut.String(), "a push the hook cannot read") || !strings.Contains(errOut.String(), "gitpush") {
			t.Errorf("%q: exit %d, stderr %q", cmd, code, errOut.String())
		}
	}
}

// ⭐ The reproduced case, end to end against a real repository: with `brief`
// the verdict is the one the bare command gets.
func TestABriefWrappedPushIsJudgedLikeABareOne(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	bare, _, bareWhy := hookOn(t, work, "gitpush origin feature")
	wrapped, _, wrappedWhy := hookOn(t, work, "brief -n 40 -- gitpush origin feature </dev/null")
	if bare != 2 || wrapped != 2 || bareWhy != wrappedWhy {
		t.Fatalf("bare exit %d, wrapped exit %d\nbare:\n%s\nwrapped:\n%s", bare, wrapped, bareWhy, wrappedWhy)
	}
}

func TestSplitSegmentsRespectsBalancedQuotes(t *testing.T) {
	for _, tc := range []struct {
		cmd  string
		want int
	}{
		{`bash -c 'cd r && gitpush x'`, 1},
		{`git commit -m "a; b | c"`, 1},
		{`echo "a \" ; b" && gitpush`, 2},
		{`echo a\;b; gitpush`, 2},
		{`a || b | c ; d && e` + "\nf", 6},
		// An open quote cannot be trusted: cut naively, which over-splits.
		{`echo it's; gitpush`, 2},
	} {
		if got := splitSegments(tc.cmd); len(got) != tc.want {
			t.Errorf("%q: %d segments %q, want %d", tc.cmd, len(got), got, tc.want)
		}
	}
	if got := pushesIn(`echo it's; gitpush origin x`, "/a"); len(got) != 1 {
		t.Errorf("a push after an apostrophe was hidden: %+v", got)
	}
}
