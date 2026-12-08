package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParseGoTest(t *testing.T) {
	for _, tt := range []struct {
		name  string
		cmd   []string
		why   string
		flags []string
		pkgs  []string
	}{
		{"go test", []string{"go", "test", "./..."}, "", nil, []string{"./..."}},
		{"no package means the directory", []string{"go", "test"}, "", nil, []string{"."}},
		{"a path and an extension", []string{"/usr/bin/go.exe", "test", "-v", "-race", "./a", "./b"}, "", []string{"-v", "-race"}, []string{"./a", "./b"}},
		{"a value after its flag", []string{"go", "test", "-count", "1", "-timeout=5s", "-tags", "x", "."}, "", []string{"-count", "1", "-timeout=5s", "-tags", "x"}, []string{"."}},
		{"a lone dash is a package argument", []string{"go", "test", "-"}, "", nil, []string{"-"}},
		{"too short", []string{"go"}, "not `go test`", nil, nil},
		{"another tool", []string{"make", "test"}, "not `go test`", nil, nil},
		{"another go verb", []string{"go", "vet", "./..."}, "not `go test`", nil, nil},
		{"a flag without its value", []string{"go", "test", "-count"}, "has no value", nil, nil},
		{"-run already selects", []string{"go", "test", "-run", "X", "./..."}, "already selects tests", nil, nil},
		{"an unknown flag", []string{"go", "test", "-coverprofile=c.out", "./..."}, "not one coverage selection understands", nil, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g, why := parseGoTest(tt.cmd)
			if tt.why != "" {
				if !strings.Contains(why, tt.why) {
					t.Fatalf("why %q, want it to contain %q", why, tt.why)
				}
				return
			}
			if why != "" {
				t.Fatalf("refused: %s", why)
			}
			if !reflect.DeepEqual(g.flags, tt.flags) || !reflect.DeepEqual(g.pkgs, tt.pkgs) {
				t.Fatalf("flags %q pkgs %q, want %q %q", g.flags, g.pkgs, tt.flags, tt.pkgs)
			}
		})
	}
}

func TestGuardsHoldWithoutPanicking(t *testing.T) {
	for _, cmd := range [][]string{nil, {}, {"go"}, {"/usr/bin/go.exe"}} {
		noPanic(t, "parseGoTest", func() {
			if _, why := parseGoTest(cmd); !strings.Contains(why, "not `go test`") {
				t.Errorf("%q: why %q", cmd, why)
			}
		})
	}
	// A value flag as the last word: the same refusal for every spelling.
	for _, cmd := range [][]string{{"go", "test", "-count"}, {"go", "test", "./...", "-timeout"}} {
		noPanic(t, "parseGoTest", func() {
			if _, why := parseGoTest(cmd); !strings.Contains(why, "has no value") {
				t.Errorf("%q: why %q", cmd, why)
			}
		})
	}
	// With its value it is accepted.
	if g, why := parseGoTest([]string{"go", "test", "-count", "1"}); why != "" || len(g.flags) != 2 {
		t.Errorf("flags %q why %q", g.flags, why)
	}
	cfg := config{dir: t.TempDir(), timeout: time.Second, mutate: filepath.Join(t.TempDir(), "absent")}
	noPanic(t, "mutant without a selection", func() {
		r := mutant(cfg, nil, guard{dir: "d", file: "f.go", line: 1}, nil)
		if r.verdict == uncovered || strings.Contains(r.note, "selected") {
			t.Errorf("%+v", r)
		}
	})
}

