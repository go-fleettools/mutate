package main

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A draft of the working tree that another branch swept while it sat on an old
// commit of the base never reached any history. Judging it refused a push that left
// the function as the base has it (go-hamadryad/hamadryad, 2026-12-03).
func TestADraftFiledAtACommitOfTheBaseIsNotJudged(t *testing.T) {
	other := "package g\n\nfunc H() int { return 1 }\n"
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"h.go": other})
	old := strings.TrimSpace(gitIn(t, work, "rev-parse", "main"))
	// The base moves on, so the draft's commit is strictly before it.
	gitIn(t, work, "checkout", "-q", "main")
	if err := os.WriteFile(filepath.Join(work, "README"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "add", "README")
	gitIn(t, work, "commit", "-qm", "main moves")
	gitIn(t, work, "push", "-q", "origin", "main")
	gitIn(t, work, "checkout", "-q", "feature")
	gitIn(t, work, "rebase", "-q", "main")
	root := rootOf(t, work)
	draft := ledgerEntry{File: "g.go", Fn: "Total", Cond: "len(xs) < 0", Body: "{ return 0 , nil }", Commit: old, Base: old}
	for _, commit := range []string{old, strings.TrimSpace(gitIn(t, work, "rev-parse", "main"))} {
		draft.Commit = commit
		if err := addToLedger(root, "other", []ledgerEntry{draft}); err != nil {
			t.Fatal(err)
		}
	}
	v := judged(t, work)
	if len(v.removed) != 0 || len(v.unread) != 0 {
		t.Errorf("a draft no history held was judged: removed %v, unread %v", v.removed, v.unread)
	}
	// Control: the same entry filed from THIS branch is its own, and is kept.
	if err := addToLedger(root, "feature", []ledgerEntry{draft}); err != nil {
		t.Fatal(err)
	}
	if v := judged(t, work); len(v.removed) != 1 {
		t.Errorf("this branch's own entry: removed %v", v.removed)
	}
}

const scopeGuarded = "package g\n\nimport \"errors\"\n\nfunc N(x int) (int, error) {\n\tif x < 0 {\n\t\treturn 0, errors.New(\"neg\")\n\t}\n\treturn x, nil\n}\n"
const scopeUnguarded = "package g\n\nfunc N(x int) (int, error) {\n\treturn x, nil\n}\n"

// The protection the ledger is for: a refusal added in one commit of the branch and
// removed in a later one is refused, filed under the branch (and so after a
// rebase) or under another name for it (a new branch of the same commits).
func TestARefusalAddedThenRemovedOnTheBranchIsStillRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		filedUnder string
		rebase     bool
	}{
		"filed under the branch, rebased": {"feature", true},
		"filed under another branch":      {"other", false},
	} {
		t.Run(name, func(t *testing.T) {
			work := removalRepo(t, map[string]string{"o.go": "package g\n\nfunc O() int { return 1 }\n"}, map[string]string{"n.go": scopeGuarded})
			root := rootOf(t, work)
			_, base, err := baseOf(work)
			if err != nil {
				t.Fatal(err)
			}
			commit := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
			fns, err := funcsOf(".", "n.go", []byte(scopeGuarded))
			if err != nil || len(fns["N"].refs) != 1 {
				t.Fatalf("refs %v, %v", fns, err)
			}
			r := fns["N"].refs[0]
			if err := addToLedger(root, tc.filedUnder, []ledgerEntry{{"n.go", "N", r.cond, r.body, commit, base}}); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(work, "n.go"), []byte(scopeUnguarded), 0o644); err != nil {
				t.Fatal(err)
			}
			gitIn(t, work, "commit", "-qam", "drop the guard")
			if tc.rebase {
				gitIn(t, work, "checkout", "-q", "main")
				if err := os.WriteFile(filepath.Join(work, "README"), []byte("x\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				gitIn(t, work, "add", "README")
				gitIn(t, work, "commit", "-qm", "main moves")
				gitIn(t, work, "push", "-q", "origin", "main")
				gitIn(t, work, "checkout", "-q", "feature")
				gitIn(t, work, "rebase", "-q", "main")
			}
			// n.go does not exist in the base: the ledger's refusal is the only one.
			if v := judged(t, work); len(v.removed) != 1 || v.removed[0].file != "n.go" {
				t.Errorf("removed %v, unread %v", v.removed, v.unread)
			}
		})
	}
}

