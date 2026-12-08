package main

// Security re-review of #61, head 03d76bc6b03a8ff3c98f452f7b5795dd9d2deac5.
// Probes: the verdict under -cover-select must be the full command's for every
// GOFLAGS value the go command accepts, whichever words it holds.

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// rev61r7Sweep is rev61r6Sweep that answers "NOLINE" when the sweep stopped
// before any mutant (a red baseline), instead of failing the test.
func rev61r7Sweep(t *testing.T, dir string, on bool, cmd []string) (string, string) {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	cfg := config{dir: dir, runIn: dir, timeout: 3 * time.Minute, mutate: buildMutate(t), coverSelect: on}
	gs, _, err := collect(cfg)
	if err != nil || len(gs) != 1 {
		t.Fatalf("guards %v, err %v", gs, err)
	}
	var out, errOut bytes.Buffer
	sweep(cfg, gs, cmd, &out, &errOut)
	log := out.String() + errOut.String()
	for _, l := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(l, "[1/1] ") {
			return strings.TrimSpace(l[len("[1/1] "):][:12]), log
		}
	}
	return "NOLINE", log
}

func rev61r7PanicModule(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	write(t, dir, "x.go", "package x\n\nfunc Clamp(n int) int {\n\tif n > 10 {\n\t\treturn 10\n\t}\n\treturn n\n}\n")
	write(t, dir, "x_test.go", "package x\n\nimport \"testing\"\n\nfunc TestTouch(t *testing.T) { _ = Clamp(50) }\n\nfunc TestKill(t *testing.T) {\n\tvar a [11]int\n\t_ = a[Clamp(50)]\n}\n")
	return dir
}

// Every GOFLAGS value here is one the go command accepts. The full command's
// verdict is the reference; -cover-select must give the same one.
func TestRev61r7GOFLAGSNeighbours(t *testing.T) {
	for _, flags := range []string{
		"-skip=TestKill",
		"-test.skip=TestKill",
		"-run=Test -skip=TestKill",
		"-list=TestKill",
		"-test.list=.",
		"-run=TestTouch --test.run=TestKill",
		"--run=TestKill -test.run=TestTouch",
		"-run=TestKill\t-run=TestTouch",
		"-run=TestKill\r\n-run=TestTouch\n",
		"-run=",
		"-run=TestTouch|TestKill -failfast=false",
		"-count=0",
		"-json",
		"-short -v -shuffle=on",
		"-bench=. -run=TestTouch",
		"-run=^TestKill$ -skip=^TestKill$",
		"-cover -covermode=atomic",
		"-vet=off -run=Kill",
	} {
		dir := rev61r6Module(t)
		t.Setenv("GOFLAGS", flags)
		cmd := []string{"go", "test", "./..."}
		off, logOff := rev61r7Sweep(t, dir, false, cmd)
		on, logOn := rev61r7Sweep(t, dir, true, cmd)
		t.Logf("GOFLAGS=%q: full %q, -cover-select %q", flags, off, on)
		if on != off {
			t.Errorf("GOFLAGS=%q: the full command says %q, -cover-select says %q\nFULL:\n%s\nSELECT:\n%s", flags, off, on, logOff, logOn)
		}
	}
}

// `go env GOFLAGS` is itself a go command that reads GOFLAGS: a word there that
// is a flag of `go env` changes what it prints, while `go test` ignores the word
// and still honours the -run beside it. GOENV points at a scratch file, since
// one of these words makes `go env` write to it.
func TestRev61r7GoEnvReadsGOFLAGSToo(t *testing.T) {
	for _, flags := range []string{
		"-changed -run=TestTouch",
		"-u -run=TestTouch",
		"-run=TestTouch -u",
		"-w -run=TestTouch",
	} {
		dir := rev61r6Module(t)
		envDir := t.TempDir()
		write(t, envDir, "env", "GOFLAGS=-count=1\n")
		t.Setenv("GOENV", filepath.Join(envDir, "env"))
		t.Setenv("GOFLAGS", flags)
		c := exec.Command("go", "env", "GOFLAGS")
		c.Dir = dir
		printed, err := c.CombinedOutput()
		after, _ := os.ReadFile(filepath.Join(envDir, "env"))
		t.Logf("GOFLAGS=%q: `go env GOFLAGS` prints %q (err %v); the go env file, which held GOFLAGS=-count=1, now holds %q", flags, printed, err, after)
		cmd := []string{"go", "test", "./..."}
		off, logOff := rev61r7Sweep(t, dir, false, cmd)
		if off != "SURVIVED" {
			t.Errorf("control, GOFLAGS=%q: the full command must let it survive, it says %q\n%s", flags, off, logOff)
			continue
		}
		on, logOn := rev61r7Sweep(t, dir, true, cmd)
		t.Logf("GOFLAGS=%q: full %q, -cover-select %q", flags, off, on)
		if on != off {
			t.Errorf("GOFLAGS=%q: the full command says %q, -cover-select says %q\n%s", flags, off, on, logOn)
		}
	}
}

// A mutant killed by a panic only: is the verdict the same whether -json comes
// from the command or from GOFLAGS?
func TestRev61r7JSONFromGOFLAGS(t *testing.T) {
	type row struct {
		flags string
		cmd   []string
	}
	var got []string
	for _, r := range []row{
		{"", []string{"go", "test", "./..."}},
		{"", []string{"go", "test", "-json", "./..."}},
		{"-json", []string{"go", "test", "./..."}},
	} {
		for _, on := range []bool{false, true} {
			dir := rev61r7PanicModule(t)
			t.Setenv("GOFLAGS", r.flags)
			v, log := rev61r7Sweep(t, dir, on, r.cmd)
			t.Logf("GOFLAGS=%q cmd=%v cover-select=%v: %q", r.flags, r.cmd, on, v)
			got = append(got, v)
			if v != got[0] {
				t.Errorf("GOFLAGS=%q cmd=%v cover-select=%v: %q, the plain command says %q\n%s", r.flags, r.cmd, on, v, got[0], log)
			}
		}
	}
}
