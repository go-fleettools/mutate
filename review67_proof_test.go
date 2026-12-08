package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/go-fleettools/mutate/internal/atomicwrite"
)

// F1: a private (0600) source file's original is saved beside it world-readable
// (0644): stage() stats the SIDE path (absent) and chmods to permIfNew, which
// also bypasses the umask.
func TestReview67SavedOriginalOfAPrivateFileIsWorldReadable(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secret.go")
	if err := os.WriteFile(path, []byte("keep me\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := newMutation(path, "keep", "drop", "", &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.apply(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("their edit\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = m.restore()
	fi, err := os.Stat(path + atomicwrite.OrigSuffix)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0o600 {
		t.Errorf("saved original has mode %o, the source was 0600", got)
	}
}

// F2: the main goroutine's restore is refused (exit 4 intended), then the
// signal handler takes the lock, sees applied==false, gets nil, exits 130.
// This is the ordering when a group SIGTERM/^C lands while the command ends.
func TestReview67SignalAfterARefusedRestoreHidesExit4(t *testing.T) {
	path := filepath.Join(t.TempDir(), "g.go")
	if err := os.WriteFile(path, []byte("keep me\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, _ := newMutation(path, "keep", "drop", "", &bytes.Buffer{})
	if err := m.apply(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("their edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.restore(); err == nil {
		t.Fatal("main restore was not refused")
	}
	got := -1
	old := osExit
	t.Cleanup(func() { osExit = old })
	osExit = func(c int) { got = c }
	sig := make(chan os.Signal, 1)
	sig <- syscall.SIGTERM
	stopOn(sig, m)
	if got != exitRestore {
		t.Errorf("exit %d after a refused restore, want %d", got, exitRestore)
	}
}

// F3: an edit made ON TOP of the mutant (formatter, editor that reloaded) leaves
// the deliberate defect in the tree, contrary to main.go:394-395 ("the mutation
// is gone with their edit").
func TestReview67AnEditOnTopOfTheMutantKeepsTheDefect(t *testing.T) {
	path := filepath.Join(t.TempDir(), "g.go")
	if err := os.WriteFile(path, []byte("keep me\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, _ := newMutation(path, "keep", "drop", "", &bytes.Buffer{})
	if err := m.apply(); err != nil {
		t.Fatal(err)
	}
	cur, _ := os.ReadFile(path)
	if err := os.WriteFile(path, append(cur, "// their line\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = m.restore()
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "drop") {
		t.Errorf("file still holds the mutant: %q", b)
	}
}
