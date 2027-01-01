package main

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

const hangSrc = `package x

func Wait(n int) {
	if n <= 0 {
		return
	}
	select {}
}
`

// noTemps fails if any `.*.atomicwrite-*` file is left under dir.
func noTemps(t *testing.T, dir string) {
	t.Helper()
	left, err := staleTemps(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Fatalf("temp file(s) left in the swept tree: %v", left)
	}
}

func hangFixture(t *testing.T) (dir string, g guard) {
	t.Helper()
	dir = t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	write(t, dir, "x.go", hangSrc)
	write(t, dir, "x_test.go", "package x\n\nimport \"testing\"\n\nfunc TestReturns(t *testing.T) { Wait(0) }\n")
	gs, _, err := collect(config{dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	return dir, gs[0]
}

func intact(t *testing.T, dir string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "x.go"))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != hangSrc {
		t.Fatalf("original not byte-identical:\n%s", b)
	}
}

// A HUNG mutant, killed by the timeout, leaves no temp file and the original intact.
func TestAHungMutantLeavesNoTempFile(t *testing.T) {
	dir, g := hangFixture(t)
	got := one(config{dir: dir, timeout: 3 * time.Second, mutate: buildMutate(t)}, g, []string{"go", "test", "./..."})
	if got.verdict != hung {
		t.Fatalf("verdict %q (%s), want %q", got.verdict, got.note, hung)
	}
	noTemps(t, dir)
	intact(t, dir)
}

// A mutate that is killed mid-mutation and cannot restore (the sweep's own
// last-resort restore runs) leaves no temp file and the original intact.
func TestAKilledMutationLeavesNoTempFile(t *testing.T) {
	dir, g := hangFixture(t)
	got := one(config{dir: dir, timeout: 2 * time.Second, mutate: buildStubborn(t)}, g, []string{"go", "test", "./..."})
	if got.verdict != hung {
		t.Fatalf("verdict %q (%s), want %q", got.verdict, got.note, hung)
	}
	noTemps(t, dir)
	intact(t, dir)
}

// A mutate shot in the middle of its restore cannot remove its own temp file.
// The sweep removes that one, and no other: not one that was there before the
// mutant, not one of another source file.
func TestATempFileOfAShotRestoreIsRemoved(t *testing.T) {
	dir, g := hangFixture(t)
	const earlier, shot, other = ".x.go.atomicwrite-5", ".x.go.atomicwrite-77", ".y.go.atomicwrite-78"
	write(t, dir, earlier, "there before the mutant")
	// 10 s, not 2: the stand-in must have started before the deadline.
	got := one(config{dir: dir, timeout: 10 * time.Second, mutate: buildStubborn(t, shot, other)}, g, []string{"true"})
	if got.verdict != hung {
		t.Fatalf("verdict %q (%s), want %q", got.verdict, got.note, hung)
	}
	left, err := staleTemps(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(dir, earlier), filepath.Join(dir, other)}
	if !slices.Equal(left, want) {
		t.Fatalf("temp files left: %v, want %v", left, want)
	}
	intact(t, dir)
}

func TestTempsOfOneSourceFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.go")
	for _, name := range []string{"x.go", ".x.go.atomicwrite-12", ".x.go.atomicwrite-", ".x.go.atomicwrite-1a",
		"x.go.atomicwrite-1", ".ax.go.atomicwrite-1", ".x.go.atomicwrite-1.atomicwrite-2"} {
		write(t, dir, name, "")
	}
	got, err := tempsOf(path)
	if want := []string{filepath.Join(dir, ".x.go.atomicwrite-12")}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("tempsOf = %v, %v, want %v", got, err, want)
	}
}

// What could not be listed or removed is said, and a listing that failed before
// the mutant removes nothing: every file would look new.
func TestATempFileThatCannotBeRemovedIsReported(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.go")
	temp := filepath.Join(dir, ".x.go.atomicwrite-1")
	write(t, dir, filepath.Base(temp), "")

	boom := errors.New("not listed")
	if err := dropNewTemps(path, nil, boom); !errors.Is(err, boom) {
		t.Errorf("err = %v, want the listing's error", err)
	}
	if _, err := os.Stat(temp); err != nil {
		t.Errorf("a file was removed without knowing whether it is new: %v", err)
	}
	if err := dropNewTemps(filepath.Join(dir, "absent", "x.go"), nil, nil); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("err = %v, want the second listing's error", err)
	}

	// A directory that is not empty cannot be removed, on every platform.
	stuck := filepath.Join(dir, ".x.go.atomicwrite-2")
	if err := os.Mkdir(stuck, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, stuck, "keep", "")
	err := dropNewTemps(path, nil, nil)
	if err == nil || !strings.Contains(err.Error(), stuck) {
		t.Errorf("err = %v, want it to name %s", err, stuck)
	}
	if _, err := os.Stat(temp); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the other temp file was not removed: %v", err)
	}
}

