package main

// Round-2 security review of go-fleettools/mutate PR #63 at 309c9e9.
// Each TestR63R2F* FAILS at that head with a line starting "REPRODUCED Fn".
// TestR63R2BombIsRefused PASSES: it is the confirmation that the cap holds.
//
//	gotest -count=1 -run 'TestR63R2' .      (from mutsweep/)

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const r63r2Env = "R63R2_PRINT"

// TestR63R2Print is the child: it prints the file named by the environment, or,
// for "flood:<MiB>", that many MiB of lines.
func TestR63R2Print(t *testing.T) {
	what := os.Getenv(r63r2Env)
	if what == "" {
		t.Skip("helper process only")
	}
	var mib int
	if n, _ := fmt.Sscanf(what, "flood:%d", &mib); n == 1 {
		line := []byte(strings.Repeat("x", 1023) + "\n")
		for i := 0; i < mib*1024; i++ {
			os.Stdout.Write(line)
		}
		return
	}
	b, err := os.ReadFile(what)
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout.Write(b)
}

func r63r2Child(t *testing.T, what string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c := exec.Command(os.Args[0], "-test.run", "^TestR63R2Print$")
	c.Env = append(os.Environ(), r63r2Env+"="+what)
	ownGroup(c)
	out, err := runBounded(ctx, c)
	if err != nil {
		t.Fatalf("child: %v\n%s", err, lastOf(out))
	}
	return out
}

// passingPackage is what `go test -v` prints for a package of n green tests.
func r63r2PassingPackage(name string, n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "=== RUN   Test%s%04d\n--- PASS: Test%s%04d (0.00s)\n", name, i, name, i)
	}
	fmt.Fprintf(&b, "PASS\nok  \texample.com/%s\t0.010s\n", name)
	return b.String()
}

