package main

// Round 3 of the review of #62: each test below failed on 1de0337.

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A value flag with nothing after it has no value to judge: no refusal, and no
// read past the words (offloadRefusal ranges over the rest instead of indexing).
func TestR3OffloadTrailingFlag(t *testing.T) {
	for _, words := range [][]string{{"--cores"}, {"-v", "--env"}, {"--pass"}} {
		if got := offloadRefusal(words); got != "" {
			t.Errorf("offloadRefusal(%q) = %q, want no refusal", words, got)
		}
	}
}

const r3Lib = "package x\n\nfunc At(s []int, i int) int { return s[i] }\n"

func r3Scan(t *testing.T, files map[string]string) []site {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	write(t, dir, "x.go", r3Lib)
	for n, b := range files {
		write(t, dir, n, b)
	}
	c, _, err := recoversIn(dir)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestR3DeferredNamedFunctionThatFailsNow(t *testing.T) {
	c := r3Scan(t, map[string]string{"x_test.go": "package x\n\nimport \"testing\"\n\n" +
		"func returned(t *testing.T, done *bool) {\n\tif !*done {\n\t\tt.Fatalf(\"At did not return\")\n\t}\n}\n\n" +
		"func TestAt(t *testing.T) {\n\tdone := false\n\tdefer returned(t, &done)\n\tAt(nil, 3)\n\tdone = true\n}\n"})
	if len(c) != 1 || c[0].line != 13 {
		t.Fatalf("sites %v, want the defer line 13", c)
	}
}

func TestR3DeferredCallThatFailsNowThroughTwoFunctions(t *testing.T) {
	c := r3Scan(t, map[string]string{"x_test.go": "package x\n\nimport \"testing\"\n\n" +
		"func inner(t *testing.T) { t.FailNow() }\n\nfunc outer(t *testing.T) { inner(t) }\n\n" +
		"func TestAt(t *testing.T) {\n\tdefer outer(t)\n\tAt(nil, 3)\n}\n"})
	if len(c) != 1 {
		t.Fatalf("sites %v", c)
	}
}

func TestR3FailNowMethodValue(t *testing.T) {
	c := r3Scan(t, map[string]string{"x_test.go": "package x\n\nimport \"testing\"\n\n" +
		"func TestAt(t *testing.T) {\n\tdone, fail := false, t.Fatalf\n" +
		"\tdefer func() {\n\t\tif !done {\n\t\t\tfail(\"At did not return\")\n\t\t}\n\t}()\n\tAt(nil, 3)\n\tdone = true\n}\n"})
	// Two true sites: the method value (line 6), which may be called from
	// anywhere, and the defer whose body reaches it (line 7).
	if len(c) != 2 || c[0].line != 6 || c[1].line != 7 {
		t.Fatalf("sites %v, want the method value at line 6 and the defer at line 7", c)
	}
}

func TestR3ProcessExitInADeferredCall(t *testing.T) {
	c := r3Scan(t, map[string]string{"x_test.go": "package x\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\n" +
		"func TestAt(t *testing.T) {\n\tdone := false\n\tdefer func() {\n\t\tif !done {\n\t\t\tos.Exit(1)\n\t\t}\n\t}()\n\tAt(nil, 3)\n\tdone = true\n}\n"})
	if len(c) != 1 {
		t.Fatalf("sites %v", c)
	}
}

func TestR3DeferredWaitGroupDoneIsClean(t *testing.T) {
	c := r3Scan(t, map[string]string{"x_test.go": "package x\n\nimport (\n\t\"sync\"\n\t\"testing\"\n)\n\n" +
		"func TestAt(t *testing.T) {\n\tvar wg sync.WaitGroup\n\twg.Add(1)\n\tdefer wg.Wait()\n\tgo wg.Done()\n}\n"})
	if len(c) != 0 {
		t.Fatalf("sites %v", c)
	}
}

// R2: a shadow never exempts, whichever file holds it.
func TestR3ShadowInACgoFileDoesNotHideTheBuiltin(t *testing.T) {
	c := r3Scan(t, map[string]string{
		"x_test.go": "package x\n\nimport \"testing\"\n\nfunc TestAt(t *testing.T) {\n" +
			"\tdefer func() {\n\t\tif r := recover(); r != nil {\n\t\t\tt.Errorf(\"panicked: %v\", r)\n\t\t}\n\t}()\n\tAt(nil, 3)\n}\n",
		"shadow.go": "package x\n\nimport \"C\"\n\nfunc recover() any { return nil }\n",
	})
	if len(c) != 1 {
		t.Fatalf("sites %v", c)
	}
}

// R2: nor does a shadow in a file with a build constraint, old or new style.
func TestR3ShadowInAConstrainedFileDoesNotHideTheBuiltin(t *testing.T) {
	for _, head := range []string{"//go:build linux\n\n", "// +build linux\n\n"} {
		c := r3Scan(t, map[string]string{
			"x_test.go": "package x\n\nimport \"testing\"\n\nfunc TestAt(t *testing.T) {\n" +
				"\tdefer func() {\n\t\tif r := recover(); r != nil {\n\t\t\tt.Errorf(\"panicked: %v\", r)\n\t\t}\n\t}()\n\tAt(nil, 3)\n}\n",
			"shadow.go": head + "package x\n\nfunc recover() any { return nil }\n",
		})
		if len(c) != 1 {
			t.Fatalf("%q: sites %v", head, c)
		}
	}
}

// R3: a helper that names itself, and an exported helper, are exempt only when
// no test file uses them.
func TestR3SelfMentioningHelperIsNotUsedByProduction(t *testing.T) {
	helper := "package x\n\nfunc noPanic(fail func(string, ...any), f func()) {\n\t_ = noPanic\n" +
		"\tdefer func() {\n\t\tif r := recover(); r != nil {\n\t\t\tfail(\"panicked: %v\", r)\n\t\t}\n\t}()\n\tf()\n}\n"
	c := r3Scan(t, map[string]string{"testhelp.go": helper,
		"x_test.go": "package x\n\nimport \"testing\"\n\nfunc TestAt(t *testing.T) { noPanic(t.Errorf, func() { At(nil, 3) }) }\n"})
	if len(c) != 1 {
		t.Fatalf("sites %v", c)
	}
}

func TestR3ExportedHelperUsedByATestIsASite(t *testing.T) {
	helper := "package x\n\nfunc NoPanic(fail func(string, ...any), f func()) {\n" +
		"\tdefer func() {\n\t\tif r := recover(); r != nil {\n\t\t\tfail(\"panicked: %v\", r)\n\t\t}\n\t}()\n\tf()\n}\n"
	c := r3Scan(t, map[string]string{"testhelp.go": helper,
		"x_test.go": "package x\n\nimport \"testing\"\n\nfunc TestAt(t *testing.T) { NoPanic(t.Errorf, func() { At(nil, 3) }) }\n"})
	if len(c) != 1 {
		t.Fatalf("sites %v", c)
	}
	// Unused by any test, production keeps its recover.
	if c := r3Scan(t, map[string]string{"testhelp.go": helper}); len(c) != 0 {
		t.Fatalf("a production recover is refused: %v", c)
	}
}

// R4: what the child alone sees is read, or the command is refused.
func TestR3BuildRefusal(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name string
		cmd  []string
		want string
	}{
		{"shell", []string{"sh", "-c", "GOFLAGS=-overlay=/x go test ./..."}, "not `[env K=V...] go test"},
		{"make", []string{"make", "test"}, "not `[env K=V...] go test"},
		{"env goflags", []string{"env", "GOFLAGS=-overlay=/x.json", "go", "test", "./..."}, "-overlay"},
		{"words", []string{"go", "test", "-overlay=/x.json", "./..."}, "-overlay"},
		{"plain", []string{"go", "test", "./..."}, ""},
		{"offload", []string{"offload", "test", "--host", "h", "--cores", "4", "--wait", "30m", "-v", "-count=1", "./mutsweep"}, ""},
		{"offload =form", []string{"offload", "test", "--host=h", "--env", "A=B", "--pass", "HOME", "./..."}, ""},
		{"offload env goflags", []string{"offload", "test", "--env", "GOFLAGS=-overlay=x", "./..."}, "GOFLAGS"},
		{"offload env goflags =form", []string{"offload", "test", "--env=GOFLAGS=-x", "./..."}, "GOFLAGS"},
		{"offload pass goflags", []string{"offload", "test", "--pass", "GOFLAGS", "./..."}, "GOFLAGS"},
		{"offload overlay arg", []string{"offload", "test", "--cores", "2", "-overlay=o.json", "./..."}, "-overlay"},
		{"offload bare word is not a flag", []string{"offload", "test", "host", "-overlay=x", "./..."}, "-overlay"},
		{"offload bare env word", []string{"offload", "test", "env", "GOFLAGS=-x", "./..."}, ""},
		{"offload v then goflags", []string{"offload", "test", "-v", "--env", "GOFLAGS=-x", "./..."}, "GOFLAGS"},
		{"offload verbose then goflags", []string{"offload", "test", "--verbose", "--pass", "GOFLAGS", "./..."}, "GOFLAGS"},
		{"offload trailing flag", []string{"offload", "test", "--cores"}, ""},
		{"env offload", []string{"env", "A=B", "offload", "test", "./..."}, ""},
		{"env tags", []string{"env", "CGO_ENABLED=0", "go", "test", "./..."}, ""},
	}
	for _, c := range cases {
		if got := buildRefusal(c.cmd, dir); !strings.Contains(got, c.want) || (c.want == "") != (got == "") {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestR3UnreadableGoFlagsIsRefused(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "absent")
	if got := buildRefusal([]string{"go", "test", "./..."}, missing); !strings.Contains(got, "cannot be read") {
		t.Fatalf("an unreadable GOFLAGS was not refused: %q", got)
	}
}

func TestR3GoEnvWPersistedOverlayIsRead(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, "goenv")
	if err := os.WriteFile(envFile, []byte("GOFLAGS=-overlay="+filepath.Join(dir, "o.json")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOENV", envFile)
	t.Setenv("GOFLAGS", "")
	if got := buildRefusal([]string{"go", "test", "./..."}, dir); !strings.Contains(got, "-overlay") {
		t.Fatalf("persisted GOFLAGS not read: %q", got)
	}
}

func TestR3SweepRefusesAWrappedCommand(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	write(t, dir, "x.go", "package x\n\nfunc At(s []int, i int) int {\n\tif i >= len(s) {\n\t\treturn 0\n\t}\n\treturn s[i]\n}\n")
	write(t, dir, "x_test.go", "package x\n\nimport \"testing\"\n\nfunc TestAt(t *testing.T) { At(nil, 3) }\n")
	var out, errOut bytes.Buffer
	code := run([]string{"-dir", dir, "-files", "x.go", "-mutate-bin", buildMutate(t), "--", "sh", "-c", "go test ./..."}, &out, &errOut)
	if code != 2 || !strings.Contains(errOut.String(), "cannot read") || strings.Contains(out.String(), "caught") {
		t.Fatalf("exit %d\n%s\n%s", code, out.String(), errOut.String())
	}
}

// R5: a FIFO named go.mod is refused, never opened.
func TestR3FifoGoModIsRefusedNotOpened(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "x.go", "package x\n")
	fifo := filepath.Join(dir, "go.mod")
	if err := mkfifo(fifo); err != nil {
		t.Skip(err)
	}
	errc := make(chan error, 1)
	go func() { _, _, err := recoversIn(dir); errc <- err }()
	select {
	case err := <-errc:
		if err == nil || !strings.Contains(err.Error(), "not a regular file") {
			t.Fatalf("err %v", err)
		}
	case <-time.After(5 * time.Second):
		if w, err := os.OpenFile(fifo, os.O_WRONLY, 0); err == nil {
			w.Close()
		}
		t.Fatal("the scan blocks on the FIFO")
	}
}

// The git source has no size check of its own on read: the listing's size is
// the only bound on what a push scan pulls out of a commit.
func TestR3OversizeGoFileInACommitIsRefused(t *testing.T) {
	work := newPushRepo(t)
	was := maxGoFileSize
	maxGoFileSize = 8
	t.Cleanup(func() { maxGoFileSize = was })
	write(t, work, "big.go", "package x\n\nvar _ = 1\n")
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "big")
	if _, _, err := recoversFrom(gitSource(work), work); err == nil || !strings.Contains(err.Error(), "bytes, more than") {
		t.Fatalf("an oversize file of a commit was read: %v", err)
	}
}

func TestR3OversizeGoModIsRefused(t *testing.T) {
	was := maxGoFileSize
	maxGoFileSize = 4
	t.Cleanup(func() { maxGoFileSize = was })
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n")
	if _, err := boundedRead(filepath.Join(dir, "go.mod")); err == nil || !strings.Contains(err.Error(), "bytes") {
		t.Fatalf("err %v", err)
	}
}