// The note of a hung mutant says what was left behind.
func TestAHungNoteNamesATempFileLeftBehind(t *testing.T) {
	dir, g := hangFixture(t)
	const stuck = ".x.go.atomicwrite-9"
	got := one(config{dir: dir, timeout: 10 * time.Second, mutate: buildStubborn(t, stuck+"/keep")}, g, []string{"true"})
	if got.verdict != hung || !strings.Contains(got.note, stuck) {
		t.Fatalf("verdict %q (%s), want %q and a note naming %s", got.verdict, got.note, hung, stuck)
	}
	intact(t, dir)
}

// A temp file that is already gone was not left behind.
func TestATempFileAlreadyGoneIsNotReported(t *testing.T) {
	if err := removeTemp(filepath.Join(t.TempDir(), ".x.go.atomicwrite-1")); err != nil {
		t.Errorf("err = %v, want nil", err)
	}
}

// Two files that cannot be removed still make a note of one line, and each is
// said to be left behind.
func TestAHungNoteIsOneLine(t *testing.T) {
	dir, g := hangFixture(t)
	const a, b = ".x.go.atomicwrite-8", ".x.go.atomicwrite-9"
	got := one(config{dir: dir, timeout: 10 * time.Second, mutate: buildStubborn(t, a+"/keep", b+"/keep")}, g, []string{"true"})
	if got.verdict != hung || strings.Contains(got.note, "\n") || strings.Count(got.note, "temp file left behind: ") != 2 ||
		!strings.Contains(got.note, a) || !strings.Contains(got.note, b) {
		t.Fatalf("verdict %q (%q), want %q and one line naming %s and %s", got.verdict, got.note, hung, a, b)
	}
}

// When a source could not be put back, its new temp file is named and kept: it
// may be the only file with the original bytes.
func TestAFailedRestoreNamesItsTempFileAndKeepsIt(t *testing.T) {
	// A leading zero, which os.CreateTemp never writes: the note may also quote the
	// random name of the write that failed, and that one may start with any other digit.
	const earlier, left = ".x.go.atomicwrite-05", ".x.go.atomicwrite-077"
	for _, mode := range []string{"restore-fail-repairable", "walks-away"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "walks-away" && runtime.GOOS == "windows" {
				t.Skip("a read-only directory does not stop a file being created on Windows")
			}
			cfg, _ := fixture(t, mode)
			t.Cleanup(func() { _ = os.Chmod(cfg.dir, 0o700) })
			t.Setenv("STANDIN_LEAVES", left)
			write(t, cfg.dir, earlier, "there before the mutant")
			gs, _, err := collect(cfg)
			if err != nil {
				t.Fatal(err)
			}
			got := one(cfg, gs[0], []string{"true"})
			if got.verdict != restoreFail || !strings.Contains(got.note, filepath.Join(cfg.dir, left)) {
				t.Errorf("verdict %q (%s), want %q and a note naming %s", got.verdict, got.note, restoreFail, left)
			}
			if strings.Contains(got.note, earlier) {
				t.Errorf("a temp file that was there before is named as this mutant's: %s", got.note)
			}
			if _, err := os.Stat(filepath.Join(cfg.dir, left)); err != nil {
				t.Errorf("the temp file was not kept: %v", err)
			}
		})
	}
}

// A control character in a path cannot break or redraw the note that names it.
func TestTheNoteOfAFailedRestoreShowsAControlCharacterInAPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no control character in a file name on Windows")
	}
	cfg, _ := fixture(t, "restore-fail-repairable")
	cfg.dir = filepath.Join(t.TempDir(), "a\nb\x1b[2K")
	cfg.runIn = cfg.dir
	if err := os.Mkdir(cfg.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, cfg.dir, "x.go", twoGuards)
	const left = ".x.go.atomicwrite-077"
	t.Setenv("STANDIN_LEAVES", left)
	gs, _, err := collect(cfg)
	if err != nil {
		t.Fatal(err)
	}
	got := one(cfg, gs[0], []string{"true"})
	if got.verdict != restoreFail || strings.ContainsAny(got.note, "\n\x1b") || !strings.Contains(got.note, `a\x0ab\x1b[2K/`+left) {
		t.Errorf("verdict %q (%q), want %q and one line naming %s", got.verdict, got.note, restoreFail, left)
	}
}

