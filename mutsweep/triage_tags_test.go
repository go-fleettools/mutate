package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// taggedFixture is the "free" package whose tests all sit behind a build tag, the
// way a repository's suite does when its command (go run ./internal/testboth)
// runs go test with the tag.
func taggedFixture(t *testing.T) string {
	t.Helper()
	dir := copyFixture(t, "free")
	body, err := os.ReadFile(filepath.Join(dir, "free_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(dir, "free_test.go"))
	if err := os.WriteFile(filepath.Join(dir, "tagged_test.go"), append([]byte("//go:build mutsweeptag\n\n"), body...), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// sweepTagged sweeps the tagged fixture with the given mutsweep flags and command.
func sweepTagged(t *testing.T, flags []string, cmd ...string) string {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	dir := taggedFixture(t)
	argv := append(append([]string{"-dir", dir, "-run-in", dir}, flags...), "--")
	cfg, command, code := parse(append(argv, cmd...), &bytes.Buffer{})
	if code != 0 {
		t.Fatalf("parse exit %d", code)
	}
	cfg.timeout, cfg.mutate = 3*time.Minute, buildMutate(t)
	guards, _, err := collect(cfg)
	if err != nil || len(guards) != 1 {
		t.Fatalf("guards %v, err %v", guards, err)
	}
	var out, errOut bytes.Buffer
	sweep(cfg, guards, command, &out, &errOut)
	return out.String()
}

const taggedSuite = "go test -tags mutsweeptag -count 1 ./..."

// The regression: the suite lives behind a build tag the command passes, and the
// triage used to build without it, so it saw no test and measured nothing.
func TestTriageBuildsWithTheTagsOfTheCommand(t *testing.T) {
	for name, tc := range map[string]struct {
		flags []string
		cmd   []string
	}{
		"-tags x in the command": {nil, []string{"go", "test", "-tags", "mutsweeptag", "-count", "1", "./..."}},
		"-tags=x in the command": {nil, []string{"go", "test", "-tags=mutsweeptag", "-count", "1", "./..."}},
		"-tags for a wrapper":    {[]string{"-tags", "mutsweeptag"}, []string{"sh", "-c", taggedSuite}},
	} {
		t.Run(name, func(t *testing.T) {
			out := sweepTagged(t, tc.flags, tc.cmd...)
			if !strings.Contains(out, "SURVIVED") || !strings.Contains(out, "no difference measured") || !strings.Contains(out, "TestSumOfNothingIsZero") {
				t.Errorf("the triage did not measure the tagged tests:\n%s", out)
			}
		})
	}
}

// Without the tag the triage says WHICH tags it tried, and what to do.
func TestTriageNamesTheTagsItTriedWhenThereIsNoTest(t *testing.T) {
	out := sweepTagged(t, nil, "sh", "-c", taggedSuite)
	for _, want := range []string{"triage not run", "has no test under", "no build tags", "-tags"} {
		if !strings.Contains(out, want) {
			t.Errorf("the triage lacks %q:\n%s", want, out)
		}
	}
	out = sweepTagged(t, []string{"-tags", "othertag"}, "sh", "-c", taggedSuite)
	if !strings.Contains(out, "-tags othertag") {
		t.Errorf("the tags tried are not named:\n%s", out)
	}
}

// A package whose test binary builds but lists no test says so too.
func TestTriageSaysWhenTheBinaryListsNoTest(t *testing.T) {
	dir := copyFixture(t, "free")
	os.WriteFile(filepath.Join(dir, "free_test.go"), []byte("package free\n\nimport \"testing\"\n\nfunc helper(t *testing.T) {}\n"), 0o644)
	gs, _, err := collect(config{dir: dir})
	if err != nil || len(gs) != 1 {
		t.Fatal(err)
	}
	tr := newTriager(config{dir: dir, runIn: dir, timeout: time.Minute})
	defer tr.close()
	got := tr.triage(result{guard: gs[0], mfrom: gs[0].from, mto: gs[0].to})
	if !strings.Contains(got, "has no test under no build tags") {
		t.Error(got)
	}
}

// The regression of the symptom seen on hamadryad: mutsweep run with a RELATIVE
// -dir (-dir cobra -run-in .) gave the overlay a relative key, the go tool ignored
// it, no TestMain was injected, and every survivor read "no tests to run".
func TestTriageWorksFromARelativeDirectory(t *testing.T) {
	dir := copyFixture(t, "free")
	t.Chdir(filepath.Dir(dir))
	gs, _, err := collect(config{dir: "free", runIn: "."})
	if err != nil || len(gs) != 1 {
		t.Fatal(err)
	}
	tr := newTriager(config{dir: "free", runIn: ".", timeout: time.Minute})
	defer tr.close()
	got := tr.triage(result{guard: gs[0], mfrom: gs[0].from, mto: gs[0].to})
	if !strings.Contains(got, "no difference measured") {
		t.Error(got)
	}
}

// A working directory that is gone cannot make a relative path absolute.
func TestTriageSaysWhenTheWorkingDirectoryIsGone(t *testing.T) {
	old := absPath
	defer func() { absPath = old }()
	absPath = func(string) (string, error) { return "", errors.New("getwd: gone") }
	tr := newTriager(config{dir: "free", runIn: ".", timeout: time.Minute})
	defer tr.close()
	if got := tr.triage(result{guard: guard{file: "free.go"}}); got != "triage not run: getwd: gone" {
		t.Error(got)
	}
}

func TestTagsOf(t *testing.T) {
	for in, want := range map[string]string{
		"go test ./...":                 "",
		"go test -tags a,b ./...":       "a,b",
		"go test --tags=a ./...":        "a",
		"go test -tags a -tags=b ./...": "b",
		"go test -run tags ./...":       "",
		"go test tags=a ./...":          "",
		"go test -tags":                 "",
	} {
		if got := tagsOf(strings.Fields(in)); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
