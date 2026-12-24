package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheFloorFollowsACdFromANonRepositoryParent(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	parent := filepath.Dir(work)
	code, _, why := hookOn(t, parent, "cd work && brief -n 60 -- gitpush origin x")
	if code != 2 || !strings.Contains(why, "refusal removed") {
		t.Errorf("cd into the repository, wrapped push: exit %d\n%s", code, why)
	}
	code, _, why = hookOn(t, parent, "cd $WORK && brief -n 60 -- gitpush origin x")
	if code != 2 || !strings.Contains(why, "cannot follow") {
		t.Errorf("a cd the hook cannot follow: exit %d\n%s", code, why)
	}
	if code, _, why := hookOn(t, work, "cd .. && brief -n 60 -- gitpush origin x"); code != 0 {
		t.Errorf("cd out of the repository: exit %d\n%s", code, why)
	}
}

func TestTheFloorModelsACommitBeforeThePush(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalGuarded + "\n// edited\n"})
	for _, line := range []string{"git commit -am x && gitpush origin x", "git commit -am x && brief -n 60 -- gitpush origin x"} {
		code, _, why := hookOn(t, work, line)
		if code != 2 || !strings.Contains(why, "#26") {
			t.Errorf("%q: exit %d\n%s", line, code, why)
		}
	}
	// Outside a repository there is nothing to judge, a commit or not.
	if code, _, why := hookOn(t, t.TempDir(), "git commit -am x && brief -- gitpush origin x"); code != 0 {
		t.Errorf("commit then wrapped push outside a repository: exit %d\n%s", code, why)
	}
}

func TestTheFloorRefusesWhatItCannotJudge(t *testing.T) {
	src := newPushRepo(t)
	origin := strings.TrimSpace(gitIn(t, src, "remote", "get-url", "origin"))
	dir := t.TempDir()
	shallow := filepath.Join(dir, "shallow")
	gitIn(t, dir, "clone", "-q", "--depth", "1", "file://"+origin, shallow)
	if err := os.WriteFile(filepath.Join(shallow, "NOTES.md"), []byte("notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, shallow, "add", ".")
	gitIn(t, shallow, "commit", "-m", "notes")
	if code, _, why := hookOn(t, shallow, "brief -n 60 -- gitpush origin x"); code != 2 || !strings.Contains(why, "shallow") {
		t.Errorf("a shallow clone: exit %d\n%s", code, why)
	}

	// An origin that cannot be read (stale URL, gone, unreachable) is refused.
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalGuarded + "\n// edited\n"})
	gitIn(t, work, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone"))
	if code, _, why := hookOn(t, work, "brief -n 60 -- gitpush origin x"); code != 2 || !strings.Contains(why, "cannot be read") {
		t.Errorf("an unreachable origin: exit %d\n%s", code, why)
	}
	// "No such remote" is NEVER a pass: the floor cannot know which remote the
	// push names, and a push to `fork` would go out while the hook looked at origin.
	gitIn(t, work, "remote", "remove", "origin")
	if code, _, why := hookOn(t, work, "brief -n 60 -- gitpush origin x"); code != 2 || !strings.Contains(why, "not a configured remote") {
		t.Errorf("no origin: exit %d\n%s", code, why)
	}
}
