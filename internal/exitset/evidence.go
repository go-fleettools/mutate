package exitset

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Status 1 is not proof that a test failed.
//
// ⛔ The go command collapses statuses. `go run ./wrapper` exits 1 when its child
// exits 75 (it prints `exit status 75` and exits 1), and `go test` exits 1 when
// the test binary is ended by SIGKILL (an OOM killer on a loaded machine: it
// prints `signal: killed`). Read by status alone, both are a failed test, and a
// runner that could not run anything certifies every mutant.
//
// So, for the `go` command only, the output is read for what the status cannot
// say: `go test` must show a failed test or a panic before status 1 is a failure,
// and `go run` states its child's own status, which is the one classified.

// Sub returns the go subcommand of cmd ("test", "run"), or "" when cmd is not
// the go command.
func Sub(cmd []string) string {
	if len(cmd) < 2 || strings.TrimSuffix(filepath.Base(cmd[0]), ".exe") != "go" {
		return ""
	}
	return cmd[1]
}

var (
	// A failed test: `--- FAIL:` of a test or subtest, or its -json event. A
	// package-level `FAIL` line is NOT evidence: a killed test binary prints it.
	failedTest = regexp.MustCompile(`(?m)^\s*--- FAIL: |"Action":"fail","Package":"[^"]*","Test":`)
	// A panic, at column 0 as the runtime prints it, or inside a -json event.
	panicLine = regexp.MustCompile(`(?m)^panic: |"Output":"panic: `)
	// go run's report of its child.
	childStatus = regexp.MustCompile(`(?m)^exit status (\d+)\s*$`)
)

// ShowsFailure says whether the output of `go test` shows a test that failed or a
// panic -- the positive evidence that status 1 was a verdict about the code.
func ShowsFailure(out []byte) bool {
	return failedTest.Match(out) || panicLine.Match(out)
}

// ChildStatus reads the status `go run` reports for its child, the last `exit
// status N` line of the output. ok is false when it printed none.
func ChildStatus(out []byte) (code int, ok bool) {
	var last []byte // empty when there is no such line, which Atoi refuses
	for _, m := range childStatus.FindAllSubmatch(out, -1) {
		last = m[1]
	}
	n, err := strconv.Atoi(string(last))
	if err != nil {
		return 0, false
	}
	return n, true
}

// Suspect reports whether a runner uses status n for something other than a failed
// test: sysexits 64-78 (a runner's usage, host or temporary failures), and 126 and
// above (a shell's "cannot execute" and "not found", and 128+signal).
func Suspect(n int) bool { return (n >= 64 && n <= 78) || n >= 126 }
