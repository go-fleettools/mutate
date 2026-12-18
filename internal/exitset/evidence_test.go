package exitset

import (
	"fmt"
	"strings"
	"testing"
)

// The cases that cannot panic come first: a mutant that removes the guard of Sub
// must go red by one of THESE assertions, not by the index panic of a short command.
func TestSubOfAnotherCommand(t *testing.T) {
	if got := Sub([]string{"make", "test"}); got != "" {
		t.Errorf("make test: %q, want \"\"", got)
	}
}

func TestSub(t *testing.T) {
	for _, tt := range []struct {
		cmd  []string
		want string
	}{
		{[]string{"go", "test", "./..."}, "test"},
		{[]string{"/usr/local/go/bin/go", "run", "."}, "run"},
		{[]string{"go.exe", "test"}, "test"},
		{[]string{"go"}, ""},
		{nil, ""},
		// The go command behind a global flag or a wrapper is still the go command.
		{[]string{"go", "-C", ".", "test", "./..."}, "test"},
		{[]string{"go", "-C=dir", "test"}, "test"},
		{[]string{"env", "GOFLAGS=-mod=mod", "go", "test", "./..."}, "test"},
		{[]string{"nice", "-n", "5", "go1.27.4", "test"}, "test"},
		{[]string{"/bin/time", "go", "run", "."}, "run"},
		{[]string{"gotest", "TestX", "./..."}, "test"},
		{[]string{"go", "-C"}, ""},
		// ⛔ R1: an assignment whose value ends in /go is not the go command.
		{[]string{"env", "GOPATH=/home/u/go", "go", "test", "./..."}, "test"},
		{[]string{"env", "GOROOT=/usr/local/go", "go", "run", "."}, "run"},
		{[]string{"env", "GOBIN=/x/go1.27", "go", "test"}, "test"},
		{[]string{"GOPATH=/home/u/go", "go", "test"}, "test"},
		{[]string{"env", "GOPATH=/home/u/go", "gotest", "./..."}, "test"},
		// A path argument ending in /go in front of the real command.
		{[]string{"wrap", "/home/u/go", "go", "test"}, "test"},
		{[]string{"env", "GOPATH=/home/u/go"}, ""},
		// ⛔ L1: a word is the go command only in command position, followed by a
		// go subcommand; `/go` inside a wrapper's argument is a path.
		{[]string{"docker", "run", "-v", "/src:/go", "golang:1.27", "go", "test", "./..."}, "test"},
		{[]string{"docker", "run", "-w", "/go", "golang", "go", "test"}, "test"},
		{[]string{"docker", "run", "-w", "/go", "golang"}, ""},
		{[]string{"go1.28rc1", "test"}, "test"},
		{[]string{"go1.28beta2", "test"}, "test"},
		{[]string{"gotip", "test"}, "test"},
		{[]string{"GO.EXE", "test"}, "test"},
		{[]string{"GO", "run", "."}, "run"},
		// ⛔ N-A: no earlier go-like word answers for the real command.
		{[]string{"docker", "run", "-v", "/src:/go", "IMG", "env", "CGO_ENABLED=0", "go", "test", "./..."}, "test"},
		{[]string{"docker", "run", "-v", "/src:/go", "--name", "build", "IMG", "go", "test"}, "test"},
		{[]string{"docker", "run", "-w", "/go", "--rm", "IMG", "env", "go", "test"}, "test"},
		{[]string{"env", "-u", "go", "env", "go", "test", "./..."}, "test"},
		{[]string{"go", "run", ".", "test"}, "run"},
	} {
		if got := Sub(tt.cmd); got != tt.want {
			t.Errorf("%v: %q, want %q", tt.cmd, got, tt.want)
		}
	}
}

