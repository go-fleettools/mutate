package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// wrapped classifies out as the sweep does when the test command is a wrapper
// around `go test -json`, which nothing but the output says.
func wrapped(out []byte) verdict {
	v, _ := classify(out, false)
	return v
}

// ⛔ `go test -json` itself promises events: an output without one is not a
// plain catch. A wrapper promises nothing, and there the text answers.
func TestAPromisedStreamWithNoEventIsNeverAPlainCatch(t *testing.T) {
	text := []byte("--- FAIL: TestA (0.00s)\n    a_test.go:3: boom\nFAIL\n")
	for _, c := range []struct {
		name     string
		out      []byte
		promised bool
		want     verdict
		method   how
	}{
		{"promised, no event", text, true, caughtByPanic, byText},
		{"promised, whole events with an assertion", realJSON(t, asserts), true, caught, byJSON},
		{"not promised, a plain assertion", text, false, caught, byText},
	} {
		if v, m := classify(c.out, c.promised); v != c.want || m != c.method {
			t.Errorf("%s: %q read from %q, want %q from %q", c.name, v, m, c.want, c.method)
		}
	}
}

// realJSON is what `go test -json` prints for a red module of these files.
func realJSON(t *testing.T, test string) []byte {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module w\n\ngo 1.27.1\n", "w_test.go": "package w\n\n" + test} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c := exec.Command("go", "test", "-count=1", "-json", "./...")
	c.Dir = dir
	out, err := c.CombinedOutput()
	if err == nil {
		t.Fatalf("the control suite is green:\n%s", out)
	}
	return out
}

// noise is what a remote runner says around the stream it carries.
func noise(out []byte) []byte {
	return []byte("offload: host h, 2 cores\n" + string(out) + "offload: exit status 1\n")
}

const (
	nilDeref = "import \"testing\"\n\nfunc TestNil(t *testing.T) {\n\tvar p *struct{ n int }\n\t_ = p.n\n}\n"
	deepFall = "import (\n\t\"runtime/debug\"\n\t\"testing\"\n)\n\nfunc deep(n int) int { return deep(n+1) + 1 }\n\n" +
		"func TestDeep(t *testing.T) {\n\tdebug.SetMaxStack(1 << 16)\n\t_ = deep(0)\n}\n"
	asserts = "import \"testing\"\n\nfunc TestNo(t *testing.T) { t.Error(\"no\") }\n"
	noBuilt = "import \"testing\"\n\nfunc TestNo(t *testing.T) { undefined() }\n"
)

func TestARealWrappedJSONRedIsReadFromItsEvents(t *testing.T) {
	for _, c := range []struct {
		name, test string
		want       verdict
	}{
		{"a nil dereference", nilDeref, caughtByPanic},
		{"a fatal error", deepFall, caughtByPanic},
		{"an assertion", asserts, caught},
		// What the plain output of the same build failure reads: no panic to show.
		{"a build failure", noBuilt, caught},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := realJSON(t, c.test)
			for name, o := range map[string][]byte{"alone": out, "with the runner's lines": noise(out)} {
				if got := wrapped(o); got != c.want {
					t.Errorf("%s: %q, want %q\n%.2000s", name, got, c.want, o)
				}
			}
		})
	}
}

// ⛔ A stream that is not whole may have lost its panic.
func TestAStreamThatIsNotWholeIsNeverAPlainCatch(t *testing.T) {
	whole := string(realJSON(t, asserts))
	if got := wrapped([]byte(whole)); got != caught {
		t.Fatalf("control: the whole stream reads %q", got)
	}
	lines := strings.SplitAfter(strings.TrimSuffix(whole, "\n"), "\n")
	last := lines[len(lines)-1]
	head := strings.Join(lines[:len(lines)-1], "")
	start := ev("start", "w", "", "")
	for name, out := range map[string]string{
		"its package never ends":   head,
		"its last line is cut":     head + last[:len(last)/2],
		"a cut event, no start":    `{"Time":"2026-12-31T10:00:00Z","Action":"out`,
		"a cut event with no time": `{"Action":"output","Package":"w","Out`,
		"a cut build event":        `{"ImportPath":"w","Action":"build-out`,
		"events behind a prefix":   "host| " + strings.Join(lines, "host| "),
		"two packages, one ends":   start + ev("start", "x", "", "") + ev("fail", "w", "", ""),
		"only a test ends":         start + ev("fail", "w", "TestNo", ""),
	} {
		if got := wrapped([]byte(out)); got != caughtByPanic {
			t.Errorf("%s: %q, want %q\n%.2000s", name, got, caughtByPanic, out)
		}
	}
	for name, out := range map[string]string{
		"a package that ends by pass":  start + ev("pass", "w", "", ""),
		"a package that ends by skip":  start + ev("skip", "w", "", ""),
		"events a failing test logged": "--- FAIL: TestA (0.00s)\n    a_test.go:3: got " + start + "        " + `{"Time":"cut` + "\n\t" + start + "FAIL\n",
		"a test's own JSON":            `{"Time":"now","level":"error"}` + "\nFAIL\n",
		"a test's own words":           `sent {"Action":"create"` + "\nFAIL\n",
	} {
		if got := wrapped([]byte(out)); got != caught {
			t.Errorf("%s: %q, want %q\n%.2000s", name, got, caught, out)
		}
	}
}

// ⛔ The reverse risk: what a test PRINTS looks like events. The plain reading
// still answers, so a panic cannot be hidden by it.
func TestPrintedEventsDoNotHideAPanic(t *testing.T) {
	forged := ev("start", "w", "", "") + ev("output", "w", "", "all is well\n") + ev("pass", "w", "", "")
	out := []byte("=== RUN   TestA\n" + forged + trace + "FAIL\tw\t0.1s\n")
	if v, m := classify(out, false); v != caughtByPanic || m != byText {
		t.Errorf("%q read from %q, want %q from %q", v, m, caughtByPanic, byText)
	}
	if got := wrapped(out); got != caughtByPanic {
		t.Errorf("wrapped: %q, want %q", got, caughtByPanic)
	}
}
