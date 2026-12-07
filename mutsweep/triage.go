package main

// # TRIAGE OF A SURVIVOR
//
// A survivor is a deleted guard that no test noticed. The wrong reflex, seen
// seven times (memory feedback-resolve-dont-bypass-gates, 2026-11-29: five
// pflag survivors), is to DECLARE it an "equivalent mutant" by argument, and then
// remove the guard or ask for the waiver. An equivalence claim needs a
// measurement, and the commonest observable a guard has is its COST: the early
// `if len(x) == 0 { return }` in front of a path that allocates is not
// equivalent to its absence, and `testing.AllocsPerRun` can assert it.
//
// So every survivor is measured. The package's test binary is built twice with
// `go test -c`: as it is, and with the mutation applied. Both carry an injected
// TestMain that reads runtime.MemStats around m.Run and prints the Mallocs and
// TotalAlloc it saw. Each top-level test is then run ALONE, several times, and
// the minimum of each counter is kept to remove noise (a background goroutine can
// only add). What the empty selection (`-test.run '^$'`) costs is subtracted, so
// the numbers are the test's own.
//
// Nothing is written into the target's tree (#423): the injected file and the
// mutated source reach the compiler through `go build -overlay`.
//
// What it says, and what it never says:
//
//	NOT equivalent: allocs differ in <test> (0 → 1) ...  an observable difference
//	no difference measured by ...                         ONLY what was measured
//
// It never calls a mutant "equivalent": a count that did not move says nothing
// about syscalls, time, or a state a test never reads back. Reading
// runtime.MemStats: Mallocs is the cumulative count of heap objects allocated,
// TotalAlloc the cumulative bytes -- both only ever grow, so a difference of two
// reads is exactly what happened between them. testing.AllocsPerRun is the
// assertion to write.
//
// The builds carry the sweep command's build tags (-tags, or the `-tags` found in
// a go test command): a test behind a tag is a test the command runs, and a triage
// compiled without it saw none. With no test under the tags tried, it says which.
//
// ⚠ Not measured: system calls, wall time, and any package that already defines
// its own TestMain (a second one does not compile). Said, as "triage not run".

import (
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
)

// triageRuns is how many times each test runs alone; the minimum is kept.
const triageRuns = 3

// allocMarker prefixes the line the injected TestMain prints.
const allocMarker = "MUTSWEEP-ALLOCS"

// injectedMain is added to the package under test, virtually.
const injectedMain = `package %s

import (
	"fmt"
	"os"
	"runtime"
	"testing"
)

func TestMain(m *testing.M) {
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	code := m.Run()
	runtime.ReadMemStats(&b)
	fmt.Fprintf(os.Stderr, "\n` + allocMarker + ` %%d %%d\n", b.Mallocs-a.Mallocs, b.TotalAlloc-a.TotalAlloc)
	os.Exit(code)
}
`

// cost is what a run allocated.
type cost struct{ mallocs, bytes uint64 }

// minus is c less o, floored at zero: noise can only add, never subtract.
func (c cost) minus(o cost) cost {
	sub := func(a, b uint64) uint64 {
		if a < b {
			return 0
		}
		return a - b
	}
	return cost{sub(c.mallocs, o.mallocs), sub(c.bytes, o.bytes)}
}

// measured is one build of the test binary and what each test cost in it.
type measured struct {
	per   map[string]cost // test -> its own cost, framework excluded
	empty cost            // what running no test costs: package init and the framework
}

// triager measures survivors; the unmutated side is built once per package.
type triager struct {
	cfg     config
	scratch string
	orig    map[string]*measured
	tests   map[string][]string
	failed  map[string]string
}

func newTriager(cfg config) *triager {
	return &triager{cfg: cfg, orig: map[string]*measured{}, tests: map[string][]string{}, failed: map[string]string{}}
}

// close removes the scratch directory.
func (t *triager) close() {
	if t.scratch != "" {
		os.RemoveAll(t.scratch)
	}
}

