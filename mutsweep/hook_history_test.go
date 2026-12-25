package main

import (
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// deepen puts n commits under the default branch (a side branch made by fast-import,
// merged into main and pushed), then rebases the branch over it: the branch stands on
// a long history it did not write.
func deepen(t *testing.T, work string, n int) {
	t.Helper()
	var sb strings.Builder
	for i := range n {
		fmt.Fprintf(&sb, "commit refs/heads/deep\nmark :%d\ncommitter t <t@t> %d +0000\ndata 2\nc\n", i+1, 1700000000+i)
		if i > 0 {
			fmt.Fprintf(&sb, "from :%d\n", i)
		}
		body := fmt.Sprintf("package g\n\nvar H = %d\n", i)
		fmt.Fprintf(&sb, "M 644 inline hist.go\ndata %d\n%s\n", len(body), body)
	}
	cmd := exec.Command("git", "fast-import", "--quiet")
	cmd.Dir = work
	cmd.Stdin = strings.NewReader(sb.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fast-import: %v %s", err, out)
	}
	gitIn(t, work, "checkout", "-q", "main")
	gitIn(t, work, "merge", "-q", "--allow-unrelated-histories", "-m", "m", "deep")
	gitIn(t, work, "push", "-q", "origin", "main")
	gitIn(t, work, "checkout", "-q", "feature")
	gitIn(t, work, "rebase", "-q", "main")
}

// ⛔ #96: what the hook asks git does not grow with the history under the branch.
// A clone with a ledger and 2000 commits below the default branch starts the same
// git commands as one with 20, and every command that walks commits is bounded by
// the push (a range, a --not, or a count), never the whole history.
func TestTheHookWorkDoesNotGrowWithTheHistoryUnderTheBranch(t *testing.T) {
	if testing.Short() {
		t.Skip("2000 commits")
	}
	run := func(n int) (cmds []string, removed int) {
		work, _, _ := cuHeld(t)
		deepen(t, work, n)
		ciCommit(t, work, "n.go", ciNone)
		withGit(t, func(args []string) ([]byte, error, bool) {
			cmds = append(cmds, strings.Join(args, " "))
			return nil, nil, false
		})
		v := judged(t, work)
		return cmds, len(v.removed)
	}
	few, rFew := run(20)
	many, rMany := run(2000)
	if rFew != 1 || rMany != 1 {
		t.Fatalf("removals = %d and %d, want the one guard removed in both", rFew, rMany)
	}
	if len(few) != len(many) {
		t.Errorf("git processes: %d with 20 commits below, %d with 2000", len(few), len(many))
	}
	for _, c := range many {
		args := strings.Fields(c)
		if args[0] != "rev-list" && args[0] != "log" {
			continue
		}
		if slices.Contains(args, "-g") || slices.Contains(args, "-n") || slices.Contains(args, "--not") || strings.Contains(c, "..") {
			continue
		}
		t.Errorf("a walk over commits that no push, count or reflog bounds: git %s", c)
	}
}
