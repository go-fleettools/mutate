//go:build unix

package atomicwrite

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A FIFO is refused without being opened, so it cannot block the reader.
func TestReadBoundedDoesNotBlockOnAFIFO(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "f")
	if err := syscall.Mkfifo(fifo, 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := ReadBounded(fifo, 3)
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, ErrNotRegular) {
			t.Errorf("fifo = %v, want ErrNotRegular (and no block)", err)
		}
	case <-time.After(5 * time.Second):
		// Release the reader blocked in open(2) so the test ends, then fail:
		// a hang is a verdict nobody can read.
		if w, err := os.OpenFile(fifo, os.O_RDWR, 0); err == nil {
			w.Close()
		}
		t.Fatal("ReadBounded blocked on a FIFO: it opened it")
	}
}
