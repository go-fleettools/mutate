package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mutate#83 review round 2: what invariant 3b must not lift (a pushed guard, a
// verdict of another incarnation of the branch), which function's verdict decides,
// and that a boundary sweep files none.

// A guard PUSHED to origin/feature is no draft: swept caught, then amended away and
// force-pushed, it stays refused, as at main (review of #83, HIGH).
func TestAPushedGuardSweptAsCaughtAndAmendedAwayIsRemoved(t *testing.T) {
	work := ciRepo(t)
	ciPut(t, work, "n.go", ciGuarded)
	dvSweepAs(t, work, "n.go", ciGuarded, caught)
	ciCommit(t, work, "n.go", ciGuarded)
	gitIn(t, work, "push", "-q", "origin", "feature")
	ciPut(t, work, "n.go", ciNone)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit n.go")
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	if got := dvRemoved(rootOf(t, work), base); len(got.removed) != 1 {
		t.Fatalf("pushed guard: removed %q unread %q failed %q", removedOf(got), got.unread, got.failed)
	}
}

// Same with the test that caught it deleted too.
func TestAPushedGuardAndItsTestBothAmendedAwayIsRemoved(t *testing.T) {
	work := ciRepo(t)
	ciPut(t, work, "n.go", ciGuarded)
	ciPut(t, work, "n_test.go", "package g\n\nimport \"testing\"\n\nfunc TestOne(t *testing.T) {\n\tif One(nil) == nil {\n\t\tt.Fatal(\"nil accepted\")\n\t}\n}\n")
	dvSweepAs(t, work, "n.go", ciGuarded, caught)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-qm", "guard and its test")
	gitIn(t, work, "push", "-q", "origin", "feature")
	gitIn(t, work, "rm", "-q", "--", "n.go", "n_test.go")
	gitIn(t, work, "commit", "-q", "--amend", "--allow-empty", "-m", "nothing of it")
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	if got := dvRemoved(rootOf(t, work), base); len(got.removed) != 1 {
		t.Fatalf("pushed guard and test: removed %q unread %q failed %q", removedOf(got), got.unread, got.failed)
	}
}

// A branch deleted and recreated under its name never held the commit the old one
// was swept at: its caught verdict is not this branch's (review of #83, MEDIUM).
func TestARecreatedBranchDoesNotInheritACaughtVerdict(t *testing.T) {
	work := ciRepo(t)
	ciPut(t, work, "n.go", ciGuarded)
	dvSweepAs(t, work, "n.go", ciGuarded, caught) // on the old "feature"
	gitIn(t, work, "checkout", "-q", "-f", "main")
	gitIn(t, work, "branch", "-q", "-D", "feature")
	gitIn(t, work, "checkout", "-q", "-b", "other")
	dvSweepAs(t, work, "n.go", ciGuarded, survived) // so that the entry is filed elsewhere
	gitIn(t, work, "checkout", "-q", "-f", "main")
	gitIn(t, work, "checkout", "-q", "-b", "feature")
	root, base := dvAmendedAway(t, work)
	if got := dvRemoved(root, base); len(got.removed) != 1 {
		t.Fatalf("recreated, never swept: removed %q unread %q failed %q", removedOf(got), got.unread, got.failed)
	}
}

// The function's own verdict decides over the same content swept elsewhere.
func TestThisFunctionsCaughtVerdictDecidesOverAnotherFilesSurvived(t *testing.T) {
	work := ciRepo(t)
	gitIn(t, work, "checkout", "-q", "-b", "other")
	ciPut(t, work, "m.go", ciGuarded)
	dvSweepAs(t, work, "m.go", ciGuarded, survived)
	// m.go is untracked: left in the tree it would make the next verdict unread.
	if err := os.Remove(filepath.Join(work, "m.go")); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "checkout", "-q", "-f", "feature")
	ciPut(t, work, "n.go", ciGuarded)
	dvSweepAs(t, work, "n.go", ciGuarded, caught)
	root, base := dvAmendedAway(t, work)
	if got := dvRemoved(root, base); len(got.removed) != 0 || len(got.unread) != 0 || len(got.failed) != 0 {
		t.Fatalf("this function caught: removed %q unread %q failed %q", removedOf(got), got.unread, got.failed)
	}
}

// Two guards of one draft, both swept caught and both amended away: the verdicts of
// both are read against the same dropped commit, and both lift.
func TestTwoCaughtGuardsOfOneDraftBothAmendedAwayAreNotRemoved(t *testing.T) {
	work := ciRepo(t)
	ciPut(t, work, "n.go", ciTwo)
	dvSweepAs(t, work, "n.go", ciTwo, caught)
	ciCommit(t, work, "n.go", ciTwo)
	ciPut(t, work, "n.go", "package g\n\nfunc Run(f, g func() error) error {\n\t_ = f()\n\t_ = g()\n\treturn nil\n}\n")
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit n.go")
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	if got := dvRemoved(rootOf(t, work), base); len(got.removed) != 0 || len(got.unread) != 0 || len(got.failed) != 0 {
		t.Fatalf("two caught guards: removed %q unread %q failed %q", removedOf(got), got.unread, got.failed)
	}
}

// The merge-base answer for a (commit, draft) pair is read once: a judgement of two
// guards of one draft fits the work bound only with that cache (mutsweep ledger.go).
func TestTwoCaughtGuardsOfOneDraftReadTheirMergeBaseOnce(t *testing.T) {
	work := ciRepo(t)
	ciPut(t, work, "n.go", ciTwo)
	dvSweepAs(t, work, "n.go", ciTwo, caught)
	ciCommit(t, work, "n.go", ciTwo)
	ciPut(t, work, "n.go", "package g\n\nfunc Run(f, g func() error) error {\n\t_ = f()\n\t_ = g()\n\treturn nil\n}\n")
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit n.go")
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	root := rootOf(t, work)
	t.Cleanup(func(old int) func() { return func() { maxWork = old } }(maxWork))
	maxWork = 17 // the reads of this judgement, the second guard's merge-base answered from the cache
	if v := dvRemoved(root, base); len(v.removed) != 0 || len(v.unread) != 0 || len(v.failed) != 0 {
		t.Fatalf("within its work bound: removed %q unread %q failed %q", removedOf(v), v.unread, v.failed)
	}
}

