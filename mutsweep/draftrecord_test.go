package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// mutate#83 review round 3 (opus, at d84ba06).
//
// HIGH: "never pushed" was an absence of refs, which `git push --delete`, `git
// fetch --prune` and a push under another name all produce. It is now a fact the
// gate RECORDED (ledger.Pushed, filed by every `gitpush` the hook sees).
// MEDIUM: a verdict is filed at HEAD but measured on the working tree: a test no
// commit held must not turn a survivor into caught.

// drDraft is ciRepo with n.go's guard swept as caught and committed, `send` run
// after the record of what a gitpush sends (the push itself, a deletion...), then
// the guard amended away. It returns what the gate says is removed.
func drDraft(t *testing.T, send func(t *testing.T, work, origin string)) verdictOf {
	t.Helper()
	work := ciRepo(t)
	origin := filepath.Join(filepath.Dir(work), "origin.git")
	ciPut(t, work, "n.go", ciGuarded)
	dvSweepAs(t, work, "n.go", ciGuarded, caught)
	ciCommit(t, work, "n.go", ciGuarded)
	if send != nil {
		send(t, work, origin)
	}
	ciPut(t, work, "n.go", ciNone)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit n.go")
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	return dvRemoved(rootOf(t, work), base)
}

// drPush is what the hook does before a gitpush runs, then the push.
func drPush(t *testing.T, work string, refspec string) {
	t.Helper()
	if err := recordPushed(work); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "push", "-q", "origin", refspec)
}

// A guard that WENT OUT stays refused whatever became of the remote branch: deleted
// by a push, pushed under another name and deleted, pruned after the remote lost it.
func TestAPushedGuardIsRefusedAfterItsRemoteBranchIsGone(t *testing.T) {
	for name, send := range map[string]func(*testing.T, string, string){
		"own name, then deleted": func(t *testing.T, work, _ string) {
			drPush(t, work, "feature")
			gitIn(t, work, "push", "-q", "origin", ":feature")
		},
		"other name, then deleted": func(t *testing.T, work, _ string) {
			drPush(t, work, "HEAD:refs/heads/tmp")
			gitIn(t, work, "push", "-q", "origin", ":tmp")
		},
		"pruned": func(t *testing.T, work, origin string) {
			drPush(t, work, "feature")
			gitIn(t, origin, "update-ref", "-d", "refs/heads/feature")
			gitIn(t, work, "fetch", "-q", "--prune", "origin")
		},
		"not deleted": func(t *testing.T, work, _ string) { drPush(t, work, "feature") },
	} {
		t.Run(name, func(t *testing.T) {
			if got := drDraft(t, send); len(got.removed) != 1 || len(got.unread) != 0 || len(got.failed) != 0 {
				t.Fatalf("removed %q unread %q failed %q", removedOf(got), got.unread, got.failed)
			}
		})
	}
}

// The control: a draft that never left the clone is still lifted when the sweep
// said caught, though the gate recorded other commits as sent.
func TestADraftNeverSentIsStillLiftedWhenTheSweepSaidCaught(t *testing.T) {
	got := drDraft(t, func(t *testing.T, work, _ string) {
		// Recorded before the draft's commit existed: the draft's is not in it.
		gitIn(t, work, "reset", "-q", "--hard", "HEAD~1")
		if err := recordPushed(work); err != nil {
			t.Fatal(err)
		}
		gitIn(t, work, "reset", "-q", "--hard", "ORIG_HEAD")
	})
	if len(got.removed) != 0 || len(got.unread) != 0 || len(got.failed) != 0 {
		t.Fatalf("removed %q unread %q failed %q", removedOf(got), got.unread, got.failed)
	}
}

// What is recorded: the commits of HEAD and of every local branch that upstream
// lacks, as a union over pushes, sorted and without duplicates.
func TestThePushRecordHoldsEveryLocalCommitUpstreamLacks(t *testing.T) {
	work := ciRepo(t)
	if err := recordPushed(work); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "checkout", "-q", "-b", "other")
	ciCommit(t, work, "m.go", ciGuarded)
	gitIn(t, work, "checkout", "-q", "feature")
	if err := recordPushed(work); err != nil { // other's commit is named by --branches
		t.Fatal(err)
	}
	if err := recordPushed(work); err != nil { // twice: no duplicate
		t.Fatal(err)
	}
	l, err := readLedger(rootOf(t, work))
	if err != nil {
		t.Fatal(err)
	}
	feature, other := strings.TrimSpace(gitIn(t, work, "rev-parse", "feature")), strings.TrimSpace(gitIn(t, work, "rev-parse", "other"))
	main := strings.TrimSpace(gitIn(t, work, "rev-parse", "origin/main"))
	want := []string{feature, other}
	slices.Sort(want)
	if !slices.Equal(l.Pushed, want) || slices.Contains(l.Pushed, main) {
		t.Fatalf("Pushed = %q, want %q (and not upstream's %s)", l.Pushed, want, main)
	}
}