func TestGarbageFromGoListIsRefusedNotLoopedOn(t *testing.T) {
	f := &tool{mod: "{nonsense", list: "TestA\n"}
	f.install(t)
	done := make(chan string, 1)
	go func() {
		sel, why := collectCoverage(config{dir: t.TempDir(), timeout: time.Minute}, []string{"go", "test", "."}, nil, &bytes.Buffer{})
		if sel != nil {
			why = "selection built"
		}
		done <- why
	}()
	select {
	case why := <-done:
		if !strings.Contains(why, "not JSON") {
			t.Fatalf("why %q", why)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("collectCoverage does not return on garbage")
	}
}

func TestArgvAndSelected(t *testing.T) {
	g, why := parseGoTest([]string{"go", "test", "-json", "-count=1", "./..."})
	if why != "" {
		t.Fatal(why)
	}
	if got, want := g.argv(true, "-x"), []string{"go", "test", "-json", "-count=1", "-x", "./..."}; !reflect.DeepEqual(got, want) {
		t.Errorf("argv(true) %q, want %q", got, want)
	}
	if got, want := g.argv(false), []string{"go", "test", "-count=1", "./..."}; !reflect.DeepEqual(got, want) {
		t.Errorf("argv(false) %q, want %q", got, want)
	}
	want := []string{"go", "test", "-json", "-count=1", "-failfast", "-run", "^(TestA|TestB)$", "./..."}
	if got := g.selected([]string{"TestA", "TestB"}); !reflect.DeepEqual(got, want) {
		t.Errorf("selected %q, want %q", got, want)
	}
}

func TestParseProfile(t *testing.T) {
	got, err := parseProfile([]byte("mode: set\nx/a.go:3.10,5.2 1 1\n\nx/a.go:6.1,8.2 2 0\nx/b.go:1.1,2.2 1 4\n"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []block{{3, 5, 1}, {6, 8, 0}}; !reflect.DeepEqual(got["x/a.go"], want) {
		t.Errorf("x/a.go %v, want %v", got["x/a.go"], want)
	}
	if len(got["x/b.go"]) != 1 {
		t.Errorf("x/b.go %v", got["x/b.go"])
	}
	for name, in := range map[string]string{
		"no mode":      "x/a.go:3.10,5.2 1 1\n",
		"no file name": "mode: set\n:3.10,5.2 1 1\n",
		"no colon":     "mode: set\nnonsense\n",
		"not a block":  "mode: set\nx/a.go:three,5.2 1 1\n",
		"short block":  "mode: set\nx/a.go:3.10,5.2 1\n",
	} {
		if _, err := parseProfile([]byte(in)); err == nil {
			t.Errorf("%s: accepted %q", name, in)
		}
	}
}

func TestCovers(t *testing.T) {
	bs := []block{{3, 5, 1}, {6, 8, 0}, {10, 10, 2}}
	for line, want := range map[int]bool{2: false, 3: true, 4: true, 5: true, 6: false, 7: false, 9: false, 10: true, 11: false} {
		if got := blockCovers(bs, line); got != want {
			t.Errorf("line %d: %v, want %v", line, got, want)
		}
	}
}

func TestListedTests(t *testing.T) {
	out := "TestB\nTestA\nTestA\nExampleX\nFuzzY\nBenchmarkZ\nok  \tx\t0.01s\n\nTest with space\nhelper\n"
	want := []string{"ExampleX", "FuzzY", "TestA", "TestB"}
	if got := listedTests([]byte(out)); !reflect.DeepEqual(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestPick(t *testing.T) {
	in := guard{dir: "d", file: "in.go", line: 1}
	none := guard{dir: "d", file: "none.go", line: 2}
	out := guard{dir: "d", file: "out.go", line: 3}
	s := &selection{
		tests:    map[guardKey][]string{keyOf(in): {"TestA"}},
		profiled: map[guardKey]bool{keyOf(in): true, keyOf(none): true},
	}
	if p, ts := s.pick(in); p != pickTests || !reflect.DeepEqual(ts, []string{"TestA"}) {
		t.Errorf("in: %v %v", p, ts)
	}
	if p, ts := s.pick(none); p != pickNone || ts != nil {
		t.Errorf("none: %v %v", p, ts)
	}
	if p, ts := s.pick(out); p != pickAll || ts != nil {
		t.Errorf("out: %v %v", p, ts)
	}
}

// A refusal no test executes is never run, never "caught", and is filed as a
// survivor; one outside the profile runs the full command; one with tests runs
// only them.
func TestMutantAnswers(t *testing.T) {
	cfg := config{dir: t.TempDir(), timeout: time.Second, mutate: filepath.Join(t.TempDir(), "absent")}
	tc, _ := parseGoTest([]string{"go", "test", "./..."})
	in := guard{dir: "d", file: "in.go", line: 1}
	none := guard{dir: "d", file: "none.go", line: 2}
	out := guard{dir: "d", file: "out.go", line: 3}
	s := &selection{
		tc:       tc,
		tests:    map[guardKey][]string{keyOf(in): {"TestA", "TestB"}},
		profiled: map[guardKey]bool{keyOf(in): true, keyOf(none): true},
		// The selection's own unmutated run is judged elsewhere; here it is green.
		verdicts: map[string]bool{"TestA|TestB": true},
	}
	// Not covered is confirmed by the full command before it is said: here that
	// run answers ENVIRONMENT, which is not "survived", so it is not NOT COVERED.
	if r := mutant(cfg, s, none, nil); r.verdict == uncovered || !strings.HasPrefix(r.note, "no test covers this line by coverage, full command; ") {
		t.Errorf("uncovered: %+v", r)
	}
	// The source files are absent, so every run answers ENVIRONMENT with its note
	// intact, which is how the notes are told apart without running anything.
	if r := mutant(cfg, s, in, nil); r.verdict == uncovered || !strings.HasPrefix(r.note, "2 test(s) selected; ") {
		t.Errorf("selected: %+v", r)
	}
	if r := mutant(cfg, s, out, nil); r.verdict == uncovered || !strings.HasPrefix(r.note, "outside the coverage profile: full command; ") {
		t.Errorf("outside: %+v", r)
	}
	if r := mutant(cfg, nil, out, nil); r.verdict == uncovered || strings.Contains(r.note, "selected") || strings.Contains(r.note, "outside the coverage") {
		t.Errorf("no selection: %+v", r)
	}
	if got := joinNote("a", ""); got != "a" {
		t.Errorf("joinNote %q", got)
	}
}

func TestProfileNames(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{filepath.Join(root, "a.go"), filepath.Join(sub, "b.go")} {
		if err := os.WriteFile(f, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mods := []module{{Path: "m", Dir: root}, {Path: "m/sub", Dir: sub}, {Path: "other", Dir: filepath.Join(root, "elsewhere")}}
	gs := []guard{
		{dir: root, file: "a.go"},
		{dir: sub, file: "b.go"},
		{dir: filepath.Dir(root), file: "outside.go"},
	}
	got := profileNames(mods, root, gs)
	want := []string{"m/a.go", "m/sub/b.go", ""}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%q, want %q", got, want)
	}

	// The longest module wins whatever the order of the listing.
	if got := profileNames([]module{mods[1], mods[0]}, root, gs[1:2]); got[0] != "m/sub/b.go" {
		t.Errorf("order: %q", got)
	}

	// A path and a module reached through different spellings (a symlinked
	// directory) are the same place.
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(root, link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := profileNames([]module{{Path: "m", Dir: link}}, root, gs[:1]); got[0] != "m/a.go" {
		t.Errorf("symlink: %q", got)
	}
}

func TestProfileNamesSeams(t *testing.T) {
	root := t.TempDir()
	g := []guard{{dir: root, file: "a.go"}}
	mods := []module{{Path: "m", Dir: root}}

	oldAbs, oldEval := absPath, evalSymlinks
	t.Cleanup(func() { absPath, evalSymlinks = oldAbs, oldEval })

	absPath = func(string) (string, error) { return "", errors.New("no cwd") }
	if got := profileNames(mods, root, g); got[0] != "" {
		t.Errorf("abs failure: %q", got)
	}
	absPath = oldAbs

	// A file that does not exist yet and a module directory that cannot be
	// resolved are used as they are.
	evalSymlinks = func(string) (string, error) { return "", errors.New("no") }
	if got := profileNames(mods, root, g); got[0] != "m/a.go" {
		t.Errorf("eval failure: %q", got)
	}
	evalSymlinks = oldEval

	// A relative module directory cannot be compared with an absolute path.
	if got := profileNames([]module{{Path: "m", Dir: "rel"}}, root, g); got[0] != "" {
		t.Errorf("relative module: %q", got)
	}
	// ".." itself is outside.
	if got := profileNames(mods, root, []guard{{dir: filepath.Dir(root), file: ""}}); got[0] != "" {
		t.Errorf("parent: %q", got)
	}
}

// tool is a stand-in for the go tool: it answers `go list -m`, `-list` and each
// per-test run from the fields, and records what it was asked.
type tool struct {
	mod, list      string
	goflags        string // the GOFLAGS of the process, with no go env file
	modErr, lstErr error
	testErr        map[string]error
	profile        map[string]string // by test name
	asked          [][]string
	seenGOFLAGS    []string // the GOFLAGS of the process at `go list` and `-list`
}

func (f *tool) install(t *testing.T) {
	t.Helper()
	oldRun, oldRead := runTool, readFile
	t.Cleanup(func() { runTool, readFile = oldRun, oldRead })
	t.Setenv("GOFLAGS", f.goflags)
	t.Setenv("GOENV", "off")
	last := ""
	runTool = func(_ context.Context, _ string, argv []string) ([]byte, error) {
		f.asked = append(f.asked, argv)
		switch {
		case argv[1] == "list":
			f.seenGOFLAGS = append(f.seenGOFLAGS, os.Getenv("GOFLAGS"))
			return []byte(f.mod), f.modErr
		case containsArg(argv, "-list"):
			f.seenGOFLAGS = append(f.seenGOFLAGS, os.Getenv("GOFLAGS"))
			return []byte(f.list), f.lstErr
		}
		for _, a := range argv {
			if strings.HasPrefix(a, "^Test") {
				last = strings.Trim(a, "^$")
			}
		}
		return []byte("boom"), f.testErr[last]
	}
	readFile = func(string) ([]byte, error) {
		p, ok := f.profile[last]
		if !ok {
			return nil, errors.New("no profile")
		}
		return []byte(p), nil
	}
}

func containsArg(argv []string, a string) bool {
	for _, x := range argv {
		if x == a {
			return true
		}
	}
	return false
}

func modJSON(dir string) string {
	b, _ := json.Marshal(module{Path: "x", Dir: dir})
	return string(b) + "\n"
}

func TestCollectCoverage(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"x.go", "y.go"} {
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f := &tool{
		mod:  modJSON(dir),
		list: "TestA\nTestB\nok  \tx\t0.1s\n",
		profile: map[string]string{
			"TestA": "mode: set\nx/x.go:3.1,5.2 1 1\nx/x.go:6.1,8.2 1 0\n",
			"TestB": "mode: set\nx/x.go:3.1,5.2 1 0\nx/x.go:6.1,8.2 1 0\n",
		},
	}
	f.install(t)
	gs := []guard{
		{dir: dir, file: "x.go", line: 4},
		{dir: dir, file: "x.go", line: 4}, // two sites on one line
		{dir: dir, file: "x.go", line: 7},
		{dir: dir, file: "y.go", line: 1}, // in no profile
		{dir: "/nowhere", file: "z.go", line: 1},
	}
	var out bytes.Buffer
	cfg := config{dir: dir, timeout: time.Minute}
	sel, why := collectCoverage(cfg, []string{"go", "test", "-json", "./..."}, gs, &out)
	if sel == nil {
		t.Fatalf("unavailable: %s", why)
	}
	if p, ts := sel.pick(gs[0]); p != pickTests || !reflect.DeepEqual(ts, []string{"TestA"}) {
		t.Errorf("line 4: %v %v", p, ts)
	}
	if p, _ := sel.pick(gs[2]); p != pickNone {
		t.Errorf("line 7: %v", p)
	}
	if p, _ := sel.pick(gs[3]); p != pickAll {
		t.Errorf("y.go: %v", p)
	}
	if p, _ := sel.pick(gs[4]); p != pickAll {
		t.Errorf("outside every module: %v", p)
	}
	if !strings.Contains(out.String(), "2 tests run alone") || !strings.Contains(out.String(), "1 lines select tests, 1 no test covers, 2 outside the profile") {
		t.Errorf("summary: %q", out.String())
	}
	// Each test runs alone, exactly, uncached, without -json, over the command's
	// own packages.
	var run []string
	for _, a := range f.asked {
		if containsArg(a, "^TestA$") {
			run = a
		}
	}
	for _, want := range []string{"-count=1", "-coverpkg=./..."} {
		if !containsArg(run, want) {
			t.Errorf("%q lacks %s", run, want)
		}
	}
	// -json, so a test-level skip is seen and the collection is called incomplete.
	if !containsArg(run, "-json") {
		t.Errorf("%q lacks -json", run)
	}
}

func TestCollectCoverageFallsBack(t *testing.T) {
	dir := t.TempDir()
	good := func() *tool {
		return &tool{
			mod:  modJSON(dir),
			list: "TestA\n",
			profile: map[string]string{
				"TestA": "mode: set\nx/x.go:3.1,5.2 1 1\n",
			},
		}
	}
	gs := []guard{{dir: dir, file: "x.go", line: 4}}
	cmd := []string{"go", "test", "./..."}
	for _, tt := range []struct {
		name string
		edit func(*tool)
		cmd  []string
		why  string
	}{
		{"not go test", func(*tool) {}, []string{"make", "test"}, "not `go test`"},
		{"GOFLAGS holds a word of another subcommand", func(f *tool) { f.goflags = "-u -run=^TestA$" }, cmd, "GOFLAGS: the flag -u is not one"},
		{"GOFLAGS holds a -skip", func(f *tool) { f.goflags = "-skip=^TestA$" }, cmd, "GOFLAGS: the flag -skip=^TestA$ is not one"},
		{"GOFLAGS selects subtests", func(f *tool) { f.goflags = "-mod=mod -run=^TestA$/x" }, cmd, "GOFLAGS: -run ^TestA$/x selects subtests"},
		{"GOFLAGS selects no test", func(f *tool) { f.goflags = "-run=^TestZ$" }, cmd, "lists no test"},
		{"go list fails", func(f *tool) { f.modErr = errors.New("exit 1") }, cmd, "`go list -m` failed"},
		{"go list prints garbage", func(f *tool) { f.mod = "{nonsense" }, cmd, "not JSON"},
		{"listing fails", func(f *tool) { f.lstErr = errors.New("exit 2") }, cmd, "listing the tests failed"},
		{"no test", func(f *tool) { f.list = "ok  \tx\t0.1s\n" }, cmd, "lists no test"},
		{"a test fails alone", func(f *tool) { f.testErr = map[string]error{"TestA": errors.New("exit 1")} }, cmd, "TestA fails alone"},
		{"a test leaves no profile", func(f *tool) { delete(f.profile, "TestA") }, cmd, "TestA left no profile"},
		{"a bad profile", func(f *tool) { f.profile["TestA"] = "garbage" }, cmd, "TestA: the profile has no"},
		{"a timeout", func(f *tool) { f.testErr = map[string]error{"TestA": context.DeadlineExceeded} }, cmd, "timed out after"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := good()
			tt.edit(f)
			f.install(t)
			var out bytes.Buffer
			sel, why := collectCoverage(config{dir: dir, timeout: time.Minute}, tt.cmd, gs, &out)
			if sel != nil || !strings.Contains(why, tt.why) {
				t.Fatalf("selection %v, why %q, want it to contain %q", sel, why, tt.why)
			}
		})
	}

	t.Run("no scratch directory", func(t *testing.T) {
		f := good()
		f.install(t)
		old := mkScratch
		t.Cleanup(func() { mkScratch = old })
		mkScratch = func() (string, error) { return "", errors.New("disk full") }
		sel, why := collectCoverage(config{dir: dir, timeout: time.Minute}, cmd, gs, &bytes.Buffer{})
		if sel != nil || !strings.Contains(why, "no scratch directory") {
			t.Fatalf("selection %v, why %q", sel, why)
		}
	})
}

// A profile left by the test before must not be read for the next one.
func TestAStaleProfileIsNeverReadForTheNextTest(t *testing.T) {
	dir := t.TempDir()
	f := &tool{mod: modJSON(dir), list: "TestA\nTestB\n",
		profile: map[string]string{"TestA": "mode: set\nx/x.go:3.1,5.2 1 1\n"}}
	f.install(t)
	var removed []string
	old := removeAll
	t.Cleanup(func() { removeAll = old })
	removeAll = func(p string) error { removed = append(removed, filepath.Base(p)); return nil }
	sel, why := collectCoverage(config{dir: dir, timeout: time.Minute}, []string{"go", "test", "."}, nil, &bytes.Buffer{})
	if sel != nil || !strings.Contains(why, "TestB left no profile") {
		t.Fatalf("selection %v, why %q", sel, why)
	}
	if n := len(removed); n < 2 || removed[0] != "cover.out" {
		t.Errorf("the profile was not removed before each run: %v", removed)
	}
}

func TestRecordsAreBackwardCompatible(t *testing.T) {
	old := `{"sha256":"k","file":"f.go","guards":2,"needed":[{"line":3,"verdict":"SURVIVED","cond":"c"}],"at":"2026-01-02T03:04:05Z"}`
	var r record
	if err := json.Unmarshal([]byte(old), &r); err != nil {
		t.Fatal(err)
	}
	if r.SweepMS != 0 || r.Mutants != nil || r.Guards != 2 || len(r.Needed) != 1 {
		t.Errorf("%+v", r)
	}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "sweep_ms") || strings.Contains(string(b), "mutants") {
		t.Errorf("a record without timings grew them: %s", b)
	}
	b, _ = json.Marshal(record{SweepMS: 1500, Mutants: []timing{{Line: 3, MS: 40}}})
	if !strings.Contains(string(b), `"sweep_ms":1500`) || !strings.Contains(string(b), `"mutants":[{"line":3,"ms":40}]`) {
		t.Errorf("%s", b)
	}
}

func TestAFullSweepRecordCarriesTimingsAndFilesNotCoveredAsSurvived(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	dir := t.TempDir()
	const src = "package x\n\nfunc F(n int) int {\n\tif n < 0 {\n\t\treturn 0\n\t}\n\treturn n\n}\n"
	write(t, dir, "x.go", src)
	rs := []result{
		{guard: guard{dir: dir, file: "x.go", line: 4, cond: "n < 0"}, verdict: uncovered, took: 7 * time.Millisecond, triage: notCoveredWhy},
		{guard: guard{dir: dir, file: "x.go", line: 7, cond: "c"}, verdict: caught, took: 9 * time.Millisecond},
	}
	var errOut bytes.Buffer
	if err := writeRecords(config{wall: 2 * time.Second}, rs, &errOut); err != nil {
		t.Fatal(err)
	}
	rec, ok, err := lookupRecord(contentKey([]byte(src)))
	if err != nil || !ok {
		t.Fatalf("record: %v %v", ok, err)
	}
	if len(rec.Needed) != 1 || rec.Needed[0].Verdict != survived || rec.Needed[0].Triage != notCoveredWhy {
		t.Errorf("needed: %+v", rec.Needed)
	}
	if rec.SweepMS != 2000 || !reflect.DeepEqual(rec.Mutants, []timing{{4, 7}, {7, 9}}) {
		t.Errorf("timings: %d %v", rec.SweepMS, rec.Mutants)
	}

	// An -only sweep of the same bytes replaces those lines and records its own times.
	rs = []result{{guard: guard{dir: dir, file: "x.go", line: 4, cond: "n < 0"}, verdict: caught, took: 3 * time.Millisecond}}
	if err := writeRecords(config{only: []target{{"x.go", 4}}, wall: time.Second}, rs, &errOut); err != nil {
		t.Fatal(err)
	}
	rec, _, _ = lookupRecord(contentKey([]byte(src)))
	if len(rec.Needed) != 0 || rec.SweepMS != 1000 || !reflect.DeepEqual(rec.Mutants, []timing{{4, 3}}) {
		t.Errorf("after -only: %+v", rec)
	}
}

func TestNotCoveredNeedsReadingAndIsCounted(t *testing.T) {
	if !needsReading(uncovered) || needsReading(caught) {
		t.Error("needsReading")
	}
	if recordedVerdict(uncovered) != survived || recordedVerdict(hung) != hung {
		t.Error("recordedVerdict")
	}
	var out, errOut bytes.Buffer
	rs := []result{{guard: guard{file: "x.go", line: 4, cond: "c"}, verdict: uncovered, triage: notCoveredWhy}, {verdict: caught}}
	if code := report(rs, time.Minute, &out, &errOut); code != 1 {
		t.Errorf("exit %d, an uncovered line is read like a survivor", code)
	}
	if !strings.Contains(out.String(), "1 of the survived are NOT COVERED") || !strings.Contains(errOut.String(), "NOT COVERED") {
		t.Errorf("stdout %q stderr %q", out.String(), errOut.String())
	}
}

// The fallback and the opt-out are both said, never silent.
func TestSweepSaysWhenCoverageSelectionIsUnavailableOrOff(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	for _, tt := range []struct {
		name   string
		on     bool
		stream string
		want   string
	}{
		{"unavailable", true, "err", "coverage selection UNAVAILABLE (the command is not `go test`): every mutant runs the full command"},
		{"off", false, "out", "coverage selection is OFF (-cover-select turns it on)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
			write(t, dir, "x.go", "package x\n\nfunc F(n int) int {\n\tif n < 0 {\n\t\treturn 0\n\t}\n\treturn n\n}\n")
			cfg := config{dir: dir, runIn: dir, timeout: time.Minute, mutate: buildMutate(t), coverSelect: tt.on}
			var out, errOut bytes.Buffer
			sweep(cfg, oneGuardOf(t, dir), []string{"true"}, &out, &errOut)
			got := out.String()
			if tt.stream == "err" {
				got = errOut.String()
			}
			if !strings.Contains(got, tt.want) {
				t.Errorf("%s stream lacks %q:\nstdout %s\nstderr %s", tt.stream, tt.want, out.String(), errOut.String())
			}
			if !strings.Contains(out.String(), "sweep wall time") {
				t.Errorf("no wall time:\n%s", out.String())
			}
		})
	}
}

func TestTheFlagIsParsed(t *testing.T) {
	var errOut bytes.Buffer
	cfg, _, code := parse([]string{"-cover-select", "-dir", t.TempDir(), "--", "go", "test", "./..."}, &errOut)
	if code != 0 && code != -1 {
		t.Logf("parse said %d: %s", code, errOut.String())
	}
	if !cfg.coverSelect {
		t.Errorf("the flag was not read: %+v", cfg)
	}
	cfg, _, _ = parse([]string{"-dir", t.TempDir(), "--", "go", "test", "./..."}, &bytes.Buffer{})
	if cfg.coverSelect {
		t.Errorf("selection is on without the flag: %+v", cfg)
	}
}

// End to end with the real go tool and the real mutate: the tests that run are
// the ones that execute the line (an external test package included), a line no
// test executes is not run, and the record says both.
func TestCoverageSelectionEndToEnd(t *testing.T) {
	recs := t.TempDir()
	t.Setenv(recordsEnv, recs)
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	write(t, dir, "x.go", `package x

func F(n int) int {
	if n < 0 {
		return -1
	}
	return n
}

func Dead(n int) int {
	if n == 7 {
		return 1
	}
	return 0
}
`)
	write(t, dir, "x_test.go", `package x

import "testing"

func TestNeg(t *testing.T) {
	if F(-5) != -1 {
		t.Fatal("F(-5)")
	}
}

func TestPos(t *testing.T) {
	if F(5) != 5 {
		t.Fatal("F(5)")
	}
}

func TestUnrelated(t *testing.T) {}
`)
	write(t, dir, "ext_test.go", `package x_test

import (
	"testing"

	"x"
)

func TestExternal(t *testing.T) {
	if x.F(2) != 2 {
		t.Fatal("x.F(2)")
	}
}
`)
	cfg := config{dir: dir, runIn: dir, timeout: 3 * time.Minute, mutate: buildMutate(t), coverSelect: true}
	gs, _, err := collect(cfg)
	if err != nil || len(gs) != 2 {
		t.Fatalf("guards %v, err %v", gs, err)
	}
	var out, errOut bytes.Buffer
	code := sweep(cfg, gs, []string{"go", "test", "./..."}, &out, &errOut)
	if code != 1 {
		t.Fatalf("exit %d, want 1 (one line is not covered):\n%s\n%s", code, out.String(), errOut.String())
	}
	o := out.String()
	for _, want := range []string{
		"4 tests run alone",
		"1 lines select tests, 1 no test covers, 0 outside the profile",
		"1 caught",
		"3 test(s) selected",
		"NOT COVERED",
		notCoveredWhy,
		"1 of the survived are NOT COVERED",
		"1 survived",
		"sweep wall time",
	} {
		if !strings.Contains(o, want) {
			t.Errorf("stdout lacks %q:\n%s", want, o)
		}
	}
	if strings.Contains(errOut.String(), "UNAVAILABLE") {
		t.Errorf("the selection fell back:\n%s", errOut.String())
	}
	src, err := os.ReadFile(filepath.Join(dir, "x.go"))
	if err != nil {
		t.Fatal(err)
	}
	// Exploratory: "caught" under selection can over-claim, so no record exists
	// for the gate to take as evidence.
	if _, ok, err := lookupRecord(contentKey(src)); err != nil || ok {
		t.Errorf("a -cover-select sweep filed a record: %v %v", ok, err)
	}
	if !strings.Contains(o, "EXPLORATORY: no record filed") {
		t.Errorf("stdout does not say the sweep is exploratory:\n%s", o)
	}
	if es, _ := os.ReadDir(recs); len(es) != 0 {
		t.Errorf("the records directory holds %d entries", len(es))
	}
}

func TestSkippedTestReadsOnlyATestsSkip(t *testing.T) {
	pkgSkip := `{"Action":"skip","Package":"x","Elapsed":0}`
	testSkip := `{"Action":"skip","Package":"x","Test":"TestAlloc"}`
	for name, tt := range map[string]struct{ out, want string }{
		"empty":          {"", ""},
		"not json":       {"ok  \tx\t0.1s\n", ""},
		"package skip":   {pkgSkip + "\n", ""},
		"a test passes":  {`{"Action":"pass","Package":"x","Test":"TestA"}` + "\n", ""},
		"a test skips":   {pkgSkip + "\nnoise\n" + testSkip + "\n", "TestAlloc"},
		"first one wins": {testSkip + "\n" + `{"Action":"skip","Package":"x","Test":"TestB"}` + "\n", "TestAlloc"},
	} {
		if got := skippedTest([]byte(tt.out)); got != tt.want {
			t.Errorf("%s: got %q, want %q", name, got, tt.want)
		}
	}
}