// Git that cannot answer is a refusal that names the ledger, never "nothing to judge".
func TestAGitThatCannotAnswerRefusesAndNamesTheLedger(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"h.go": "package g\n"})
	root := rootOf(t, work)
	_, base, _ := baseOf(work)
	e := ledgerEntry{File: "g.go", Fn: "Total", Cond: "c", Body: "b", Commit: base, Base: base}
	if err := addToLedger(root, "other", []ledgerEntry{e}); err != nil {
		t.Fatal(err)
	}
	dir, name, _ := ledgerFile(root, "other")
	real := gitStatus
	t.Cleanup(func() { gitStatus = real })
	for what, fake := range map[string]func(string, ...string) (int, error){
		"no answer":   func(string, ...string) (int, error) { return -1, errors.New("killed") },
		"an odd exit": func(string, ...string) (int, error) { return 2, nil },
		"fails afterward": func(_ string, a ...string) (int, error) {
			return map[bool]int{true: 0, false: 3}[a[0] == "merge-base" && a[3] == "HEAD"], nil
		},
	} {
		t.Run(what, func(t *testing.T) {
			gitStatus = fake
			got, err := branchLedger(root, base)
			if err == nil || !strings.Contains(err.Error(), filepath.Join(dir, name)) {
				t.Fatalf("got %v, err %v", got, err)
			}
			if what == "fails afterward" {
				return
			}
			v := verdictOf{root: root}
			judgeRemoved(&v, base, false)
			if len(v.unread) != 1 || !strings.Contains(v.unread[0], filepath.Join(dir, name)) {
				t.Errorf("unread %q", v.unread)
			}
		})
	}
}

// A ledger that needs more git questions than the bound is refused, and a question
// asked twice is asked once.
func TestTheGitQuestionsOfALedgerAreBounded(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"h.go": "package g\n"})
	root := rootOf(t, work)
	real := gitStatus
	t.Cleanup(func() { gitStatus = real })
	calls := 0
	gitStatus = func(string, ...string) (int, error) { calls++; return 0, nil }
	var es []ledgerEntry
	for i := 0; i < 3; i++ {
		es = append(es, ledgerEntry{File: "g.go", Fn: "Total", Cond: "c" + strconv.Itoa(i), Body: "b", Commit: "same", Base: "same"})
	}
	if err := addToLedger(root, "feature", es); err != nil {
		t.Fatal(err)
	}
	if _, err := branchLedger(root, "x"); err != nil || calls != 1 {
		t.Errorf("err %v, %d calls for one base", err, calls)
	}
	es = es[:0]
	for i := 0; i <= maxLedgerProbes; i++ {
		es = append(es, ledgerEntry{File: "g.go", Fn: "Total", Cond: "c", Body: "b", Commit: "c", Base: "b" + strconv.Itoa(i)})
	}
	if err := addToLedger(root, "feature", es); err != nil {
		t.Fatal(err)
	}
	if _, err := branchLedger(root, "x"); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Errorf("err = %v", err)
	}
}

func TestGitStatusSaysACodeAndOnlyFailsWhenGitDoesNotAnswer(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"h.go": "package g\n"})
	if code, err := gitStatus(work, "rev-parse", "--git-dir"); code != 0 || err != nil {
		t.Errorf("a yes: %d, %v", code, err)
	}
	if code, err := gitStatus(work, "rev-parse", "--verify", "-q", "nothere"); code != 1 || err != nil {
		t.Errorf("a no: %d, %v", code, err)
	}
	old := gitProbeTimeout
	t.Cleanup(func() { gitProbeTimeout = old })
	gitProbeTimeout = time.Nanosecond
	if code, err := gitStatus(work, "rev-parse", "--git-dir"); err == nil {
		t.Errorf("an overrun was an answer: %d", code)
	}
	gitProbeTimeout = old
	t.Setenv("PATH", "")
	if code, err := gitStatus(work, "rev-parse", "--git-dir"); err == nil {
		t.Errorf("no git was an answer: %d", code)
	}
}