// A path is printed as escaped text wherever a sweep stops for the machine: a source
// that cannot be read, a full disk, and a file left mutated.
func TestAStoppedSweepShowsAControlCharacterInAPath(t *testing.T) {
	const shown = `a\x0ab\x1b[2K`
	dir := filepath.Join(t.TempDir(), "a\nb\x1b[2K")
	check := func(what, got string) {
		t.Helper()
		if strings.Contains(got, "\x1b") || strings.Contains(got, "a\nb") || !strings.Contains(got, shown) {
			t.Errorf("%s: %q, want the path shown as %s", what, got, shown)
		}
	}

	cfg, _ := fixture(t, "leaves-mutated")
	gs, _, err := collect(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cfg.dir, cfg.runIn = dir, dir // absent: its source cannot be read
	g := gs[0]
	g.dir = dir
	got := one(cfg, g, []string{"true"})
	if got.verdict != envFail {
		t.Errorf("verdict %q (%q), want %q", got.verdict, got.note, envFail)
	}
	check("a source that cannot be read", got.note)

	old := freeBytes
	t.Cleanup(func() { freeBytes = old })
	freeBytes = func(string) (uint64, error) { return 0, nil }
	cfg.minFreeMB = 1
	if err := checkFreeSpace(cfg); err == nil {
		t.Error("a full disk was not refused")
	} else {
		check("a full disk", err.Error())
	}

	var stderr bytes.Buffer
	abort(result{verdict: restoreFail}, 1, 1, snapshot{filepath.Join(dir, "x.go"): []byte("package x\n")}, &stderr)
	check("a file left mutated", stderr.String())
}

// A source file's own name is printed as escaped text on every line that names it, and so
// are the paths of the check that runs before the first mutant.
func TestASweepShowsAControlCharacterInAFileName(t *testing.T) {
	const name, shown = "a\x1b[2K\r.go", `a\x1b[2K\x0d.go`
	check := func(what, got string) {
		t.Helper()
		if strings.ContainsAny(got, "\x1b\r") || !strings.Contains(got, shown) {
			t.Errorf("%s: %q, want the file shown as %s", what, got, shown)
		}
	}
	at := func(v verdict) result {
		return result{guard: guard{file: name, line: 3, cond: "n <= 0"}, verdict: v, note: "n"}
	}
	var out, errOut bytes.Buffer

	abort(at(envFail), 1, 2, snapshot{}, &errOut)
	check("where the sweep stopped", errOut.String())

	for _, v := range []verdict{noVerdict, unread, survived} {
		errOut.Reset()
		report([]result{at(v)}, time.Minute, &out, &errOut)
		check("the report of "+string(v), errOut.String())
	}
	check("the hung ones to run again", onlyList([]result{at(hung)}))

	out.Reset()
	tally([]guard{at(survived).guard}, ".", "refusals", &out)
	check("the tally", out.String())
	out.Reset()
	tallyDiff([]guard{at(survived).guard}, nil, config{scope: &diffScope{}}, &out)
	check("the tally of a diff", out.String())

	if runtime.GOOS == "windows" {
		return // no control character in a file name on Windows
	}
	t.Setenv(recordsEnv, t.TempDir())
	t.Setenv("STUB_EXIT", "1")
	t.Setenv("STUB_OUT", "")
	dir := t.TempDir()
	write(t, dir, name, oneGuard)
	gs := oneGuardOf(t, dir)
	out.Reset()
	errOut.Reset()
	cfg := config{dir: dir, timeout: time.Minute, mutate: stubMutate(t), only: []target{{file: name, line: gs[0].line}}}
	sweep(cfg, gs, []string{"true"}, &out, &errOut)
	check("the line of a mutant and its triage", out.String())
	check("the record of a few lines", errOut.String())

	write(t, dir, "."+name+".atomicwrite-1", "")
	if err := refuseStale(config{dir: dir}); err == nil {
		t.Error("a stale temp file was not refused")
	} else {
		check("a stale temp file", err.Error())
	}
	err := refuseStale(config{dir: filepath.Join(dir, "absent", name)})
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want the walk's error", err)
	}
	check("a tree that cannot be read", err.Error())
}

