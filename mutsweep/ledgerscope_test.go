package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeID is a well-formed object name that no repository holds.
const fakeID = "0123456789abcdef0123456789abcdef01234567"

const hasSourceSrc = `package main

import (
	"os"
	"strings"
)

func wanted(string) bool { return true }

func hasSource(dir string) (bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".go") && wanted(e.Name()) {
			return true, nil
		}
	}
	return false, nil
}
`

// The replay of go-hamadryad/hamadryad (2026-12-03): another branch's ledger holds
// drafts of a guard the BASE already has, filed at commits this repository does
// not hold. The base's guard is the base's: nothing is removed, nothing is unread.
func TestADraftOfAGuardTheBaseHoldsIsNotJudged(t *testing.T) {
	const path = "tools/clistart/cmd/shimgen/main.go"
	work := removalRepo(t, map[string]string{path: hasSourceSrc}, map[string]string{"x.go": "package main\n"})
	root := rootOf(t, work)
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	fns, err := funcsOf(".", path, []byte(hasSourceSrc))
	if err != nil || len(fns["hasSource"].refs) != 2 {
		t.Fatalf("refs %v, %v", fns, err)
	}
	unknown := []string{
		"6ee971196c4c006e2ce2696dd3f6caa66b813f23",
		"ff8514dd1fc05af2c05911c657b36d7b10813b1f",
		"2a3beac156391072a5a99600a2681e4ba83795e8",
		"71dd5c1c3fb2b929671e94ce47e26790dff064bb",
	}
	for i, filedUnder := range []string{"other", "feature"} {
		var es []ledgerEntry
		for _, r := range fns["hasSource"].refs {
			for _, body := range []string{r.body, "{ return true ; } ;"} {
				es = append(es,
					ledgerEntry{path, "hasSource", r.cond, body, base, base},
					ledgerEntry{path, "hasSource", r.cond, body, unknown[i], base},
					ledgerEntry{path, "hasSource", r.cond, body, unknown[i+2], unknown[i+2]})
			}
		}
		if filedUnder == "feature" {
			// the pushed branch's own entries are judged against a base it holds
			es = es[:0]
			for _, r := range fns["hasSource"].refs {
				es = append(es, ledgerEntry{path, "hasSource", r.cond, "{ return true ; } ;", unknown[i], base})
			}
		}
		if err := addToLedger(root, filedUnder, es); err != nil {
			t.Fatal(err)
		}
	}
	v := judged(t, work)
	if len(v.removed) != 0 || len(v.unread) != 0 {
		t.Errorf("removed %q unread %q", removedOf(v), v.unread)
	}
}

// The ledger's own protection: a guard the branch wrote, which the base's tree does
// not hold, is refused when a later commit removes it, however the branch is called
// by then (reviewer's M1 and M2).
func TestAGuardOfTheBranchRemovedLaterIsRefusedWhateverTheBranchIsCalled(t *testing.T) {
	for name, rename := range map[string]func(t *testing.T, work string){
		"same name":   func(*testing.T, string) {},
		"branch -m":   func(t *testing.T, work string) { gitIn(t, work, "branch", "-m", "renamed") },
		"checkout -b": func(t *testing.T, work string) { gitIn(t, work, "checkout", "-q", "-b", "other") },
		"detached":    func(t *testing.T, work string) { gitIn(t, work, "checkout", "-q", "--detach") },
		"a tag of its name": func(t *testing.T, work string) {
			gitIn(t, work, "checkout", "-q", "--detach")
			gitIn(t, work, "tag", "feature")
		},
		"case variant": func(t *testing.T, work string) {
			gitIn(t, work, "branch", "-m", "tmp")
			gitIn(t, work, "branch", "-m", "Feature")
		},
	} {
		t.Run(name, func(t *testing.T) {
			work := sweptNew(t)
			commitNew(t, work, newUnguarded)
			rename(t, work)
			v := judged(t, work)
			if got := removedOf(v); len(got) != 1 || got[0] != "n.go:New  if with == nil" {
				t.Errorf("removed %q unread %q", got, v.unread)
			}
		})
	}
}

