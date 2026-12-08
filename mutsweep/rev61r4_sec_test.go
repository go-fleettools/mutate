package main

// Security review of #61, round 4, head a1de922.

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// sweepWith sweeps the one-guard module in dir with the given command and
// returns the verdict of its only mutant and the whole log.
func sweepWith(t *testing.T, dir string, on bool, cmd []string) (string, string) {
	t.Helper()
	return sweepWithin(t, dir, on, cmd, 3*time.Minute)
}

// CONFIRMATION of the round-3 fix, the half no test of the PR holds: a mutant
// that HANGS the selected tests is run again with the full command, and says so.
// It takes twice the timeout: once for the selection, once for the full command.
func TestRev61r4AHangAmongSelectedTestsIsConfirmed(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	write(t, dir, "x.go", "package x\n\nfunc Clamp(n int) int {\n\tfor {\n\t\tif n > 10 {\n\t\t\treturn 10\n\t\t}\n\t\tn++\n\t}\n}\n")
	write(t, dir, "x_test.go", "package x\n\nimport \"testing\"\n\nfunc TestTouch(t *testing.T) { _ = Clamp(50) }\n")
	on, log := sweepWithin(t, dir, true, []string{"go", "test", "./..."}, 20*time.Second)
	if on != "HUNG" || !strings.Contains(log, "1 test(s) selected, not caught by them: full command") {
		t.Errorf("verdict %q\n%s", on, log)
	}
}

func sweepWithin(t *testing.T, dir string, on bool, cmd []string, timeout time.Duration) (string, string) {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	cfg := config{dir: dir, runIn: dir, timeout: timeout, mutate: buildMutate(t), coverSelect: on}
	gs, _, err := collect(cfg)
	if err != nil || len(gs) != 1 {
		t.Fatalf("guards %v, err %v", gs, err)
	}
	var out, errOut bytes.Buffer
	sweep(cfg, gs, cmd, &out, &errOut)
	log := out.String() + errOut.String()
	if on && strings.Contains(log, "UNAVAILABLE") {
		t.Fatalf("the selection fell back, so this measures nothing:\n%s", log)
	}
	for _, l := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(l, "[1/1] ") {
			return strings.TrimSpace(l[len("[1/1] "):][:12]), log
		}
	}
	t.Fatalf("no mutant line:\n%s", log)
	return "", ""
}

// FINDING 1. parseGoTest files EVERY word that is not a flag as a package. The
// go command does not: once a flag has followed the package list, the next
// such word and everything after it are arguments of the TEST BINARY
// (cmd/go/internal/test/testflag.go, "must be a positional argument, and so
// must everything after it"). So `go test . -v ./k` tests the package `.` and
// hands "./k" to its binary, while the command the selection rebuilds,
// `go test -v -failfast -run ... . ./k`, also tests ./k: a package the baseline
// and the full command NEVER ran. A test of ./k that kills the mutant makes it
// "caught"; the command the sweep was given lets it SURVIVE.
func TestRev61r4AWordAfterAFlagIsNotAPackage(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	write(t, dir, "x.go", "package x\n\nfunc Clamp(n int) int {\n\tif n > 10 {\n\t\treturn 10\n\t}\n\treturn n\n}\n")
	write(t, dir, "x_test.go", "package x\n\nimport \"testing\"\n\nfunc TestTouch(t *testing.T) { _ = Clamp(50) }\n")
	if err := os.Mkdir(filepath.Join(dir, "k"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "k"), "k_test.go", "package k\n\nimport (\n\t\"testing\"\n\n\t\"x\"\n)\n\nfunc TestKill(t *testing.T) {\n\tif x.Clamp(50) != 10 {\n\t\tt.Fatal(\"Clamp\")\n\t}\n}\n")
	cmd := []string{"go", "test", ".", "-v", "./k"}
	off, logOff := sweepWith(t, dir, false, cmd)
	if off != "SURVIVED" {
		t.Fatalf("control: the full command must let it survive, it says %q\n%s", off, logOff)
	}
	on, logOn := sweepWith(t, dir, true, cmd)
	if on != off {
		t.Errorf("the full command says %q, -cover-select says %q\n%s", off, on, logOn)
	}
}

// The same word, read by the parser alone.
func TestRev61r4ParseGoTestRefusesAPositionalArgument(t *testing.T) {
	tc, why := parseGoTest([]string{"go", "test", ".", "-v", "./k"})
	if why == "" {
		t.Errorf("`go test . -v ./k` was taken apart as packages %q: ./k is an argument of the test binary, not a package", tc.pkgs)
	}
}

// FINDING 2. What a collection run prints and the profile it leaves are held
// to 32 MiB, but each is then split into lines: one 16-byte string header per
// line, so input made of newlines costs about 17 times its size (some 550 MiB
// for an input at the bound). The bound on the input is not a bound on the
// memory.
func TestRev61r4ParsingABoundedInputIsBoundedInMemory(t *testing.T) {
	const n = 4 << 20
	alloc := func(f func()) uint64 {
		var a, b runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&a)
		f()
		runtime.ReadMemStats(&b)
		return b.TotalAlloc - a.TotalAlloc
	}
	newlines := bytes.Repeat([]byte("\n"), n)
	profile := append([]byte("mode: set\n"), newlines...)
	for name, f := range map[string]func(){
		"parseProfile": func() { _, _ = parseProfile(profile) },
		"skippedTest":  func() { _ = skippedTest(newlines) },
		"listedTests":  func() { _ = listedTests(newlines) },
	} {
		if got := alloc(f); got > 4*n {
			t.Errorf("%s allocated %d MiB for %d MiB of input: more than 4 times it", name, got>>20, n>>20)
		}
	}
}