// What the walk of the sources says names files too.
func TestTheWalkShowsAControlCharacterInAFileName(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no control character in a file name on Windows")
	}
	const shown = `a\x1b[2K\x0d.go`
	for what, src := range map[string]string{
		"generated":      "// Code generated by x. DO NOT EDIT.\n\npackage x\n",
		"excluded":       "//go:build never\n\npackage x\n",
		"does not parse": "package x\n\nfunc {\n",
	} {
		dir := t.TempDir()
		write(t, dir, "x.go", oneGuard)
		write(t, dir, "a\x1b[2K\r.go", src)
		var out, errOut bytes.Buffer
		run([]string{"-dir", dir, "-tally", "--", "true"}, &out, &errOut)
		if got := errOut.String(); strings.ContainsAny(got, "\x1b\r") || !strings.Contains(got, shown) {
			t.Errorf("%s: %q, want the file shown as %s", what, got, shown)
		}
	}
}

// The errors of -diff and of a record that could not be filed name paths too. A symbolic
// link to a source is enough for the first: it can be committed, and is refused by name.
func TestTheErrorsOfADiffAndOfARecordShowAControlCharacterInAPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no control character in a file name on Windows")
	}
	const name, shown = "a\x1b[2K\r.go", `a\x1b[2K\x0d.go`
	check := func(what, got, says string) {
		t.Helper()
		if strings.ContainsAny(got, "\x1b\r") || !strings.Contains(got, shown) || !strings.Contains(got, says) {
			t.Errorf("%s: %q, want %q and the path shown as %s", what, got, says, shown)
		}
	}

	work := diffRepo(t)
	if err := os.Symlink("g.go", filepath.Join(work, name)); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "a link to a source")
	code, _, errOut := runOut("-dir", work, "-diff", "HEAD~1", "-tally")
	if code != 2 {
		t.Errorf("a link under -diff: exit %d, want 2", code)
	}
	check("a link under -diff", errOut, "is not a regular file")

	// git hides the other control characters of its own messages, not a line break.
	code, _, errOut = runOut("-dir", filepath.Join(work, "a\nb"), "-diff", "HEAD~1", "-tally")
	if code != 2 || strings.Contains(errOut, "a\nb") || !strings.Contains(errOut, `a\x0ab`) {
		t.Errorf("-diff in an absent directory: exit %d, %q, want 2 and the path shown as %s", code, errOut, `a\x0ab`)
	}

	// The records directory cannot be made: its parent is a file.
	dir := t.TempDir()
	write(t, dir, "x.go", oneGuard)
	gs := oneGuardOf(t, dir)
	records := t.TempDir()
	write(t, records, name, "")
	t.Setenv(recordsEnv, filepath.Join(records, name, "records"))
	t.Setenv("STUB_EXIT", "0")
	t.Setenv("STUB_OUT", "")
	var out, stderr bytes.Buffer
	if code := sweep(config{dir: dir, timeout: time.Minute, mutate: stubMutate(t)}, gs, []string{"true"}, &out, &stderr); code == 0 {
		t.Error("a sweep whose record was not filed exits 0")
	}
	check("a record that could not be filed", stderr.String(), "its record was NOT filed")

	stderr.Reset()
	if code := sweep(config{dir: dir, timeout: time.Minute, mutate: filepath.Join(dir, name)}, gs, []string{"true"}, &out, &stderr); code != 2 {
		t.Errorf("an absent mutate: exit %d, want 2", code)
	}
	if got := stderr.String(); strings.ContainsAny(got, "\x1b\r") || !strings.Contains(got, "exec "+filepath.Join(dir, shown)) {
		t.Errorf("an absent mutate: %q, want its path shown as %s", got, shown)
	}

	stderr.Reset()
	if code := sweep(config{dir: dir, timeout: time.Minute, mutate: stubMutate(t)}, gs, []string{filepath.Join(dir, name)}, &out, &stderr); code != exitUnread {
		t.Errorf("an absent command: exit %d, want %d", code, exitUnread)
	}
	check("an absent command", stderr.String(), "infrastructure, not a red suite")
}