// exeSuffix is what this platform needs on an executable it will run: Windows
// will not start a file without it, and `go build -o` does not add one.
func exeSuffix() string { return exeSuffixOn(runtime.GOOS) }

func exeSuffixOn(goos string) string {
	if goos == "windows" {
		return ".exe"
	}
	return ""
}

// absPath is filepath.Abs; a variable so a test can make the working directory unreadable.
var absPath = filepath.Abs

// tagsText says which build tags a triage build used, and what to do about it.
func (t *triager) tagsText() string {
	if t.cfg.tags == "" {
		return "no build tags (if the command passes a tag, give it with -tags)"
	}
	return "-tags " + t.cfg.tags
}

func notRun(why string) string { return "triage not run: " + why }

// triage measures one survived mutation and says what was and was not seen.
func (t *triager) triage(r result) string {
	runIn := t.cfg.runDir()
	// ⛔ The overlay's keys are matched against the path as the go tool sees it,
	// which is the REAL path: through a symlink (/var is one on macOS) an overlay
	// is silently ignored, and nothing would be injected.
	//
	// ⛔ It must also be ABSOLUTE: the go tool runs in the package directory, so a
	// relative key (-dir cobra -run-in .) names a file that does not exist there,
	// the overlay is silently ignored, no TestMain is injected, and the run prints
	// "no tests to run" and no allocation line.
	abs, err := absPath(filepath.Join(runIn, r.pathFrom(runIn)))
	if err != nil {
		return notRun(err.Error())
	}
	path, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return notRun(err.Error())
	}
	src, err := os.ReadFile(path)
	if err != nil {
		return notRun(err.Error())
	}
	pkgDir := filepath.Dir(path)
	if strings.Count(string(src), r.mfrom) != 1 {
		return notRun("the mutation's text does not occur exactly once in " + r.file)
	}
	mutated := strings.Replace(string(src), r.mfrom, r.mto, 1)
	pkg, err := packageName(path, src)
	if err != nil {
		return notRun(err.Error())
	}
	if hasTestMain(pkgDir) {
		return notRun("the package defines its own TestMain, and a second one does not compile")
	}
	if t.scratch == "" {
		if t.scratch, err = os.MkdirTemp("", "mutsweep-triage-"); err != nil {
			return notRun(err.Error())
		}
	}
	inject := filepath.Join(t.scratch, "inject_test.go")
	if err := os.WriteFile(inject, []byte(fmt.Sprintf(injectedMain, pkg)), 0o600); err != nil {
		return notRun(err.Error())
	}
	virtual := filepath.Join(pkgDir, "zz_mutsweep_triage_test.go")

	if _, done := t.orig[pkgDir]; !done && t.failed[pkgDir] == "" {
		m, tests, err := t.measure(pkgDir, "orig", map[string]string{virtual: inject}, nil)
		if err != nil {
			t.failed[pkgDir] = err.Error()
		}
		t.orig[pkgDir], t.tests[pkgDir] = m, tests
	}
	if why := t.failed[pkgDir]; why != "" {
		return notRun("the unmutated package: " + why)
	}
	mutFile := filepath.Join(t.scratch, "mutated.go")
	if err := os.WriteFile(mutFile, []byte(mutated), 0o600); err != nil {
		return notRun(err.Error())
	}
	m, _, err := t.measure(pkgDir, "mutant", map[string]string{virtual: inject, path: mutFile}, t.tests[pkgDir])
	if err != nil {
		return notRun("the mutant: " + err.Error())
	}
	return describe(t.orig[pkgDir], m, t.tests[pkgDir])
}

