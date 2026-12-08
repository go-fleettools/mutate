//go:build unix

package atomicwrite

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
)

// A FIFO is refused without being opened, so it cannot block the reader.
func TestReadBoundedDoesNotBlockOnAFIFO(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "f")
	if err := syscall.Mkfifo(fifo, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadBounded(fifo, 3); !errors.Is(err, ErrNotRegular) {
		t.Errorf("fifo = %v, want ErrNotRegular (and no block)", err)
	}
}