// Without a default branch to subtract, everything local is recorded, and what
// cannot be recorded is an error, never a silent partial record.
func TestThePushRecordWithoutAnUpstreamAndItsErrors(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	lone := t.TempDir()
	gitIn(t, lone, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(lone, "a.go"), []byte("package g\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, lone, "add", "-A")
	gitIn(t, lone, "commit", "-qm", "one")
	if err := recordPushed(lone); err != nil {
		t.Fatal(err)
	}
	l, err := readLedger(rootOf(t, lone))
	if err != nil || len(l.Pushed) != 1 {
		t.Fatalf("Pushed = %q, %v", l.Pushed, err)
	}
	// The refusal is the top-level lookup's own: without it the empty root would
	// send the next git call to the process's working directory, which may be
	// another repository.
	if err := recordPushed(t.TempDir()); err == nil || !strings.Contains(err.Error(), "rev-parse --show-toplevel") {
		t.Errorf("a directory that is no repository: %v", err)
	}
	was := maxSent
	t.Cleanup(func() { maxSent = was })
	maxSent = 0
	if err := recordPushed(lone); err == nil || !strings.Contains(err.Error(), "too many to record") {
		t.Errorf("over the bound: %v", err)
	}
	maxSent = was
	// An unborn HEAD names nothing to send: git cannot list it, and that is an error.
	unborn := t.TempDir()
	gitIn(t, unborn, "init", "-q", "-b", "main")
	if err := recordPushed(unborn); err == nil {
		t.Error("an unborn HEAD was recorded")
	}
}

// The hook files the record before it judges: a gitpush leaves the commit it may
// send in the ledger, and a ledger that cannot be written refuses the push, with
// the waiver or without it.
func TestTheHookRecordsWhatItLetsOutAndRefusesWhenItCannot(t *testing.T) {
	work := ciRepo(t)
	head := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	hookOn(t, work, "gitpush origin feature")
	l, err := readLedger(rootOf(t, work))
	if err != nil || !slices.Contains(l.Pushed, head) {
		t.Fatalf("Pushed = %q (%v), want %s", l.Pushed, err, head)
	}
	dir, name, err := ledgerFile(rootOf(t, work), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"gitpush origin feature", skipEnv + "=1 gitpush origin feature"} {
		code, _, why := hookOn(t, work, cmd)
		if code != 2 || !strings.Contains(why, "could not be recorded") {
			t.Errorf("%s: exit %d, want 2 naming the record:\n%s", cmd, code, why)
		}
	}
}

// drTests commits the given files first, then a guarded n.go swept as caught with
// the tests changed as `then` says, and amends the guard away.
func drTested(t *testing.T, committed map[string]string, then func(t *testing.T, work string)) verdictOf {
	t.Helper()
	work := ciRepo(t)
	for _, f := range slices.Sorted(maps_keys(committed)) {
		ciCommit(t, work, f, committed[f])
	}
	ciPut(t, work, "n.go", ciGuarded)
	if then != nil {
		then(t, work)
	}
	dvSweepAs(t, work, "n.go", ciGuarded, caught)
	gitIn(t, work, "add", "n.go")
	gitIn(t, work, "commit", "-qm", "guard")
	ciPut(t, work, "n.go", ciNone)
	gitIn(t, work, "add", "n.go")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit n.go")
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	return dvRemoved(rootOf(t, work), base)
}

func maps_keys(m map[string]string) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

const drTest = "package g\n\nimport \"testing\"\n\nfunc TestOne(t *testing.T) { _ = One(nil) }\n"

// A `caught` swept with a test that differs from HEAD is filed unread: no commit
// ever held that test, so it proves nothing once the draft is amended away. With
// every test committed the verdict stands and the draft is lifted.
func TestACaughtVerdictSweptWithAnUncommittedTestIsNotCaught(t *testing.T) {
	for name, tc := range map[string]struct {
		committed map[string]string
		then      func(t *testing.T, work string)
		removed   int
	}{
		"every test committed": {map[string]string{"n_test.go": drTest}, nil, 0},
		"no test at all":       {nil, nil, 0},
		"a new test": {nil, func(t *testing.T, work string) {
			ciPut(t, work, "n_test.go", drTest)
		}, 1},
		"a test edited": {map[string]string{"n_test.go": drTest}, func(t *testing.T, work string) {
			ciPut(t, work, "n_test.go", drTest+"\n// edited\n")
		}, 1},
		"a test deleted": {map[string]string{"n_test.go": drTest}, func(t *testing.T, work string) {
			if err := os.Remove(filepath.Join(work, "n_test.go")); err != nil {
				t.Fatal(err)
			}
		}, 1},
		"a new fixture": {nil, func(t *testing.T, work string) {
			ciPut(t, work, "testdata/in.txt", "x\n")
		}, 1},
		"an ignored test": {map[string]string{".gitignore": "ig_test.go\n"}, func(t *testing.T, work string) {
			ciPut(t, work, "ig_test.go", drTest)
		}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			if got := drTested(t, tc.committed, tc.then); len(got.removed) != tc.removed || len(got.unread) != 0 || len(got.failed) != 0 {
				t.Fatalf("removed %q (want %d) unread %q failed %q", removedOf(got), tc.removed, got.unread, got.failed)
			}
		})
	}
}
