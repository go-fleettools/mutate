package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Security review of #72, round 3 (not committed). Each test states a property
// and is RED when the property does not hold on the reviewed head.

// R3-1 (gate). hunksBetween now fails on a diff line over maxDiffLine, and the
// gate files that failure as "not judged": allowed. One long line in the push
// must not switch off the judgement of the refusals the same push changes.
func TestSec72R3ALongLineDoesNotSwitchTheGateOff(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t) // feature adds the guard on line 10, unswept
	if code, _, _ := hookOn(t, work, "gitpush"); code != 2 {
		t.Fatalf("control: the unswept push exited %d, want 2", code)
	}
	long := "// " + strings.Repeat("x", 1<<20+16) + "\n"
	if err := os.WriteFile(filepath.Join(work, "g.go"), []byte(guardedTwo+long), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "commit", "-am", "a long comment")
	code, msg, why := hookOn(t, work, "gitpush")
	if code != 2 {
		t.Errorf("a long line in the push switched the gate off: exit %d, %.300q, %.300q", code, msg, why)
	}
}

// R3-2. resolveDiff promises full commit ids; `^rev` passes rev-parse --verify
// and comes back as "^<sha>", a negated revision, not a commit.
func TestSec72R3ANegatedRevIsNotABase(t *testing.T) {
	work := diffRepo(t)
	s, err := resolveDiff(work, "^HEAD~1")
	if err == nil && (len(s.base) != 40 || strings.HasPrefix(s.base, "^")) {
		t.Errorf("base %q is not a commit id, and no error", s.base)
	}
}

// R3-2, what it does to the scope: informative, the edited guard must stay.
func TestSec72R3ANegatedRevDoesNotEmptyTheDiffScope(t *testing.T) {
	work := diffRepo(t)
	code, out, errOut := runOut("-dir", work, "-diff", "^HEAD~1", "-tally")
	t.Logf("exit %d\n%s%s", code, out, errOut)
	if code != 2 && !strings.Contains(out, "    1 of     2  g.go") {
		t.Errorf("the edited guard left the scope (exit %d):\n%s%s", code, out, errOut)
	}
}

// R3-3 (gate, base side). A graft makes history say the remote's branch descends
// from HEAD: the merge base is HEAD and the push holds no change.
func TestSec72R3AGraftDoesNotSwitchTheGateOff(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	if code, _, _ := hookOn(t, work, "gitpush"); code != 2 {
		t.Fatalf("control: the unswept push exited %d, want 2", code)
	}
	head := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	base := strings.TrimSpace(gitIn(t, work, "rev-parse", "origin/main"))
	if err := os.MkdirAll(filepath.Join(work, ".git", "info"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, ".git", "info", "grafts"), []byte(base+" "+head+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, msg, why := hookOn(t, work, "gitpush")
	if code != 2 {
		t.Errorf("a graft switched the gate off: exit %d, %.300q, %.300q", code, msg, why)
	}
}

// R3-4 (-diff). The same long line under -diff must refuse or keep the edited
// guard: never "0 refusals in diff".
func TestSec72R3ALongLineDoesNotEmptyTheDiffScope(t *testing.T) {
	work := diffRepo(t)
	long := "// " + strings.Repeat("x", 1<<20+16) + "\n"
	edited := strings.Replace(guardedTwo, "n > 100", "n > 99", 1)
	writeAll(t, work, map[string]string{"g.go": edited + long})
	gitIn(t, work, "commit", "-am", "a long comment")
	code, out, errOut := runOut("-dir", work, "-diff", "HEAD~2", "-tally")
	if code != 2 && !strings.Contains(out, "    1 of     2  g.go") {
		t.Errorf("the edited guard left the scope (exit %d):\n%.300s%.300s", code, out, errOut)
	}
}
