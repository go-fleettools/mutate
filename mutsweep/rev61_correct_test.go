package main

// Adversarial review of #61 (-cover-select). Each test states the contract the
// selection claims -- "an optimisation: the verdict a mutant gets is the one the
// full command would give, or a conservative NOT COVERED" -- and fails where it
// does not hold.

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// sweepVerdicts runs a real sweep of dir with coverage selection on or off and
// returns the verdict column of each mutant line.
func sweepVerdicts(t *testing.T, dir string, on bool) (string, string) {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	cfg := config{dir: dir, runIn: dir, timeout: 3 * time.Minute, mutate: buildMutate(t), coverSelect: on}
	gs, _, err := collect(cfg)
	if err != nil || len(gs) != 1 {
		t.Fatalf("guards %v, err %v", gs, err)
	}
	var out, errOut bytes.Buffer
	sweep(cfg, gs, []string{"go", "test", "./..."}, &out, &errOut)
	if on && strings.Contains(errOut.String(), "UNAVAILABLE") {
		t.Fatalf("the selection fell back, so this proves nothing:\n%s", errOut.String())
	}
	for _, l := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(l, "[1/1] ") {
			return strings.TrimSpace(l[len("[1/1] "):][:12]), out.String() + errOut.String()
		}
	}
	t.Fatalf("no mutant line:\n%s\n%s", out.String(), errOut.String())
	return "", ""
}

// A test run ALONE can execute a line that the full suite, in its real order,
// never reaches with the same state. Here TestAAdd fills a package-level slice
// first, so in the full run the empty-cache refusal is evaluated but never
// taken and its deletion SURVIVES. The collection runs TestBCount alone, on a
// cold cache, selects it, and the selected run reports the mutant CAUGHT: a
// survivor of the suite CI actually runs becomes a "held" refusal.
func TestRev61SelectionTurnsAnOrderMaskedSurvivorIntoCaught(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	write(t, dir, "x.go", `package x

import "errors"

var errEmpty = errors.New("empty")

var cache []int

func Add(v int) { cache = append(cache, v) }

func Count() (int, error) {
	if cache == nil {
		return 0, errEmpty
	}
	return len(cache), nil
}
`)
	write(t, dir, "x_test.go", `package x

import "testing"

func TestAAdd(t *testing.T) { Add(1) }

func TestBCount(t *testing.T) {
	if n, err := Count(); err == nil && n == 0 {
		t.Fatal("an empty cache must be refused")
	}
}
`)
	off, logOff := sweepVerdicts(t, dir, false)
	on, logOn := sweepVerdicts(t, dir, true)
	if off != on {
		t.Errorf("the full command says %q, -cover-select says %q: the selection changed the verdict\n--- off\n%s\n--- on\n%s",
			off, on, logOff, logOn)
	}
}

// A test that skips itself under coverage (the usual guard of an ALLOCATION
// test, the very kind #59 names: TestKeepLargestDropsWithoutAllocating) leaves
// no coverage, so the line it alone holds reads NOT COVERED -- "no test
// executes the line" -- and is filed SURVIVED, while the full command CATCHES
// the mutant. Nothing on stderr says the collection could not see that test.
func TestRev61ATestSkippedUnderCoverageIsDroppedSilently(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	write(t, dir, "x.go", `package x

func Clamp(n int) int {
	if n > 10 {
		return 10
	}
	return n
}
`)
	write(t, dir, "x_test.go", `package x

import "testing"

func TestClampWithoutAllocating(t *testing.T) {
	if testing.CoverMode() != "" {
		t.Skip("coverage instrumentation changes allocation counts")
	}
	if Clamp(50) != 10 {
		t.Fatal("Clamp(50)")
	}
}
`)
	off, logOff := sweepVerdicts(t, dir, false)
	on, logOn := sweepVerdicts(t, dir, true)
	if off != on {
		t.Errorf("the full command says %q, -cover-select says %q\n--- off\n%s\n--- on\n%s", off, on, logOff, logOn)
	}
}

// The summary line counts survivors without the NOT COVERED ones, although the
// record files every NOT COVERED as SURVIVED: a sweep whose only finding is an
// uncovered refusal prints "0 survived", the line a reader (or a grep) takes as
// the answer.
func TestRev61SummarySurvivorCountMatchesTheRecord(t *testing.T) {
	rs := []result{{guard: guard{file: "x.go", line: 4, cond: "n < 0"}, verdict: uncovered, triage: notCoveredWhy}}
	var out, errOut bytes.Buffer
	report(rs, time.Minute, &out, &errOut)
	filed := 0
	for _, r := range rs {
		if recordedVerdict(r.verdict) == survived {
			filed++
		}
	}
	if strings.Contains(out.String(), " 0 survived") && filed > 0 {
		t.Errorf("the summary says 0 survived while the record files %d as SURVIVED:\n%s", filed, out.String())
	}
}
