package main

import (
	"reflect"
	"strings"
	"testing"
)

// A directory (or a submodule) named like a Go file is a tree entry, not a blob:
// the package read skips it, where reading it as a file would be a refusal of an
// honest push ("object ... tree"), and the refusals the push removes are still found.
func TestADirectoryNamedLikeAGoFileIsNotReadAsASourceFile(t *testing.T) {
	work := removalRepo(t,
		map[string]string{"a.go": guarded(1, true), "x.go/inner.go": guarded(2, true)},
		map[string]string{"a.go": guarded(1, false)})
	v := judged(t, work)
	if len(v.failed) != 0 {
		t.Fatalf("failed = %v, want a directory x.go skipped, not refused", v.failed)
	}
	if got := len(v.removed); got != 1 {
		t.Fatalf("%d refusals removed, want the 1 the push drops: %v", got, removedOf(v))
	}
}

// names lists a ref's entries repo-relative, NUL-separated so a name with white
// space is read whole, for the root and for a subdirectory; a ref git does not know
// is git's error, returned.
func TestNamesOfARefReadsWholeNames(t *testing.T) {
	work := removalRepo(t,
		map[string]string{"a.go": guarded(1, true), "with space.go": guarded(2, true), "sub/b.go": guarded(3, true)},
		map[string]string{"c.go": guarded(4, true)})
	s := source{root: work, ref: "main"}
	got, err := s.names(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"a.go", "with space.go", "sub", "go.mod"} {
		found := false
		for _, n := range got {
			found = found || n == want
		}
		if !found {
			t.Errorf("names(.) = %q, want %q among them", got, want)
		}
	}
	for _, n := range got {
		if n == "c.go" {
			t.Errorf("names(.) at main lists c.go, which only the feature branch holds: %q", got)
		}
	}
	sub, err := s.names("sub")
	if err != nil || !reflect.DeepEqual(sub, []string{"sub/b.go"}) {
		t.Errorf("names(sub) = %q, %v, want [sub/b.go]", sub, err)
	}
	if got, err := (source{root: work, ref: "no-such-ref"}).names("."); err == nil || len(got) != 0 {
		t.Errorf("names of an unknown ref = %q, %v, want git's error", got, err)
	} else if !strings.Contains(err.Error(), "ls-tree") && !strings.Contains(err.Error(), "exit status") {
		t.Errorf("error = %v, want git's own failure", err)
	}
}
