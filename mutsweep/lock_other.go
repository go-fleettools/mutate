//go:build !unix && !windows

package main

import (
	"errors"
	"os"
)

// tryLock cannot lock here: the ledger is then refused, never written unguarded.
func tryLock(*os.File) (bool, error) {
	return false, errors.New("file locks are not available on this platform")
}

func unlock(*os.File) {}
