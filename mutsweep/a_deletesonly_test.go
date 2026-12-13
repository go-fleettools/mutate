package main

// ⛔ This file sorts FIRST on purpose (see a_panicassert_test.go): a guard removed
// from deletesOnly makes it index past its words and panic, and a panic in the
// hook-level tests that run before this one would end the binary and leave the
// guard "caught by PANIC". Each case here recovers and reports an assertion.

import "testing"

// TestDeletesOnlyReadsItsWordsDirectly calls deletesOnly itself: the hook
// refuses most of these lines earlier, so only a direct call sees the guards
// inside it.
func TestDeletesOnlyReadsItsWordsDirectly(t *testing.T) {
	root := t.TempDir()
	gitIn(t, root, "init", "-q")
	gitIn(t, root, "remote", "add", "origin", "https://example.invalid/o.git")
	for args, want := range map[string]bool{
		"origin --delete a":    true,
		"origin :a :b":         true,
		"--delete":             false, // no word at all
		"":                     false,
		"origin":               false, // a remote and no refspec
		"origin --delete":      false,
		":a :b":                false, // the first positional is the remote, never ":x"
		":a origin --delete":   false,
		"origin --delete $x":   false, // a word a shell may expand
		"origin --delete $x a": false,
		"origin :a $x":         false,
		"GIT_DIR=x origin :a":  false,
		"origin --delete a:b":  false,
		"origin a :b":          false,
		"origin :":             false,
	} {
		got := func() (got bool) {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("deletesOnly(%q) panicked: %v", args, r)
					got = !want
				}
			}()
			return deletesOnly(root, args)
		}()
		if got != want {
			t.Errorf("deletesOnly(%q) = %v, want %v", args, got, want)
		}
	}
}