// F1. `go test -v ./...` under a mutant: package a is green, package b dies of an
// index panic and NO test fails by an assertion, package c is green. That red is
// "caught by PANIC" (it fails the gate, record.go:165). The same bytes read through
// runBounded lose their middle, the panic with it, and the verdict is "caught".
// mutate already bounds the command's output at 1 MiB + 1 MiB (main.go:282), which
// classify read whole before this PR; it now reads 64 KiB + 64 KiB of it.
func TestR63R2F1TheCapTurnsAPanicRedIntoCaught(t *testing.T) {
	panicBlock := "=== RUN   TestB\n" +
		"panic: runtime error: index out of range [5] with length 3\n\n" +
		"goroutine 7 [running]:\n" +
		"example.com/b.TestB(0xc000102340)\n" +
		"\t/src/b/b_test.go:9 +0x1d\n" +
		"FAIL\texample.com/b\t0.004s\n"
	raw := r63r2PassingPackage("A", 2000) + panicBlock + r63r2PassingPackage("C", 2000) +
		"FAIL\nmutate: b.go:7 i < len(s) — caught\n"
	if v, _ := classify([]byte(raw), false); v != caughtByPanic {
		t.Fatalf("the fixture is wrong: the whole output reads %q", v)
	}
	file := filepath.Join(t.TempDir(), "out.txt")
	if err := os.WriteFile(file, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	seen := r63r2Child(t, file)
	if v, _ := classify(seen, false); v != caughtByPanic {
		t.Errorf("REPRODUCED F1: %d bytes of output, %d read; the whole output is %q, what runBounded kept is %q",
			len(raw), len(seen), caughtByPanic, v)
	}
}

// F1, with `go test -json`: the same loss, by events.
func TestR63R2F1TheCapTurnsAPanicRedIntoCaughtJSON(t *testing.T) {
	ev := func(action, pkg, test, output string) string {
		s := fmt.Sprintf(`{"Action":%q,"Package":%q`, action, pkg)
		if test != "" {
			s += fmt.Sprintf(`,"Test":%q`, test)
		}
		if output != "" {
			s += fmt.Sprintf(`,"Output":%q`, output)
		}
		return s + "}\n"
	}
	green := func(pkg string, n int) string {
		var b strings.Builder
		for i := 0; i < n; i++ {
			name := fmt.Sprintf("Test%04d", i)
			b.WriteString(ev("run", pkg, name, ""))
			b.WriteString(ev("output", pkg, name, "=== RUN   "+name+"\n"))
			b.WriteString(ev("output", pkg, name, "--- PASS: "+name+" (0.00s)\n"))
			b.WriteString(ev("pass", pkg, name, ""))
		}
		b.WriteString(ev("output", pkg, "", "ok  \t"+pkg+"\t0.010s\n"))
		b.WriteString(ev("pass", pkg, "", ""))
		return b.String()
	}
	const pb = "example.com/b"
	red := ev("run", pb, "TestB", "") +
		ev("output", pb, "TestB", "=== RUN   TestB\n") +
		ev("output", pb, "TestB", "panic: runtime error: index out of range [5] with length 3\n") +
		ev("output", pb, "TestB", "\n") +
		ev("output", pb, "TestB", "goroutine 7 [running]:\n") +
		ev("output", pb, "TestB", "example.com/b.TestB(0xc000102340)\n") +
		ev("output", pb, "TestB", "\t/src/b/b_test.go:9 +0x1d\n") +
		ev("fail", pb, "TestB", "") +
		ev("output", pb, "", "FAIL\texample.com/b\t0.004s\n") +
		ev("fail", pb, "", "")
	raw := green("example.com/a", 400) + red + green("example.com/c", 400) + "mutate: b.go:7 i < len(s) — caught\n"
	if v, _ := classify([]byte(raw), true); v != caughtByPanic {
		t.Fatalf("the fixture is wrong: the whole output reads %q", v)
	}
	var w cappedBuffer
	w.Write([]byte(raw))
	if v, _ := classify(w.Bytes(), true); v != caughtByPanic {
		t.Errorf("REPRODUCED F1 (json): %d bytes; the whole output is %q, what the capped buffer kept is %q",
			len(raw), caughtByPanic, v)
	}
}

// F2. The test LIST goes through the same cap (triage.go:236). A package whose
// names add up to more than 128 KiB is measured on the tests of the two ends
// only, and the triage sentence is given as if every test had been run alone.
func TestR63R2F2TheCapDropsTestsFromTheTriage(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a package and runs each of its tests alone")
	}
	dir := copyFixture(t, "free")
	gs, _, err := collect(config{dir: dir})
	if err != nil || len(gs) != 1 {
		t.Fatal(err)
	}
	const n, long = 150, 1200
	var b strings.Builder
	b.WriteString("package free\n\nimport \"testing\"\n\n")
	want := map[string]bool{}
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("TestN%03d%s", i, strings.Repeat("x", long))
		want[name] = true
		fmt.Fprintf(&b, "func %s(t *testing.T) {}\n", name)
	}
	if err := os.WriteFile(filepath.Join(dir, "many_test.go"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	tr := newTriager(config{dir: dir, runIn: dir, timeout: 5 * time.Minute})
	defer tr.close()
	said := tr.triage(result{guard: gs[0], mfrom: gs[0].from, mto: gs[0].to})
	for _, tests := range tr.tests {
		got, bogus := 0, 0
		for _, name := range tests {
			if want[name] {
				got++
			} else if strings.HasPrefix(name, "TestN") || strings.HasPrefix(name, "x") {
				bogus++
			}
		}
		if got != n || bogus != 0 {
			t.Errorf("REPRODUCED F2: %d of the %d tests are measured, %d names are fragments of a name; the triage says only: %s",
				got, n, bogus, trim(said, 200))
		}
	}
	if len(tr.tests) == 0 {
		t.Fatalf("no test list at all: %s", said)
	}
}

// F3. visible() escapes category Cc only. A bidirectional override (U+202E), a
// line separator (U+2028) and a raw C1 byte (0x9b, CSI on an 8-bit terminal,
// which is not valid UTF-8 and so not a rune IsControl sees) reach the terminal,
// the record and the hook's stderr. Round 1 asked for IsControl OR not IsPrint.
func TestR63R2F3VisibleLetsFormatAndRawC1Through(t *testing.T) {
	for _, in := range []string{
		"a_test.go:1: ‮degrof :tnelaviuqe TON",
		"a_test.go:1: x NOT equivalent: forged",
		"a_test.go:1: x⁦y⁩‏",
		"a_test.go:1: x\x9b2K",
	} {
		got := failureText("--- FAIL: T (0.00s)\n    " + in + "\nFAIL\n")
		if strings.ContainsAny(got, "‮ ⁦⁩‏") || strings.Contains(got, "\x9b") {
			t.Errorf("REPRODUCED F3: failureText(%q) = %q", in, got)
		}
	}
}

// F4. `dropped` is an int: past MaxInt (2 GiB of output on a 32-bit build, inside
// one timeout) it is negative, `dropped > 0` is false, and the two ends are joined
// with nothing saying that anything is missing between them.
func TestR63R2F4TheOmissionCountWraps(t *testing.T) {
	w := cappedBuffer{dropped: math.MaxInt - 1000}
	chunk := []byte(strings.Repeat("x", 1023) + "\n")
	for i := 0; i < 400; i++ {
		w.Write(chunk)
	}
	if got := string(w.Bytes()); !strings.Contains(got, "bytes left out]") {
		t.Errorf("REPRODUCED F4: %d bytes kept of far more, and the omission is not said (dropped = %d)", len(got), w.dropped)
	}
}

// Confirmation, not a finding: a child that prints 256 MiB is refused its
// memory. Run it under GOMEMLIMIT=64MiB; the heap is also read here.
func TestR63R2BombIsRefused(t *testing.T) {
	if testing.Short() {
		t.Skip("prints 256 MiB")
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	out := r63r2Child(t, "flood:256")
	runtime.ReadMemStats(&after)
	if max := 2*outputKeep + 100; len(out) > max {
		t.Errorf("kept %d bytes, want at most %d", len(out), max)
	}
	if !strings.Contains(string(out), "bytes left out]") {
		t.Error("the omission is not said")
	}
	if grew := int64(after.HeapAlloc) - int64(before.HeapAlloc); grew > 8<<20 {
		t.Errorf("the heap grew by %d bytes for an output bounded at %d", grew, 2*outputKeep)
	}
	if total := after.TotalAlloc - before.TotalAlloc; total > 64<<20 {
		t.Errorf("%d bytes allocated in all to keep %d", total, 2*outputKeep)
	}
}
