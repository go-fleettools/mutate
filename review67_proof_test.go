package main

// Regression tests for the adversarial review of PR #67 (restore guard).
// Each one was a failing proof at 216b55c and asserts the accepted behaviour.

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/go-fleettools/mutate/internal/atomicwrite"
)

// Review item 1: the original saved beside a private (0600) file must not be
// wider than the file. At 216b55c it was 0644, which leaked the full contents.
func TestReview67SavedOriginalOfAPrivateFileStaysPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits")
	}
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
	if err := m.restore(); !errors.Is(err, errChangedUnderneath) {
		t.Fatalf("restore = %v, want errChangedUnderneath", err)
	}
	fi, err := os.Stat(path + atomicwrite.OrigSuffix)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got&^0o600 != 0 {
		t.Errorf("saved original has mode %o, wider than the source's 0600", got)
	}
}

// Review item 2: the main goroutine's restore is refused, then the signal
// handler takes the lock. It must exit 4, not 130 ("interrupted, file back").
func TestReview67SignalAfterARefusedRestoreStillExits4(t *testing.T) {
	path := filepath.Join(t.TempDir(), "g.go")
	if err := os.WriteFile(path, []byte("keep me\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := newMutation(path, "keep", "drop", "", &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.apply(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("their edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.restore(); err == nil {
		t.Fatal("the main restore was not refused")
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

// Review item 3, accepted behaviour: an edit made ON TOP of the mutant (a
// formatter, an editor that reloaded) is left alone, so the file still carries
// the mutation. Writing the original back would erase the edit, which is what
// this PR exists to stop. What is required is that the refusal SAYS the file
// may still hold the mutation, and that the original is kept beside it.
func TestReview67AnEditOnTopOfTheMutantIsLeftAndSaidToMayHoldIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "g.go")
	if err := os.WriteFile(path, []byte("keep me\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var errb bytes.Buffer
	m, err := newMutation(path, "keep", "drop", "", &errb)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.apply(); err != nil {
		t.Fatal(err)
	}
	cur, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	edited := append(cur, "// their line\n"...)
	if err := os.WriteFile(path, edited, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.restore(); !errors.Is(err, errChangedUnderneath) {
		t.Fatalf("restore = %v, want errChangedUnderneath", err)
	}
	if b, _ := os.ReadFile(path); !bytes.Equal(b, edited) {
		t.Errorf("the file holds %q: their edit was not left as they made it", b)
	}
	if b, _ := os.ReadFile(path + atomicwrite.OrigSuffix); string(b) != "keep me\n" {
		t.Errorf("the original beside it holds %q", b)
	}
	if !strings.Contains(errb.String(), "MAY STILL HOLD THE MUTATION") {
		t.Errorf("the refusal does not say the file may still hold the mutation: %q", errb.String())
	}
}
