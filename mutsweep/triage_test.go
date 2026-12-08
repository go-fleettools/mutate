package main

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// copyFixture puts testdata/triage/<pkg> in a module of its own under a temp dir
// and returns the package directory.
func copyFixture(t *testing.T, pkg string) string {
	t.Helper()
	root := t.TempDir()
	for _, rel := range []string{"go.mod", pkg} {
		src := filepath.Join("testdata", "triage", rel)
		err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			r, _ := filepath.Rel(filepath.Join("testdata", "triage"), p)
			if d.IsDir() {
				return os.MkdirAll(filepath.Join(root, r), 0o755)
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(root, r), b, 0o644)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(root, pkg)
}

// sweepFixture sweeps the fixture's one guard and returns what it printed.
func sweepFixture(t *testing.T, pkg string) (stdout, stderr string, code int) {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	dir := copyFixture(t, pkg)
	cfg := config{dir: dir, runIn: dir, timeout: 3 * time.Minute, mutate: buildMutate(t)}
	guards, _, err := collect(cfg)
	if err != nil || len(guards) != 1 {
		t.Fatalf("guards %v, err %v", guards, err)
	}
	var out, errOut bytes.Buffer
	code = sweep(cfg, guards, []string{"go", "test", "-count", "1", "./..."}, &out, &errOut)
	return out.String(), errOut.String(), code
}

// The positive control: the pattern of the pflag survivors, a `len(x) == 0`
// early return in front of a path that allocates. The suite stays green without
// the guard, and the triage says the guard has a cost, naming the test.
func TestTriageSaysAllocsDifferWhereAGuardSavesAnAllocation(t *testing.T) {
	out, errOut, code := sweepFixture(t, "costly")
	if code != 1 || !strings.Contains(out, "SURVIVED") {
		t.Fatalf("the fixture's guard must survive (exit %d):\n%s", code, out)
	}
	for _, want := range []string{
		"NOT equivalent: allocs differ in TestNamesOfNothingIsEmpty",
		"[+1]",
		"testing.AllocsPerRun",
		"refused practice",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the triage lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "TestNamesAreSorted (") {
		t.Errorf("a test that does not reach the guard is named:\n%s", out)
	}
	if !strings.Contains(errOut, "NOT equivalent") {
		t.Errorf("the closing list does not repeat the triage:\n%s", errOut)
	}
}

// The negative control: a redundant guard that costs nothing. The honest answer
// is what was measured, never the word the rule forbids.
func TestTriageSaysNoDifferenceWhereAGuardCostsNothing(t *testing.T) {
	out, _, code := sweepFixture(t, "free")
	if code != 1 || !strings.Contains(out, "SURVIVED") {
		t.Fatalf("the fixture's guard must survive (exit %d):\n%s", code, out)
	}
	if !strings.Contains(out, "no difference measured by per-test heap allocations") {
		t.Errorf("no measurement is reported:\n%s", out)
	}
	if !strings.Contains(out, "TestSumOfNothingIsZero") {
		t.Errorf("the tests it ran are not named:\n%s", out)
	}
	for _, bad := range []string{"equivalent", "Equivalent"} {
		if strings.Contains(out, bad) {
			t.Errorf("a mutant must never be called %q without a proof:\n%s", bad, out)
		}
	}
	if !strings.Contains(out, "system calls") || !strings.Contains(out, "refused practice") {
		t.Errorf("it does not say what else could be measured:\n%s", out)
	}
}

// The record carries the triage, and the push gate prints it with the rule.
func TestTheGateShowsTheTriageAndRefusesRemoval(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	rec := record{SHA256: committedKey(t, work, "g.go"), Guards: 2, Lines: []int{10},
		Needed: []entry{{Line: 10, Verdict: survived, Cond: "n > 100", Triage: "NOT equivalent: allocs differ in TestX (0 → 1)"}}}
	if err := storeRecord(rec); err != nil {
		t.Fatal(err)
	}
	code, _, errText := hookOn(t, work, "gitpush")
	if code != 2 {
		t.Fatalf("exit %d, want 2: %s", code, errText)
	}
	errOut := struct{ String func() string }{func() string { return errText }}
	for _, want := range []string{"triage: NOT equivalent: allocs differ in TestX", "refused", "testing.AllocsPerRun", "another observable"} {
		if !strings.Contains(errOut.String(), want) {
			t.Errorf("the refusal lacks %q:\n%s", want, errOut.String())
		}
	}
}

func TestMeasuringCostsAreFlooredNotWrapped(t *testing.T) {
	if got := (cost{1, 5}).minus(cost{3, 2}); got != (cost{0, 3}) {
		t.Errorf("got %+v", got)
	}
}

func TestDescribeNamesAChangeInPackageInit(t *testing.T) {
	a := &measured{per: map[string]cost{"TestA": {}}}
	b := &measured{per: map[string]cost{"TestA": {}}, empty: cost{2, 32}}
	if got := describe(a, b, []string{"TestA"}); !strings.Contains(got, "(package init and the framework)") {
		t.Errorf("%s", got)
	}
}

func TestDescribeShortensLongLists(t *testing.T) {
	var tests []string
	per, per2 := map[string]cost{}, map[string]cost{}
	for _, n := range []string{"T1", "T2", "T3", "T4", "T5", "T6", "T7", "T8"} {
		tests = append(tests, n)
		per[n], per2[n] = cost{}, cost{1, 8}
	}
	same := describe(&measured{per: per}, &measured{per: per}, tests)
	if !strings.Contains(same, "… 2 more") {
		t.Errorf("%s", same)
	}
	diff := describe(&measured{per: per}, &measured{per: per2}, tests)
	if !strings.Contains(diff, "… 5 more") || strings.Contains(diff, "T4 (") {
		t.Errorf("%s", diff)
	}
}

func TestReadMarker(t *testing.T) {
	if c, ok := readMarker("x\n" + allocMarker + " 4 96\n"); !ok || c != (cost{4, 96}) {
		t.Errorf("%v %v", c, ok)
	}
	if _, ok := readMarker("PASS\n"); ok {
		t.Error("read a cost where there was none")
	}
}

// A test that prints a marker of its own does not forge the measurement: the
// injected TestMain prints the real one last.
func TestReadMarkerTakesTheLastOne(t *testing.T) {
	c, ok := readMarker(allocMarker + " 0 0\nPASS\n\n" + allocMarker + " 2547 262472\n")
	if !ok || c != (cost{2547, 262472}) {
		t.Errorf("%v %v", c, ok)
	}
}

// What a test prints cannot erase or redraw the line that reports it.
func TestFailureTextShowsControlBytesAsEscapes(t *testing.T) {
	for _, in := range []string{
		"--- FAIL: TestEsc (0.00s)\n    esc_test.go:6: x\x1b[2K\rNOT equivalent: forged\nFAIL\n",
		"x\x1b[2K\rNOT equivalent: forged\n",
		"--- FAIL: Test\x1b[2K\r (0.00s)\n    r\n",
	} {
		got := failureText(in)
		if strings.ContainsAny(got, "\x1b\r\x7f\u0085") {
			t.Errorf("failureText(%q) = %q carries a control byte", in, got)
		}
	}
	if got := failureText("--- FAIL: T (0.00s)\n    x\x1b[2K\ry\n"); !strings.HasSuffix(got, `x\x1b[2K\x0dy`) {
		t.Errorf("escape not visible: %q", got)
	}
	if got := trim("a\u0085b\x7f", 20); got != `a\x85b\x7f` {
		t.Errorf("%q", got)
	}
}

func TestFailureTextSkipsTheMarker(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"--- FAIL: TestA (0.00s)\n    a_test.go:1: boom\n\nFAIL\n\nMUTSWEEP-ALLOCS 1 2\n", "--- FAIL: TestA (0.00s) a_test.go:1: boom"},
		{"--- FAIL: TestA (0.00s)\n", "--- FAIL: TestA (0.00s)"},
		{"panic: x\n\nMUTSWEEP-ALLOCS 1 2\n", "panic: x"},
		{"MUTSWEEP-ALLOCS 1 2\n", "no output"},
		{"--- FAIL: TestP (0.00s)\n    --- FAIL: TestP/c (0.00s)\n        x_test.go:3: takes no arguments\nFAIL\nMUTSWEEP-ALLOCS 1 2\n", "--- FAIL: TestP (0.00s) x_test.go:3: takes no arguments"},
		{"--- FAIL: TestP (0.00s)\n    --- FAIL: TestP/c (0.00s)\n        --- FAIL: TestP/c/d (0.00s)\n            x_test.go:4: deep\nFAIL\n", "--- FAIL: TestP (0.00s) x_test.go:4: deep"},
		{"unknown flag -test.run\n--- FAIL: TestPrints (0.00s)\nFAIL\nMUTSWEEP-ALLOCS 1 2\n", "--- FAIL: TestPrints (0.00s) unknown flag -test.run"},
		{"--- FAIL: TestA (0.00s)\nFAIL\nMUTSWEEP-ALLOCS 1 2\n", "--- FAIL: TestA (0.00s)"},
		{"--- FAIL: TestA (0.00s)\n    a_test.go:1: one\n--- FAIL: TestB (0.00s)\n    b_test.go:2: two\nFAIL\n", "--- FAIL: TestA (0.00s) a_test.go:1: one"},
		{"noise --- FAIL: Fake (0.00s)\n--- FAIL: TestA (0.00s)\n    a_test.go:1: one\nFAIL\n", "--- FAIL: TestA (0.00s) a_test.go:1: one"},
		{"first\nnoise --- FAIL: Fake (0.00s)\nlast\n", "last"},
		{"", "no output"},
		{"\n\n  \nMUTSWEEP-ALLOCS 1 2\n\n", "no output"},
	} {
		if got := failureTextOrPanic(c.in); got != c.want {
			t.Errorf("failureText(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// A long test name takes its own share of the width and leaves the reason whole.
func TestFailureTextKeepsTheReasonOfALongTestName(t *testing.T) {
	name := "TestTheDashesAreExplainedInTheUsageTextOfEveryCommandAndEverySubcommand"
	reason := "cli_test.go:44: no arguments gave unknown command and a long explanation of it"
	got := failureText("--- FAIL: " + name + " (0.00s)\n    " + reason + "\nFAIL\n")
	if !strings.HasSuffix(got, " "+reason) || !strings.HasPrefix(got, "--- FAIL: Test") {
		t.Error(got)
	}
	if n := len([]rune(got)); n > 40+1+80 {
		t.Errorf("%d runes: %s", n, got)
	}
}

// failureTextOrPanic turns a panic into a value, so that a missing guard is an
// assertion failure and not a crash of the whole test binary.
func failureTextOrPanic(in string) (got string) {
	defer func() {
		if r := recover(); r != nil {
			got = "panic"
		}
	}()
	return failureText(in)
}

// Every way a triage cannot run says so, and none of them says anything about the
// code.
func TestATriageThatCannotRunSaysSo(t *testing.T) {
	good := func(t *testing.T) (string, result) {
		dir := copyFixture(t, "free")
		gs, _, err := collect(config{dir: dir})
		if err != nil || len(gs) != 1 {
			t.Fatal(err)
		}
		return dir, result{guard: gs[0], mfrom: gs[0].from, mto: gs[0].to}
	}
	run := func(dir string, r result) string {
		tr := newTriager(config{dir: dir, runIn: dir, timeout: time.Minute})
		defer tr.close()
		return tr.triage(r)
	}
	t.Run("file unreadable", func(t *testing.T) {
		dir, r := good(t)
		r.file = "gone.go"
		if got := run(dir, r); !strings.HasPrefix(got, "triage not run:") || !strings.Contains(got, "gone.go") {
			t.Error(got)
		}
	})
	t.Run("file is a directory", func(t *testing.T) {
		dir, r := good(t)
		os.Mkdir(filepath.Join(dir, "d.go"), 0o755)
		r.file = "d.go"
		if got := run(dir, r); !strings.HasPrefix(got, "triage not run: read ") || !strings.Contains(got, "d.go") { // the OS words the error itself
			t.Error(got)
		}
	})
	t.Run("windows needs .exe", func(t *testing.T) {
		if exeSuffixOn("windows") != ".exe" || exeSuffixOn("linux") != "" {
			t.Error("wrong suffix")
		}
	})
	t.Run("no scratch directory can be made", func(t *testing.T) {
		dir, r := good(t)
		absent := filepath.Join(t.TempDir(), "absent")
		t.Setenv("TMPDIR", absent) // Unix
		t.Setenv("TMP", absent)    // Windows reads TMP, then TEMP
		t.Setenv("TEMP", absent)
		if got := run(dir, r); !strings.HasPrefix(got, "triage not run:") || !strings.Contains(got, "absent") {
			t.Error(got)
		}
	})
	t.Run("the injected file cannot be written", func(t *testing.T) {
		dir, r := good(t)
		tr := newTriager(config{dir: dir, runIn: dir, timeout: time.Minute})
		tr.scratch = filepath.Join(t.TempDir(), "absent")
		if got := tr.triage(r); !strings.HasPrefix(got, "triage not run:") || !strings.Contains(got, "inject_test.go") {
			t.Error(got)
		}
	})
	t.Run("the mutated file cannot be written", func(t *testing.T) {
		dir, r := good(t)
		tr := newTriager(config{dir: dir, runIn: dir, timeout: time.Minute})
		defer tr.close()
		tr.scratch = t.TempDir()
		os.Mkdir(filepath.Join(tr.scratch, "mutated.go"), 0o755)
		if got := tr.triage(r); !strings.HasPrefix(got, "triage not run:") || !strings.Contains(got, "mutated.go") {
			t.Error(got)
		}
	})
	t.Run("a test binary that dies listing", func(t *testing.T) {
		dir, r := good(t)
		os.WriteFile(filepath.Join(dir, "die_test.go"), []byte("package free\n\nimport \"os\"\n\nfunc init() {\n\tfor _, a := range os.Args {\n\t\tif a == \"^(Test|Example|Fuzz)\" {\n\t\t\tos.Exit(3)\n\t\t}\n\t}\n}\n"), 0o644)
		if got := run(dir, r); !strings.Contains(got, "cannot list its tests") {
			t.Error(got)
		}
	})
	t.Run("a test list that does not fit what is kept", func(t *testing.T) {
		dir, r := good(t)
		var src strings.Builder
		src.WriteString("package free\n\nimport \"testing\"\n\n")
		for i := 0; i < 60; i++ {
			fmt.Fprintf(&src, "func TestListed%03d%s(t *testing.T) {}\n", i, strings.Repeat("x", 40))
		}
		os.WriteFile(filepath.Join(dir, "many_test.go"), []byte(src.String()), 0o644)
		old := listKeep
		listKeep = 200
		defer func() { listKeep = old }()
		if got := run(dir, r); !strings.Contains(got, "list was truncated") {
			t.Error(got)
		}
	})
	t.Run("a test binary that dies on the empty selection", func(t *testing.T) {
		dir, r := good(t)
		os.WriteFile(filepath.Join(dir, "die_test.go"), []byte("package free\n\nimport \"os\"\n\nfunc init() {\n\tfor _, a := range os.Args {\n\t\tif a == \"^$\" {\n\t\t\tos.Exit(3)\n\t\t}\n\t}\n}\n"), 0o644)
		if got := run(dir, r); !strings.Contains(got, "failed alone") {
			t.Error(got)
		}
	})
	t.Run("a test that fails alone names its own failure, not the allocation marker", func(t *testing.T) {
		dir, r := good(t)
		os.WriteFile(filepath.Join(dir, "args_test.go"), []byte("package free\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestTakesNoArguments(t *testing.T) {\n\tif len(os.Args) > 1 {\n\t\tt.Fatal(\"takes no arguments\")\n\t}\n}\n"), 0o644)
		got := run(dir, r)
		if !strings.Contains(got, "failed alone") || !strings.HasSuffix(got, ": takes no arguments") || !strings.Contains(got, "--- FAIL: TestTakesNoArguments") || !strings.Contains(got, "args_test.go:") || strings.Contains(got, allocMarker) {
			t.Error(got)
		}
	})
	t.Run("mutation not unique", func(t *testing.T) {
		dir, r := good(t)
		r.mfrom = "return"
		if got := run(dir, r); !strings.Contains(got, "exactly once") {
			t.Error(got)
		}
	})
	t.Run("no package clause", func(t *testing.T) {
		dir, r := good(t)
		os.WriteFile(filepath.Join(dir, r.file), []byte(r.mfrom), 0o644)
		if got := run(dir, r); !strings.HasPrefix(got, "triage not run:") || !strings.Contains(got, "expected 'package'") {
			t.Error(got)
		}
	})
	t.Run("own TestMain", func(t *testing.T) {
		dir, r := good(t)
		os.WriteFile(filepath.Join(dir, "m_test.go"), []byte("package free\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestMain(m *testing.M) { os.Exit(m.Run()) }\n"), 0o644)
		if got := run(dir, r); !strings.Contains(got, "its own TestMain") {
			t.Error(got)
		}
	})
	t.Run("a broken test file is not a TestMain", func(t *testing.T) {
		dir, _ := good(t)
		os.WriteFile(filepath.Join(dir, "bad_test.go"), []byte("not go"), 0o644)
		if hasTestMain(dir) {
			t.Error("found a TestMain in a file that does not parse")
		}
	})
	t.Run("unmutated package does not build", func(t *testing.T) {
		dir, r := good(t)
		os.WriteFile(filepath.Join(dir, "broken_test.go"), []byte("package free\n\nvar x int = \"s\"\n"), 0o644)
		got := run(dir, r)
		if !strings.Contains(got, "the unmutated package: does not build") {
			t.Error(got)
		}
		// asked twice, it does not rebuild and says the same
		tr := newTriager(config{dir: dir, runIn: dir, timeout: time.Minute})
		defer tr.close()
		first, second := tr.triage(r), tr.triage(r)
		if first != second {
			t.Errorf("%q then %q", first, second)
		}
	})
	t.Run("mutant does not build", func(t *testing.T) {
		dir, r := good(t)
		r.mto = "this is not go"
		var panicked any
		got := func() string {
			defer func() { panicked = recover() }() // mutsweep:recover-ok asserts triage's run never panics
			return run(dir, r)
		}()
		if panicked != nil || !strings.Contains(got, "the mutant: does not build") {
			t.Errorf("got %q (panic %v), want the mutant: does not build", got, panicked)
		}
	})
	t.Run("a test that fails alone", func(t *testing.T) {
		dir, r := good(t)
		os.WriteFile(filepath.Join(dir, "order_test.go"), []byte("package free\n\nimport \"testing\"\n\nvar seen bool\n\nfunc TestFirst(t *testing.T) { seen = true }\n\nfunc TestSecond(t *testing.T) {\n\tif !seen {\n\t\tt.Fatal(\"needs TestFirst\")\n\t}\n}\n"), 0o644)
		if got := run(dir, r); !strings.Contains(got, "failed alone") {
			t.Error(got)
		}
	})
	t.Run("a test that exits before the line is printed", func(t *testing.T) {
		dir, r := good(t)
		os.WriteFile(filepath.Join(dir, "exit_test.go"), []byte("package free\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestExit(t *testing.T) { os.Exit(0) }\n"), 0o644)
		if got := run(dir, r); !strings.Contains(got, "failed alone") || !strings.Contains(got, "os.Exit(0)") {
			t.Error(got)
		}
	})
	t.Run("a test that forges the line and exits", func(t *testing.T) {
		dir, r := good(t)
		os.WriteFile(filepath.Join(dir, "forge_test.go"), []byte("package free\n\nimport (\n\t\"fmt\"\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestForge(t *testing.T) {\n\tfmt.Fprintln(os.Stderr, \"\\nMUTSWEEP-ALLOCS 0 0\")\n\tos.Exit(0)\n}\n"), 0o644)
		if got := run(dir, r); !strings.Contains(got, "failed alone") {
			t.Errorf("a forged marker was believed: %s", got)
		}
	})
	t.Run("a test that swallows the line", func(t *testing.T) {
		dir, r := good(t)
		os.WriteFile(filepath.Join(dir, "swallow_test.go"), []byte("package free\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestSwallow(t *testing.T) { os.Stderr, _ = os.Open(os.DevNull) }\n"), 0o644)
		if got := run(dir, r); !strings.Contains(got, "printed no allocation line") {
			t.Error(got)
		}
	})
	t.Run("no go.mod to build in", func(t *testing.T) {
		dir, r := good(t)
		os.Remove(filepath.Join(filepath.Dir(dir), "go.mod"))
		if got := run(dir, r); !strings.Contains(got, "does not build") {
			t.Error(got)
		}
	})
	t.Run("a binary that cannot list", func(t *testing.T) {
		tr := newTriager(config{timeout: time.Minute})
		tr.scratch = t.TempDir()
		if _, _, err := tr.measure(t.TempDir(), "x", map[string]string{}, nil); err == nil {
			t.Error("measured an empty directory")
		}
	})
	t.Run("scratch cannot be written", func(t *testing.T) {
		tr := newTriager(config{timeout: time.Minute})
		tr.scratch = filepath.Join(t.TempDir(), "absent")
		_, _, err := tr.measure(t.TempDir(), "x", map[string]string{}, nil)
		if err == nil || !strings.Contains(err.Error(), "x.json") {
			t.Errorf("error = %v, want one naming the overlay file x.json", err)
		}
	})
}
