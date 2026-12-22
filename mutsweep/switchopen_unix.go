//go:build unix

package main

import (
	"os"
	"syscall"
)

// openSibling opens path for reading without following a symlink and without
// waiting on a pipe: O_NOFOLLOW refuses a link at the last element (ELOOP), O_NONBLOCK
// returns from the open of a FIFO that has no writer instead of hanging on it. The
// kind of what was opened is read from the handle by the caller, so no change between
// a look at the name and the open can swap a different file in (#91 N5).
func openSibling(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}
