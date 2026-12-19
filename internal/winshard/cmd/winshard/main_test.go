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

func TestGoRunnerRunsGo(t *testing.T) {
	var b bytes.Buffer
	if err := goRunner([]string{"version"}, &b); err != nil || !strings.HasPrefix(b.String(), "go version") {
		t.Fatalf("err %v out %q", err, b.String())
	}
}
