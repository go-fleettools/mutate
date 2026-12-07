package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// say runs mutate over the fake command, which prints text and exits status.
func say(t *testing.T, status int, text string) (int, string) {
	t.Helper()
	dir := t.TempDir()
	p := write(t, dir, "x.go", "package x\n\nconst A = 1\n")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MUTATE_EXIT", strconv.Itoa(status))
	t.Setenv("MUTATE_SAY", text)
	code, _, errb := runMutate(t, "-file", p, "-from", "A = 1", "-to", "A = 2", "--", self, "-test.run", "TestHelperExits")
	return code, errb
}

// ⛔ mutate's reading of the STATUS outranks what the command printed: an unread
// status whose output looks like a build failure is UNREAD (5), not "did not
// compile" (2), which mutsweep files as "not a mutant" and which clears the gate.
func TestAnUnreadStatusOutranksBuildFailureText(t *testing.T) {
	code, errb := say(t, 72, "FAIL\tx [build failed]")
	if code != 5 || !strings.Contains(errb, "UNREAD") {
		t.Fatalf("exit %d, want 5 (UNREAD): %q", code, errb)
	}
	// The same text under a status that IS a test failure stays a build failure.
	if code, errb = say(t, 1, "FAIL\tx [build failed]"); code != 2 || !strings.Contains(errb, "DID NOT COMPILE") {
		t.Fatalf("a build failure under status 1: exit %d: %q", code, errb)
	}
}

const evTarget = "package x\n\nfunc F(n int) bool {\n\tif n < 0 {\n\t\treturn true\n\t}\n\treturn false\n}\n"

// goModule writes a module holding evTarget and the given test file.
func goModule(t *testing.T, testSrc string) (dir, file string) {
	t.Helper()
	dir = t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.24\n")
	file = write(t, dir, "x.go", evTarget)
	write(t, dir, "x_test.go", testSrc)
	return dir, file
}

func mutateGo(t *testing.T, dir, file string, cmd ...string) (int, string) {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	t.Setenv("GOFLAGS", "-mod=mod")
	code, _, errb := runMutate(t, append([]string{"-file", file, "-from", "n < 0", "-to", "n < -1", "--"}, cmd...)...)
	return code, errb
}

// ⛔ Status 1 from `go test` is a failed test only with a `--- FAIL` or a panic to
// show for it. A TestMain that exits 1 prints neither.
func TestGoTestStatusOneNeedsEvidence(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command")
	}
	t.Run("assertion", func(t *testing.T) {
		dir, file := goModule(t, "package x\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) {\n\tif F(-1) != true {\n\t\tt.Error(\"want true\")\n\t}\n}\n")
		if code, errb := mutateGo(t, dir, file, "go", "test", "./..."); code != 0 {
			t.Errorf("a failed test: exit %d: %q", code, errb)
		}
	})
	t.Run("panic", func(t *testing.T) {
		dir, file := goModule(t, "package x\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) {\n\tif F(-1) != true {\n\t\tpanic(\"boom\")\n\t}\n}\n")
		if code, errb := mutateGo(t, dir, file, "go", "test", "./..."); code != 0 {
			t.Errorf("a panicking test: exit %d: %q", code, errb)
		}
	})
	// Code that exits 1 on its own (log.Fatal, os.Exit(1)) prints neither a
	// `--- FAIL` nor a panic, only the package FAIL line of a run that happened.
	t.Run("exit1-package-fail-is-a-failure", func(t *testing.T) {
		dir, file := goModule(t, "package x\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestMain(m *testing.M) {\n\tif F(-1) != true {\n\t\tos.Exit(1)\n\t}\n\tos.Exit(m.Run())\n}\n\nfunc TestF(t *testing.T) {}\n")
		if code, errb := mutateGo(t, dir, file, "go", "test", "./..."); code != 0 {
			t.Errorf("an exit 1 under a ran package: exit %d, want 0: %q", code, errb)
		}
	})
	t.Run("stack-overflow", func(t *testing.T) {
		dir, file := goModule(t, "package x\n\nimport \"testing\"\n\nfunc rec(n int) int { return rec(n+1) + 1 }\n\nfunc TestF(t *testing.T) {\n\tif F(-1) != true {\n\t\trec(0)\n\t}\n}\n")
		if code, errb := mutateGo(t, dir, file, "go", "test", "./..."); code != 0 {
			t.Errorf("a stack overflow: exit %d, want 0: %q", code, errb)
		}
	})
	t.Run("killed-binary", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("no SIGKILL")
		}
		dir, file := goModule(t, "package x\n\nimport (\n\t\"os\"\n\t\"syscall\"\n\t\"testing\"\n)\n\nfunc TestMain(m *testing.M) {\n\tif F(-1) != true {\n\t\tsyscall.Kill(os.Getpid(), syscall.SIGKILL)\n\t}\n\tos.Exit(m.Run())\n}\n\nfunc TestF(t *testing.T) {}\n")
		code, errb := mutateGo(t, dir, file, "go", "test", "./...")
		if code != 5 || !strings.Contains(errb, "no failed test") {
			t.Errorf("a killed test binary: exit %d, want 5: %q", code, errb)
		}
	})
}

