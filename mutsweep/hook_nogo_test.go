package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// nogoRepo is a clone whose ledger holds a swept guard (of another branch's work)
// and whose push changes .github/workflows/ci.yml alone.
func nogoRepo(t *testing.T) string {
	t.Helper()
	work := removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{".github/workflows/ci.yml": "name: ci\n"})
	ciPut(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	if err := os.Remove(filepath.Join(work, "n.go")); err != nil {
		t.Fatal(err)
	}
	return work
}

// go-authn bridge, 2026-12-19: a push that changed only .github/workflows/ci.yml
// hit the 25 s bound. What the hook asks git of a push with no Go file is counted,
// not timed: the work is a handful of commands whatever the ledger holds.
func TestAPushWithoutGoFilesAsksGitLittle(t *testing.T) {
	work := nogoRepo(t)
	var cmds []string
	withGit(t, func(args []string) ([]byte, error, bool) {
		cmds = append(cmds, strings.Join(args, " "))
		return nil, nil, false
	})
	v := judged(t, work)
	for _, c := range cmds {
		t.Logf("git %s", c)
	}
	ciWant(t, v)
	// 13 commands are the judgment itself; the ledger adds the reflog reads its
	// invariant owes even to a push that changed no Go file (a branch reset to its
	// base still held what its reflog says), 9 here. A new command is a decision.
	if len(cmds) > 22 {
		t.Errorf("%d git processes for a push of no Go file, want at most 22", len(cmds))
	}
}

// An empty Go diff still reads the ledger (a Go-free push can owe a dropped swept
// guard); a diff that failed is refused, not read as empty.
func TestAFailedGoDiffOfAPushWithoutGoFilesIsRefused(t *testing.T) {
	work := nogoRepo(t)
	withGit(t, func(args []string) ([]byte, error, bool) {
		if len(args) > 1 && args[0] == "diff" && strings.Contains(strings.Join(args, " "), "--diff-filter=MDT") {
			return nil, errors.New("the diff failed"), true
		}
		return nil, nil, false
	})
	v := judged(t, work)
	if len(v.failed) == 0 || !strings.Contains(strings.Join(v.failed, "\n"), "the diff failed") {
		t.Errorf("a failed diff was not refused: failed %q unread %q", v.failed, v.unread)
	}
}