// measure builds the package's test binary under an overlay and measures it.
// With tests nil it lists them first.
func (t *triager) measure(pkgDir, tag string, overlay map[string]string, tests []string) (*measured, []string, error) {
	ov, _ := json.Marshal(map[string]map[string]string{"Replace": overlay}) // a map of strings always marshals
	ovFile := filepath.Join(t.scratch, tag+".json")
	bin := filepath.Join(t.scratch, tag+exeSuffix())
	if err := os.WriteFile(ovFile, ov, 0o600); err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), t.cfg.timeout)
	defer cancel()
	build := []string{"test", "-c", "-overlay", ovFile, "-o", bin}
	if t.cfg.tags != "" {
		build = append(build, "-tags", t.cfg.tags)
	}
	out, err := runIt(ctx, pkgDir, "go", append(build, ".")...)
	if err != nil {
		return nil, nil, fmt.Errorf("does not build: %s", trim(strings.TrimSpace(lastLine(out)), 90))
	}
	if tests == nil {
		out, err := runIt(ctx, pkgDir, bin, "-test.list", "^(Test|Example|Fuzz)")
		if err != nil {
			return nil, nil, fmt.Errorf("cannot list its tests: %v", err)
		}
		if tests, err = parseList(out); err != nil {
			return nil, nil, err
		}
		if len(tests) == 0 {
			return nil, nil, fmt.Errorf("the package has no test under %s", t.tagsText())
		}
	}
	m := &measured{per: map[string]cost{}}
	if m.empty, err = minCost(ctx, pkgDir, bin, "^$"); err != nil {
		return nil, nil, err
	}
	for _, name := range tests {
		c, err := minCost(ctx, pkgDir, bin, "^"+name+"$")
		if err != nil {
			return nil, nil, err
		}
		m.per[name] = c.minus(m.empty)
	}
	return m, tests, nil
}

// minCost runs the selection triageRuns times and keeps each counter's minimum.
func minCost(ctx context.Context, dir, bin, run string) (cost, error) {
	var best cost
	for i := 0; i < triageRuns; i++ {
		// -test.paniconexit0, as go test passes it: a test that calls os.Exit(0)
		// panics instead of ending the run early after printing a forged marker.
		out, err := runIt(ctx, dir, bin, "-test.run", run, "-test.count=1", "-test.paniconexit0")
		if err != nil {
			return cost{}, fmt.Errorf("%s failed alone: %s", run, failureText(out))
		}
		c, ok := readMarker(out)
		if !ok {
			return cost{}, fmt.Errorf("%s printed no allocation line (it exits before TestMain returns?): %s", run, trim(strings.TrimSpace(out), 120))
		}
		if i == 0 || c.mallocs < best.mallocs {
			best.mallocs = c.mallocs
		}
		if i == 0 || c.bytes < best.bytes {
			best.bytes = c.bytes
		}
	}
	return best, nil
}

// failureText says why a test binary failed, from its output.
//
// ⛔ The injected TestMain prints the allocation marker AFTER the tests, so the
// LAST line of a failing run is always the marker: reporting it said "failed
// alone: MUTSWEEP-ALLOCS 2547 262472" for a test that failed for a real reason
// (here, one that reads os.Args and rejects -test.run) two lines above. The
// marker is ours, never the reason: name the first "--- FAIL" header and the
// first line under it that is neither another header (a subtest prints its own
// after its parent's) nor the closing "FAIL". A header with no reason under it
// takes the line printed just before it (a test that prints, then fails). Else
// the last line that is not the marker. The header and the reason each keep
// their own share of the width, so a long test name cannot crowd the reason out.
func failureText(out string) string {
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, allocMarker) {
			lines = append(lines, l)
		}
	}
	first := slices.IndexFunc(lines, isFailHeader)
	if first < 0 {
		if len(lines) == 0 {
			return "no output"
		}
		return trim(lines[len(lines)-1], 80)
	}
	head := trim(lines[first], 40)
	for _, l := range lines[first+1:] {
		if !isFailHeader(l) && l != "FAIL" {
			return head + " " + trim(l, 80)
		}
	}
	if first > 0 {
		return head + " " + trim(lines[first-1], 80)
	}
	return head
}

// isFailHeader is a "--- FAIL: Name (time)" line of a test run.
func isFailHeader(l string) bool { return strings.HasPrefix(l, "--- FAIL") }

