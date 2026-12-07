package main

import (
	"fmt"
	"strings"
	"testing"
)

// The bulk read of the dropped commits (drops), asked directly: what a sweep of
// it found held by nothing, or by a crash alone.

// dzTrees is a read of one commit of a repository and of a file it does not hold,
// so that the bulk read is the only git process drops starts.
func dzTrees(t *testing.T) (tr *trees, rev string) {
	t.Helper()
	work := ciRepo(t)
	rev = strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	return &trees{root: work, files: []string{"absent-from-every-commit.go"}, parsed: map[string]state{}}, rev
}

// ⛔ The bulk read is a git process and counts as one: at the bound it is started,
// over it the read is refused and git is NOT started.
func TestTheBulkReadOfDroppedCommitsCountsAgainstTheWork(t *testing.T) {
	tr, rev := dzTrees(t)
	started := 0
	withFed(t, func(in string, real []byte) ([]byte, error) {
		started++
		return real, nil
	})
	t.Cleanup(func(old int) func() { return func() { maxWork = old } }(maxWork))
	maxWork = 5

	tr.work = maxWork - 1
	sts, err := tr.drops([]string{rev})
	if err != nil || len(sts) != 1 || started != 1 || tr.work != maxWork {
		t.Fatalf("at the bound: %d states, error %v, git started %d times, work %d; want 1, nil, 1, %d", len(sts), err, started, tr.work, maxWork)
	}

	sts, err = tr.drops([]string{rev})
	want := fmt.Sprintf("its commits and files take over %d git reads", maxWork)
	if err == nil || err.Error() != want || sts != nil {
		t.Errorf("over the bound: %d states, error %v; want none and %q", len(sts), err, want)
	}
	if started != 1 {
		t.Errorf("over the bound git was started: %d bulk reads, want 1", started)
	}
}

// ⛔ Where a dropped commit started is asked of git ONCE: every guard lost in the
// same line of dropped commits asks again, and a second process for each would
// make the cost of a read grow with the ledger, up to UNREAD.
func TestTheStartOfADroppedCommitIsAskedOnce(t *testing.T) {
	tr, rev := dzTrees(t)
	tr.tip, tr.from = rev, map[string]string{}
	for i := range 3 {
		from, err := tr.start(rev, rev)
		if err != nil || from != rev {
			t.Fatalf("ask %d: start %q, error %v; want %q", i, from, err, rev)
		}
	}
	if tr.work != 1 {
		t.Errorf("asked three times, git was started %d times, want 1", tr.work)
	}
}

// ⛔ An answer that does not hold one line per lookup is not read by position:
// one line more or one line less is an error, never states built from rows that
// belong to another question.
func TestABulkAnswerOfAnotherLengthIsRefused(t *testing.T) {
	tr, rev := dzTrees(t)
	answer := func(real []byte) []byte { return real }
	withFed(t, func(in string, real []byte) ([]byte, error) { return answer(real), nil })

	if sts, err := tr.drops([]string{rev}); err != nil || len(sts) != 1 {
		t.Fatalf("control: %d states, error %v", len(sts), err)
	}

	answer = func(real []byte) []byte { return append(append([]byte{}, real...), "tree 0\n"...) }
	sts, err := tr.drops([]string{rev})
	if want := "git answered 3 of the 2 lookups in the dropped commits"; err == nil || err.Error() != want || sts != nil {
		t.Fatalf("one line more: %d states, error %v; want none and %q", len(sts), err, want)
	}

	answer = func(real []byte) []byte {
		first, _, _ := strings.Cut(string(real), "\n")
		return []byte(first + "\n")
	}
	sts, err = tr.drops([]string{rev})
	if want := "git answered 1 of the 2 lookups in the dropped commits"; err == nil || err.Error() != want || sts != nil {
		t.Fatalf("one line less: %d states, error %v; want none and %q", len(sts), err, want)
	}
}
