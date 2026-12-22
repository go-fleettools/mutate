//go:build !unix

package main

import "os"

// openSibling is the open of path where there is no flag that refuses a link: a
// Lstat first, then the open. RESIDUAL WINDOW, stated and not closed here: a name
// that is replaced by a link between the two is followed. What is opened is still
// checked as a regular file on the handle and read within the bound by the caller, so
// the window costs a read of at most the bound from a file that is not a sibling,
// never an unbounded one (#91 N5).
func openSibling(path string) (*os.File, error) {
	if li, err := os.Lstat(path); err != nil {
		return nil, err
	} else if !li.Mode().IsRegular() {
		return nil, os.ErrInvalid
	}
	return os.Open(path)
}
