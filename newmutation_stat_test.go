package main

import (
	"errors"
	"io/fs"
	"path/filepath"
	"testing"
)

// newMutation records the file's mode BEFORE it reads it, so a path that cannot
// be stat'ed is refused at the stat, and the error says so. Without the check
// the later read fails too, with an "open" error: the same refusal by another
// operation, which only the operation named in the error tells apart.
func TestNewMutationRefusesAnUnstatablePathAtTheStat(t *testing.T) {
	_, err := newMutation(filepath.Join(t.TempDir(), "absent.go"), "a", "b", "", nil)
	var pe *fs.PathError
	if !errors.As(err, &pe) {
		t.Fatalf("got %v, want a *fs.PathError", err)
	}
	if pe.Op != "stat" {
		t.Errorf("refused by %q, want the stat that records the mode", pe.Op)
	}
}
