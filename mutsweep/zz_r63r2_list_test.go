package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Review r63r2 (opus). measure() reads the WHOLE output of `-test.list`
// (triage.go:236-244) through runIt -> runBounded, which now keeps only the first
// and last outputKeep bytes (sweep.go cappedBuffer). A package whose test names
// exceed 2*outputKeep loses the middle of its list silently, and the two names
// cut at the boundaries become bogus names that match no test (a run of
// "^<half a name>$" passes with zero cost). Every name must survive.
func TestR63r2TheTestListIsNotTruncated(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a test binary")
	}
	dir := t.TempDir()
	const n = 4000
	var src strings.Builder
	src.WriteString("package big\n\nimport \"testing\"\n\n")
	want := map[string]bool{}
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("TestAGeneratedTestWithALongNameNumber%05d", i)
		want[name] = true
		fmt.Fprintf(&src, "func %s(t *testing.T) {}\n", name)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module big\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "big_test.go"), []byte(src.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	bin := filepath.Join(dir, "big.test")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if out, err := runIt(ctx, dir, "go", "test", "-c", "-o", bin, "."); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	out, err := runIt(ctx, dir, bin, "-test.list", "^(Test|Example|Fuzz)")
	if err != nil {
		t.Fatal(err)
	}
	got := 0
	var bogus []string
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l == "" || strings.ContainsAny(l, " \t") {
			continue
		}
		if want[l] {
			got++
		} else {
			bogus = append(bogus, l)
		}
	}
	if got != n || len(bogus) > 0 {
		t.Errorf("-test.list read %d of %d names (%d bytes of output), bogus names %q", got, n, len(out), bogus)
	}
}
