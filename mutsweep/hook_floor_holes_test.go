package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// The holes two reviewers reproduced on the first floor: each line pushes from a
// repository with a removed guard, from a directory that is NOT that repository.
// Each must be refused (exit 2), and a plain `cd W && wrapper gitpush` already was.

func TestTheFloorDoesNotPassAPushThatLeavesTheRepositoryByAnotherRoute(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	parent := filepath.Dir(work)
	for _, tc := range []struct{ name, line string }{
		{"subshell", "(cd " + work + " && brief -n 60 -- gitpush origin x)"},
		{"pushd", "pushd " + work + " && brief -n 60 -- gitpush origin x"},
		{"GIT_DIR", "GIT_DIR=" + work + "/.git GIT_WORK_TREE=" + work + " brief -- gitpush origin x"},
		{"env -C", "env -C " + work + " gitpush origin x"},
		{"bash -c", "bash -c 'cd " + work + " && gitpush'"},
		{"clone then cd", "git clone -q " + work + " d && cd d && brief -- gitpush"},
		{"group", "{ cd " + work + "; brief -- gitpush; }"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if code, _, why := hookOn(t, parent, tc.line); code != 2 {
				t.Errorf("%q from a non-repository: exit %d, want 2\n%s", tc.line, code, why)
			}
		})
	}
	// The plain form, which the first floor already refused.
	if code, _, why := hookOn(t, parent, "cd "+work+" && brief -- gitpush origin x"); code != 2 || !strings.Contains(why, "refusal removed") {
		t.Errorf("plain cd: exit %d\n%s", code, why)
	}
}

func TestTheFloorDoesNotPassOnARemoteThatIsNotNamedOrigin(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	gitIn(t, work, "remote", "rename", "origin", "fork")
	for _, line := range []string{"brief -- gitpush fork main", "brief -- gitpush https://example.invalid/r.git main"} {
		if code, _, why := hookOn(t, work, line); code != 2 {
			t.Errorf("%q with only a remote named fork: exit %d, want 2\n%s", line, code, why)
		}
	}
}
