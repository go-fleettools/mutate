package main

import (
	"errors"
	"strings"
	"testing"
)

// The replay of go-filesystems-apfs (2026-12-04), case 1: a guard new on the branch,
// swept as a draft whose body is not the one committed. HEAD holds the guard with
// the same condition and another body: nothing is removed.
func TestADraftBodyOfAGuardHeadStillHoldsIsNotARemoval(t *testing.T) {
	committedBody := strings.Replace(newGuarded, "return -1", "return 0", 1)
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": committedBody})
	sweepOf(t, work, newGuarded) // the draft's body is `return -1`
	if v := judged(t, work); len(v.removed) != 0 || len(v.unread) != 0 {
		t.Errorf("removed %q unread %q", removedOf(v), v.unread)
	}
	// The control: the guard, held by the swept commit, is later removed.
	commitNew(t, work, newUnguarded)
	if v := judged(t, work); len(v.removed) != 1 {
		t.Errorf("a removed guard escaped: removed %q unread %q", removedOf(v), v.unread)
	}
}

// Case 2: a draft guard that no commit held at the swept commit, committed later
// with another condition. The draft is no refusal of the branch's history.
func TestADraftNoCommitHeldIsNotARefusalOfTheBranch(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": newUnguarded})
	sweepOf(t, work, newGuarded)
	commitNew(t, work, strings.Replace(newGuarded, "with == nil", "with == nil && false", 1))
	if v := judged(t, work); len(v.removed) != 0 || len(v.unread) != 0 {
		t.Errorf("removed %q unread %q", removedOf(v), v.unread)
	}
}

// A ledger entry is kept or dropped by what its own commit holds.
func TestCommittedKeepsWhatItCannotAskAbout(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": newGuarded, "bad.go": "not go at all"})
	root := rootOf(t, work)
	head := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	known := map[string]bool{head: true}
	e := func(file, fn, cond, commit string) ledgerEntry {
		return ledgerEntry{File: file, Fn: fn, Cond: cond, Body: "b", Commit: commit, Base: head}
	}
	in := map[string][]ledgerEntry{
		"n.go":    {e("n.go", "New", "with == nil", head), e("n.go", "New", "other", head), e("n.go", "Gone", "with == nil", head)},
		"zz.go":   {e("zz.go", "F", "c", head)},            // no such file at the commit
		"bad.go":  {e("bad.go", "F", "c", head)},           // does not parse
		"u.go":    {e("u.go", "F", "c", fakeID)},           // a commit this repository lacks
		"a\nb.go": {e("a\nb.go", "F", "c", head)},          // cannot be asked line by line
		"dup.go":  {e("n.go", "New", "with == nil", head)}, // the same question twice
	}
	got, err := committed(root, in, known)
	if err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]int{"n.go": 1, "zz.go": 0, "bad.go": 1, "u.go": 1, "a\nb.go": 1, "dup.go": 1} {
		if len(got[file]) != want {
			t.Errorf("%q: kept %d, want %d (%v)", file, len(got[file]), want, got[file])
		}
	}
	if got["n.go"][0].Cond != "with == nil" || got["n.go"][0].Fn != "New" {
		t.Errorf("kept the wrong entry: %v", got["n.go"])
	}
	// Nothing to ask: no git call.
	real := gitBulk
	t.Cleanup(func() { gitBulk = real })
	gitBulk = func(string, string, ...string) ([]byte, error) { t.Error("git was asked"); return nil, nil }
	if got, err := committed(root, map[string][]ledgerEntry{"u.go": {e("u.go", "F", "c", fakeID)}}, known); err != nil || len(got["u.go"]) != 1 {
		t.Errorf("%v, %v", got, err)
	}
}

func TestCommittedRefusesAnAnswerItCannotRead(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": newGuarded})
	root := rootOf(t, work)
	head := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	in := map[string][]ledgerEntry{"n.go": {{File: "n.go", Fn: "New", Cond: "c", Commit: head, Base: head}}}
	real := gitBulk
	t.Cleanup(func() { gitBulk = real })
	for name, tc := range map[string]struct {
		answer []byte
		err    error
		want   string
	}{
		"git failing":     {nil, errors.New("cat-file failed"), "cat-file failed"},
		"no answer":       {[]byte(""), nil, "fewer lines"},
		"not a blob":      {[]byte("x tree 3\nabc\n"), nil, "unreadable answer"},
		"no size":         {[]byte("x blob\nabc\n"), nil, "unreadable answer"},
		"a size too long": {[]byte("x blob 99\nabc\n"), nil, "unreadable answer"},
		"a size of sign":  {[]byte("x blob -1\nabc\n"), nil, "unreadable answer"},
	} {
		t.Run(name, func(t *testing.T) {
			gitBulk = func(string, string, ...string) ([]byte, error) { return tc.answer, tc.err }
			if _, err := committed(root, in, map[string]bool{head: true}); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v", err)
			}
		})
	}
	// And branchLedger names the ledger when it fails.
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	if err := addToLedger(root, "other", []ledgerEntry{{"n.go", "New", "with == nil", "b", head, base}}); err != nil {
		t.Fatal(err)
	}
	gitBulk = func(dir, stdin string, args ...string) ([]byte, error) {
		if args[0] == "cat-file" && args[1] == "--batch" {
			return nil, errors.New("batch failed")
		}
		return real(dir, stdin, args...)
	}
	if _, err := branchLedger(root); err == nil || !strings.Contains(err.Error(), "cannot be judged") || !strings.Contains(err.Error(), "batch failed") {
		t.Errorf("err = %v", err)
	}
	gitBulk = real
	got, err := branchLedger(root)
	if err != nil || len(got["n.go"]) != 1 {
		t.Errorf("%v, %v", got, err)
	}
}
