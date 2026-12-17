package main

// Tests that kill the survivors of the mutsweep run over citation.go, equivalent.go
// and hook.go (go-fleettools/mutate#69). A site whose mutation loops forever is
// tested through within(), so the test FAILS FAST instead of hanging.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// within runs f and fails the test when it has not returned in a few seconds.
func within(t *testing.T, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatalf("%s did not return: it loops", what)
	}
}

func TestModCacheDirReadsTheVariableThenGoEnv(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command on PATH")
	}
	realPath := os.Getenv("PATH")

	// The variable answers by itself: with no go command to ask, it is still read.
	t.Setenv("GOMODCACHE", "/named/cache")
	t.Setenv("PATH", t.TempDir())
	if got := modCacheDir(); got != "/named/cache" {
		t.Errorf("modCacheDir = %q, want the variable's value", got)
	}

	// No variable and no go command: nothing, never a guess.
	t.Setenv("GOMODCACHE", "")
	if got := modCacheDir(); got != "" {
		t.Errorf("modCacheDir with no variable and no go command = %q, want empty", got)
	}

	// No variable, a go command: what `go env` says.
	t.Setenv("PATH", realPath)
	want, err := exec.Command("go", "env", "GOMODCACHE").Output()
	if err != nil || len(want) < 2 {
		t.Fatalf("control: go env GOMODCACHE answers nothing here: %v", err)
	}
	if got := modCacheDir(); got == "" || got+"\n" != string(want) {
		t.Errorf("modCacheDir = %q, want %q", got, string(want))
	}
}