// ⛔ `go run` exits 1 for any non-zero child; the child's own status is the one
// classified, so a runner's 75 behind it is UNREAD, and a child's 1 is a failure.
func TestGoRunChildStatusIsTheOneClassified(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command")
	}
	for _, tt := range []struct {
		child, want int
		say         string
	}{
		{75, 5, ""},
		// ⛔ A wrapper's own status 1 is a failure only with the evidence of a
		// failed run, as under go test: a silent exit 1 is UNREAD.
		{1, 5, ""},
		{1, 0, "--- FAIL: TestF (0.00s)\\n"},
	} {
		dir, file := goModule(t, "package x\n")
		wrap := filepath.Join(dir, "wrap")
		if err := os.MkdirAll(wrap, 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, wrap, "main.go", "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n)\n\nfunc main() {\n\tfmt.Print(\""+tt.say+"\")\n\tos.Exit("+strconv.Itoa(tt.child)+")\n}\n")
		code, errb := mutateGo(t, dir, file, "go", "run", "./wrap")
		if code != tt.want {
			t.Errorf("child %d behind go run: exit %d, want %d: %q", tt.child, code, tt.want, errb)
		}
		if tt.want == 5 && !strings.Contains(errb, "behind go run") {
			t.Errorf("the UNREAD line does not say it was behind go run: %q", errb)
		}
	}
}

// ⛔ The evidence rule follows the go command through its global flags and any
// wrapper: it must not fail open for a spelling of `go test` it did not expect.
func TestEvidenceFollowsGoThroughFlagsAndWrappers(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command")
	}
	if runtime.GOOS == "windows" {
		t.Skip("no SIGKILL")
	}
	src := "package x\n\nimport (\n\t\"os\"\n\t\"syscall\"\n\t\"testing\"\n)\n\nfunc TestMain(m *testing.M) {\n\tif F(-1) != true {\n\t\tsyscall.Kill(os.Getpid(), syscall.SIGKILL)\n\t}\n\tos.Exit(m.Run())\n}\n\nfunc TestF(t *testing.T) {}\n"
	for _, cmd := range [][]string{
		{"go", "-C", ".", "test", "./..."},
		{"env", "GOFLAGS=-mod=mod", "go", "test", "./..."},
	} {
		dir, file := goModule(t, src)
		code, errb := mutateGo(t, dir, file, cmd...)
		if code != 5 {
			t.Errorf("%v with a killed test binary: exit %d, want 5: %q", cmd, code, errb)
		}
	}
}

// ⛔ A wrapper behind `go run` that is ended by a signal makes go run exit 1 with
// no `exit status N` line: that is no verdict.
func TestGoRunChildKilledBySignalIsUnread(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command")
	}
	if runtime.GOOS == "windows" {
		t.Skip("no SIGKILL")
	}
	dir, file := goModule(t, "package x\n")
	wrap := filepath.Join(dir, "wrap")
	if err := os.MkdirAll(wrap, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, wrap, "main.go", "package main\n\nimport (\n\t\"os\"\n\t\"syscall\"\n)\n\nfunc main() { syscall.Kill(os.Getpid(), syscall.SIGKILL) }\n")
	code, errb := mutateGo(t, dir, file, "go", "run", "./wrap")
	if code != 5 || !strings.Contains(errb, "exit status") {
		t.Errorf("a wrapper killed behind go run: exit %d, want 5: %q", code, errb)
	}
}