// The same, with the entry filed by a draft: a rename after a draft sweep.
func TestAGuardSweptAsADraftAndRenamedIsStillRefusedWhenRemoved(t *testing.T) {
	work := sweptNew(t)
	gitIn(t, work, "branch", "-m", "renamed")
	commitNew(t, work, newUnguarded)
	if v := judged(t, work); len(v.removed) != 1 {
		t.Errorf("removed %q unread %q", removedOf(v), v.unread)
	}
}

// A guard the base holds, with the same condition in the ledger, is judged by the
// ordinary base-to-head diff: removing it is refused.
func TestAGuardTheBaseHoldsAndTheBranchRemovesIsRefusedByTheDiff(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	root := rootOf(t, work)
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	fns, err := funcsOf(".", "g.go", []byte(totalGuarded))
	if err != nil || len(fns["Total"].refs) != 1 {
		t.Fatalf("refs %v, %v", fns, err)
	}
	r := fns["Total"].refs[0]
	if err := addToLedger(root, "other", []ledgerEntry{{"g.go", "Total", r.cond, "{ return 0 , nil ; } ;", fakeID, base}}); err != nil {
		t.Fatal(err)
	}
	if v := judged(t, work); len(v.removed) != 1 {
		t.Errorf("removed %q unread %q", removedOf(v), v.unread)
	}
}

// What the content rule does NOT fix: a sibling branch whose commits are gone
// (deleted, gc'd) has entries that apply to every branch on the same base.
func TestAPrunedSiblingsEntriesStillApplyAndTheContentRuleDoesNotClearThem(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": newUnguarded})
	root := rootOf(t, work)
	gitIn(t, work, "checkout", "-q", "-b", "sib")
	commitNew(t, work, newGuarded)
	sweepOf(t, work, newGuarded)
	sib := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	gitIn(t, work, "checkout", "-q", "feature")
	gitIn(t, work, "branch", "-D", "sib")
	gitIn(t, work, "reflog", "expire", "--expire=now", "--all")
	gitIn(t, work, "gc", "-q", "--prune=now")
	r, err := reachOf(root, []string{sib})
	if err != nil {
		t.Fatal(err)
	}
	if r.known[sib] {
		t.Skip("git kept the pruned commit")
	}
	if v := judged(t, work); len(v.removed) != 1 {
		t.Errorf("the pruned sibling's entry was cleared: removed %q unread %q", removedOf(v), v.unread)
	}
}

// An entry of the pushed branch against a base this repository does not hold is
// unread, not silently dropped; an entry with no full object name cannot be read.
func TestAnEntryOfTheBranchThatCannotBeJudgedIsARefusal(t *testing.T) {
	for name, tc := range map[string]struct {
		commit, base, want string
	}{
		"an unknown base": {fakeID, fakeID, "is no commit of this repository"},
		"an empty base":   {fakeID, "", "cannot read the ledger entry"},
		"a short commit":  {"abc123", fakeID, "cannot read the ledger entry"},
		"an option":       {"--all", fakeID, "cannot read the ledger entry"},
		"upper case":      {strings.ToUpper(fakeID), fakeID, "cannot read the ledger entry"},
	} {
		t.Run(name, func(t *testing.T) {
			work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"h.go": "package g\n"})
			root := rootOf(t, work)
			if err := addToLedger(root, "feature", []ledgerEntry{{"g.go", "Total", "c", "b", tc.commit, tc.base}}); err != nil {
				t.Fatal(err)
			}
			if _, err := branchLedger(root); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v", err)
			}
			if v := judged(t, work); len(v.unread) != 1 {
				t.Errorf("unread %q", v.unread)
			}
		})
	}
}

