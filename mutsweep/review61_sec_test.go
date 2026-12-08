package main

// Security review of #61 (coverage selection), head 516ad0c.
//
// A selection-based mutant runs a command NOBODY RAN GREEN: the baseline is of
// the full command, the collection is of each test alone, and the mutant runs
// a third thing, `-run '^(A|C)$'`. mutate calls any non-zero exit of its command
// "caught" (main.go:113), so a selection that is red with NOTHING mutated files
// every refusal it serves as caught. The tests below are two ways to get there;
// each asserts the verdict a sweep WITHOUT -cover-select gives, as its control.

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
	"time"
)

// sweepBoth sweeps the module in dir with the full command and then with
// -cover-select, and returns both stdouts.
func sweepBoth(t *testing.T, dir string) (full, selected string) {
	t.Helper()
	for i, on := range []bool{false, true} {
		t.Setenv(recordsEnv, t.TempDir())
		cfg := config{dir: dir, runIn: dir, timeout: 3 * time.Minute, mutate: buildMutate(t), coverSelect: on}
		gs, _, err := collect(cfg)
		if err != nil || len(gs) != 1 {
			t.Fatalf("guards %v, err %v", gs, err)
		}
		var out, errOut bytes.Buffer
		sweep(cfg, gs, []string{"go", "test", "./..."}, &out, &errOut)
		if on && strings.Contains(errOut.String(), "UNAVAILABLE") {
			t.Fatalf("the selection fell back, so this measures nothing:\n%s", errOut.String())
		}
		if i == 0 {
			full = out.String()
		} else {
			selected = out.String()
		}
	}
	return full, selected
}

// FINDING 1. Every test passes alone, the full suite passes, and the SUBSET that
// covers the line fails with nothing mutated: TestA leaves state, TestB (which
// does not execute the line) clears it, TestC refuses to run on it. No test
// asserts anything about the guard, so the full command says SURVIVED.
func TestASelectionThatIsRedUnmutatedIsNotCaught(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	write(t, dir, "x.go", `package x

var dirty bool

func Poison()     { dirty = true }
func Heal()       { dirty = false }
func Dirty() bool { return dirty }

func F(n int) int {
	if n < 0 {
		return -1
	}
	return n
}
`)
	write(t, dir, "x_test.go", `package x

import "testing"

func TestA(t *testing.T) {
	_ = F(1)
	Poison()
}

func TestB(t *testing.T) { Heal() }

func TestC(t *testing.T) {
	_ = F(2)
	if Dirty() {
		t.Fatal("state left by an earlier test")
	}
}
`)
	full, selected := sweepBoth(t, dir)
	if !strings.Contains(full, "0 caught") || !strings.Contains(full, "1 survived") {
		t.Fatalf("control: the full command should let the guard survive:\n%s", full)
	}
	if !strings.Contains(selected, "2 test(s) selected") {
		t.Fatalf("the selection is not the two tests that execute the line:\n%s", selected)
	}
	if strings.Contains(selected, "1 caught") {
		t.Errorf("FALSE CAUGHT: nothing asserts on the guard (the full command says SURVIVED), "+
			"and the selection of two tests is red with nothing mutated:\n%s", selected)
	}
}

// FINDING 2. `go test -list` prints the test binary's own stdout too, and
// listedTests takes any spaceless line beginning with Test as a name. A line that
// is a valid pattern alone and not inside `^(...)$` passes the collection and
// breaks every selection it joins.
func TestAListedNameIsAnIdentifier(t *testing.T) {
	const junk = `TestOne|Test\Q`
	if _, err := regexp.Compile("^" + junk + "$"); err != nil {
		t.Fatalf("the junk must be valid alone: %v", err)
	}
	names := listedTests([]byte("TestOne\n" + junk + "\nok  \tx\t0.1s\n"))
	for _, n := range names {
		if n == junk {
			t.Errorf("listedTests kept %q, which is not a Go identifier", n)
		}
	}
	argv := testCmd{bin: "go", pkgs: []string{"."}}.selected(names)
	if _, err := regexp.Compile(argv[len(argv)-2]); err != nil {
		t.Errorf("the selection %q is not a pattern go test accepts: %v", argv[len(argv)-2], err)
	}
}

// The same, end to end: one line printed at init turns a guard no test asserts
// on from SURVIVED into caught.
func TestAPrintedLineDoesNotTurnASurvivorIntoCaught(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	write(t, dir, "x.go", `package x

func F(n int) int {
	if n < 0 {
		return -1
	}
	return n
}
`)
	write(t, dir, "x_test.go", `package x

import (
	"fmt"
	"testing"
)

func init() { fmt.Println("TestOne|Test\\Q") }

func TestOne(t *testing.T) { _ = F(1) }
`)
	full, selected := sweepBoth(t, dir)
	if !strings.Contains(full, "0 caught") || !strings.Contains(full, "1 survived") {
		t.Fatalf("control: the full command should let the guard survive:\n%s", full)
	}
	if strings.Contains(selected, "1 caught") {
		t.Errorf("FALSE CAUGHT: a line the test binary printed was taken for a test name, and the "+
			"selection it joined is a pattern go test refuses:\n%s", selected)
	}
}
