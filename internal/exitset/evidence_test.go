package exitset

import "testing"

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
		{"timeout with a failed test", "--- FAIL: TestG (0.00s)\npanic: test timed out after 2s\n", false},
		{"json timeout", `{"Action":"output","Package":"x","Output":"panic: test timed out after 2s\n"}` + "\n", false},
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
	want := "abcd\n[... 6 bytes of output dropped ...]\nklmn"
	if got != want {
		t.Errorf("%q, want %q", got, want)
	}
	small := &Capped{Head: 8, Tail: 8}
	small.Write([]byte("abc"))
	if got := string(small.Bytes()); got != "abc" {
		t.Errorf("under the cap: %q, want abc", got)
	}
}
