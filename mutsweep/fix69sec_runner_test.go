package main

import "testing"

// A runner that answers every question as a success would resolve the unparsable
// marker to a pushed tip. The guard on unparsableRefs must refuse before any
// runner is asked, whatever the runner would say: os/exec refusing a NUL argument
// is a backstop this guard must not lean on.
func TestPushedTipsOfUnparsableRefsNeverAsksTheRunner(t *testing.T) {
	old := gitOut
	t.Cleanup(func() { gitOut = old })
	asked := 0
	gitOut = func(dir string, args ...string) ([]byte, error) {
		asked++
		return []byte("0123456789abcdef0123456789abcdef01234567\n"), nil
	}
	got := pushedTips(t.TempDir(), unparsableRefs)
	if got == nil || len(got) != 0 {
		t.Fatalf("pushedTips(unparsableRefs) = %#v, want an empty non-nil list", got)
	}
	if asked != 0 {
		t.Fatalf("the runner was asked %d times for an unparsable command, want 0", asked)
	}
}
