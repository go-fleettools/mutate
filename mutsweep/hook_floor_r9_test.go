package main

import (
	"strings"
	"testing"
)

// ⛔ A selector word (-C, --git-dir, --work-tree, --chdir, --cwd, --directory) in
// a segment that runs gitpush makes the repository it judges unknowable: git(1)
// picks it whatever the directory is. selectsDir is the only refusal of that
// form (modelled does not read selectors), so each one is pinned here, at the
// reader and end to end from a directory that is NOT a repository (where the
// floor would otherwise pass).
func TestASelectorWordInAFloorPushLosesTheDirectory(t *testing.T) {
	repo := newPushRepo(t)
	for _, line := range []string{
		"brief -- gitpush -C " + repo + " origin x",
		"brief -- gitpush -C" + repo + " origin x",
		"brief -- gitpush --git-dir=" + repo + "/.git origin x",
		"brief -- gitpush --work-tree=" + repo + " origin x",
		"nice --cwd=" + repo + " gitpush origin x",
		"nice --chdir=" + repo + " gitpush origin x",
		"timeout 60 gitpush --directory=" + repo + " origin x",
	} {
		_, floors := readLine(line, t.TempDir())
		if len(floors) != 1 || !floors[0].unknownDir {
			t.Errorf("%q: floors %+v, want one floor push whose directory is unknown", line, floors)
		}
		code, _, why := hookOn(t, t.TempDir(), line)
		if code != 2 || !strings.Contains(why, "cannot follow") {
			t.Errorf("%q from a directory that is not a repository: exit %d, want 2 naming a directory the hook cannot follow\n%s", line, code, why)
		}
	}
	// Control: the same wrapped push without a selector is judged in the cwd.
	_, floors := readLine("brief -- gitpush origin x", t.TempDir())
	if len(floors) != 1 || floors[0].unknownDir {
		t.Errorf("a wrapped push without a selector: floors %+v, want one with a known directory", floors)
	}
}