// With no module cache named, a file of the working directory must not stand for
// a module file: the cache path would be relative.
func TestNoModuleCacheFindsNoModuleFileInTheWorkingDirectory(t *testing.T) {
	root := citeRepo(t)
	cwd := t.TempDir()
	full := filepath.Join(cwd, "example.net", "one@v0.1.0")
	if err := os.MkdirAll(full, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(full, "o.go"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(cwd)
	if !citationsOK(root, nil, "a.go", "see example.net/one/o.go:1") {
		t.Fatal("control: the module file in the cache is not found")
	}
	old := modCacheDir
	defer func() { modCacheDir = old }()
	modCacheDir = func() string { return "" }
	if citationsOK(root, nil, "a.go", "see example.net/one/o.go:1") {
		t.Error("a module file was read from the working directory")
	}
}

// A declared file that lies outside the tree names no nested module: the root's
// go.mod answers, and the walk up ends.
func TestADeclaredFileOutsideTheTreeFallsBackToTheRootGoMod(t *testing.T) {
	root := citeRepo(t)
	for _, decl := range []string{"../x/y.go", "../../y.go", "..", "/abs/y.go", "", ".", "no/such/dir/f.go"} {
		within(t, "nearestGoMod("+decl+")", func() {
			if !citationsOK(root, nil, decl, "see example.net/one/o.go:1") {
				t.Errorf("declared %q: the root go.mod did not answer", decl)
			}
		})
	}
}

// A tree with no go.mod at all has no module to cite.
func TestNoGoModAnywhereCitesNoModule(t *testing.T) {
	root := t.TempDir()
	gitIn(t, root, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, root, "add", ".")
	gitIn(t, root, "commit", "-m", "x")
	cache := t.TempDir()
	t.Setenv("GOMODCACHE", cache)
	if err := os.MkdirAll(filepath.Join(cache, "example.net", "one@v0.1.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "example.net", "one@v0.1.0", "o.go"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, decl := range []string{"sub/a.go", "a.go", "../a.go"} {
		within(t, "a tree with no go.mod: "+decl, func() {
			if citationsOK(root, nil, decl, "see example.net/one/o.go:1") {
				t.Errorf("declared %q: a module was cited from a tree that has no go.mod", decl)
			}
		})
	}
}

// A log that cannot be read is an error, not an empty list of declarations.
func TestLoadEquivalentsOfAnUnknownBaseIsAnError(t *testing.T) {
	root := citeRepo(t)
	within(t, "loadEquivalents of an unknown base", func() {
		if q, err := loadEquivalents(root, "no-such-base"); err == nil {
			t.Errorf("an unreadable log answered %+v, want an error", q)
		}
	})
}

// A second git step that fails loses only the stray warning.
func TestLoadEquivalentsLosesOnlyTheStrayWarningWhenTheMessagesCannotBeRead(t *testing.T) {
	root := citeRepo(t)
	base := trimNL(gitIn(t, root, "rev-parse", "HEAD"))
	gitIn(t, root, "commit", "--allow-empty", "-m", "declare", "-m", "Mutant-Equivalent: a.go:F: x > 1: see a.go:1")
	old := gitOut
	defer func() { gitOut = old }()
	calls := 0
	gitOut = func(dir string, args ...string) ([]byte, error) {
		for _, a := range args {
			if a == "-z" {
				calls++
				// a failed read may still hand back bytes: none of them is believed
				return []byte("x\n\nMutant-Equivalent: a.go:G: y > 2: see a.go:1\n\nend"), os.ErrInvalid
			}
		}
		return old(dir, args...)
	}
	q, err := loadEquivalents(root, base)
	if err != nil || q == nil || len(q.decls) != 1 || len(q.stray) != 0 || calls != 1 {
		t.Errorf("q=%+v err=%v calls=%d: want the declaration kept, no stray, the message read tried once", q, err, calls)
	}
	if q != nil && q.msgErr == nil {
		t.Errorf("the unreadable messages left no trace in msgErr: the refusal could not say a stray trailer may be missed")
	}
}

// End to end: the unreadable messages are said in the refusal of an unanswered
// survivor, and said only then.
func TestUnreadableMessagesAreSaidInTheRefusal(t *testing.T) {
	old := gitOut
	defer func() { gitOut = old }()
	gitOut = func(dir string, args ...string) ([]byte, error) {
		for _, a := range args {
			if a == "-z" {
				return nil, os.ErrInvalid
			}
		}
		return old(dir, args...)
	}
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	panicRecord(t, work, []entry{{Line: 10, Verdict: survived, Cond: "n > 100"}})
	code, _, why := hookOn(t, work, "gitpush")
	if code != 2 || !strings.Contains(why, "commit messages could not be read") {
		t.Errorf("exit %d: the unreadable messages were not said:\n%s", code, why)
	}
	gitOut = old
	work = newPushRepo(t)
	panicRecord(t, work, []entry{{Line: 10, Verdict: survived, Cond: "n > 100"}})
	_, _, why = hookOn(t, work, "gitpush")
	if strings.Contains(why, "could not be read") {
		t.Errorf("readable messages were reported unreadable:\n%s", why)
	}
}

// A line number too large for an int is no citation, not a wrapped one.
func TestACitedLineBeyondAnIntIsNoCitation(t *testing.T) {
	if got := citations("see a.go:99999999999999999999 and b.go:2"); len(got) != 1 || got[0].path != "b.go" {
		t.Errorf("citations = %+v, want only b.go:2", got)
	}
	root := citeRepo(t)
	if citationsOK(root, nil, "a.go", "see a.go:99999999999999999999") {
		t.Error("an overflowing line number was accepted")
	}
}

// A module file the user cannot open is not a citation.
func TestAnUnreadableModuleFileIsNotACitation(t *testing.T) {
	root := citeRepo(t)
	file := filepath.Join(os.Getenv("GOMODCACHE"), "example.net", "one@v0.1.0", "o.go")
	if !citationsOK(root, nil, "a.go", "see example.net/one/o.go:1") {
		t.Fatal("control: the readable module file is not accepted")
	}
	if err := os.Chmod(file, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(file, 0o644)
	if f, err := os.Open(file); err == nil {
		f.Close()
		t.Skip("this user can open a mode-0 file (root, or a file system without modes)")
	}
	if citationsOK(root, nil, "a.go", "see example.net/one/o.go:1") {
		t.Error("an unreadable module file was accepted")
	}
}

func TestIsAssignmentNames(t *testing.T) {
	for w, want := range map[string]bool{
		"A=1": true, "a1=x": true, "_x=1": true, "A_b9=": true, "ab=c=d": true,
		"1A=x": false, "a-b=x": false, "a b=x": false, "=x": false, "x": false, "a.b=1": false, "a/=1": false, "a:=1": false,
	} {
		if got := isAssignment(w); got != want {
			t.Errorf("isAssignment(%q) = %v, want %v", w, got, want)
		}
	}
}

func TestRefspecsOfTheWordsAfterTheRemote(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, ""},
		{[]string{"origin"}, ""},
		{[]string{"-u", "origin"}, ""},
		{[]string{"origin", "a"}, "a"},
		{[]string{"-u", "origin", "a", "b"}, "a b"},
		{[]string{"-o", "ci.skip", "origin", "x"}, "x"},
		{[]string{"-o", "ci.skip", "origin", `"x"`}, unparsableRefs}, // a quoted word is not read: fail closed
		{[]string{"--force", "origin", "main:feat", "--dry-run"}, "main:feat"},
		{[]string{"origin", "main:feat", "--tags"}, unparsableRefs},
		{[]string{"--all", "origin"}, unparsableRefs},
		{[]string{"--mirror", "origin"}, unparsableRefs},
		{[]string{"origin", "-d", "feat"}, unparsableRefs},
	} {
		if got := refspecsOf(tc.args); got != tc.want {
			t.Errorf("refspecsOf(%q) = %q, want %q", tc.args, got, tc.want)
		}
	}
}

func trimNL(s string) string {
	for len(s) > 0 && (s[len(s)-1] == '\n' || s[len(s)-1] == '\r') {
		s = s[:len(s)-1]
	}
	return s
}
