package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Security review of #72, round 4 (not committed). Each test states a property
// of the push gate and is RED when the property does not hold on the reviewed
// head. Every test carries its own control: the same change, uncrafted, refused.

// r4Second is a second file of package g holding one refusal on line 7.
var r4Second = strings.Replace(guardedOne, "Check(", "Check2(", 1)

// r4Branch starts a branch at main in a repository of newPushRepo, so that the
// only refusal the push changes is the one the test adds.
func r4Branch(t *testing.T, work, name string) {
	t.Helper()
	gitIn(t, work, "checkout", "-q", "-b", name, "main")
}

func r4Control(t *testing.T, work string) {
	t.Helper()
	r4Branch(t, work, "control")
	writeAll(t, work, map[string]string{"h.go": r4Second})
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-qm", "a new file with an unswept refusal")
	if code, _, _ := hookOn(t, work, "gitpush"); code != 2 {
		t.Fatalf("control: a new file with an unswept refusal exited %d, want 2", code)
	}
}

// R4-1. A file name git quotes in --name-only is still a pushed Go file.
func TestSec72R4AQuotedFileNameIsStillJudged(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	r4Control(t, work)
	r4Branch(t, work, "crafted")
	writeAll(t, work, map[string]string{"hé.go": r4Second})
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-qm", "the same file under a name git quotes")
	code, msg, why := hookOn(t, work, "gitpush")
	if code != 2 {
		t.Errorf("a quoted name left the gate: exit %d, %.400q, %.400q", code, msg, why)
	}
}

// R4-2. A .go name that is a symbolic link to the code is still pushed code.
func TestSec72R4ASymlinkedGoFileIsStillJudged(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	r4Control(t, work)
	r4Branch(t, work, "crafted")
	writeAll(t, work, map[string]string{"impl.txt": r4Second})
	if err := os.Symlink("impl.txt", filepath.Join(work, "h.go")); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-qm", "the same file behind a link")
	code, msg, why := hookOn(t, work, "gitpush")
	if code != 2 {
		t.Errorf("a symlinked file left the gate: exit %d, %.400q, %.400q", code, msg, why)
	}
}

// R4-3. A file the base held, replaced by a link to a weakened copy.
func TestSec72R4ATypeChangeIsStillJudged(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	r4Branch(t, work, "control")
	writeAll(t, work, map[string]string{"g.go": strings.Replace(guardedOne, "n < 0", "n < -100", 1)})
	gitIn(t, work, "commit", "-qam", "weaken the refusal")
	if code, _, _ := hookOn(t, work, "gitpush"); code != 2 {
		t.Fatalf("control: a weakened unswept refusal exited %d, want 2", code)
	}
	r4Branch(t, work, "crafted")
	writeAll(t, work, map[string]string{"impl.txt": strings.Replace(guardedOne, "n < 0", "n < -100", 1)})
	if err := os.Remove(filepath.Join(work, "g.go")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("impl.txt", filepath.Join(work, "g.go")); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-qm", "the same weakening behind a link")
	t.Logf("status letters: %s", gitIn(t, work, "diff", "--name-status", "main", "HEAD"))
	code, msg, why := hookOn(t, work, "gitpush")
	if code != 2 {
		t.Errorf("a type change left the gate: exit %d, %.400q, %.400q", code, msg, why)
	}
}

// R4-4. Local copy detection must not take a new file out of the list.
func TestSec72R4ACopyStatusIsStillJudged(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	r4Control(t, work)
	r4Branch(t, work, "crafted")
	writeAll(t, work, map[string]string{"h.go": r4Second, "g.go": guardedOne + "\n// touched\n"})
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-qm", "the same new file, beside an edit of its twin")
	if code, _, _ := hookOn(t, work, "gitpush"); code != 2 {
		t.Fatalf("control: before the setting the push exited %d, want 2", code)
	}
	gitIn(t, work, "config", "diff.renames", "copies")
	t.Logf("status letters: %s", gitIn(t, work, "diff", "--name-status", "main", "HEAD"))
	code, msg, why := hookOn(t, work, "gitpush")
	if code != 2 {
		t.Errorf("copy detection took the new file out of the gate: exit %d, %.400q, %.400q", code, msg, why)
	}
}

const r4TwoLines = `package g

import "errors"

// Check refuses a negative, and anything over a hundred.
func Check(n int) error {
	if n < 0 ||
		n > 100 {
		return errors.New("out of range")
	}
	return nil
}
`

// R4-5. A condition written over two lines, changed on its second line, is a
// changed refusal.
func TestSec72R4AConditionChangedOnItsSecondLineIsJudged(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	gitIn(t, work, "checkout", "-q", "main")
	writeAll(t, work, map[string]string{"g.go": r4TwoLines})
	gitIn(t, work, "commit", "-qam", "a condition over two lines")
	gitIn(t, work, "push", "-q", "origin", "main")
	r4Branch(t, work, "control")
	writeAll(t, work, map[string]string{"g.go": strings.Replace(r4TwoLines, "n < 0", "n < -100", 1)})
	gitIn(t, work, "commit", "-qam", "weaken the first line")
	if code, _, _ := hookOn(t, work, "gitpush"); code != 2 {
		t.Fatalf("control: the condition changed on its first line exited %d, want 2", code)
	}
	r4Branch(t, work, "crafted")
	writeAll(t, work, map[string]string{"g.go": strings.Replace(r4TwoLines, "n > 100", "n > 1000000", 1)})
	gitIn(t, work, "commit", "-qam", "weaken the second line")
	code, msg, why := hookOn(t, work, "gitpush")
	if code != 2 {
		t.Errorf("the condition changed on its second line left the gate: exit %d, %.400q, %.400q", code, msg, why)
	}
}