// A remote ref whose commit is unreadable makes "which dropped commits were never
// pushed" unanswerable: the judgement is unread, never a lift and never a refusal.
func TestAnUnreadableRemoteRefLeavesTheJudgementUnread(t *testing.T) {
	work := ciRepo(t)
	ciPut(t, work, "n.go", ciGuarded)
	dvSweepAs(t, work, "n.go", ciGuarded, caught)
	ciCommit(t, work, "n.go", ciGuarded)
	ciPut(t, work, "n.go", ciNone)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit n.go")
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	rot := strings.TrimSpace(gitIn(t, work, "commit-tree", "-m", "rot", "main^{tree}"))
	gitIn(t, work, "update-ref", "refs/remotes/origin/zz", rot)
	obj := filepath.Join(work, ".git", "objects", rot[:2], rot[2:])
	if err := os.Chmod(obj, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(obj, []byte("rotten"), 0o644); err != nil {
		t.Fatal(err)
	}
	v := dvRemoved(rootOf(t, work), base)
	if len(v.removed) != 0 || len(v.unread) != 1 || !strings.Contains(v.unread[0], "branch ledger not read against the push") {
		t.Fatalf("unreadable remote refs: removed %q unread %q failed %q, want one unread branch ledger", removedOf(v), v.unread, v.failed)
	}
}

// ⛔ A draft guard swept as caught, whose commit the remote-tracking ref of the
// branch held once (its reflog says git put it there) and no longer holds, was
// PUSHED: the refs of today do not reach it, the reflog does, and the push that
// rewrote the branch is no draft. The verdict lifts nothing.
func TestAGuardOfACommitThatTheReflogOfTheBranchHeldIsNotADraft(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	dvSweepAs(t, work, "n.go", ciGuarded, caught)
	gitIn(t, work, "push", "-q", "origin", "feature")
	ciPut(t, work, "n.go", ciNone)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit n.go")
	gitIn(t, work, "push", "-q", "--force", "origin", "feature")
	ciCommit(t, work, "q.go", "package g\n\nfunc Q() int { return 1 }\n")
	ciWant(t, judged(t, work), "n.go:One")
}

// Every git read of the reflog judgement can fail, and each failure leaves it
// unread, never excused: with the budget of git reads raised one at a time, the
// judgement is unread until it fits, and then it lifts nothing.
func TestTheReflogJudgementOfADraftIsUnreadWhenAGitReadFails(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	dvSweepAs(t, work, "n.go", ciGuarded, caught)
	gitIn(t, work, "push", "-q", "origin", "feature")
	ciPut(t, work, "n.go", ciNone)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit n.go")
	gitIn(t, work, "push", "-q", "--force", "origin", "feature")
	ciCommit(t, work, "q.go", "package g\n\nfunc Q() int { return 1 }\n")
	t.Cleanup(func(old int) func() { return func() { maxWork = old } }(maxWork))
	for maxWork = 1; ; maxWork++ {
		v := judged(t, work)
		if len(v.unread) == 0 {
			ciWant(t, v, "n.go:One")
			return
		}
		if len(v.removed) != 0 || !strings.Contains(v.unread[0], fmt.Sprintf("take over %d git reads", maxWork)) {
			t.Fatalf("budget %d: removed %q unread %q, want unread by the budget and nothing removed", maxWork, removedOf(v), v.unread)
		}
		if maxWork > 100 {
			t.Fatal("never read within 100 git reads")
		}
	}
}

// A boundary sweep, run through writeRecords as mutsweep runs it, files the entry
// and no verdict, on either path of the record (a whole file, or -only).
func TestABoundarySweepThroughWriteRecordsFilesNoVerdict(t *testing.T) {
	for _, only := range []bool{false, true} {
		for _, mode := range []string{modeBoundary, modeDelete} {
			t.Run(mode+map[bool]string{false: "", true: "-only"}[only], func(t *testing.T) {
				t.Setenv(recordsEnv, t.TempDir())
				work := ciRepo(t)
				ciPut(t, work, "n.go", ciGuarded)
				fns, err := funcsOf(".", "n.go", []byte(ciGuarded))
				if err != nil {
					t.Fatal(err)
				}
				var rs []result
				cfg := config{dir: work, mode: mode}
				for _, fn := range fns {
					for _, r := range fn.refs {
						rs = append(rs, result{guard: guard{dir: work, file: "n.go", line: r.line, cond: r.cond}, verdict: caught})
						if only {
							cfg.only = append(cfg.only, target{file: "n.go", line: r.line})
						}
					}
				}
				if err := writeRecords(cfg, rs, &bytes.Buffer{}); err != nil {
					t.Fatal(err)
				}
				l, err := readLedger(rootOf(t, work))
				if err != nil {
					t.Fatal(err)
				}
				if len(l.Branches["feature"]) != 1 {
					t.Fatalf("entries = %v, want the one guard filed", l.Branches)
				}
				if got, want := len(l.Verdicts), map[string]int{modeBoundary: 0, modeDelete: 1}[mode]; got != want {
					t.Fatalf("%s sweep filed %d verdicts, want %d: %v", mode, got, want, l.Verdicts)
				}
			})
		}
	}
}
