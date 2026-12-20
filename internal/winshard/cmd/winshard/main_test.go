package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-fleettools/mutate/internal/winshard"
)

// call fails the test by an assertion, not by a crash, if run panics.
func call(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errw bytes.Buffer
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("run(%q) panicked: %v", args, r)
		}
	}()
	code := run(args, &out, &errw, func([]string, io.Writer) error { return nil })
	return code, out.String(), errw.String()
}

func TestAFailingCostsFileIsReported(t *testing.T) {
	loadCosts = func() (map[string]float64, error) { return nil, errors.New("costs are broken") }
	defer func() { loadCosts = winshard.EmbeddedCosts }()
	if code, _, e := call(t, "run", "-shard", "1"); code != 1 || !strings.Contains(e, "costs are broken") {
		t.Fatalf("code %d err %q", code, e)
	}
}

func TestAFlagThatDoesNotExistIsNamedByTheFlagPackage(t *testing.T) {
	if code, _, e := call(t, "run", "-bogus"); code != 2 || !strings.Contains(e, "flag provided but not defined: -bogus") {
		t.Fatalf("code %d err %q", code, e)
	}
	// -shard is parsed BEFORE the bad flag: only the parse error stops the run
	if code, o, e := call(t, "run", "-shard", "1", "-bogus"); code != 2 || o != "" || !strings.Contains(e, "flag provided but not defined: -bogus") || strings.Contains(e, "outside") {
		t.Fatalf("code %d out %q err %q", code, o, e)
	}
	if code, _, e := call(t, "matrix", "-bogus"); code != 2 || !strings.Contains(e, "flag provided but not defined: -bogus") {
		t.Fatalf("code %d err %q", code, e)
	}
}

func TestAMissingLogIsNamedNotMistakenForAnEmptyOne(t *testing.T) {
	code, out, e := call(t, "costs", filepath.Join(t.TempDir(), "absent.txt"))
	if code != 1 || out != "" || e == "" || strings.Contains(e, "no per-test time") {
		t.Fatalf("code %d out %q err %q", code, out, e)
	}
}

func TestMatrixPrintsTheShardCount(t *testing.T) {
	code, out, _ := call(t, "matrix", "-shards", "2")
	if code != 0 || out != "matrix={\"shard\":[1,2]}\nshards=2\n" {
		t.Fatalf("code %d out %q", code, out)
	}
	if code, _, e := call(t, "matrix", "-shards", "0"); code != 2 || !strings.Contains(e, "need at least 1") {
		t.Fatalf("code %d err %q", code, e)
	}
	if code, _, _ := call(t, "matrix", "-bogus"); code != 2 {
		t.Fatalf("code %d", code)
	}
}

func TestRunRequiresAShardWithNoDefault(t *testing.T) {
	if code, _, e := call(t, "run"); code != 2 || !strings.Contains(e, "-shard is required") {
		t.Fatalf("code %d err %q", code, e)
	}
	if code, _, _ := call(t, "run", "-bogus"); code != 2 {
		t.Fatalf("code %d", code)
	}
}

func TestRunReportsAFailedShard(t *testing.T) {
	// the stub lists nothing, so the listing is refused: exit 1 with the reason
	code, _, e := call(t, "run", "-shard", "1")
	if code != 1 || !strings.Contains(e, "holds no test at all") {
		t.Fatalf("code %d err %q", code, e)
	}
}

func TestRunSucceedsOnAGoodShard(t *testing.T) {
	runner := func(args []string, w io.Writer) error {
		if args[1] == "-list" {
			io.WriteString(w, "TestA\nok  \tp\t1s\n")
			return nil
		}
		io.WriteString(w, "=== RUN   TestA\n")
		return nil
	}
	var out, errw bytes.Buffer
	if code := run([]string{"run", "-shard", "1", "-shards", "1", "-pkgs", "p"}, &out, &errw, runner); code != 0 {
		t.Fatalf("code %d err %q", code, errw.String())
	}
}

