package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A sibling that is a link is not read, whatever its target holds: the directory is
// untrusted, and a link leads out of it. The control is the same content as a file.
func TestASiblingThatIsALinkIsNotRead(t *testing.T) {
	const src = "package g\n\nfunc F(n int) Kind {\n\tswitch {\n\tcase n < 0:\n\t\treturn Small\n\tdefault:\n\t\treturn Unknown\n\t}\n}\n"
	if g := defaultOf(t, src, map[string]string{"k.go": kindSibling}); !strings.HasSuffix(g.altTo, "return 1") {
		t.Fatalf("control: mutation %q, want `return 1`", g.altTo)
	}
	target := filepath.Join(t.TempDir(), "kind.txt")
	if err := os.WriteFile(target, []byte(kindSibling), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Symlink(target, filepath.Join(dir, "k.go")); err != nil {
		t.Skipf("no links here: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "g.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	gs, err := guardsIn(dir, "g.go", []byte(src), false)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range gs {
		if g.dflt && strings.HasSuffix(g.altTo, "return 1") {
			t.Errorf("mutation %q from a sibling that is a link", g.altTo)
		}
	}
}

// What is read of a sibling is its content, bounded as it is read: the same bytes
// as the file holds, and none past the bound.
func TestReadSiblingReturnsTheContentOfARegularFileWithinTheBound(t *testing.T) {
	dir := t.TempDir()
	at := func(name string, n int) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(strings.Repeat("x", n)), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if got := readSibling(at("exact.go", siblingBytes)); len(got) != siblingBytes {
		t.Errorf("a file of exactly %d bytes read as %d bytes", siblingBytes, len(got))
	}
	if got := readSibling(at("over.go", siblingBytes+1)); got != nil {
		t.Errorf("a file of %d bytes read as %d bytes", siblingBytes+1, len(got))
	}
	if got := readSibling(filepath.Join(dir, "missing.go")); got != nil {
		t.Errorf("a file that is not there read as %d bytes", len(got))
	}
}

// The package is read and checked once for a file, however many clauses ask what the
// checker says: three clauses that refuse, one run.
func TestThePackageIsReadOnceForAFileWhateverItsClauses(t *testing.T) {
	const src = "package g\n\nfunc F(n int) Kind {\n\tswitch n {\n\tcase 1:\n\t\treturn Small\n\tcase 2:\n\t\treturn Small\n\tdefault:\n\t\treturn Unknown\n\t}\n}\n"
	dir := t.TempDir()
	for name, text := range map[string]string{"k.go": kindSibling, "g.go": src} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	before := pkgInfoRuns.Load()
	gs, err := guardsIn(dir, "g.go", []byte(src), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(gs) < 3 {
		t.Fatalf("%d guards, want one for each of the three clauses", len(gs))
	}
	if runs := pkgInfoRuns.Load() - before; runs != 1 {
		t.Errorf("the package was read and checked %d times for %d guards, want once", runs, len(gs))
	}
}
