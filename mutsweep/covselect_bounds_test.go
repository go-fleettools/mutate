package main

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// The selected command is a command nobody ran green: it is run once, unmutated,
// per distinct selection, and a red one is not trusted.
func TestAGreenSelectionIsRunOncePerDistinctSelection(t *testing.T) {
	old := runTool
	defer func() { runTool = old }()
	var calls int
	var red bool
	runTool = func(ctx context.Context, dir string, argv []string) ([]byte, error) {
		calls++
		if red {
			return nil, errors.New("red")
		}
		return nil, nil
	}
	s := &selection{tc: testCmd{bin: "go", pkgs: []string{"."}}}
	cfg := config{dir: t.TempDir(), timeout: time.Minute}
	if !s.green(cfg, []string{"TestA", "TestB"}) || !s.green(cfg, []string{"TestA", "TestB"}) || calls != 1 {
		t.Errorf("a green selection ran %d times, want 1", calls)
	}
	red = true
	if s.green(cfg, []string{"TestC"}) || s.green(cfg, []string{"TestC"}) || calls != 2 {
		t.Errorf("a red selection must be refused once and remembered (calls %d)", calls)
	}
}

func TestACommandThatPrintsTooMuchIsCutAndSaid(t *testing.T) {
	out, err := runBoundedMax(context.Background(), exec.Command("go", "version"), 5)
	if !errors.Is(err, errOutputCap) || len(out) != 5 {
		t.Errorf("out %q err %v", out, err)
	}
	// A failure keeps its own error.
	out, err = runBoundedMax(context.Background(), exec.Command("go", "nosuchverb"), 5)
	if err == nil || errors.Is(err, errOutputCap) || len(out) != 5 {
		t.Errorf("out %q err %v", out, err)
	}
}

// sweepSmall sweeps a one-guard module with -cover-select and returns the log.
func sweepSmall(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	write(t, dir, "x.go", "package x\n\nfunc F(n int) int {\n\tif n < 0 {\n\t\treturn -1\n\t}\n\treturn n\n}\n")
	write(t, dir, "x_test.go", "package x\n\nimport \"testing\"\n\nfunc TestNeg(t *testing.T) {\n\tif F(-5) != -1 {\n\t\tt.Fatal(\"F\")\n\t}\n}\n")
	_, log, _ := sweepVerdicts(t, dir, true)
	return log
}

func TestALongSelectionRunsTheFullCommand(t *testing.T) {
	old := maxRunPattern
	defer func() { maxRunPattern = old }()
	maxRunPattern = 3
	if log := sweepSmall(t); !strings.Contains(log, "command line too long: full command") || !strings.Contains(log, "caught") {
		t.Errorf("%s", log)
	}
}

// The bound is on the whole command line, and under the Windows limit of 32767.
func TestTheCommandLineBoundFitsWindows(t *testing.T) {
	if maxRunPattern >= 32767 {
		t.Fatalf("maxRunPattern %d leaves no room under 32767", maxRunPattern)
	}
	if n := commandLineLen([]string{"go", "test", "./..."}); n != 5+7+8 {
		t.Errorf("commandLineLen = %d", n)
	}
	// Each quote and each backslash may be doubled by Windows quoting.
	if n := commandLineLen([]string{`a"\`}); n != 3+3+2 {
		t.Errorf("commandLineLen of a quoted word = %d", n)
	}
	// One test name that alone fills the bound makes the whole line exceed it.
	long := strings.Repeat("a", maxRunPattern-10)
	if commandLineLen([]string{"go", "test", "-run", long}) <= maxRunPattern {
		t.Errorf("a pattern of %d with the other arguments fits in %d", len(long), maxRunPattern)
	}
	if commandLineLen([]string{"go", "test", "-run", strings.Repeat("a", maxRunPattern-22)}) > maxRunPattern {
		t.Errorf("a line at the bound is refused")
	}
}

// The bound counts mutate's whole argument list: the guard's own text, the
// file path and the prefix as well as the go test line.
func TestTheBoundCountsMutatesWholeArgv(t *testing.T) {
	cfg := config{dir: "d", runIn: "d", mutate: "mutate"}
	g := guard{file: "x.go", from: strings.Repeat("f", maxRunPattern), to: ""}
	if !tooLong(cfg, g, []string{"go", "test"}) {
		t.Error("a guard as long as the bound fits beside the command")
	}
	g.from = "if x {"
	if tooLong(cfg, g, []string{"go", "test"}) {
		t.Error("a short guard and command are too long")
	}
	// The alternative mutation is the one that is long.
	g.altFrom, g.altTo = strings.Repeat("f", maxRunPattern), ""
	if !tooLong(cfg, g, []string{"go", "test"}) {
		t.Error("the alternative mutation's length is not counted")
	}
}

func TestACollectionPastItsBoundsIsIncomplete(t *testing.T) {
	oldT, oldO := maxCollection, maxCollectOutput
	defer func() { maxCollection, maxCollectOutput = oldT, oldO }()
	maxCollection = -1
	if log := sweepSmall(t); !strings.Contains(log, "UNAVAILABLE") || !strings.Contains(log, "the collection exceeded") {
		t.Errorf("time: %s", log)
	}
	maxCollection, maxCollectOutput = oldT, 1
	if log := sweepSmall(t); !strings.Contains(log, "UNAVAILABLE") || !strings.Contains(log, "printed more than the collection allows") {
		t.Errorf("output: %s", log)
	}
}
