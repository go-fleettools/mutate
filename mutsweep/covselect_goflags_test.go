package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGoflagsFromEnvFile(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"", ""},
		{"GOFLAGS=-count=1\n", "-count=1"},
		{"GOFLAGS=-v\nGOFLAGS=-short\n", "-short"},
		{"GOFLAGS=-v\r\n", "-v"},
		{"goflags=-v\n", ""},
		{"# GOFLAGS=-v\n", ""},
		{"GOFLAGS\n", ""},
		{"XGOFLAGS=-v\n", ""},
		{"GOFLAGS=-tags=a=b\n", "-tags=a=b"},
	} {
		if got := goflagsFromEnvFile(c.in); got != c.want {
			t.Errorf("goflagsFromEnvFile(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestEffectiveGOFLAGS(t *testing.T) {
	file := filepath.Join(t.TempDir(), "env")
	if err := os.WriteFile(file, []byte("GOFLAGS=-count=2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, flags, goenv, want string }{
		{"environment wins", "-short", file, "-short"},
		{"empty environment falls to the file", "", file, "-count=2"},
		{"GOENV=off reads no file", "", "off", ""},
		{"missing file", "", filepath.Join(t.TempDir(), "none"), ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("GOFLAGS", c.flags)
			t.Setenv("GOENV", c.goenv)
			if got := effectiveGOFLAGS(); got != c.want {
				t.Errorf("effectiveGOFLAGS() = %q, want %q", got, c.want)
			}
		})
	}
}

func TestGoflagsVet(t *testing.T) {
	for _, c := range []struct {
		in      string
		refused bool
	}{
		{"", false},
		{"-v -race", false},
		{"-count=1 -run=^TestA$", false},
		{"-count 1 -test.run ^TestA$", false},
		{"-tags integration -short", false},
		{"-u", true},
		{"-w", true},
		{"-changed", true},
		{"-run=^TestKill$ -skip=^TestKill$", true},
		{"-test.skip=B --run A", true},
		{"-skip=B -skip=C", false},
		{"-skip ^TestKill$ -test.skip=^B$", false},
		{"-skip", true},
		{"-count", true},
		{"-run", true},
		{"-list", true},
		{"-bench=.", true},
		{"notaflag", true},
		{"-", true},
		{`-tags="a b"`, true},
	} {
		if got := goflagsVet(c.in); (got != "") != c.refused {
			t.Errorf("goflagsVet(%q) = %q, refused want %v", c.in, got, c.refused)
		}
	}
}

func TestWithGOFLAGSRestores(t *testing.T) {
	t.Setenv("GOFLAGS", "-v")
	withGOFLAGS("-short", func() {
		if got := os.Getenv("GOFLAGS"); got != "-short" {
			t.Errorf("inside: %q", got)
		}
	})
	if got := os.Getenv("GOFLAGS"); got != "-v" {
		t.Errorf("after: %q", got)
	}
	os.Unsetenv("GOFLAGS")
	withGOFLAGS("", func() {})
	if _, ok := os.LookupEnv("GOFLAGS"); ok {
		t.Error("a variable that was unset is set after")
	}
}

// The refusal names the spelling it read, not always -run.
func TestGoflagsRunNamesItsSpelling(t *testing.T) {
	for _, w := range []string{"-run", "--run", "-test.run", "--test.run"} {
		_, why := goflagsRun("-v " + w)
		if why != w+" has no value" {
			t.Errorf("goflagsRun(%q) = %q, want %q", w, why, w+" has no value")
		}
	}
}

// A bound of zero (or less) means no bound, not "keep nothing".
func TestRunBoundedMaxZeroIsUnbounded(t *testing.T) {
	for _, max := range []int{0, -1} {
		out, err := runBoundedMax(context.Background(), exec.Command("go", "version"), max)
		if err != nil || !strings.HasPrefix(string(out), "go version") {
			t.Errorf("max %d: %q, %v", max, out, err)
		}
	}
}

// The go commands of the collection run under the vetted GOFLAGS, whether it came
// from the process or from the go env file, and the process's own value is back
// afterwards.
func TestCollectCoverageRunsItsGoCommandsUnderTheVettedGOFLAGS(t *testing.T) {
	for _, c := range []struct{ name, env, file, want string }{
		{"process", "-count=1", "GOFLAGS=-v\n", "-count=1"},
		{"go env file", "", "GOFLAGS=-tags=x\n", "-tags=x"},
		{"none", "", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "x.go"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
			f := &tool{mod: modJSON(dir), list: "TestA\n", goflags: c.env,
				profile: map[string]string{"TestA": "mode: set\nx/x.go:3.1,5.2 1 1\n"}}
			f.install(t)
			file := filepath.Join(t.TempDir(), "env")
			if err := os.WriteFile(file, []byte(c.file), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GOENV", file)
			sel, why := collectCoverage(config{dir: dir, timeout: time.Minute}, []string{"go", "test", "./..."},
				[]guard{{dir: dir, file: "x.go", line: 4}}, &discard{})
			if sel == nil {
				t.Fatalf("unavailable: %s", why)
			}
			if len(f.seenGOFLAGS) != 2 || f.seenGOFLAGS[0] != c.want || f.seenGOFLAGS[1] != c.want {
				t.Errorf("GOFLAGS at go list and -list: %q, want %q twice", f.seenGOFLAGS, c.want)
			}
			if got := os.Getenv("GOFLAGS"); got != c.env {
				t.Errorf("GOFLAGS after: %q, want %q", got, c.env)
			}
		})
	}
}

// A file system is asked once however many of the three directories name it, and
// an unset GOCACHE is not asked: whatever the environment the suite runs in.
func TestCheckFreeSpaceAsksEachDirectoryOnce(t *testing.T) {
	old := freeBytes
	t.Cleanup(func() { freeBytes = old })
	dir := t.TempDir()
	for _, cache := range []string{"", dir} {
		t.Setenv("TMPDIR", dir)
		t.Setenv("GOCACHE", cache)
		var asked []string
		freeBytes = func(d string) (uint64, error) { asked = append(asked, d); return 1 << 40, nil }
		cfg := config{dir: dir, runIn: dir, minFreeMB: 1}
		if err := checkFreeSpace(cfg); err != nil || len(asked) != 1 {
			t.Errorf("GOCACHE=%q: err %v, asked %v, want one question", cache, err, asked)
		}
	}
}

// -json may come from GOFLAGS; the last one wins, GOFLAGS being read first.
func TestAsksForJSONReadsGOFLAGS(t *testing.T) {
	t.Setenv("GOENV", "off")
	for _, c := range []struct {
		flags string
		cmd   string
		want  bool
	}{
		{"-json", "go test ./...", true},
		{"--json=true -v", "go test ./...", true},
		{"-json=false", "go test ./...", false},
		{"-json=maybe", "go test ./...", false},
		{"-json", "go test -json=false ./...", false},
		{"-json=false", "go test -json ./...", true},
		{"-json", "go test -run X -- -json=false", true},
		{"-json", "go vet ./...", false},
		{"-v", "go test ./...", false},
		{"", "go test ./...", false},
	} {
		t.Setenv("GOFLAGS", c.flags)
		if got := asksForJSON(strings.Fields(c.cmd)); got != c.want {
			t.Errorf("GOFLAGS=%q %q: %v, want %v", c.flags, c.cmd, got, c.want)
		}
	}
}
