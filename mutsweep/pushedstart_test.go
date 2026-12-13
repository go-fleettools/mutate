package main

import "testing"

// pushedFixture is a trees with no git behind it: the start of the dropped commit
// "rev" is `from`, whether `from` is behind the base is `moved` when known, and one
// remote tip holds rev with FEWER copies of the guard F/id than rev does. Whatever
// pushed asks of git is an error, so a path that reaches git is seen.
func pushedFixture(from string, ahead map[string]bool) *trees {
	guard := place{file: "f.go", fn: "F", line: 1}
	return &trees{
		root:   "/nonexistent-m71-r5",
		tip:    "tip",
		from:   map[string]string{"rev": from},
		ahead:  ahead,
		owns:   map[string]state{"rev": {"F": {"id": {guard}}}},
		tipsOK: true,
		tips:   []*remoteTip{{holds: map[string]bool{"rev": true}, loaded: true, st: state{}, unlike: map[string]bool{}}},
	}
}

// ⛔ A dropped commit with no start, or one that started from the base of today, is
// answered by nothing: an amend or a reset is the removal of THIS push, even when a
// tip pushed after it deleted the guard. Neither is ever asked of git.
func TestPushedAnswersNothingForACommitWithoutAStartOrOnTheBase(t *testing.T) {
	for _, from := range []string{"", "base"} {
		n, err := pushedFixture(from, map[string]bool{}).pushed("rev", nil, "base", "F", "id")
		if err != nil || n != 0 {
			t.Fatalf("start %q: pushed = %d, %v; want 0 and no error", from, n, err)
		}
	}
}

// ⛔ A dropped commit that started from a commit the base does not hold is answered
// by nothing either, and the same commit started from the base's history is
// excused by the tip that deleted the guard: the control that proves the fixture
// reaches the count.
func TestPushedCountsOnlyACommitThatStartedBehindTheBase(t *testing.T) {
	n, err := pushedFixture("mid", map[string]bool{"mid": false}).pushed("rev", nil, "base", "F", "id")
	if err != nil || n != 0 {
		t.Fatalf("ahead of the base: pushed = %d, %v; want 0 and no error", n, err)
	}
	n, err = pushedFixture("mid", map[string]bool{"mid": true}).pushed("rev", nil, "base", "F", "id")
	if err != nil || n != 1 {
		t.Fatalf("behind the base: pushed = %d, %v; want 1 and no error", n, err)
	}
}

// pushed asks for the start of a dropped commit itself, and a start git cannot be
// asked for (the bound on git reads is reached) is an error, never "nothing was
// pushed": the caller turns it into UNREAD. The caller asks upstream first, which
// caches the start, so only a direct call reaches this refusal.
func TestPushedRefusesWhenTheStartOfTheDroppedCommitCannotBeRead(t *testing.T) {
	t.Cleanup(func(old int) func() { return func() { maxWork = old } }(maxWork))
	maxWork = 3
	tr := &trees{root: t.TempDir(), tip: "tip", work: maxWork, from: map[string]string{}, ahead: map[string]bool{}}
	n, err := tr.pushed("dropped", nil, "base", "F", "id")
	if err == nil || n != 0 {
		t.Fatalf("pushed = %d, %v; want 0 and an error", n, err)
	}
}
