package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// The third review of #57: the dropped commits are read in bulk (drops), and a
// copy upstream held since a dropped commit started is upstream's (upstream).

const dbUnread = "branch ledger not read against the push: "

// withFed answers for git cat-file --batch-check: f is given what was asked and
// the real answer.
func withFed(t *testing.T, f func(in string, real []byte) ([]byte, error)) {
	t.Helper()
	was := gitFed
	t.Cleanup(func() { gitFed = was })
	gitFed = func(dir, in string, args ...string) ([]byte, error) {
		out, err := was(dir, in, args...)
		if err != nil {
			t.Fatal(err)
		}
		return f(in, out)
	}
}

func dbWantUnread(t *testing.T, v verdictOf, why string) {
	t.Helper()
	if len(v.unread) != 1 || v.unread[0] != dbUnread+why || len(v.removed) != 0 {
		t.Errorf("unread %q removed %q failed %q, want unread %q", v.unread, removedOf(v), v.failed, dbUnread+why)
	}
}

// dbSquashed is a branch whose swept guard upstream took in (a squash-merge) and
// then deleted by a commit of its own, reset to that new main to go on.
func dbSquashed(t *testing.T) (work, root, base string) {
	t.Helper()
	work = ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	origin := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, filepath.Dir(other), "clone", "-q", origin, other)
	gitIn(t, other, "config", "user.email", "o@example.com")
	gitIn(t, other, "config", "user.name", "o")
	ciPut(t, other, "h.go", "package g\n\nfunc H() int { return 1 }\n")
	ciCommit(t, other, "n.go", ciGuarded)
	ciCommit(t, other, "n.go", ciNone)
	gitIn(t, other, "push", "-q", "origin", "main")
	gitIn(t, work, "fetch", "-q", "origin")
	gitIn(t, work, "reset", "-q", "--hard", "origin/main")
	ciCommit(t, work, "p.go", "package g\n\nfunc P() int { return 1 }\n")
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	return work, rootOf(t, work), base
}

// ⛔ Whatever git answers of the dropped commits that is not an answer to each
// question asked, the push is UNREAD: never a dropped commit read as holding
// nothing.
func TestDroppedCommitsGitDoesNotAnswerForAreUnread(t *testing.T) {
	type answered struct {
		answer func(asked []string, dropped string) ([]byte, error)
		want   func(asked []string, dropped string) string
	}
	run := func(name string, tc answered) {
		t.Run(name, func(t *testing.T) {
			_, root, base, dropped := rfAmended(t)
			if v := rfJudge(root, base); len(v.removed) != 1 || len(v.unread) != 0 {
				t.Fatalf("control: removed %q unread %q", removedOf(v), v.unread)
			}
			var asked []string
			withFed(t, func(in string, real []byte) ([]byte, error) {
				asked = strings.Split(strings.TrimSuffix(in, "\n"), "\n")
				if len(asked) < 2 || asked[0] != dropped+"^{tree}" || !strings.HasPrefix(asked[1], dropped+":") {
					t.Fatalf("asked %q", asked)
				}
				if tc.answer == nil {
					return append(slices.Clone(real), "tree 0a\n"...), nil
				}
				return tc.answer(asked, dropped)
			})
			dbWantUnread(t, rfJudge(root, base), tc.want(asked, dropped))
		})
	}
	// First, and alone in reading git's true answer: without the count of the
	// answers this one is read as if nothing were wrong, where a short answer
	// crashes, and a crash is not a test.
	run("an answer longer than the questions", answered{nil, func(asked []string, _ string) string {
		return fmt.Sprintf("git answered %d of the %d lookups in the dropped commits", len(asked)+1, len(asked))
	}})
	for name, tc := range map[string]answered{
		"git fails": {
			func([]string, string) ([]byte, error) { return nil, errors.New("git said no") },
			func([]string, string) string { return "git said no" },
		},
		"an answer short of the questions": {
			func([]string, string) ([]byte, error) { return []byte("tree 0a\n"), nil },
			func(asked []string, _ string) string {
				return fmt.Sprintf("git answered 1 of the %d lookups in the dropped commits", len(asked))
			},
		},
		"a commit without a tree": {
			func(asked []string, _ string) ([]byte, error) {
				return []byte(strings.Join(asked, " missing\n") + " missing\n"), nil
			},
			func(_ []string, dropped string) string {
				return fmt.Sprintf("the dropped commit %s has no tree git can read: %s^{tree} missing", dropped, dropped)
			},
		},
		"an answer that is none": {
			func(asked []string, _ string) ([]byte, error) {
				return []byte("tree 0a\n" + strings.Repeat("what is this\n", len(asked)-1)), nil
			},
			func(asked []string, dropped string) string {
				return fmt.Sprintf("git answered %q for %s in the dropped commit %s", "what is this", strings.TrimPrefix(asked[1], dropped+":"), dropped)
			},
		},
		"a file missing under another name": {
			func(asked []string, _ string) ([]byte, error) {
				return []byte("tree 0a\n" + strings.Repeat("elsewhere missing\n", len(asked)-1)), nil
			},
			func(asked []string, dropped string) string {
				return fmt.Sprintf("git answered %q for %s in the dropped commit %s", "elsewhere missing", strings.TrimPrefix(asked[1], dropped+":"), dropped)
			},
		},
	} {
		run(name, tc)
	}
}

