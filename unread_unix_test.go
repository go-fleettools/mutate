//go:build unix

package main

import (
	"os"
	"strings"
	"syscall"
	"testing"
)

// TestHelperKillsItself is not a test: the fake command that dies of a signal
// (the OOM killer's 137, a runner's timeout), which has no exit status at all.
func TestHelperKillsItself(t *testing.T) {
	if os.Getenv("MUTATE_KILL") == "" {
		t.Skip("not a test: the subprocess for TestAKilledCommandIsUnread")
	}
	syscall.Kill(os.Getpid(), syscall.SIGKILL)
	select {}
}

func TestAKilledCommandIsUnread(t *testing.T) {
	const body = "package x\n\nconst A = 1\n"
	p := write(t, t.TempDir(), "x.go", body)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MUTATE_KILL", "1")
	code, _, errb := runMutate(t, "-file", p, "-from", "A = 1", "-to", "A = 2",
		"--", self, "-test.run", "TestHelperKillsItself")
	if code != 5 || !strings.Contains(errb, "ended by a signal") {
		t.Errorf("exit %d: %q", code, errb)
	}
	if b, _ := os.ReadFile(p); string(b) != body {
		t.Errorf("the file was not restored: %q", b)
	}
}
