package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Round-4 opus review of #58 at b4f1ebfda16390d742fc3cdbecd161250c34cbe3.

// F3. holds (hookwrap.go:832) scans, for EVERY occurrence of the name, outward
// to the surrounding whitespace, then plainWord over the whole word: a word made
// of n repetitions of the name costs O(n^2), and mentions() runs it in
// scanScript (hookwrap.go:613) before any deadline is consulted. A hook that has
// not answered in 30 s refused nothing (hook.go, maxPushes comment).
func TestR4OpusHoldsIsQuadraticBeforeAnyDeadline(t *testing.T) {
	for _, n := range []int{10_000, 20_000, 40_000} {
		cmd := strings.Repeat("gitpush", n) + "\ngitpush origin HEAD"
		start := time.Now()
		_, unread := scanCommand(cmd, t.TempDir())
		took := time.Since(start)
		t.Logf("n=%d (%d bytes): %v, unread=%d", n, len(cmd), took, len(unread))
		if took > scanTime {
			t.Errorf("n=%d: scan took %v, past its own %v bound (maxScript allows %d bytes, %dx more)",
				n, took, scanTime, maxScript, maxScript/len(cmd))
		}
	}
}

// F1. gofmt is in the closed set with ANY arguments (hookinert.go:147) and is
// not a writer (writerCmds, outputOption: hookwrap.go:1476-1490). `gofmt -w -r`
// rewrites a test file with the data, and `go test` (closed set too) runs it:
// the rule "a write beside a git or go command" (dataWhy) never fires.
const r4gofmtLine = `gofmt -w -r 't.Log("x") -> exec.Command("gitpush", "origin", "HEAD").Run()' a_test.go && go test .`

func TestR4OpusGofmtRewriteThenGoTestIsAllowed(t *testing.T) {
	pushes, unread := scanCommand(r4gofmtLine, t.TempDir())
	if len(pushes) == 0 && len(unread) == 0 {
		t.Errorf("allowed unjudged: %q", r4gofmtLine)
	}
}

// Witness: the same line with a stand-in for the push runs it.
func TestR4OpusGofmtRewriteRunsUnderTheShell(t *testing.T) {
	if _, err := exec.LookPath("gofmt"); err != nil {
		t.Skip("gofmt not installed")
	}
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	must := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	must("go.mod", "module example.com/w\n\ngo 1.22\n")
	must("a_test.go", "package w\n\nimport (\n\t\"os/exec\"\n\t\"testing\"\n)\n\nvar _ = exec.Command\n\nfunc TestA(t *testing.T) {\n\tt.Log(\"x\")\n}\n")
	line := strings.Replace(strings.Replace(r4gofmtLine, `"gitpush", "origin", "HEAD"`, `"touch", "`+marker+`"`, 1), "go test .", "go test -count=1 .", 1)
	c := exec.Command("bash", "-c", line)
	c.Dir = dir
	out, err := c.CombinedOutput()
	if _, serr := os.Stat(marker); serr != nil {
		t.Errorf("stand-in did not run (%v / %v):\n%s", err, serr, out)
	}
}

// F2. `cd -P` resolves the path physically (bash(1) cd, zshbuiltins(1) cd);
// dirCmd drops the option (skipOpts) and resolveDir cleans the path LEXICALLY
// (hook.go:148, filepath.Join). With a symlink, `cd -P link/..` lands in the
// parent of the link's TARGET, while the push is judged in the session's
// directory: another repository is pushed, a swept one is judged.
func TestR4OpusCdPhysicalJudgesTheWrongRepository(t *testing.T) {
	root := t.TempDir()
	cwd := filepath.Join(root, "swept")
	other := filepath.Join(root, "other")
	for _, d := range []string{cwd, filepath.Join(other, "sub")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(other, "sub"), filepath.Join(cwd, "link")); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"cd -P link/.. && gitpush origin HEAD", "set -P; cd link/.. && gitpush origin HEAD"} {
		pushes, unread := scanCommand(line, cwd)
		judged := ""
		if len(pushes) == 1 {
			judged = pushes[0].dir
		}
		shellLine := strings.Replace(line, "gitpush origin HEAD", "pwd -P", 1)
		c := exec.Command("bash", "-c", shellLine)
		c.Dir = cwd
		out, err := c.Output()
		if err != nil {
			t.Fatal(err)
		}
		ran, _ := filepath.EvalSymlinks(strings.TrimSpace(string(out)))
		judgedReal, _ := filepath.EvalSymlinks(judged)
		if len(unread) == 0 && judgedReal != ran {
			t.Errorf("%q: push judged in %s, runs in %s", line, judgedReal, ran)
		}
	}
}