// A file a dropped commit does not hold, or holds as a directory or a submodule,
// is no file of it: it holds no guard there.
func TestAFileADroppedCommitDoesNotHoldHoldsNoGuard(t *testing.T) {
	for name, line := range map[string]func(asked string) string{
		"missing":     func(asked string) string { return asked + " missing" },
		"a directory": func(string) string { return "tree 0a" },
		"a submodule": func(string) string { return "commit 0a" },
	} {
		t.Run(name, func(t *testing.T) {
			_, root, base, _ := rfAmended(t)
			if v := rfJudge(root, base); len(v.removed) != 1 || len(v.unread) != 0 {
				t.Fatalf("control: removed %q unread %q", removedOf(v), v.unread)
			}
			withFed(t, func(in string, _ []byte) ([]byte, error) {
				asked := strings.Split(strings.TrimSuffix(in, "\n"), "\n")
				out := "tree 0a\n"
				for _, q := range asked[1:] {
					out += line(q) + "\n"
				}
				return []byte(out), nil
			})
			ciWant(t, rfJudge(root, base))
		})
	}
}

// gitFed hands git its questions, and says what git said when it fails.
func TestGitFedAsksAndSaysWhatGitSaid(t *testing.T) {
	work := ciRepo(t)
	out, err := gitFed(work, "HEAD^{tree}\nHEAD:h.go\nHEAD:none.go\n", "cat-file", "--batch-check=%(objecttype)")
	if err != nil || string(out) != "tree\nblob\nHEAD:none.go missing\n" {
		t.Errorf("answered %q, %v", out, err)
	}
	_, err = gitFed(t.TempDir(), "HEAD\n", "cat-file", "--batch-check")
	if err == nil || !strings.HasPrefix(err.Error(), "git cat-file --batch-check: exit status 128 (over ") || !strings.Contains(err.Error(), "of output: false): fatal: not a git repository") {
		t.Errorf("outside a repository: %v", err)
	}
}

