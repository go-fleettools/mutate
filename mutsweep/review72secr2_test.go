package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Security review of #72, round 2 (not committed). Each test states a property
// and is RED when the property does not hold on the reviewed head.

// N1 (gate). A replace ref makes git read other bytes for an object id.
func TestSec72R2AReplaceRefDoesNotSwitchTheGateOff(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	if code, _, _ := hookOn(t, work, "gitpush"); code != 2 {
		t.Fatalf("control: the unswept push exited %d, want 2", code)
	}
	head := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD:g.go"))
	base := strings.TrimSpace(gitIn(t, work, "rev-parse", "origin/main:g.go"))
	gitIn(t, work, "replace", head, base)
	code, msg, why := hookOn(t, work, "gitpush")
	if code != 2 {
		t.Errorf("a replace ref switched the gate off: exit %d, %q, %q", code, msg, why)
	}
}

// N1 (-diff). The same ref empties the scope although headHolds passes.
func TestSec72R2AReplaceRefDoesNotEmptyTheDiffScope(t *testing.T) {
	work := diffRepo(t)
	head := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD:g.go"))
	base := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD~1:g.go"))
	gitIn(t, work, "replace", head, base)
	code, out, errOut := runOut("-dir", work, "-diff", "HEAD~1", "-tally")
	if code != 2 && !strings.Contains(out, "    1 of     2  g.go") {
		t.Errorf("the edited guard left the scope (exit %d):\n%s%s", code, out, errOut)
	}
}

// N2. headHolds hashes the file through the clean filter, so a filter makes
// any working-tree bytes hash as HEAD's blob.
func TestSec72R2ACleanFilterDoesNotMakeOtherBytesHeads(t *testing.T) {
	work := diffRepo(t)
	copyOf := filepath.Join(t.TempDir(), "head-g.go")
	if err := os.WriteFile(copyOf, []byte(strings.Replace(guardedTwo, "n > 100", "n > 99", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "config", "filter.x.clean", "cat >/dev/null; cat "+copyOf)
	if err := os.WriteFile(filepath.Join(work, ".git", "info", "attributes"), []byte("g.go filter=x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(guardedTwo, "n > 100", "n > 99", 1)
	edited = strings.Replace(edited, "n < 0", "n < -9", 1)         // weakens the guard on line 7
	edited = strings.Replace(edited, "a hundred.", "a hundred", 1) // same size: git trusts the size before the bytes
	writeAll(t, work, map[string]string{"g.go": edited})
	code, out, errOut := runOut("-dir", work, "-diff", "HEAD~1", "-tally")
	t.Logf("exit %d\n%s%s\nstatus: %q", code, out, errOut, gitIn(t, work, "status", "--porcelain"))
	if code != 2 && !strings.Contains(out, "    2 of     2  g.go") {
		t.Errorf("an uncommitted weakening of line 7 is outside the scope and not refused (exit %d):\n%s%s", code, out, errOut)
	}
}

// N3 (-diff). An environment variable turns `:(literal)g.go` into a file name.
func TestSec72R2LiteralPathspecsEnvDoesNotEmptyTheDiffScope(t *testing.T) {
	work := diffRepo(t)
	t.Setenv("GIT_LITERAL_PATHSPECS", "1")
	code, out, errOut := runOut("-dir", work, "-diff", "HEAD~1", "-tally")
	if code != 2 && !strings.Contains(out, "    1 of     2  g.go") {
		t.Errorf("the edited guard left the scope (exit %d):\n%s%s", code, out, errOut)
	}
}

// N3 (gate).
func TestSec72R2LiteralPathspecsEnvDoesNotSwitchTheGateOff(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	if code, _, _ := hookOn(t, work, "gitpush"); code != 2 {
		t.Fatalf("control: the unswept push exited %d, want 2", code)
	}
	t.Setenv("GIT_LITERAL_PATHSPECS", "1")
	code, msg, why := hookOn(t, work, "gitpush")
	if code != 2 {
		t.Errorf("an environment variable switched the gate off: exit %d, %q, %q", code, msg, why)
	}
}
