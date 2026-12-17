//go:build unix

package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// A lock call that fails for a reason other than "held" returns that error: a closed
// descriptor is refused with EBADF, which is neither "taken" nor a lock had.
func TestTryLockReturnsAnErrorThatIsNotAHeldLock(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "l"))
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	got, err := tryLock(f)
	if got {
		t.Error("a lock was had on a closed file")
	}
	if err != syscall.EBADF {
		t.Errorf("error %v, want EBADF", err)
	}
}
