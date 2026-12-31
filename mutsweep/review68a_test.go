package main

import (
	"os"
	"testing"
)

// Real go1.27.4 output (`go test -trimpath .`): a fuzz test whose BODY panics
// (seed construction calls the mutated code) after logging one f.Logf line. Its
// panic goes through testing.fRunner.func1, not tRunner.func1, so testOwnsPanic
// says "not the test's", the panic moves to the package, FuzzDecode's progress
// log is marked finished, and decide reads it as an assertion.
const fuzzBodyPanic = `--- FAIL: FuzzDecode (0.00s)
    fx_test.go:8: seeding 1 inputs
panic: runtime error: index out of range [3] with length 1 [recovered, repanicked]

goroutine 19 [running]:
testing.fRunner.func1.2({0x1011fc280, 0x4a6f2ffa8030})
	testing/fuzz.go:697 +0x14c
testing.fRunner.func1()
	testing/fuzz.go:700 +0x228
panic({0x1011fc280?, 0x4a6f2ffa8030?})
	runtime/panic.go:859 +0x120
fx.decode(...)
	fx/fx_test.go:5
fx.FuzzDecode(0x4a6f2ffe8008?)
	fx/fx_test.go:9 +0x54
testing.fRunner(0x4a6f2ffe8008, 0x101207710)
	testing/fuzz.go:738 +0xa0
created by testing.runFuzzTests in goroutine 1
	testing/fuzz.go:537 +0x73c
FAIL	fx	0.179s
FAIL
`

func TestReview68AFuzzBodyPanicStaysAPanic(t *testing.T) {
	if v, _ := classify([]byte(fuzzBodyPanic), false); v != caughtByPanic {
		t.Errorf("plain: a fuzz test that panicked itself read as %q, want %q", v, caughtByPanic)
	}
	if js, err := os.ReadFile("/Users/david_delavennat/Documents/VCS/GIT/localhost/review68-opusA/fuzz-json.txt"); err == nil {
		v, m := classify(js, true)
		t.Logf("same suite under -json: %q (%s)", v, m)
	}
}