// ⛔ The lookups of one read are bounded: over maxLook it is UNREAD, at the bound
// it is read.
func TestDroppedCommitsOverTheLookupsAreUnread(t *testing.T) {
	_, root, base, _ := rfAmended(t)
	files := 0
	withFed(t, func(in string, real []byte) ([]byte, error) {
		files = strings.Count(in, "\n") - 1
		return real, nil
	})
	t.Cleanup(func(old int) func() { return func() { maxLook = old } }(maxLook))
	if v := rfJudge(root, base); len(v.removed) != 1 || len(v.unread) != 0 || files < 1 {
		t.Fatalf("control: removed %q unread %q, %d files", removedOf(v), v.unread, files)
	}
	maxLook = files
	ciWant(t, rfJudge(root, base), "n.go:One  if with == nil")
	maxLook--
	dbWantUnread(t, rfJudge(root, base), fmt.Sprintf("its 1 dropped commits and their %d files take over %d lookups", files, files-1))
}

// ⛔ A file name with a line break cannot be asked of a process that reads a
// question a line: UNREAD.
func TestADroppedFileNamedWithALineBreakIsUnread(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no line break in a file name there")
	}
	work := ciRepo(t)
	ciPut(t, work, "a\nb.go", "package g\n\nfunc Nl() int { return 1 }\n")
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciPut(t, work, "n.go", ciNone)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit n.go")
	dbWantUnread(t, judged(t, work), `"a\nb.go" has a line break in its name and cannot be looked up in a dropped commit`)
}

// ⛔ The bound on git processes holds at every step of a read that goes through
// the dropped commits, their start and what upstream held since: under what the
// read takes it is UNREAD, never a verdict from half of it.
func TestEveryStepOfAReadOverItsWorkIsUnread(t *testing.T) {
	for name, repo := range map[string]func(t *testing.T) (root, base string, want []string){
		"a guard upstream took in and deleted": func(t *testing.T) (string, string, []string) {
			_, root, base := dbSquashed(t)
			return root, base, nil
		},
		"a guard amended away": func(t *testing.T) (string, string, []string) {
			_, root, base, _ := rfAmended(t)
			return root, base, []string{"n.go:One  if with == nil"}
		},
		"a dropped commit that shares nothing with the base": func(t *testing.T) (string, string, []string) {
			work, root, base := dbOrphan(t)
			_ = work
			return root, base, []string{"n.go:One  if with == nil"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			root, base, want := repo(t)
			t.Cleanup(func(old int) func() { return func() { maxWork = old } }(maxWork))
			ciWant(t, rfJudge(root, base), want...)
			for maxWork = 1; ; maxWork++ {
				v := rfJudge(root, base)
				if len(v.unread) == 0 {
					ciWant(t, v, want...)
					break
				}
				dbWantUnread(t, v, fmt.Sprintf("its commits and files take over %d git reads", maxWork))
				if t.Failed() || maxWork > 100 {
					t.Fatalf("stopped at %d git reads", maxWork)
				}
			}
			if maxWork < 8 {
				t.Errorf("read in %d git processes: the dropped commits were not gone through", maxWork)
			}
		})
	}
}