// Any other verdict says nothing about temp files.
func TestACaughtMutantSaysNothingOfTempFiles(t *testing.T) {
	cfg, _ := fixture(t, "leaves-mutated")
	t.Setenv("STANDIN_LEAVES", ".x.go.atomicwrite-77")
	gs, _, err := collect(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got := one(cfg, gs[0], []string{"true"}); got.verdict != caught || strings.Contains(got.note, "temp file") {
		t.Errorf("verdict %q (%s), want %q and no temp file in the note", got.verdict, got.note, caught)
	}
}

// What could not be listed after a failed restore is said, never read as "none".
func TestTempFilesThatCannotBeListedAfterAFailedRestoreAreSaid(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.go")
	write(t, dir, ".x.go.atomicwrite-1", "")
	if got := leftTemps(path, nil, errors.New("boom")); !strings.Contains(got, "not listed before the mutant: boom") ||
		strings.Contains(got, "atomicwrite-1") {
		t.Errorf("note %q, want the first listing's error and no file named as new", got)
	}
	if got := leftTemps(filepath.Join(dir, "absent", "x.go"), nil, nil); !strings.Contains(got, "could not all be listed") {
		t.Errorf("note %q, want the second listing's error", got)
	}
	if got := leftTemps(path, []string{filepath.Join(dir, ".x.go.atomicwrite-1")}, nil); got != "" {
		t.Errorf("note %q, want none: nothing is new", got)
	}
}

// The error path: mutate cannot even be started.
func TestAnErrorPathLeavesNoTempFile(t *testing.T) {
	dir, g := hangFixture(t)
	got := one(config{dir: dir, timeout: 30 * time.Second, mutate: filepath.Join(dir, "no-such-mutate")}, g,
		[]string{"go", "test", "./..."})
	if got.verdict != unrun {
		t.Fatalf("verdict %q (%s), want %q", got.verdict, got.note, unrun)
	}
	noTemps(t, dir)
	intact(t, dir)
}

// The gate: a stale temp file, in dir or in the run-in tree, is refused before
// anything is mutated, and every one is named.
func TestASweepRefusesAStaleAtomicwriteTemp(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "x.go", oneGuard)
	mutateBin := buildMutate(t)
	cfg := config{dir: dir, timeout: 30 * time.Second, mutate: mutateBin}

	var out, errOut bytes.Buffer
	if code := sweep(cfg, oneGuardOf(t, dir), []string{"true"}, &out, &errOut); code == 2 {
		t.Fatalf("the control was refused: %s", errOut.String())
	}

	root := t.TempDir()
	sub := filepath.Join(root, "pkg")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, sub, "x.go", oneGuard)
	write(t, sub, ".x.go.atomicwrite-123", "stale")
	write(t, root, ".kdf.go.atomicwrite-4168939430", "stale")
	gitDir := filepath.Join(root, ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, gitDir, ".y.go.atomicwrite-9", "inside .git is not the tree")

	cfg = config{dir: sub, runIn: root, timeout: 30 * time.Second, mutate: mutateBin}
	out.Reset()
	errOut.Reset()
	code := sweep(cfg, oneGuardOf(t, sub), []string{"true"}, &out, &errOut)
	if code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	for _, want := range []string{filepath.Join(sub, ".x.go.atomicwrite-123"),
		filepath.Join(root, ".kdf.go.atomicwrite-4168939430"), "2 stale"} {
		if !strings.Contains(errOut.String(), want) {
			t.Errorf("the refusal does not mention %q: %s", want, errOut.String())
		}
	}
	if strings.Contains(errOut.String(), ".y.go") {
		t.Errorf("a file under .git was named: %s", errOut.String())
	}
	if out.Len() != 0 {
		t.Errorf("it started anyway: %s", out.String())
	}
	intactSrc, _ := os.ReadFile(filepath.Join(sub, "x.go"))
	if string(intactSrc) != oneGuard {
		t.Errorf("the source was touched")
	}
}

func TestAnUnreadableTreeIsRefusedNotSkipped(t *testing.T) {
	cfg := config{dir: filepath.Join(t.TempDir(), "absent")}
	err := refuseStale(cfg)
	if err == nil || !strings.Contains(err.Error(), "looking for stale") {
		t.Fatalf("err = %v, want a refusal that says it could not look", err)
	}
}

func TestWhatCountsAsAnAtomicwriteTemp(t *testing.T) {
	for name, want := range map[string]bool{
		".kdf.go.atomicwrite-4168939430": true,
		".a.atomicwrite-1":               true,
		"kdf.go.atomicwrite-1":           false,
		".atomicwrite-1":                 false,
		".kdf.go.atomicwrite-":           false,
		".kdf.go":                        false,
	} {
		if got := isAtomicTemp(name); got != want {
			t.Errorf("isAtomicTemp(%q) = %v, want %v", name, got, want)
		}
	}
}
