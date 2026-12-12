package main

import "testing"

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
