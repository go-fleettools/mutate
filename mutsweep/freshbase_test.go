package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// advanceOrigin makes origin's main one commit newer, from a second clone, the
// way another person's merge does. It returns the new tip and the old one.
func advanceOrigin(t *testing.T, work string, files map[string]string) (tip, old string) {
	t.Helper()
	origin := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	old = strings.TrimSpace(gitIn(t, work, "rev-parse", "origin/main"))
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, filepath.Dir(other), "clone", "-q", "-b", "main", origin, other)
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(other, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, other, "add", ".")
	gitIn(t, other, "commit", "-m", "another merge")
	gitIn(t, other, "push", "-q", "origin", "main")
	tip = strings.TrimSpace(gitIn(t, other, "rev-parse", "HEAD"))
	return tip, old
}

func refusedWith(t *testing.T, work, want string) {
	t.Helper()
	code, out, errOut := hookOn(t, work, "gitpush origin feature")
	if code != 2 {
		t.Fatalf("exit %d, want 2 (a push whose base cannot be established is refused)\n%s%s", code, out, errOut)
	}
	if !strings.Contains(out+errOut, want) {
		t.Errorf("the refusal does not say %q:\n%s%s", want, out, errOut)
	}
}

// ⭐ THE PEER CASE. main moved (it now holds the second guard, which the branch
// carries too), the branch was rebuilt on that main, and the local origin/main is
// older than the commit the branch sits on. Against that older ref the second
// guard looks like the push's own and unswept; against the remote's tip it is not.
func TestAStaleLocalBaseChargesNothingMainAlreadyHolds(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	gitIn(t, work, "checkout", "-q", "main")
	gitIn(t, work, "branch", "-D", "feature")
	tip, old := advanceOrigin(t, work, map[string]string{"g.go": guardedTwo, "g_test.go": heldTest})
	gitIn(t, work, "fetch", "-q", "origin")
	gitIn(t, work, "checkout", "-q", "-b", "feature", tip)
	if err := os.WriteFile(filepath.Join(work, "NOTES.md"), []byte("notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "notes")
	// The local ref goes back to what it was before the fetch: the stale memory.
	gitIn(t, work, "update-ref", "refs/remotes/origin/main", old)

	if code, out, errOut := hookOn(t, work, "gitpush origin feature"); code != 0 {
		t.Fatalf("exit %d: the push adds one markdown file, and the guard main already holds was charged to it\n%s%s", code, out, errOut)
	}
}

// The other direction of the same case: the fresh base does not hide what the
// push really adds.
func TestAFreshBaseStillJudgesWhatThePushAdds(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	code, out, errOut := hookOn(t, work, "gitpush origin feature")
	if code != 2 {
		t.Fatalf("exit %d, want 2: the branch adds a guard no sweep covers\n%s%s", code, out, errOut)
	}
}

func TestARemoteThatCannotBeReadRefusesThePush(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	gitIn(t, work, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone.git"))
	refusedWith(t, work, "cannot be read")
}

func TestARemoteAheadOfThisCloneRefusesAndNamesTheFetch(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	advanceOrigin(t, work, map[string]string{"x.txt": "x\n"})
	refusedWith(t, work, "git fetch origin")
}

func TestAShallowCloneRefusesThePush(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	src := newPushRepo(t)
	origin := strings.TrimSpace(gitIn(t, src, "remote", "get-url", "origin"))
	dir := t.TempDir()
	work := filepath.Join(dir, "shallow")
	gitIn(t, dir, "clone", "-q", "--depth", "1", "file://"+origin, work)
	gitIn(t, work, "checkout", "-q", "-b", "feature")
	if err := os.WriteFile(filepath.Join(work, "NOTES.md"), []byte("notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "notes")
	refusedWith(t, work, "shallow")
}

func TestAHeadWithNoHistoryInCommonWithTheRemoteRefusesThePush(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	gitIn(t, work, "checkout", "-q", "--orphan", "feature2")
	gitIn(t, work, "commit", "-q", "-m", "unrelated")
	code, out, errOut := hookOn(t, work, "gitpush origin feature2")
	if code != 2 || !strings.Contains(out+errOut, "no merge base") {
		t.Fatalf("exit %d, want 2 naming the missing merge base\n%s%s", code, out, errOut)
	}
}

func TestAnEmptyRemoteHasNoTipToJudgeAgainst(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	empty := filepath.Join(t.TempDir(), "empty.git")
	gitIn(t, filepath.Dir(empty), "init", "-q", "--bare", empty)
	gitIn(t, work, "remote", "set-url", "origin", empty)
	refusedWith(t, work, "no HEAD")
}

func TestParseTipReadsOnlyAWholeCommitIdOnTheHeadLine(t *testing.T) {
	sha1 := strings.Repeat("ab", 20)
	sha256 := strings.Repeat("0f", 32)
	for _, c := range []struct {
		name, in, want string
		ok             bool
	}{
		{"sha1", sha1 + "\tHEAD\n", sha1, true},
		{"sha256", sha256 + "\tHEAD\n", sha256, true},
		{"after another ref", sha256 + "\trefs/heads/main\n" + sha1 + "\tHEAD\n", sha1, true},
		{"empty answer", "", "", false},
		{"no HEAD line", sha1 + "\trefs/heads/main\n", "", false},
		{"short id", "abcdef\tHEAD\n", "", false},
		{"upper case", strings.ToUpper(sha1) + "\tHEAD\n", "", false},
		{"not hex", strings.Repeat("zz", 20) + "\tHEAD\n", "", false},
		{"extra field", sha1 + "\tHEAD\textra\n", "", false},
	} {
		got, err := parseTip(c.in)
		if (err == nil) != c.ok || got != c.want {
			t.Errorf("%s: parseTip(%q) = %q, %v; want %q, ok=%v", c.name, c.in, got, err, c.want, c.ok)
		}
	}
}

func TestIsOidKeepsTheLengthsOfShaOneAndShaTwoFiftySix(t *testing.T) {
	for n, want := range map[int]bool{0: false, 39: false, 40: true, 41: false, 63: false, 64: true, 65: false} {
		if got := isOid(strings.Repeat("a", n)); got != want {
			t.Errorf("isOid(%d hex digits) = %v, want %v", n, got, want)
		}
	}
	for _, edge := range []string{"/", "0", "9", ":", "`", "a", "f", "g"} {
		s := edge + strings.Repeat("a", 39)
		want := edge == "0" || edge == "9" || edge == "a" || edge == "f"
		if got := isOid(s); got != want {
			t.Errorf("isOid(%q...) = %v, want %v", edge, got, want)
		}
	}
}

// A git that cannot say whether the clone is shallow leaves the base unknown: refused.
func TestAnUnreadableShallowFlagRefusesThePush(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	withGit(t, func(args []string) ([]byte, error, bool) {
		if len(args) > 1 && args[1] == "--is-shallow-repository" {
			return nil, errors.New("git could not say"), true
		}
		return nil, nil, false
	})
	refusedWith(t, work, "git could not say")
}

// forkOf makes a bare second remote from origin's current main, adds it to work as
// `fork`, and moves the fork's main on by one commit that holds the guard the
// branch will carry. Origin is not touched. It returns the fork's new tip.
func forkOf(t *testing.T, work string) string {
	t.Helper()
	origin := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	fork := filepath.Join(t.TempDir(), "fork.git")
	gitIn(t, filepath.Dir(fork), "clone", "-q", "--bare", origin, fork)
	gitIn(t, work, "remote", "add", "fork", fork)
	other := filepath.Join(t.TempDir(), "forkwork")
	gitIn(t, filepath.Dir(other), "clone", "-q", "-b", "main", fork, other)
	for name, body := range map[string]string{"g.go": guardedTwo, "g_test.go": heldTest} {
		if err := os.WriteFile(filepath.Join(other, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, other, "add", ".")
	gitIn(t, other, "commit", "-m", "the fork's own work")
	gitIn(t, other, "push", "-q", "origin", "main")
	return strings.TrimSpace(gitIn(t, other, "rev-parse", "HEAD"))
}

// ⭐ The push goes to a remote that is not origin. The branch sits on the FORK's
// main, which holds a guard origin's main does not: judged against origin that
// guard is charged to the push, judged against the remote pushed to it is not.
func TestAPushToAnotherRemoteIsJudgedAgainstThatRemotesDefaultBranch(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	gitIn(t, work, "checkout", "-q", "main")
	gitIn(t, work, "branch", "-D", "feature")
	tip := forkOf(t, work)
	gitIn(t, work, "fetch", "-q", "fork")
	gitIn(t, work, "checkout", "-q", "-b", "feature", tip)
	if err := os.WriteFile(filepath.Join(work, "NOTES.md"), []byte("notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "notes")

	if code, out, errOut := hookOn(t, work, "gitpush -u fork feature"); code != 0 {
		t.Fatalf("to the fork: exit %d, the guard the fork's main holds was charged to the push\n%s%s", code, out, errOut)
	}
	// Control: the same HEAD pushed to origin does add that guard to origin's main.
	if code, out, errOut := hookOn(t, work, "gitpush -u origin feature"); code != 2 {
		t.Fatalf("to origin: exit %d, want 2 (the control: against origin the guard is the push's)\n%s%s", code, out, errOut)
	}
	// And with no remote word, git's own choice decides.
	gitIn(t, work, "config", "branch.feature.pushRemote", "fork")
	if code, out, errOut := hookOn(t, work, "gitpush"); code != 0 {
		t.Fatalf("branch.feature.pushRemote=fork, no remote word: exit %d\n%s%s", code, out, errOut)
	}
}

func TestAnotherRemoteThatCannotBeReadRefusesEvenWhenOriginCan(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	gitIn(t, work, "remote", "add", "fork", filepath.Join(t.TempDir(), "gone.git"))
	code, out, errOut := hookOn(t, work, "gitpush fork feature")
	if code != 2 {
		t.Fatalf("exit %d, want 2\n%s%s", code, out, errOut)
	}
	if !strings.Contains(out+errOut, "cannot be read (fork)") {
		t.Errorf("the refusal does not name the remote it could not read:\n%s%s", out, errOut)
	}
}

func TestRemoteOfReadsTheRemoteWordOfAGitpushLine(t *testing.T) {
	for _, tc := range []struct {
		line, want string
	}{
		{"gitpush", ""},
		{"gitpush origin", "origin"},
		{"gitpush -u fork feature", "fork"},
		{"gitpush --force-with-lease fork feature", "fork"},
		{"gitpush -o ci.skip fork feature", "fork"},
		{"gitpush --push-option ci.skip fork x", "fork"},
		{"gitpush --receive-pack /bin/x fork x", "fork"},
		{"gitpush --exec /bin/x fork x", "fork"},
		{"gitpush --repo=up x", "up"},
		{"gitpush --repo up x", "up"},
		{"gitpush --repo", ""},
		{"gitpush https://example.test/r.git main", "https://example.test/r.git"},
		{"gitpush -o", ""},
	} {
		if got := remoteOf(strings.Fields(tc.line)); got != tc.want {
			t.Errorf("%q: remote %q, want %q", tc.line, got, tc.want)
		}
	}
}

func TestDefaultPushRemoteFollowsGitsOwnOrder(t *testing.T) {
	work := newPushRepo(t)
	gitIn(t, work, "checkout", "-q", "feature")
	if got := defaultPushRemote(work); got != "origin" {
		t.Errorf("nothing configured: %q, want origin", got)
	}
	gitIn(t, work, "config", "branch.feature.remote", "up")
	if got := defaultPushRemote(work); got != "up" {
		t.Errorf("branch.feature.remote: %q, want up", got)
	}
	gitIn(t, work, "config", "remote.pushDefault", "pd")
	if got := defaultPushRemote(work); got != "pd" {
		t.Errorf("remote.pushDefault beats branch.remote: %q, want pd", got)
	}
	gitIn(t, work, "config", "branch.feature.pushRemote", "pr")
	if got := defaultPushRemote(work); got != "pr" {
		t.Errorf("branch.feature.pushRemote beats both: %q, want pr", got)
	}
	// A detached HEAD has no branch keys: the global one is read, then origin.
	gitIn(t, work, "checkout", "-q", "--detach")
	if got := defaultPushRemote(work); got != "pd" {
		t.Errorf("detached, remote.pushDefault: %q, want pd", got)
	}
	gitIn(t, work, "config", "--unset", "remote.pushDefault")
	if got := defaultPushRemote(work); got != "origin" {
		t.Errorf("detached, nothing configured: %q, want origin", got)
	}
}

func TestShortOidNeverSlicesPastTheEnd(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", ""},
		{"abc", "abc"},
		{"abcdefg", "abcdefg"},
		{"abcdefgh", "abcdefg"},
		{strings.Repeat("a", 40), "aaaaaaa"},
	} {
		if got := shortOid(tc.in); got != tc.want {
			t.Errorf("shortOid(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