func TestTheGitCallsOfALedgerAreThreeAndBounded(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"h.go": "package g\n"})
	root := rootOf(t, work)
	head := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	r, err := reachOf(root, []string{head, fakeID})
	if err != nil || !r.known[head] || !r.inHead[head] || r.known[fakeID] || r.inHead[fakeID] {
		t.Fatalf("reach %+v, %v", r, err)
	}
	real, realTimeout, realMax := gitBulk, gitBulkTimeout, maxBulkOutput
	t.Cleanup(func() { gitBulk, gitBulkTimeout, maxBulkOutput = real, realTimeout, realMax })

	calls := 0
	gitBulk = func(dir, stdin string, args ...string) ([]byte, error) { calls++; return real(dir, stdin, args...) }
	many := make([]string, 0, 50)
	for i := 0; i < 50; i++ {
		many = append(many, strings.Repeat("a", 39)+string(rune('a'+i%6)))
	}
	if _, err := reachOf(root, many); err != nil || calls != 2 {
		t.Errorf("err %v, %d calls for %d ids", err, calls, len(many))
	}

	maxBulkOutput = 1
	if _, err := gitBulk(root, "", "rev-list", "HEAD"); err == nil || !strings.Contains(err.Error(), "printed more than") {
		t.Errorf("over the bound: %v", err)
	}
	maxBulkOutput = realMax
	gitBulkTimeout = time.Nanosecond
	if _, err := real(root, "", "rev-list", "HEAD"); err == nil {
		t.Error("an overrun was an answer")
	}
	gitBulkTimeout = realTimeout
	if _, err := real(filepath.Join(root, "absent"), "", "rev-list", "HEAD"); err == nil {
		t.Error("git failing was an answer")
	}
	if _, err := real(root, "", "rev-list", "--end-of-options", "nothere"); err == nil {
		t.Error("an unknown revision was an answer")
	}

	gitBulk = func(string, string, ...string) ([]byte, error) { return []byte("a\nb\n"), nil }
	func() {
		defer func() {
			if p := recover(); p != nil {
				t.Errorf("too many answers indexed past the ids: %v", p)
			}
		}()
		if _, err := reachOf(root, []string{fakeID}); err == nil || !strings.Contains(err.Error(), "answered 2 lines") {
			t.Errorf("a miscount: %v", err)
		}
	}()
	gitBulk = func(string, string, ...string) ([]byte, error) { return []byte("a\n"), nil }
	if _, err := reachOf(root, []string{fakeID, head}); err == nil || !strings.Contains(err.Error(), "answered 1 lines") {
		t.Errorf("too few answers: %v", err)
	}
	gitBulk = func(_ string, _ string, args ...string) ([]byte, error) {
		if args[0] == "cat-file" {
			return nil, errors.New("cat-file failed")
		}
		return nil, nil
	}
	if _, err := reachOf(root, []string{fakeID}); err == nil || !strings.Contains(err.Error(), "cat-file failed") {
		t.Errorf("cat-file: %v", err)
	}
	gitBulk = func(_ string, _ string, args ...string) ([]byte, error) {
		if args[0] == "rev-list" {
			return nil, errors.New("rev-list failed")
		}
		return []byte(fakeID + " missing\n"), nil
	}
	if _, err := reachOf(root, []string{fakeID}); err == nil || !strings.Contains(err.Error(), "rev-list failed") {
		t.Errorf("rev-list: %v", err)
	}
	gitBulk = func(string, string, ...string) ([]byte, error) { return nil, errors.New("no git") }
	if _, err := branchLedger(root); err != nil {
		t.Errorf("an empty ledger needs no git: %v", err)
	}
	if err := addToLedger(root, "feature", []ledgerEntry{{"g.go", "Total", "c", "b", fakeID, fakeID}}); err != nil {
		t.Fatal(err)
	}
	if _, err := branchLedger(root); err == nil || !strings.Contains(err.Error(), "cannot be judged") {
		t.Errorf("git that cannot answer: %v", err)
	}

	// Whatever the number of entries, three calls.
	gitBulk = func(dir, stdin string, args ...string) ([]byte, error) { calls++; return real(dir, stdin, args...) }
	work = removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"h.go": "package g\n"})
	root = rootOf(t, work)
	head = strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	var es []ledgerEntry
	for i := 0; i < 20; i++ {
		es = append(es, ledgerEntry{"g.go", "Total", "c" + strings.Repeat("x", i), "b", head, base})
	}
	if err := addToLedger(root, "other", es); err != nil {
		t.Fatal(err)
	}
	calls = 0
	if _, err := branchLedger(root); err != nil || calls != 3 {
		t.Errorf("err %v, %d calls for %d entries", err, calls, len(es))
	}
}
