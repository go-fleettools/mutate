package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRefspecsOfWideningOptionsAreUnparsable(t *testing.T) {
	for _, opt := range []string{"--all", "--mirror", "--tags", "--prune", "-d", "--delete"} {
		if got := refspecsOf([]string{opt, "origin"}); got != unparsableRefs {
			t.Errorf("refspecsOf(%s origin) = %q, want unparsable: it sends more than the words name", opt, got)
		}
		if got := refspecsOf([]string{"origin", "main", opt}); got != unparsableRefs {
			t.Errorf("refspecsOf(origin main %s) = %q, want unparsable", opt, got)
		}
	}
}

func TestSendsHEADFollowsTheConfiguration(t *testing.T) {
	cfg := func(args ...string) string {
		work := newPushRepo(t)
		if len(args) > 0 {
			gitIn(t, work, append([]string{"config"}, args...)...)
		}
		return work
	}
	for _, tc := range []struct {
		name string
		args []string
		want bool
	}{
		{"unset", nil, true},
		{"simple", []string{"push.default", "simple"}, true},
		{"current", []string{"push.default", "current"}, true},
		{"upstream", []string{"push.default", "upstream"}, true},
		{"tracking", []string{"push.default", "tracking"}, true},
		{"matching", []string{"push.default", "matching"}, false},
		{"nothing", []string{"push.default", "nothing"}, false},
		{"unknown", []string{"push.default", "bogus"}, false},
		{"remote push", []string{"remote.origin.push", "refs/heads/*:refs/heads/*"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sendsHEAD(cfg(tc.args...)); got != tc.want {
				t.Errorf("sendsHEAD = %v, want %v", got, tc.want)
			}
		})
	}
	err := errors.New("git config --get x: exit status 128: fatal")
	if exitedOne(err) || !exitedOne(errors.New("git config --get x: exit status 1: ")) {
		t.Error("exitedOne must read exit status 1 exactly, not 128")
	}
}

// A configuration git fails to read (not "unset", which is exit 1) is not a reading
// that HEAD is sent.
func TestSendsHEADUnreadableConfigurationIsNo(t *testing.T) {
	old := gitOut
	defer func() { gitOut = old }()
	for _, tc := range []struct {
		name  string
		first error
		then  error
	}{
		{"regexp read fails", errors.New("git config: exit status 128: bad"), nil},
		{"push.default read fails", errors.New("git config: exit status 1: "), errors.New("git config: exit status 128: bad")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := 0
			gitOut = func(dir string, args ...string) ([]byte, error) {
				n++
				if n == 1 {
					return nil, tc.first
				}
				// Each later key answers as an unset one does, except push.default, so a
				// guard-less reading goes on to accept "simple" and only the guard under
				// test (not the reads after it) can make the answer "no".
				if args[len(args)-1] != "push.default" {
					return nil, errors.New("git config: exit status 1: ")
				}
				if tc.then == nil {
					return []byte("simple\n"), nil
				}
				return nil, tc.then
			}
			if sendsHEAD(t.TempDir()) {
				t.Error("sendsHEAD = true on a configuration that could not be read")
			}
		})
	}
}

func TestSharesPushedCommitsUnrelatedTipIsDropped(t *testing.T) {
	work := newPushRepo(t)
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	head := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	if !sharesPushedCommits(work, base, head) {
		t.Error("HEAD itself shares nothing with HEAD")
	}
	if sharesPushedCommits(work, base, base) {
		t.Error("the base holds no commit the base lacks")
	}
	gitIn(t, work, "checkout", "--orphan", "other")
	gitIn(t, work, "commit", "--allow-empty", "-m", "unrelated")
	other := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	gitIn(t, work, "checkout", "feature")
	if sharesPushedCommits(work, base, other) {
		t.Error("an unrelated history shares nothing with HEAD")
	}
	if !sharesPushedCommits(work, base, "not-a-commit") {
		t.Error("a tip that cannot be compared must be kept, not dropped")
	}
}