func TestShowsFailure(t *testing.T) {
	for _, tt := range []struct {
		name, out string
		want      bool
	}{
		{"fail line", "--- FAIL: TestF (0.00s)\n    x_test.go:9: want true\nFAIL\n", true},
		{"subtest fail", "    --- FAIL: TestF/sub (0.00s)\nFAIL\n", true},
		{"panic", "panic: boom\n\ngoroutine 7 [running]:\n", true},
		{"json fail event", `{"Action":"fail","Package":"x","Test":"TestF","Elapsed":0}` + "\n", true},
		{"json panic", `{"Action":"output","Package":"x","Test":"TestF","Output":"panic: boom\n"}` + "\n", true},
		{"killed binary", "signal: killed\nFAIL\tx\t0.2s\nFAIL\n", false},
		{"stack overflow", "runtime: goroutine stack exceeds 1000000000-byte limit\nfatal error: stack overflow\n\ngoroutine 7 [running]:\nFAIL\tx\t1.2s\nFAIL\n", true},
		{"json stack overflow", `{"Action":"output","Package":"x","Output":"fatal error: stack overflow\n"}` + "\n", true},
		{"log.Fatal", "2026/12/06 01:00:00 bad\nexit status 1\nFAIL\tx\t0.2s\nFAIL\n", true},
		{"json log.Fatal", `{"Action":"output","Package":"x","Output":"FAIL\tx\t0.2s\n"}` + "\n" + `{"Action":"fail","Package":"x","Elapsed":0.2}` + "\n", true},
		{"build failed", "FAIL\tx [build failed]\nFAIL\n", false},
		{"setup failed", "FAIL\tx [setup failed]\nFAIL\n", false},
		{"json build failed", `{"Action":"output","Package":"x","Output":"FAIL\tx [build failed]\n"}` + "\n" + `{"Action":"fail","Package":"x","Elapsed":0}` + "\n", false},
		{"json killed binary", `{"Action":"output","Package":"x","Output":"signal: killed\n"}` + "\n" + `{"Action":"output","Package":"x","Output":"FAIL\tx\t0.2s\n"}` + "\n", false},
		// ⛔ A timeout is a slow suite, not a failed test, even beside a panic line.
		{"timeout", "panic: test timed out after 2s\n\trunning tests:\n\t\tTestF (2s)\nFAIL\tx\t2.1s\n", false},
		// ⛔ L2: a test that failed BEFORE the timeout is a verdict.
		{"timeout after a failed test", "--- FAIL: TestG (0.00s)\npanic: test timed out after 2s\n", true},
		{"json timeout after a failed test", `{"Action":"output","Package":"x","Output":"--- FAIL: TestG (0.00s)\n"}` + "\n" + `{"Action":"output","Package":"x","Output":"panic: test timed out after 2s\n"}` + "\n", true},
		{"json timeout, test2json fail event only", `{"Action":"output","Package":"x","Output":"panic: test timed out after 2s\n"}` + "\n" + `{"Action":"fail","Package":"x","Test":"TestSlow","Elapsed":2}` + "\n", false},
		{"json timeout", `{"Action":"output","Package":"x","Output":"panic: test timed out after 2s\n"}` + "\n", false},
		// ⛔ R2: a partial line before the panic puts it mid-line, in text and in -json.
		{"timeout after a partial line", "working...panic: test timed out after 2s\nFAIL\tx\t2.0s\n", false},
		{"json timeout after a partial line", `{"Action":"output","Package":"x","Output":"working...panic: test timed out after 2s\n"}` + "\n" + `{"Action":"output","Package":"x","Output":"FAIL\tx\t2.0s\n"}` + "\n", false},
		{"killed after a partial line", "working...signal: killed\nFAIL\tx\t0.2s\n", false},
		// ⛔ R4: go test's own SIGQUIT of a binary that outlives -timeout.
		{"SIGQUIT", "SIGQUIT: quit\nPC=0x1 m=0\n\nexit status 2\nFAIL\tx\t1.0s\n", false},
		{"test killed", "*** Test killed with quit: ran too long (1s).\nFAIL\tx\t1.0s\n", false},
		{"json SIGQUIT", `{"Action":"output","Package":"x","Output":"SIGQUIT: quit\n"}` + "\n" + `{"Action":"output","Package":"x","Output":"PC=0x1 m=0\n"}` + "\n" + `{"Action":"output","Package":"x","Output":"FAIL\tx\t1.0s\n"}` + "\n", false},
		// ⛔ D3: a pty writes \r\n; a killed run is still a kill.
		{"CRLF killed", "signal: killed\r\nFAIL\tx\t0.2s\r\n", false},
		{"CRLF SIGQUIT", "SIGQUIT: quit\r\nPC=0x1 m=0\r\n\r\nexit status 2\r\nFAIL\tx\t1.0s\r\n", false},
		{"CRLF failed test", "--- FAIL: TestA (0.00s)\r\nFAIL\tx\t1.0s\r\n", true},
		// ⛔ R6-1: a pty writes \r\n after each -json event, too.
		{"json CRLF killed", `{"Action":"output","Package":"x","Output":"signal: killed\n"}` + "\r\n" + `{"Action":"output","Package":"x","Output":"FAIL\tx\t0.2s\n"}` + "\r\n", false},
		{"json CRLF SIGQUIT", `{"Action":"output","Package":"x","Output":"SIGQUIT: quit\n"}` + "\r\n" + `{"Action":"output","Package":"x","Output":"PC=0x1 m=0\n"}` + "\r\n" + `{"Action":"output","Package":"x","Output":"FAIL\tx\t1.0s\n"}` + "\r\n", false},
		{"json CRLF killed at the end", `{"Action":"output","Package":"x","Output":"signal: killed\n"}` + "\r\n", false},
		// ⛔ L1: a printed `SIGHUP: received` then log.Fatal is a failure, not a kill.
		{"SIG word then log.Fatal", "SIGHUP: received\nexit status 1\nFAIL\tx\t0.2s\n", true},
		// ⛔ D2: `signal: ` inside a message is not the binary's end.
		{"signal word then log.Fatal", "handler got signal: hangup\nexit status 1\nFAIL\tx\t0.2s\n", true},
		{"json signal word then log.Fatal", `{"Action":"output","Package":"x","Output":"got signal: hangup\n"}` + "\n" + `{"Action":"output","Package":"x","Output":"exit status 1\n"}` + "\n" + `{"Action":"output","Package":"x","Output":"FAIL\tx\t0.2s\n"}` + "\n", true},
		// ⛔ N-C: SIGABRT has the SIGQUIT shape.
		{"SIGABRT", "SIGABRT: abort\nPC=0x1 m=0\n\nexit status 2\nFAIL\tx\t1.0s\n", false},
		{"nil dereference is a panic", "--- FAIL: TestN (0.00s)\npanic: runtime error [recovered]\n\t[signal SIGSEGV: segmentation violation]\nFAIL\tx\t1.0s\n", true},
		{"core dumped", "signal: aborted (core dumped)\nFAIL\tx\t0.2s\n", false},
		{"json package fail", `{"Action":"fail","Package":"x","Elapsed":0}` + "\n", false},
		{"word in a log", "    x_test.go:3: the panic: word and --- FAIL: mid-line\n", false},
		{"empty", "", false},
	} {
		if got := ShowsFailure([]byte(tt.out)); got != tt.want {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestSuspect(t *testing.T) {
	for n, want := range map[int]bool{0: false, 1: false, 2: false, 63: false, 64: true, 78: true, 79: false, 125: false, 126: true, 255: true} {
		if got := Suspect(n); got != want {
			t.Errorf("%d: %v, want %v", n, got, want)
		}
	}
}

func TestChildStatus(t *testing.T) {
	for _, tt := range []struct {
		name, out string
		code      int
		ok        bool
	}{
		{"trailer", "ssh: refused\nexit status 75\n", 75, true},
		{"last wins", "exit status 3\nexit status 75\n", 75, true},
		{"none", "ssh: refused\n", 0, false},
		{"indented is not the trailer", "  exit status 75\n", 0, false},
		{"too big", "exit status 99999999999999999999\n", 0, false},
	} {
		code, ok := ChildStatus([]byte(tt.out))
		if code != tt.code || ok != tt.ok {
			t.Errorf("%s: %d, %v; want %d, %v", tt.name, code, ok, tt.code, tt.ok)
		}
	}
}

func TestCappedKeepsHeadAndTail(t *testing.T) {
	c := &Capped{Head: 4, Tail: 4}
	for _, s := range []string{"ab", "cdef", "ghij", "klmn"} {
		if n, err := c.Write([]byte(s)); n != len(s) || err != nil {
			t.Fatalf("Write(%q) = %d, %v", s, n, err)
		}
	}
	got := string(c.Bytes())
	// ⛔ N1: nothing after the marker's bracket but a space, so the tail never
	// starts at column 0.
	want := "abcd\n[... 6 bytes of output dropped ...] klmn"
	if got != want {
		t.Errorf("%q, want %q", got, want)
	}
	small := &Capped{Head: 8, Tail: 8}
	small.Write([]byte("abc"))
	if got := string(small.Bytes()); got != "abc" {
		t.Errorf("under the cap: %q, want abc", got)
	}
}

// ⛔ R3: the timeout panic line sits before a goroutine dump larger than the tail;
// the capped stream keeps only `FAIL pkg 5.0s`, which must not read as a failure.
func TestACappedTimeoutDumpIsNoEvidence(t *testing.T) {
	c := &Capped{Head: 9, Tail: 64}
	c.Write([]byte("progress\n"))
	c.Write([]byte("panic: test timed out after 5s\n"))
	for range 50 {
		c.Write([]byte("goroutine 7 [chan receive]:\n"))
	}
	c.Write([]byte("FAIL\tx\t5.0s\n"))
	out := c.Bytes()
	if timedOut.Match(out) {
		t.Fatalf("the fixture kept the timeout line, it does not test the cap: %q", out)
	}
	if c.ShowsFailure() {
		t.Errorf("a truncated timeout dump read as a failed test: %q", out)
	}
	if !c.EndedBySignal() {
		t.Error("the dropped timeout line was not remembered")
	}
	if !EndedBySignal([]byte("signal: killed\n")) || !EndedBySignal([]byte("x panic: test timed out after 1s\n")) {
		t.Error("EndedBySignal missed a kill or a timeout")
	}
	if EndedBySignal([]byte("--- FAIL: TestF\nsignal: killed\n")) || EndedBySignal([]byte("ok\n")) {
		t.Error("EndedBySignal fired on a failed test or on nothing")
	}
}

// ⛔ D3: the end-of-output kill line through a pty ends in \r\n.
func TestACRLFKillAtTheEndIsASignal(t *testing.T) {
	for _, s := range []string{"signal: killed\r\n", "signal: killed\r", `{"Action":"output","Package":"x","Output":"signal: killed\n"}` + "\r\n"} {
		if !EndedBySignal([]byte(s)) {
			t.Errorf("EndedBySignal(%q) = false", s)
		}
		c := &Capped{Head: 8, Tail: 8}
		c.Write([]byte("x\n" + s))
		if !c.EndedBySignal() || c.ShowsFailure() {
			t.Errorf("capped %q: ended %v, failure %v", s, c.EndedBySignal(), c.ShowsFailure())
		}
	}
}

// A wrapper word between the go command and a later `run` does not hide it.
func TestSubFindsRunBehindAWrapperWord(t *testing.T) {
	if got := Sub([]string{"go", "wrapper", "run"}); got != "run" {
		t.Errorf("%q, want run", got)
	}
}

// The carry stays bounded and keeps the incomplete last line when the complete line
// before it is longer than the bound.
func TestACarryAfterALongLineKeepsTheIncompleteLine(t *testing.T) {
	long := strings.Repeat("x", maxCarry+10)
	c := &Capped{Head: 8, Tail: 8}
	c.Write([]byte("a\n" + long + "\n--- FA"))
	if len(c.carry) > maxCarry+1 || !strings.HasSuffix(string(c.carry), "\n--- FA") {
		t.Fatalf("carry %d bytes, want the bounded tail ending in the incomplete line", len(c.carry))
	}
	c.Write([]byte("IL: TestX (0.00s)\n"))
	if !c.ShowsFailure() {
		t.Error("a failure line split after a long line was lost")
	}
}

// Under the bound the carry is exactly the incomplete line and the line before it.
func TestACarryUnderTheBoundIsTwoLines(t *testing.T) {
	c := &Capped{Head: 8, Tail: 8}
	c.Write([]byte("a\nb\nc"))
	if string(c.carry) != "b\nc" {
		t.Errorf("carry %q, want %q", c.carry, "b\nc")
	}
	c.Write([]byte("d"))
	if string(c.carry) != "b\ncd" {
		t.Errorf("carry %q, want %q", c.carry, "b\ncd")
	}
}

// A single line longer than the bound keeps a bounded tail, behind a NUL.
func TestACarryOfAnOverlongLineIsBounded(t *testing.T) {
	c := &Capped{Head: 8, Tail: 8}
	for range 3 {
		c.Write([]byte(strings.Repeat("x", maxCarry+10)))
		if len(c.carry) != maxCarry+1 || c.carry[0] != 0 {
			t.Errorf("carry %d bytes, first byte %d, want %d bytes behind a NUL", len(c.carry), c.carry[0], maxCarry+1)
		}
	}
}

// ⛔ F1: a kill line that ends a line longer than maxCarry, written in the chunks an
// io.Copy delivers, must read as the kill whatever the chunk boundaries are: the
// streamed verdict is never "failed" where the whole stream's is not.
func TestAStreamedKillAfterALongLineIsNotCaught(t *testing.T) {
	ends := []string{
		"signal: killed\nFAIL\tx\t0.012s\nFAIL\n",
		"panic: test timed out after 5s\n\trunning tests:\n\t\tTestA (5s)\n\ngoroutine 1 [running]:\nmain.main()\n\nFAIL\tx\t5.012s\nFAIL\n",
		"SIGQUIT: quit\nPC=0x1 m=0 sigcode=0\n\ngoroutine 1 [running]:\nFAIL\tx\t1.012s\nFAIL\n",
	}
	lens := []int{100, 65521, 65522, 65536, 65559, 98289}
	// Every (end, chunk, line length) case is independent and CPU-bound: they run
	// in parallel subtests, each asserting exactly what the sequential loop did.
	for ei, end := range ends {
		for _, chunk := range []int{32768, 20000} {
			for _, l := range lens {
				t.Run(fmt.Sprintf("end%d/chunk%d/line%d", ei, chunk, l), func(t *testing.T) {
					t.Parallel()
					whole := strings.Repeat(".", l) + end
					want := ShowsFailure([]byte(whole))
					for cut := len(end); cut >= 0; cut -= 7 {
						c := &Capped{Head: 1 << 20, Tail: 1 << 20}
						body := whole[:len(whole)-cut]
						for len(body) > 0 {
							k := min(chunk, len(body))
							c.Write([]byte(body[:k]))
							body = body[k:]
						}
						c.Write([]byte(whole[len(whole)-cut:]))
						if got := c.ShowsFailure(); got && !want {
							t.Fatalf("%.15q: line %d, chunk %d, cut %d: streamed reads as failed, whole stream does not", end, l, chunk, cut)
						}
					}
				})
			}
		}
	}
}

// ⛔ F2: another goroutine's line between the runtime's `panic: ` and its value
// must not turn a -timeout into a panic.
func TestAnInterleavedTimeoutIsNoPanic(t *testing.T) {
	out := "line\npanic: line\ntest timed out after 5s\n\trunning tests:\n\t\tTestA (5s)\n\nFAIL\tx\t5.012s\nFAIL\n"
	if ShowsFailure([]byte(out)) {
		t.Error("an interleaved timeout read as a failed test")
	}
}

func writeAll(c *Capped, s string, chunk int) {
	for i := 0; i < len(s); i += chunk {
		c.Write([]byte(s[i:min(i+chunk, len(s))]))
	}
}

// ⛔ D1: the `--- FAIL:` line of a suite that prints more than the cap falls in the
// dropped middle; the verdict is read from the stream, not from what was kept.
func TestAFailureInTheDroppedMiddleIsEvidence(t *testing.T) {
	filler := strings.Repeat(strings.Repeat("x", 99)+"\n", 200)
	for _, chunk := range []int{1, 7, 100, 4096} {
		c := &Capped{Head: 64, Tail: 64}
		writeAll(c, "head\n"+filler+"--- FAIL: TestA (0.00s)\n"+filler+"FAIL\tx\t1.0s\n", chunk)
		if out := c.Bytes(); failedTest.Match(out) {
			t.Fatalf("chunk %d: the fixture kept the failure, it does not test the cap: %q", chunk, out)
		}
		if !c.ShowsFailure() {
			t.Errorf("chunk %d: a failure in the dropped middle is not evidence", chunk)
		}
	}
	// The same, with the failure in the middle and a package FAIL line only after it.
	c := &Capped{Head: 64, Tail: 64}
	writeAll(c, filler+"    --- FAIL: TestB/sub (0.00s)\n"+filler+"FAIL\tx\t1.0s\n", 33)
	if !c.ShowsFailure() {
		t.Error("a subtest failure in the dropped middle is not evidence")
	}
	// Dropped output alone fabricates nothing.
	c = &Capped{Head: 64, Tail: 64}
	writeAll(c, filler+"FAIL\tx\t1.0s\n", 33)
	if !c.ShowsFailure() {
		t.Error("a package FAIL line that ran, with no signal, is the log.Fatal evidence")
	}
	// A line cut by the chunks never reads as column 0.
	c = &Capped{Head: 8, Tail: 8}
	c.Write([]byte("ab--- FA"))
	c.Write([]byte("IL: TestX\n"))
	if c.ShowsFailure() {
		t.Error("a fragment mid-line read as a failed test")
	}
	// A match crossing a chunk boundary is still found, and a signal line before FAIL
	// withdraws the package line even when the two arrive apart.
	c = &Capped{Head: 8, Tail: 8}
	writeAll(c, filler+"signal: killed\nFAIL\tx\t0.2s\n", 5)
	if c.ShowsFailure() || !c.EndedBySignal() {
		t.Error("a signal line split across chunks was lost")
	}
}

// ⛔ D2: `got signal: hangup` at the end of a chunk is not the end of the output.
func TestASignalWordAtAChunkEndIsNotTheKill(t *testing.T) {
	c := &Capped{Head: 64, Tail: 64}
	c.Write([]byte("handler got signal: hangup"))
	c.Write([]byte("\nexit status 1\nFAIL\tx\t0.2s\n"))
	if !c.ShowsFailure() || c.EndedBySignal() {
		t.Error("a signal word in a message read as a killed binary")
	}
}

// ⛔ N-B: a timeout line cut by the head must not leave `panic: test ` as a panic.
func TestACutTimeoutLineIsNoPanic(t *testing.T) {
	for _, line := range []string{
		"panic: test timed out after 5s\nFAIL\tx\t5.0s\n",
		`{"Action":"output","Package":"x","Output":"panic: test timed out after 5s\n"}` + "\n" + `{"Action":"output","Package":"x","Output":"FAIL\tx\t5.0s\n"}` + "\n",
	} {
		for _, chunk := range []int{1, 5, 4096} {
			c := &Capped{Head: 12, Tail: 16}
			if line[0] == '{' {
				c.Head = 80
			}
			writeAll(c, line, chunk)
			if c.ShowsFailure() {
				t.Errorf("chunk %d: a cut timeout line read as a panic: %q", chunk, c.Bytes())
			}
		}
	}
}
