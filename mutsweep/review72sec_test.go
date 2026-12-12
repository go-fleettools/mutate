package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Security review of #72 (-diff <base-ref>). Each test states a property the
// scope must hold and is RED on the reviewed head.

// F1. hunksOf lets git decide that a Go file is not text. An attribute the push
// itself carries makes `git diff -U0` print "Binary files differ": no hunk, so
// the gate reads "this push changed no refusal here" and allows in silence.
func TestSec72AnAttributeDoesNotHideAChangedRefusalFromTheGate(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t) // feature adds the guard on line 10, unswept
	if code, _, _ := hookOn(t, work, "gitpush"); code != 2 {
		t.Fatalf("control: the unswept push exited %d, want 2", code)
	}
	writeAll(t, work, map[string]string{".gitattributes": "*.go -diff\n"})
	gitIn(t, work, "add", ".gitattributes")
	gitIn(t, work, "commit", "-m", "attributes")
	code, msg, why := hookOn(t, work, "gitpush")
	if code != 2 {
		t.Errorf("an attribute in the push switched the gate off: exit %d, %q, %q", code, msg, why)
	}
}

// F1 again, on the new surface: -diff says the edited guard is not in the diff.
func TestSec72AnAttributeDoesNotEmptyTheDiffScope(t *testing.T) {
	work := diffRepo(t) // HEAD~1..HEAD moves the bound of the guard on line 10
	writeAll(t, work, map[string]string{".gitattributes": "*.go -diff\n"})
	gitIn(t, work, "add", ".gitattributes")
	gitIn(t, work, "commit", "-m", "attributes")
	code, out, errOut := runOut("-dir", work, "-diff", "HEAD~2", "-tally")
	if code != 2 && !strings.Contains(out, "    1 of     2  g.go") {
		t.Errorf("the edited guard left the scope (exit %d):\n%s%s", code, out, errOut)
	}
}

// F2. applyDiff never checks that the bytes whose refusals it selects are the
// blob HEAD holds at the path it diffs. A path HEAD does not hold has an empty
// diff, and reads as "unchanged" where the README says a new file is kept.
func TestSec72AFileHeadDoesNotHoldIsNotReadAsUnchanged(t *testing.T) {
	work := diffRepo(t)
	writeAll(t, work, map[string]string{".gitignore": "h.go\n"})
	gitIn(t, work, "add", ".gitignore")
	gitIn(t, work, "commit", "-m", "ignore")
	writeAll(t, work, map[string]string{"h.go": strings.Replace(guardedOne, "Check", "Check2", -1)})
	code, out, errOut := runOut("-dir", work, "-files", "h.go", "-diff", "HEAD~1", "-tally")
	if code != 2 && !strings.Contains(out, "    1 of     1  h.go") {
		t.Errorf("a file HEAD does not hold was read as unchanged (exit %d):\n%s%s", code, out, errOut)
	}
}

// F2: the "uncommitted edits exit 2" promise rests on `git status`, which is
// silent about a skip-worktree (or assume-unchanged) path.
func TestSec72AnEditStatusDoesNotShowIsStillRefused(t *testing.T) {
	work := diffRepo(t)
	gitIn(t, work, "update-index", "--skip-worktree", "g.go")
	edited := strings.Replace(guardedTwo, "n > 100", "n > 99", 1)
	edited = strings.Replace(edited, "n < 0", "n < -1000", 1) // weakens the guard on line 7
	writeAll(t, work, map[string]string{"g.go": edited})
	code, out, _ := runOut("-dir", work, "-diff", "HEAD~1", "-tally")
	if code != 2 && !strings.Contains(out, "    2 of     2  g.go") {
		t.Errorf("an uncommitted weakening of line 7 is outside the scope and not refused (exit %d):\n%s", code, out)
	}
}

// F2: a tracked symlink whose target changed has no diff at its own path.
func TestSec72ASymlinkedSourceIsNotReadAsUnchanged(t *testing.T) {
	work := t.TempDir()
	gitIn(t, work, "init", "-b", "main")
	writeAll(t, work, map[string]string{"go.mod": "module example.com/g\n\ngo 1.27\n", "g.go.src": guardedTwo})
	if err := os.Symlink("g.go.src", filepath.Join(work, "g.go")); err != nil {
		t.Skip(err)
	}
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "base")
	writeAll(t, work, map[string]string{"g.go.src": strings.Replace(guardedTwo, "n > 100", "n > 99", 1)})
	gitIn(t, work, "commit", "-am", "move the bound")
	code, out, errOut := runOut("-dir", work, "-diff", "HEAD~1", "-tally")
	if code != 2 && !strings.Contains(out, "    1 of     2  g.go") {
		t.Errorf("the edited guard behind a symlink left the scope (exit %d):\n%s%s", code, out, errOut)
	}
}

// F3. resolveDiff trims git's answers with TrimSpace: a directory whose name
// starts with white space becomes another path, which has no diff.
func TestSec72APrefixIsNotTrimmedIntoAnotherPath(t *testing.T) {
	work := t.TempDir()
	gitIn(t, work, "init", "-b", "main")
	writeAll(t, work, map[string]string{" pkg/g.go": guardedTwo})
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "base")
	writeAll(t, work, map[string]string{" pkg/g.go": strings.Replace(guardedTwo, "n > 100", "n > 99", 1)})
	gitIn(t, work, "commit", "-am", "move the bound")
	scope, err := resolveDiff(filepath.Join(work, " pkg"), "HEAD~1")
	if err != nil {
		t.Fatal(err)
	}
	kept, err := applyDiff(config{scope: scope}, []guard{{file: "g.go", line: 10, end: 12}})
	if err == nil && len(kept) != 1 {
		t.Errorf("prefix %q: the edited guard left the scope, with no error", scope.prefix)
	}
}

// F4. newSide accepts a count git never prints; a negative one shrinks the hunk.
func TestSec72ANegativeHunkCountIsNotAHunk(t *testing.T) {
	if s, c, err := newSide("@@ -5,3 +5,-3 @@"); err == nil {
		t.Errorf("start %d, count %d: a negative count was read as a hunk", s, c)
	}
}