// ⛔ A passing command whose output mentions a build failure is a SURVIVOR.
func TestAPassingCommandThatPrintsBuildFailedSurvives(t *testing.T) {
	code, errb := say(t, 0, "FAIL\tx [build failed]")
	if code != 1 {
		t.Errorf("exit %d, want 1 (survived): %q", code, errb)
	}
}

// ⛔ R1: `env GOPATH=$HOME/go go test` -- the assignment's base name is "go" -- must
// still demand evidence of a killed test binary.
func TestAnAssignmentEndingInGoDoesNotHideTheGoCommand(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command")
	}
	if runtime.GOOS == "windows" {
		t.Skip("no SIGKILL")
	}
	src := "package x\n\nimport (\n\t\"os\"\n\t\"syscall\"\n\t\"testing\"\n)\n\nfunc TestMain(m *testing.M) {\n\tif F(-1) != true {\n\t\tsyscall.Kill(os.Getpid(), syscall.SIGKILL)\n\t}\n\tos.Exit(m.Run())\n}\n\nfunc TestF(t *testing.T) {}\n"
	for _, cmd := range [][]string{
		{"env", "GOPATH=/home/u/go", "go", "test", "./..."},
		{"env", "GOROOT=/usr/local/go1.27", "go", "test", "./..."},
	} {
		dir, file := goModule(t, src)
		code, errb := mutateGo(t, dir, file, cmd...)
		if code != 5 {
			t.Errorf("%v with a killed test binary: exit %d, want 5: %q", cmd, code, errb)
		}
	}
}

// ⛔ Status 1 from `go test` with nothing to show for it -- no failed test, no panic,
// no package FAIL line, no signal, no build failure -- is UNREAD. The fake command is
// this test binary copied under the name `go`, so the evidence rule reads it as go test.
func TestGoTestStatusOneWithEmptyOutputIsUnread(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	name := "go"
	if runtime.GOOS == "windows" {
		name = "go.exe"
	}
	fake := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(fake, b, 0o755); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	p := write(t, dir, "x.go", "package x\n\nconst A = 1\n")
	t.Setenv("MUTATE_EXIT", "1")
	t.Setenv("MUTATE_SAY", "something odd happened")
	code, _, errb := runMutate(t, "-file", p, "-from", "A = 1", "-to", "A = 2", "--", fake, "-test.run", "TestHelperExits", "test")
	if code != 5 || !strings.Contains(errb, "no failed test") {
		t.Errorf("exit %d, want 5 (UNREAD): %q", code, errb)
	}
}

// ⛔ R5: a killed binary whose suite printed `[build failed]` is UNREAD, not a
// mutation that "DID NOT COMPILE".
func TestAKilledBinaryPrintingBuildFailedIsUnread(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command")
	}
	if runtime.GOOS == "windows" {
		t.Skip("no SIGKILL")
	}
	src := "package x\n\nimport (\n\t\"fmt\"\n\t\"os\"\n\t\"syscall\"\n\t\"testing\"\n)\n\nfunc TestMain(m *testing.M) {\n\tif F(-1) != true {\n\t\tfmt.Println(\"FAIL\\tx [build failed]\")\n\t\tsyscall.Kill(os.Getpid(), syscall.SIGKILL)\n\t}\n\tos.Exit(m.Run())\n}\n\nfunc TestF(t *testing.T) {}\n"
	dir, file := goModule(t, src)
	code, errb := mutateGo(t, dir, file, "go", "test", "./...")
	if code != 5 || strings.Contains(errb, "DID NOT COMPILE") {
		t.Errorf("exit %d, want 5 (UNREAD): %q", code, errb)
	}
}
