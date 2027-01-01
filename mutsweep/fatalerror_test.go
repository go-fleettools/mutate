package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The runtime ends a program by `fatal error: ` as well as by `panic: `: a stack
// overflow, a deadlock, and on Windows a nil dereference whose exception does not fit in
// the goroutine's stack (runtime/signal_windows.go, sigtrampgo). No assertion spoke, so it
// is a PANIC red, not a catch.

const fatalTrace = `fatal error: exception dispatched below goroutine stack bottom

runtime stack:
runtime.throw({0x7ff6d1, 0x32})
	C:/go/src/runtime/panic.go:1229 +0x4d fp=0xc000067f10 sp=0xc000067ee0 pc=0x7ff6d1

goroutine 7 gp=0xc000003dc0 m=0 mp=0x7ff6e0 [running]:
g.TestGet(0xc000136000)
	C:/work/g_test.go:9 +0x1d
`

// runtime.winthrow and runtime.fatalsignal: no `panic: ` and no `fatal error: `.
const exceptionTrace = `Exception 0xc0000005 0x0 0x0 0x7ff6d1
PC=0x7ff6d1

goroutine 7 gp=0xc000003dc0 m=0 mp=0x7ff6e0 [running]:
g.TestGet(0xc000136000)
	C:/work/g_test.go:9 +0x1d
`

func TestAFatalErrorOfTheRuntimeIsReadAsAPanic(t *testing.T) {
	for _, tt := range []struct {
		name, out string
		want      verdict
	}{
		{"alone", fatalTrace + "FAIL\tg\t0.3s\nFAIL\n", caughtByPanic},
		{"an exception", exceptionTrace + "FAIL\tg\t0.3s\nFAIL\n", caughtByPanic},
		{"an exception, after the assertion of a test that finished",
			"--- FAIL: TestA (0.00s)\n    g_test.go:5: wrong\n" + exceptionTrace + "FAIL\tg\t0.3s\n", caught},
		{"with -v, after a log of the test it ends",
			"=== RUN   TestGet\n    g_test.go:8: progress\n" + fatalTrace + "FAIL\tg\t0.3s\n", caughtByPanic},
		// A test the fatal error ends prints no --- FAIL block: this one is another's.
		{"after the assertion of a test that finished",
			"--- FAIL: TestA (0.00s)\n    g_test.go:5: wrong\n" + fatalTrace + "FAIL\tg\t0.3s\n", caught},
		{"the words, with no trace",
			"--- FAIL: TestA (0.00s)\n    g_test.go:5: wrong\nfatal error: said by the code\nFAIL\nFAIL\tg\t0.3s\n", caught},
		{"the words, with no trace and no end of the binary",
			"--- FAIL: TestA (0.00s)\n    g_test.go:5: wrong\nfatal error: said by the code\nFAIL\tg\t0.3s\n", caughtByPanic},
		{"the words inside a line",
			"--- FAIL: TestA (0.00s)\n    g_test.go:5: got fatal error: x\ngoroutine 7 [running]:\nFAIL\tg\t0.3s\n", caught},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got, _ := classify([]byte(tt.out), false); got != tt.want {
				t.Errorf("%s, want %s", got, tt.want)
			}
		})
	}
}

// What the runtime of this machine prints, not a copy of it.
func TestARealFatalErrorIsReadAsAPanic(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"go.mod": "module g\n\ngo 1.21\n",
		"g_test.go": `package g

import (
	"runtime/debug"
	"testing"
)

func deep(n int) int { return deep(n+1) + 1 }

func TestDeep(t *testing.T) {
	debug.SetMaxStack(1 << 16)
	_ = deep(0)
}
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"test", "./..."}, {"test", "-v", "./..."}, {"test", "-json", "./..."}} {
		c := exec.Command("go", args...)
		c.Dir = dir
		out, err := c.CombinedOutput()
		if err == nil {
			t.Fatalf("%v: the control suite is green", args)
		}
		if got, _ := classify(out, args[1] == "-json"); got != caughtByPanic {
			t.Errorf("%v: %s, want %s\n%.600s", args, got, caughtByPanic, out)
		}
	}
}
