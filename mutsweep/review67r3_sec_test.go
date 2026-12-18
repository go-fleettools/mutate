//go:build unix

package main

// Security review, round 3, of PR #67 at 8e3dd34304b0d02fb82c4693a6241e40977af217.
//
// R3-F2: ensureRestored is the restore of last resort (mutate was killed). When
// the file can no longer be read for a reason other than "too long" or "not a
// regular file" -- another writer removed it (git stash -u, git clean, a branch
// switch) or made it unreadable -- it answers RESTORE IMPOSSIBLE and saves
// NOTHING: the original lives only in the memory of a sweep that then stops.
// mutate's own restore keeps the original beside the file for every read error
// (main.go restoreLocked -> keepApart); the sweep does so for two of them only.
//
// Both tests FAIL at the head above.

import (
	"os"
	"path/filepath"
	"testing"
)

func r3OriginalIsKept(t *testing.T, path string, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("control: the restore was not refused")
	}
	got, rerr := os.ReadFile(path + ".mutsweep-orig")
	if rerr != nil {
		t.Fatalf("the original was saved nowhere (%v); ensureRestored said: %v", rerr, err)
	}
	if string(got) != "original\n" {
		t.Fatalf("the copy holds %q", got)
	}
}

func TestR3SecEnsureRestoredKeepsTheOriginalOfAFileThatWasRemoved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.go") // never created: removed by the other writer
	err := ensureRestored(path, []byte("original\n"), []byte("mutant\n"), 0o600, nil)
	r3OriginalIsKept(t, path, err)
}

func TestR3SecEnsureRestoredKeepsTheOriginalOfAFileMadeUnreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a 0000 file")
	}
	path := filepath.Join(t.TempDir(), "p.go")
	if err := os.WriteFile(path, []byte("theirs\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	err := ensureRestored(path, []byte("original\n"), []byte("mutant\n"), 0o600, nil)
	r3OriginalIsKept(t, path, err)
}
