package main

import (
	"os"
	"os/exec"
	"path/filepath"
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
	t.Run("exit1-without-evidence", func(t *testing.T) {
		dir, file := goModule(t, "package x\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestMain(m *testing.M) {\n\tif F(-1) != true {\n\t\tos.Exit(1)\n\t}\n\tos.Exit(m.Run())\n}\n\nfunc TestF(t *testing.T) {}\n")
		code, errb := mutateGo(t, dir, file, "go", "test", "./...")
		if code != 5 || !strings.Contains(errb, "no failed test") {
			t.Errorf("status 1 with no failed test: exit %d, want 5: %q", code, errb)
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
	}{{75, 5}, {1, 0}} {
		dir, file := goModule(t, "package x\n")
		wrap := filepath.Join(dir, "wrap")
		if err := os.MkdirAll(wrap, 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, wrap, "main.go", "package main\n\nimport \"os\"\n\nfunc main() { os.Exit("+strconv.Itoa(tt.child)+") }\n")
		code, errb := mutateGo(t, dir, file, "go", "run", "./wrap")
		if code != tt.want {
			t.Errorf("child %d behind go run: exit %d, want %d: %q", tt.child, code, tt.want, errb)
		}
		if tt.want == 5 && !strings.Contains(errb, "behind go run") {
			t.Errorf("the UNREAD line does not say it was behind go run: %q", errb)
		}
	}
}