// dbOrphan is a branch that was, for a moment, at a commit without a parent that
// holds a swept guard: it shares no commit with the base.
func dbOrphan(t *testing.T) (work, root, base string) {
	t.Helper()
	work = ciRepo(t)
	back := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	ciPut(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	gitIn(t, work, "add", "-A")
	tree := strings.TrimSpace(gitIn(t, work, "write-tree"))
	orphan := strings.TrimSpace(gitIn(t, work, "commit-tree", "-m", "alone", tree))
	gitIn(t, work, "reset", "-q", "--hard", orphan)
	gitIn(t, work, "reset", "-q", "--hard", back)
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	return work, rootOf(t, work), base
}

// A dropped commit that shares no commit with the base started from nothing: all
// it holds counts.
func TestADroppedCommitWithoutAStartCountsWhole(t *testing.T) {
	work, _, _ := dbOrphan(t)
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// ⛔ What upstream held since a dropped commit started, when it cannot be read:
// UNREAD.
func TestWhatUpstreamHeldThatCannotBeReadIsUnread(t *testing.T) {
	for name, pick := range map[string]func(a []string, base string) bool{
		"the upstream commits that touched the file": func(a []string, base string) bool {
			return a[0] == "rev-list" && slices.Contains(a, "--") && strings.HasSuffix(a[2], ".."+base)
		},
		"the tree of one of them": func(a []string, base string) bool {
			return a[0] == "ls-tree" && !slices.Contains(a, base) && !slices.Contains(a, "HEAD") && slices.Contains(a, "upstream")
		},
	} {
		t.Run(name, func(t *testing.T) {
			work, root, base := dbSquashed(t)
			ciWant(t, rfJudge(root, base))
			took := strings.TrimSpace(gitIn(t, work, "rev-parse", base+"~1"))
			cuRefuse(t, func(a []string) bool {
				if a[0] == "ls-tree" && slices.Contains(a, took) {
					a = append(slices.Clone(a), "upstream")
				}
				return pick(a, base)
			})
			dbWantUnread(t, rfJudge(root, base), "git said no")
		})
	}
}

// ⛔ The same when git cannot say where the dropped commit started: no start, and
// the guard counts.
func TestADroppedCommitWhoseStartGitCannotSayCountsWhole(t *testing.T) {
	_, root, base := dbSquashed(t)
	cuRefuse(t, func(a []string) bool { return a[0] == "merge-base" && a[len(a)-1] == base })
	ciWant(t, rfJudge(root, base), "n.go:One  if with == nil")
}

// ⛔ Upstream answers only for what IT held: a branch reused after its squash-merge
// that commits the guard again on the new main and amends it away removed it.
func TestAGuardCommittedAgainAfterASquashMergeAndAmendedAwayIsRefused(t *testing.T) {
	work, _, _ := dbSquashed(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciPut(t, work, "n.go", ciNone)
	ciPut(t, work, "q.go", "package g\n\nfunc Q() int { return 1 }\n")
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit q.go")
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// ⛔ And only for as many copies as it held: a dropped commit with two copies of a
// guard upstream held once lost one.
func TestUpstreamAnswersForNoMoreCopiesThanItHeld(t *testing.T) {
	twice := ciOne("if with == nil {\n\t\treturn errors.New(\"nil\")\n\t}\n\tif with == nil {\n\t\treturn errors.New(\"nil\")\n\t}")
	work := ciRepo(t)
	ciCommit(t, work, "n.go", twice)
	ciSweep(t, work, "n.go", twice)
	origin := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, filepath.Dir(other), "clone", "-q", origin, other)
	gitIn(t, other, "config", "user.email", "o@example.com")
	gitIn(t, other, "config", "user.name", "o")
	ciCommit(t, other, "n.go", ciGuarded)
	ciCommit(t, other, "n.go", ciNone)
	gitIn(t, other, "push", "-q", "origin", "main")
	gitIn(t, work, "fetch", "-q", "origin")
	gitIn(t, work, "reset", "-q", "--hard", "origin/main")
	ciCommit(t, work, "p.go", "package g\n\nfunc P() int { return 1 }\n")
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// The lines of dropped commits a branch rebased again and again leaves behind are
// read by the same few git processes, whatever their number.
func TestTheCostOfDroppedCommitsDoesNotGrowWithTheRebases(t *testing.T) {
	cost := func(k int) int {
		work := r3Rebased(t, 3, k)
		root := rootOf(t, work)
		_, base, err := baseOf(work)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func(old int) func() { return func() { maxWork = old } }(maxWork))
		for maxWork = 1; ; maxWork++ {
			if v := rfJudge(root, base); len(v.unread) == 0 {
				ciWant(t, v)
				return maxWork
			}
			if maxWork > 100 {
				t.Fatalf("rebased %d times: over %d git reads", k, maxWork)
			}
		}
	}
	// A rebase adds an upstream file (m<k>.go is not the branch's: no blob of it is
	// read), and no process.
	if one, six := cost(1), cost(6); one != six {
		t.Errorf("rebased once %d git processes, six times %d", one, six)
	}
}