func TestCostsReadsALogAndRefusesAMissingOne(t *testing.T) {
	log := filepath.Join(t.TempDir(), "l.txt")
	if err := os.WriteFile(log, []byte("--- PASS: TestA (1.00s)\nok  \tp\t1s\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ := call(t, "costs", log)
	if code != 0 || !strings.Contains(out, "p\tTestA\t1.00\n") {
		t.Fatalf("code %d out %q", code, out)
	}
	if code, _, _ := call(t, "costs", log+".missing"); code != 1 {
		t.Fatalf("code %d", code)
	}
	empty := filepath.Join(t.TempDir(), "e.txt")
	os.WriteFile(empty, []byte("x\n"), 0o644)
	if code, _, e := call(t, "costs", empty); code != 1 || !strings.Contains(e, "no per-test time") {
		t.Fatalf("code %d err %q", code, e)
	}
	if code, _, _ := call(t, "costs"); code != 2 {
		t.Fatalf("code %d", code)
	}
}

func TestUsageAndUnknownCommand(t *testing.T) {
	if code, _, e := call(t); code != 2 || !strings.Contains(e, "usage") {
		t.Fatalf("code %d err %q", code, e)
	}
	if code, _, e := call(t, "frob"); code != 2 || !strings.Contains(e, `unknown command "frob"`) {
		t.Fatalf("code %d err %q", code, e)
	}
}

func TestMainExitsWithWhatRunSays(t *testing.T) {
	got := -1
	osExit = func(c int) { got = c }
	defer func() { osExit = os.Exit }()
	old := os.Args
	os.Args = []string{"winshard"}
	defer func() { os.Args = old }()
	main()
	if got != 2 {
		t.Fatalf("exit %d", got)
	}
}

// A failing child must be an error: this is what makes a red test red.
func TestGoRunnerReturnsTheFailureOfGo(t *testing.T) {
	var b bytes.Buffer
	if err := goRunner([]string{"test", "-run", "x", "./no/such/package"}, &b); err == nil {
		t.Fatalf("a failing go test returned nil; out %q", b.String())
	}
}

// With no -pkgs the listing and the run cover the whole module.
func TestTheDefaultPackagesAreTheWholeModule(t *testing.T) {
	var lists [][]string
	runner := func(args []string, w io.Writer) error {
		if args[1] == "-list" {
			lists = append(lists, args)
			io.WriteString(w, "TestA\nok  \tp\t1s\n")
			return nil
		}
		io.WriteString(w, "=== RUN   TestA\n")
		return nil
	}
	var out, errw bytes.Buffer
	if code := run([]string{"run", "-shard", "1", "-shards", "1", "--", "-race"}, &out, &errw, runner); code != 0 {
		t.Fatalf("code %d err %q", code, errw.String())
	}
	if len(lists) != 1 || strings.Join(lists[0], " ") != "test -list . -race ./..." {
		t.Fatalf("listing %q", lists)
	}
}

func goodRunner(args []string, w io.Writer) error {
	if args[1] == "-list" {
		io.WriteString(w, "TestA\nTestB\nok  \tp\t1s\n")
		return nil
	}
	io.WriteString(w, "=== RUN   TestA\n=== RUN   TestB\n")
	return nil
}

// -digest-file is what windows-all compares: it is written on success AND when
// the shard failed, and its failure to be written turns the shard red.
func TestRunWritesTheDigestFile(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "digest-1.txt")
	var out, errw bytes.Buffer
	if code := run([]string{"run", "-shard", "1", "-shards", "1", "-pkgs", "p", "-digest-file", f}, &out, &errw, goodRunner); code != 0 {
		t.Fatalf("code %d err %q", code, errw.String())
	}
	b, err := os.ReadFile(f)
	if err != nil || !strings.HasPrefix(string(b), "winshard-plan shard=1 shards=1 digest=") {
		t.Fatalf("digest file %q err %v", b, err)
	}
	// a failing shard still states its plan
	failing := func(args []string, w io.Writer) error {
		if args[1] == "-list" {
			return goodRunner(args, w)
		}
		io.WriteString(w, "=== RUN   TestA\n=== RUN   TestB\n--- FAIL: TestA (0.00s)\n")
		return errors.New("exit status 1")
	}
	f2 := filepath.Join(dir, "digest-f.txt")
	if code := run([]string{"run", "-shard", "1", "-shards", "1", "-pkgs", "p", "-digest-file", f2}, &out, &errw, failing); code != 1 {
		t.Fatalf("code %d", code)
	}
	b2, err := os.ReadFile(f2)
	if err != nil || string(b2) != string(b) {
		t.Fatalf("failing shard digest %q err %v, want %q", b2, err, b)
	}
	// an unwritable digest file is a failure
	bad := filepath.Join(dir, "no", "such", "dir", "d.txt")
	if code, _, e := runWith(t, goodRunner, "run", "-shard", "1", "-shards", "1", "-pkgs", "p", "-digest-file", bad); code != 1 || e == "" {
		t.Fatalf("code %d err %q", code, e)
	}
	// a shard that never got a plan writes none
	f3 := filepath.Join(dir, "digest-3.txt")
	if code, _, _ := call(t, "run", "-shard", "1", "-digest-file", f3); code != 1 {
		t.Fatalf("code %d", code)
	}
	if _, err := os.Stat(f3); err == nil {
		t.Fatal("a shard with no plan wrote a digest file")
	}
}

// mutate#108 N2: the file names the shard that wrote it, not shard 1.
func TestTheDigestFileNamesItsOwnShard(t *testing.T) {
	f := filepath.Join(t.TempDir(), "digest-2.txt")
	if code, _, e := runWith(t, goodRunner, "run", "-shard", "2", "-shards", "2", "-pkgs", "p", "-digest-file", f); code != 0 {
		t.Fatalf("code %d err %q", code, e)
	}
	b, err := os.ReadFile(f)
	if err != nil || !strings.HasPrefix(string(b), "winshard-plan shard=2 shards=2 digest=") {
		t.Fatalf("digest file %q err %v", b, err)
	}
}

func runWith(t *testing.T, r winshard.Runner, args ...string) (int, string, string) {
	t.Helper()
	var out, errw bytes.Buffer
	code := run(args, &out, &errw, r)
	return code, out.String(), errw.String()
}

func TestAgreeAcceptsOnePlanAndRefusesTheRest(t *testing.T) {
	d := strings.Repeat("a", 64)
	write := func(dir string, shard, n int, digest string) {
		name := filepath.Join(dir, "digest-"+string(rune('0'+shard))+".txt")
		if err := os.WriteFile(name, []byte(winshard.DigestFile(shard, n, digest)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	write(dir, 1, 2, d)
	write(dir, 2, 2, d)
	code, out, e := call(t, "agree", "-shards", "2", dir)
	if code != 0 || !strings.Contains(out, "2 shards agree") || e != "" {
		t.Fatalf("code %d out %q err %q", code, out, e)
	}
	// a shard that computed another plan
	other := t.TempDir()
	write(other, 1, 2, d)
	write(other, 2, 2, strings.Repeat("b", 64))
	if code, _, e := call(t, "agree", "-shards", "2", other); code != 1 || !strings.Contains(e, "shard 2 computed plan bbbbbbbbbbbb") || !strings.Contains(e, "shard 1 computed plan aaaaaaaaaaaa") {
		t.Fatalf("code %d err %q", code, e)
	}
	// a shard that sent nothing: missing digest = red
	missing := t.TempDir()
	write(missing, 1, 2, d)
	if code, _, e := call(t, "agree", "-shards", "2", missing); code != 1 || !strings.Contains(e, "shard 2 sent no plan digest") {
		t.Fatalf("code %d err %q", code, e)
	}
	// a directory with nothing in it
	if code, _, e := call(t, "agree", "-shards", "2", t.TempDir()); code != 1 || !strings.Contains(e, "sent no plan digest") {
		t.Fatalf("code %d err %q", code, e)
	}
	// a digest file that cannot be read
	unreadable := t.TempDir()
	if err := os.Mkdir(filepath.Join(unreadable, "digest-1.txt"), 0o755); err != nil {
		t.Fatal(err)
	}
	// (the read error itself is the reason, not a verdict of Agree about empty content)
	if code, _, e := call(t, "agree", "-shards", "1", unreadable); code != 1 || e == "" || strings.Contains(e, "not a plan digest file") {
		t.Fatalf("code %d err %q", code, e)
	}
	// a malformed glob is named, not mistaken for "no digest"
	if code, _, e := call(t, "agree", "-shards", "2", "["); code != 1 || e == "" || strings.Contains(e, "sent no plan digest") {
		t.Fatalf("code %d err %q", code, e)
	}
	if code, _, e := call(t, "agree"); code != 2 || !strings.Contains(e, "usage: winshard agree") {
		t.Fatalf("code %d err %q", code, e)
	}
	// a bad flag stops the command even when a directory follows it
	if code, o, e := call(t, "agree", "-bogus", dir); code != 2 || o != "" || !strings.Contains(e, "flag provided but not defined: -bogus") {
		t.Fatalf("code %d out %q err %q", code, o, e)
	}
}

func TestCostsConcatenatesSeveralLogs(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.txt"), filepath.Join(dir, "b.txt")
	// no trailing newline on the first: the logs must not fuse
	if err := os.WriteFile(a, []byte("--- PASS: TestA (1.00s)\nok  \tp\t1s"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, []byte("--- PASS: TestB (2.00s)\nok  \tq\t2s\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, e := call(t, "costs", a, b)
	if code != 0 || !strings.Contains(out, "p\tTestA\t1.00\n") || !strings.Contains(out, "q\tTestB\t2.00\n") {
		t.Fatalf("code %d out %q err %q", code, out, e)
	}
	if code, _, _ := call(t, "costs", a, b+".missing"); code != 1 {
		t.Fatalf("code %d", code)
	}
}

func TestGoRunnerRunsGo(t *testing.T) {
	var b bytes.Buffer
	if err := goRunner([]string{"version"}, &b); err != nil || !strings.HasPrefix(b.String(), "go version") {
		t.Fatalf("err %v out %q", err, b.String())
	}
}
