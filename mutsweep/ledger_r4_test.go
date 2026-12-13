package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// Review of #71 at 2c26bda (reviewer agent, round 4). Each test states what the
// gate should answer; a failure is the finding.

// r4Fold: the branch commits a swept guard in a file it creates, then a commit
// that takes the change away again, pushes both, and then -- main having moved on
// by an unrelated commit, the branch never merged -- folds the two away (the
// rebase drops the second commit's message, and with it any trailer). The comment
// of remoteTips says such a fold "removes it", and the `unlike` test is there to
// refuse it.
func r4Fold(t *testing.T, deleteFile bool) string {
	t.Helper()
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	if deleteFile {
		ciDrop(t, work, "n.go")
	} else {
		ciCommit(t, work, "n.go", ciNone)
	}
	gitIn(t, work, "push", "-q", "origin", "feature")
	other := s3Other(t, work)
	s3MainMoves(t, work, other)
	return work
}

// Control: the file kept, the guard deleted: refused (the tip's n.go differs from
// the default branch's).
func TestR4AFoldedRemovalUnmergedIsRefused(t *testing.T) {
	ciWant(t, judged(t, r4Fold(t, false)), "n.go:One")
}

// The same fold when the branch's second commit deleted the whole file it created:
// the default branch "holds what the tip holds" (no n.go at either), so `unlike`
// is false although the default branch never took in anything.
func TestR4AFoldedRemovalOfAFileTheBranchCreatedIsRefused(t *testing.T) {
	ciWant(t, judged(t, r4Fold(t, true)), "n.go:One")
}

// r4Sweep counts the git calls pick selects in one judging of the push, then
// judges it again once per call with that call alone refused: each must make the
// push UNREAD, never a verdict from a half-read one. `want` is how many such
// calls the push is known to make at least.
func r4Sweep(t *testing.T, work string, from func(a []string) bool, pick func(a []string) bool, want int, removed ...string) {
	t.Helper()
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	root := rootOf(t, work)
	// Only the calls from the first one `from` selects on, and the first `want` of
	// them: the reads before are of other refusals, which may be tolerated.
	n, started := 0, false
	selected := func(a []string) bool {
		started = started || from(a)
		return started && pick(a)
	}
	cuRefuse(t, func(a []string) bool {
		if selected(a) && n < want {
			n++
		}
		return false
	})
	ciWant(t, rfJudge(root, base), removed...)
	if n < want {
		t.Fatalf("%d calls selected, want %d", n, want)
	}
	for i := 1; i <= n; i++ {
		t.Run(fmt.Sprint("call ", i), func(t *testing.T) {
			seen, started := 0, false
			cuRefuse(t, func(a []string) bool {
				started = started || from(a)
				if !started || !pick(a) {
					return false
				}
				seen++
				return seen == i
			})
			dbWantUnread(t, rfJudge(root, base), "git said no")
		})
	}
}

// ⛔ The fold of a file the branch created and deleted reads the default branch's
// tip, the fork point and the tree at the fork point: each answer missing makes
// the push UNREAD.
func TestR4AFoldOfADeletedFileWithAnAnswerMissingIsUnread(t *testing.T) {
	work := r4Fold(t, true)
	mb := func(a []string) bool { return a[0] == "merge-base" && len(a) > 1 && a[1] == "--" }
	r4Sweep(t, work, mb, mb, 1, "n.go:One")
	r4Sweep(t, work, mb, func(a []string) bool { return a[0] == "ls-tree" }, 1, "n.go:One")
}

// ⛔ The tree of a dropped commit is read once, and when git cannot read it the
// push is UNREAD.
func TestR4ADroppedCommitTreeWithAnAnswerMissingIsUnread(t *testing.T) {
	counted := func(a []string) bool { return a[0] == "rev-list" && slices.Contains(a, "--count") }
	r4Sweep(t, lbSquashed(t, true), counted, func(a []string) bool { return a[0] == "ls-tree" }, 3)
}

// Cost: the squash case of the PR with a function holding several swept guards.
// pushedGone re-reads the dropped commit's tree (t.at(rev), one ls-tree per chunk)
// for every (dropped commit, function, content), although drops already read it.
func TestR4AManyGuardsSquashMergedIsNotUnread(t *testing.T) {
	const guards, commits = 10, 110
	var b strings.Builder
	b.WriteString("package g\n\nimport \"errors\"\n\nfunc One(")
	for i := range guards {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "p%d", i)
	}
	b.WriteString(" *int) error {\n")
	for i := range guards {
		fmt.Fprintf(&b, "\tif p%d == nil {\n\t\treturn errors.New(\"p%d\")\n\t}\n", i, i)
	}
	b.WriteString("\treturn nil\n}\n")
	src := b.String()
	work := ciRepo(t)
	ciCommit(t, work, "n.go", src)
	ciSweep(t, work, "n.go", src)
	for range commits {
		gitIn(t, work, "commit", "-q", "--allow-empty", "-m", "e")
	}
	ciCommit(t, work, "n.go", ciNone)
	gitIn(t, work, "push", "-q", "origin", "feature")
	other := s3Other(t, work)
	ciCommit(t, other, "n.go", ciNone) // the squash
	gitIn(t, other, "push", "-q", "origin", "main")
	gitIn(t, work, "fetch", "-q", "origin")
	gitIn(t, work, "reset", "-q", "--hard", "origin/main")
	ciCommit(t, work, "p.go", "package g\n\nfunc P() int { return 1 }\n")
	v := judged(t, work)
	if len(v.unread) != 0 || len(removedOf(v)) != 0 {
		t.Errorf("%d guards over %d commits: removed %q unread %q", guards, commits, removedOf(v), v.unread)
	}
}
