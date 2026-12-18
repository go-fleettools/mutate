package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The destination of a push is what GIT pushes to, not what the command text
// seems to say. Each test below is a way the text-reading gate was pointed at a
// decoy repository whose HEAD is the pushed HEAD (so nothing is judged) while the
// removal reaches origin (the review of mutate#104).

const strippedGuard = `package g

// Check refuses nothing any more.
func Check(n int) error {
	return nil
}
`

// decoyOf is a bare repository whose default branch is at work's HEAD:
// merge-base(HEAD, its tip) is HEAD itself, so base..HEAD is empty.
func decoyOf(t *testing.T, work string) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), "decoy.git")
	gitIn(t, filepath.Dir(d), "init", "-q", "--bare", "-b", "main", d)
	gitIn(t, d, "fetch", "-q", work, "HEAD:refs/heads/main")
	return d
}

// stripRepo is a push repo with a branch `strip` that deletes the guard origin's
// main holds.
func stripRepo(t *testing.T) string {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	return filepath.Join(copiedRepo(t, "striprepo", func(t *testing.T, root string) {
		buildPushRepo(t, root)
		work := filepath.Join(root, "work")
		gitIn(t, work, "checkout", "-q", "-b", "strip", "main")
		if err := os.WriteFile(filepath.Join(work, "g.go"), []byte(strippedGuard), 0o644); err != nil {
			t.Fatal(err)
		}
		gitIn(t, work, "commit", "-q", "-am", "strip the guard")
	}), "work")
}

func refusesRemoval(t *testing.T, work, line string) string {
	t.Helper()
	code, out, errOut := hookOn(t, work, line)
	if code != 2 {
		t.Fatalf("FAIL-OPEN: %q exit %d, want 2\n%s%s", line, code, out, errOut)
	}
	return out + errOut
}

func TestControlTheStrippedGuardIsRefusedOnAPlainPush(t *testing.T) {
	work := stripRepo(t)
	if got := refusesRemoval(t, work, "gitpush origin strip"); !strings.Contains(got, "g.go") {
		t.Errorf("the refusal does not name the file:\n%s", got)
	}
}

// git gives the positional <repository> precedence over --repo.
func TestRepoOptionNeverReplacesThePositionalRemote(t *testing.T) {
	work := stripRepo(t)
	d := decoyOf(t, work)
	refusesRemoval(t, work, "gitpush --repo="+d+" origin strip")
	refusesRemoval(t, work, "gitpush --repo "+d+" origin strip")
	refusesRemoval(t, work, "gitpush --repo "+d)
}

// `-uo X` is -u and -o, whose value is X.
func TestABundledPushOptionDoesNotChooseTheRemote(t *testing.T) {
	work := stripRepo(t)
	d := decoyOf(t, work)
	refusesRemoval(t, work, "gitpush -uo "+d+" origin strip")
}

// --recurse-submodules takes a separate value: the word after it is not the remote.
func TestAnOptionValueIsNotTheRemote(t *testing.T) {
	work := stripRepo(t)
	d := decoyOf(t, work)
	gitIn(t, work, "remote", "add", "check", d)
	refusesRemoval(t, work, "gitpush --recurse-submodules check origin strip")
	refusesRemoval(t, work, "gitpush -o check origin strip")
	refusesRemoval(t, work, "gitpush --receive-pack check origin strip")
}

// ls-remote reads the FETCH url; git pushes to the PUSH url (a regression against
// the old baseOf, which read local refs and so was not fooled by it).
func TestThePushUrlNotTheFetchUrlIsWhereTheBaseIsRead(t *testing.T) {
	work := stripRepo(t)
	d := decoyOf(t, work)
	real := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	gitIn(t, work, "remote", "set-url", "origin", d)
	gitIn(t, work, "remote", "set-url", "--push", "origin", real)
	refusesRemoval(t, work, "gitpush origin strip")
	// With no remote word too: git's default remote is origin.
	refusesRemoval(t, work, "gitpush")
}

// A push URL is pushed to once per URL: several are not one base.
func TestSeveralPushUrlsAreRefusedAsNotOneDestination(t *testing.T) {
	work := stripRepo(t)
	d := decoyOf(t, work)
	real := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	gitIn(t, work, "remote", "set-url", "--push", "origin", real)
	gitIn(t, work, "remote", "set-url", "--add", "--push", "origin", d)
	got := refusesRemoval(t, work, "gitpush origin strip")
	if !strings.Contains(got, "push URLs") {
		t.Errorf("the refusal does not say the remote has several push URLs:\n%s", got)
	}
}

// A word that is not a configured remote is a URL git pushes to, rewritten by
// settings this gate does not follow: refused, not guessed.
func TestAUrlInPlaceOfARemoteIsRefused(t *testing.T) {
	work := stripRepo(t)
	d := decoyOf(t, work)
	got := refusesRemoval(t, work, "gitpush "+d+" strip")
	if !strings.Contains(got, "not a configured remote") {
		t.Errorf("the refusal does not say why:\n%s", got)
	}
}

// An option the gate does not model could change where the push goes: refused.
func TestAnOptionTheGateDoesNotModelIsRefused(t *testing.T) {
	work := stripRepo(t)
	for _, line := range []string{
		"gitpush --no-such-option origin strip",
		"gitpush -x origin strip",
		"gitpush -uX origin strip",
		"gitpush -- origin strip",
		"gitpush --recurse-submodules origin strip",
	} {
		got := refusesRemoval(t, work, line)
		if !strings.Contains(got, "does not model") {
			t.Errorf("%q: the refusal does not say the option is not modelled:\n%s", line, got)
		}
	}
}
