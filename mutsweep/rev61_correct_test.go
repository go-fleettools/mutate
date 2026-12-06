package main

// Adversarial review of #61 (-cover-select). Each test states the contract the
// selection claims and fails where it does not hold.

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"
)

// sweepVerdicts runs a real sweep of dir with coverage selection on or off and
// returns the verdict column of the mutant line, the whole log and the
// directory the records would be filed in.
func sweepVerdicts(t *testing.T, dir string, on bool) (string, string, string) {
	t.Helper()
	recs := t.TempDir()
	t.Setenv(recordsEnv, recs)
	cfg := config{dir: dir, runIn: dir, timeout: 3 * time.Minute, mutate: buildMutate(t), coverSelect: on}
	gs, _, err := collect(cfg)
	if err != nil || len(gs) != 1 {
		t.Fatalf("guards %v, err %v", gs, err)
	}
	var out, errOut bytes.Buffer
	sweep(cfg, gs, []string{"go", "test", "./..."}, &out, &errOut)
	for _, l := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(l, "[1/1] ") {
			return strings.TrimSpace(l[len("[1/1] "):][:12]), out.String() + errOut.String(), recs
		}
	}
	t.Fatalf("no mutant line:\n%s\n%s", out.String(), errOut.String())
	return "", "", ""
}

// A test run ALONE can execute a line that the full suite, in its real order,
// never reaches with the same state. Here TestAAdd fills a package-level slice
// first, so in the full run the empty-cache refusal is evaluated but never
// taken and its deletion SURVIVES. The collection runs TestBCount alone, on a
// cold cache, selects it, and the selected run reports the mutant CAUGHT: an
// over-claim. So a -cover-select sweep is EXPLORATORY: the full command files a
// record, the selected one files NONE, and says why.
func TestRev61SelectionCanOverClaimSoItFilesNoRecord(t *testing.T) {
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
	off, _, recOff := sweepVerdicts(t, dir, false)
	if off != "SURVIVED" {
		t.Errorf("the full command says %q, the order-masked refusal must SURVIVE", off)
	}
	if es, _ := os.ReadDir(recOff); len(es) == 0 {
		t.Error("the full sweep filed no record")
	}
	on, logOn, recOn := sweepVerdicts(t, dir, true)
	if on != "CAUGHT" {
		t.Logf("selection said %q (it over-claims as CAUGHT)", on)
	}
	if es, _ := os.ReadDir(recOn); len(es) != 0 {
		t.Errorf("a -cover-select sweep filed %d record file(s): it must never be evidence\n%s", len(es), logOn)
	}
	if !strings.Contains(logOn, "EXPLORATORY: no record filed") {
		t.Errorf("the log does not say the sweep is exploratory:\n%s", logOn)
	}
}

// A test that skips itself under coverage (the usual guard of an ALLOCATION
// test, the very kind #59 names) leaves no coverage. The collection sees the
// skip in the -json output and is incomplete, so the sweep falls back to the
// full command, says so, and gives the verdict the full command gives.
func TestRev61ATestSkippedUnderCoverageFallsBack(t *testing.T) {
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
	off, _, _ := sweepVerdicts(t, dir, false)
	on, logOn, _ := sweepVerdicts(t, dir, true)
	if off != on {
		t.Errorf("the full command says %q, -cover-select says %q\n%s", off, on, logOn)
	}
	if !strings.Contains(logOn, "UNAVAILABLE") || !strings.Contains(logOn, "TestClampWithoutAllocating skips under coverage") {
		t.Errorf("the fall back was not said:\n%s", logOn)
	}
}

// The summary line counts survivors with the NOT COVERED ones, as the record
// files every NOT COVERED as SURVIVED: summary and record agree.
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
	if !strings.Contains(out.String(), " 1 survived") || filed != 1 {
		t.Errorf("the summary and the record disagree (record files %d):\n%s", filed, out.String())
	}
}