func TestTrailerSeparatorsConfigDoesNotChangeTheParse(t *testing.T) {
	work := newPushRepo(t)
	gitIn(t, work, "config", "trailer.separators", "=")
	msg := filepath.Join(t.TempDir(), "m")
	if err := os.WriteFile(msg, []byte("subject\n\nbody\n\nMutant-Equivalent: a:b: c: d\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "commit", "--allow-empty", "-F", msg)
	got, err := gitOut(work, "log", "-1", "--format=%(trailers:key=Mutant-Equivalent,valueonly)")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(got)) != "a:b: c: d" {
		t.Errorf("trailer value = %q with trailer.separators set, want the colon reading", got)
	}
}

// A push whose base cannot be found has no range to compare the tips against: it
// resolves nothing (empty, non-nil), it does not keep every tip.
func TestPushedTipsWithoutABaseKeepsNone(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-b", "main")
	gitIn(t, dir, "commit", "--allow-empty", "-m", "one")
	if tips := pushedTips(dir, "HEAD"); tips == nil || len(tips) != 0 {
		t.Errorf("tips = %#v, want an empty non-nil list: no base, no comparison", tips)
	}
}

func TestGitCmdIgnoresGrafts(t *testing.T) {
	cmd := gitCmd(context.Background(), t.TempDir(), "status")
	var graft, replace, comment bool
	for _, e := range cmd.Env {
		if e == "GIT_GRAFT_FILE="+os.DevNull {
			graft = true
		}
	}
	for _, a := range cmd.Args {
		replace = replace || a == "--no-replace-objects"
		comment = comment || a == "core.commentChar=#"
	}
	if !graft || !replace || !comment {
		t.Errorf("gitCmd graft=%v replace=%v commentChar=%v, want all pinned", graft, replace, comment)
	}
	t.Setenv("GIT_GRAFT_FILE", "/some/where")
	for _, e := range gitCmd(context.Background(), t.TempDir(), "status").Env {
		if e == "GIT_GRAFT_FILE=/some/where" {
			t.Error("the caller's GIT_GRAFT_FILE reached git")
		}
	}
}

func TestGitBudgetRefusesWhenExhausted(t *testing.T) {
	work := newPushRepo(t)
	b := &gitBudget{left: 2}
	for i := 0; i < 2; i++ {
		if _, err := b.git(work, "rev-parse", "HEAD"); err != nil {
			t.Fatalf("read %d refused: %v", i, err)
		}
	}
	if b.out {
		t.Error("out set before the budget ran out")
	}
	if _, err := b.git(work, "rev-parse", "HEAD"); !errors.Is(err, errGitBudget) {
		t.Errorf("third read err = %v, want errGitBudget", err)
	}
	if !b.out || b.left != 0 {
		t.Errorf("out=%v left=%d, want out and 0 left", b.out, b.left)
	}
}

// citedInModule is handed a path that cleanCitedPath would have refused: the
// containment check holds on its own, without that filter before it.
func TestCitedInModuleNeverLeavesTheModuleCache(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	root := t.TempDir()
	cache := filepath.Join(root, "cache")
	if err := os.MkdirAll(filepath.Join(cache, "example.com", "m@v1.0.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "secret.txt"), []byte("a\nb\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := modCacheDir
	defer func() { modCacheDir = old }()
	modCacheDir = func() string { return cache }
	if err := os.WriteFile(filepath.Join(work, "go.mod"), []byte("module example.com/g\n\ngo 1.27\n\nrequire example.com/m v1.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "commit", "-qam", "a required module")
	if citedInModule(work, []string{"HEAD"}, "g.go", cite{path: "example.com/m/../../../secret.txt", from: 1, to: 2}) {
		t.Error("a file outside the module cache was read as a module's file")
	}
}

// A proof whose citations, read against every pushed ref, cost more git processes
// than one push may spend is refused, and the refusal says why.
func TestTheGitBudgetOfOnePushIsSaidInTheRefusal(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	panicRecord(t, work, review69Survivor)
	old := modCacheDir
	t.Cleanup(func() { modCacheDir = old })
	modCacheDir = func() string { return "" }
	proof := strings.Repeat("(no.such:1)", maxCitations)
	gitIn(t, work, "commit", "--allow-empty", "-m", "declare", "-m", "Mutant-Equivalent: g.go:Check: n > 100: "+proof)
	words := ""
	for i := 0; i < maxPushedTips; i++ {
		name := fmt.Sprintf("t%02d", i)
		// Each ref is its own commit on top of the declaration: the tips are distinct,
		// and every one of them carries it.
		gitIn(t, work, "switch", "-q", "-c", name)
		gitIn(t, work, "commit", "--allow-empty", "-m", name)
		gitIn(t, work, "switch", "-q", "-")
		words += " " + name
	}
	code, msg, why := hookOn(t, work, "gitpush origin"+words)
	if code != 2 {
		t.Fatalf("exit %d, want 2:\n%s\n%s", code, msg, why)
	}
	if !strings.Contains(msg+why, fmt.Sprintf("more than %d git processes", maxEquivGit)) {
		t.Errorf("the refusal does not name the git budget:\n%s\n%s", msg, why)
	}
}

// The go.mod a tip requires is read once per tip, however many citations ask:
// the second citation costs no git process.
func TestRequiredModulesAreReadOncePerTip(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	if err := os.WriteFile(filepath.Join(work, "go.mod"), []byte("module example.com/g\n\ngo 1.27\n\nrequire example.com/m v1.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "commit", "-qam", "a required module")
	old := modCacheDir
	t.Cleanup(func() { modCacheDir = old })
	modCacheDir = func() string { return filepath.Join(t.TempDir(), "cache") }
	b := &gitBudget{left: maxProofGit}
	r := &citer{root: work, tips: []string{"HEAD"}, decl: "g.go", b: b, mods: map[string]map[string]string{}}
	r.inModule(cite{path: "example.com/m/a.go", from: 1, to: 1})
	after := b.left
	if after == maxProofGit {
		t.Fatal("the first citation read no go.mod")
	}
	r.inModule(cite{path: "example.com/m/b.go", from: 1, to: 1})
	if b.left != after {
		t.Errorf("a second citation at the same tip spent %d more git process(es)", after-b.left)
	}
	if got := r.required("HEAD")["example.com/m"]; got != "v1.0.0" {
		t.Errorf("required = %q, want v1.0.0", got)
	}
}