// readMarker finds the injected TestMain's line in a run's output.
//
// ⛔ The LAST marker, never the first: the injected TestMain prints its line
// after every test, so a test that prints "MUTSWEEP-ALLOCS 0 0" itself must not
// be the one believed.
func readMarker(out string) (cost, bool) {
	lines := strings.Split(out, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		var c cost
		if n, _ := fmt.Sscanf(lines[i], allocMarker+" %d %d", &c.mallocs, &c.bytes); n == 2 {
			return c, true
		}
	}
	return cost{}, false
}

// runIt runs a command and returns its combined output; on a deadline it stops.
func runIt(ctx context.Context, dir, name string, args ...string) (string, error) {
	c := exec.Command(name, args...)
	c.Dir = dir
	c.Env = append(os.Environ(), active+"=1")
	ownGroup(c)
	out, err := runKeeping(ctx, c, listKeep)
	return string(out), err
}

// parseList reads the output of -test.list: one name a line. A list that lost
// its middle is refused, since the triage would then say nothing of the tests
// left out.
func parseList(out string) ([]string, error) {
	if wasCut(out) {
		return nil, fmt.Errorf("the test list was truncated, so the triage would leave tests out")
	}
	var tests []string
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.ContainsAny(l, " \t") && !strings.HasPrefix(l, allocMarker) {
			tests = append(tests, l)
		}
	}
	sort.Strings(tests)
	return tests, nil
}

// listKeep is what the test list keeps at each end: a list is data, not a log,
// and a name cut in two matches no test.
//
// A variable, so that a test can lower it and see a truncated list refused.
var listKeep = 4 << 20

// packageName is the package clause of a Go file.
func packageName(path string, src []byte) (string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), path, src, parser.PackageClauseOnly)
	if err != nil {
		return "", err
	}
	return f.Name.Name, nil
}

// hasTestMain reports whether some _test.go file of dir declares TestMain.
func hasTestMain(dir string) bool {
	files, _ := filepath.Glob(filepath.Join(dir, "*_test.go"))
	for _, p := range files {
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == "TestMain" {
				return true
			}
		}
	}
	return false
}

// difference is one test whose cost moved under the mutation.
type difference struct {
	test    string
	was, is cost
}

// differences lists, in a stable order, where the mutant's cost is not the
// original's. A change in what running NO test costs (package init) is named too.
func differences(orig, mut *measured, tests []string) []difference {
	var out []difference
	if orig.empty != mut.empty {
		out = append(out, difference{"(package init and the framework)", orig.empty, mut.empty})
	}
	for _, name := range tests {
		if orig.per[name] != mut.per[name] {
			out = append(out, difference{name, orig.per[name], mut.per[name]})
		}
	}
	return out
}

// describe is the sentence printed for a survivor.
func describe(orig, mut *measured, tests []string) string {
	diffs := differences(orig, mut, tests)
	if len(diffs) == 0 {
		names := tests
		if len(names) > 6 {
			names = append(append([]string{}, names[:6]...), fmt.Sprintf("… %d more", len(tests)-6))
		}
		return fmt.Sprintf("no difference measured by per-test heap allocations (runtime.MemStats Mallocs and "+
			"TotalAlloc, each test alone, minimum of %d runs; tests: %s). That is all it measured: system calls, "+
			"time, and the state a test never reads back after the call were not -- assert one of those if the guard "+
			"has such an effect. Removing the guard to quiet the gate is refused practice.",
			triageRuns, strings.Join(names, ", "))
	}
	parts := make([]string, 0, 3)
	for i, d := range diffs {
		if i == 3 {
			parts = append(parts, fmt.Sprintf("… %d more", len(diffs)-3))
			break
		}
		parts = append(parts, fmt.Sprintf("%s (allocs %d → %d [%+d], bytes %d → %d [%+d])", d.test,
			d.was.mallocs, d.is.mallocs, int64(d.is.mallocs)-int64(d.was.mallocs),
			d.was.bytes, d.is.bytes, int64(d.is.bytes)-int64(d.was.bytes)))
	}
	return "NOT equivalent: allocs differ in " + strings.Join(parts, ", ") +
		" — the guard has an observable cost: assert it with testing.AllocsPerRun in that test; " +
		"removing the guard to quiet the gate is refused practice."
}
