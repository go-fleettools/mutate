package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// newMutation records the file's mode BEFORE it reads it, so a path that cannot
// be stat'ed is refused at the stat, and the error says so. Without the check
// the later read fails too, with an "open" error: the same refusal by another
// operation, which only the operation named in the error tells apart.
func TestNewMutationRefusesAnUnstatablePathAtTheStat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "absent.go")
	// The stat's operation name is the platform's: "stat" on Unix,
	// "GetFileAttributesEx" on Windows. Ask os.Stat for it on the same path.
	_, statErr := os.Stat(path)
	var want *fs.PathError
	if !errors.As(statErr, &want) {
		t.Fatalf("os.Stat of an absent path: got %v, want a *fs.PathError", statErr)
	}
	_, err := newMutation(path, "a", "b", "", nil)
	var pe *fs.PathError
	if !errors.As(err, &pe) {
		t.Fatalf("got %v, want a *fs.PathError", err)
	}
	if pe.Op != want.Op {
		t.Errorf("refused by %q, want the stat that records the mode (%q)", pe.Op, want.Op)
	}
	if _, openErr := os.Open(path); openErr != nil {
		var oe *fs.PathError
		if errors.As(openErr, &oe) && oe.Op == want.Op {
			t.Fatalf("open and stat share the name %q here: the test cannot tell them apart", want.Op)
		}
	}
}
