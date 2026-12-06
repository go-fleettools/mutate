package main

// Tests for the refusals the sweep of recover.go found held by no assertion.
// None of them stops a panic.

import (
	"errors"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// load refuses a file by the size its listing gives, before it opens it. On
// disk the read checks the size again, so only a source whose read does not
// can show that the listing's bound is there.
func TestR7LoadRefusesByTheSizeOfTheListing(t *testing.T) {
	opened := 0
	src := scanSource{
		list: func(string) ([]goEntry, error) {
			return []goEntry{{name: "big.go", regular: true, size: maxGoFileSize + 1}}, nil
		},
		read: func(string) ([]byte, error) {
			opened++
			return []byte("package x\n"), nil
		},
	}
	pd, err := newScanner(src).load("d")
	if err == nil || !strings.Contains(err.Error(), "more than the") {
		t.Errorf("a file listed over the size bound was accepted: %v", err)
	}
	if opened != 0 {
		t.Errorf("a file listed over the size bound was opened %d time(s)", opened)
	}
	if pd == nil || len(pd.raw) != 0 {
		t.Errorf("load = %+v, want the directory with no file read", pd)
	}
}

// load returns the directory with its error, and does not keep it: the next
// load of the same directory reads again.
func TestR7LoadReturnsTheDirectoryWithItsError(t *testing.T) {
	boom := errors.New("listing refused")
	lists := 0
	src := scanSource{
		list: func(string) ([]goEntry, error) {
			lists++
			return nil, boom
		},
	}
	s := newScanner(src)
	for i := 1; i <= 2; i++ {
		pd, err := s.load("d")
		if !errors.Is(err, boom) {
			t.Errorf("load %d: err = %v, want the listing's error", i, err)
		}
		if pd == nil || pd.dir != "d" {
			t.Errorf("load %d = %+v, want the directory \"d\"", i, pd)
		}
		if lists != i {
			t.Errorf("load %d listed %d time(s): a directory that failed was kept", i, lists)
		}
	}
}

// The scan of a directory whose listing fails refuses with that error, and
// not with one met later.
func TestR7AListingErrorRefusesTheScan(t *testing.T) {
	boom := errors.New("listing refused")
	src := scanSource{
		list: func(string) ([]goEntry, error) { return nil, boom },
		read: func(string) ([]byte, error) { return nil, errors.New("read after a listing that failed") },
	}
	if calls, stray, err := newScanner(src).recovers("d", nil); !errors.Is(err, boom) {
		t.Errorf("recovers = %v, %v, %v, want the listing's error", calls, stray, err)
	}
}

// The bindings of a declaration are computed once: the second question gets
// the map of the first.
func TestR7BindingsAreComputedOnce(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "x.go", "package x\n\nfunc f() {\n\ta := 1\n\t_ = a\n}\n", 0)
	if err != nil {
		t.Fatal(err)
	}
	top := f.Decls[0]
	s := newScanner(diskSource)
	first := s.bindings(top)
	if len(first["a"]) != 1 {
		t.Fatalf("bindings = %v, want one value bound to a", first)
	}
	first["probe"] = nil
	if _, held := s.bindings(top)["probe"]; !held {
		t.Errorf("the declaration was walked a second time")
	}
}
