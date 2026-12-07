package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"mvdan.cc/sh/v3/syntax"
)

// lineRefusedAlone reports whether scanning the command line, as it is, refuses it.
func lineRefusedAlone(cmd string) bool {
	_, unread := scanCommand(cmd, "/")
	return len(unread) > 0
}

// lineJudged reports whether the command line is refused once it names gitpush
// (as the argument of echo, which runs nothing): the reasons the reader cannot
// follow what it runs refuse a line only then.
func lineJudged(cmd string) bool {
	return lineRefusedAlone(cmd + "\necho gitpush")
}

func checkJudged(t *testing.T, want bool, cmds ...string) {
	t.Helper()
	for _, c := range cmds {
		if got := lineJudged(c); got != want {
			t.Errorf("%q: judged=%v, want %v", c, got, want)
		}
	}
}

// A redirect that writes a file next to a statement that is not inert is judged.
func TestFileWritesBesideARunningStatementAreJudged(t *testing.T) {
	checkJudged(t, true,
		"echo x > f && make", "echo x >> f && make", "echo x >| f && make",
		"echo x &> f && make", "echo x &>> f && make", "echo x <> f && make",
		"echo x >&f && make", "echo x > $f && make", "echo x 1> f; make",
		"cp a b && make", "tee f && make", "dd of=f && make", "mv a b && make",
		"install a b && make", "ln -s a b && make",
		"git log --output=f && make", "git log --out=f && make",
	)
	checkJudged(t, false,
		"echo x > f", "echo x > /dev/null && ls", "echo x 2>&1 && ls",
		"echo x >&- && ls", "echo x >&2 && ls", "echo x 2>/dev/null; ls",
		"ls && cat f", "git log --oneline",
	)
	// make is out of the closed set beside the name, with or without a write
	checkJudged(t, true, "ls && make", "echo x > /dev/null && make", "sort -o f x && make", "make --output-sync && make")
}

// A write into a startup file or a git hook is judged even alone.
func TestProtectedWritesAreJudgedAlone(t *testing.T) {
	for _, c := range []string{
		"echo x >> ~/.zshenv", "echo x > ~/.zshrc", "cp a .git/hooks/pre-push", "echo x > .git/config",
	} {
		if !lineRefusedAlone(c) {
			t.Errorf("%q: a write into a startup file or a git hook is refused with no name in the line", c)
		}
	}
	if lineRefusedAlone("echo x > notes.txt") || lineRefusedAlone("cp a b") {
		t.Error("an ordinary write is allowed when nothing names gitpush")
	}
	checkJudged(t, true,
		"echo x >> ~/.zshenv", "echo x > ~/.zshrc", "echo x >> ~/.bashrc",
		"echo x > ~/.profile", "echo x > ~/.bash_profile", "echo x > .envrc",
		"echo x > .git/hooks/pre-push", "cp a .git/hooks/pre-push",
		"echo x > .git/config", "tee ~/.config/git/config", "echo x > '.git/hooks/pre-push'",
		`echo x > .gi\t/hooks/pre-push`, "echo x > /etc/profile",
	)
	checkJudged(t, false, "echo x > notes.txt")
	// cp is itself not inert and writes a file
	checkJudged(t, true, "cp a b")
}

// go runs what its variables and flags name: only the read-only forms are inert.
func TestGoIsJudgedExceptTheReadOnlyForms(t *testing.T) {
	checkJudged(t, true,
		"go run .", "go generate ./...", "go tool x", "go build -toolexec x ./...", "gotest -exec x",
		"go env -w X=1", "go env -u X", "gotip env -w X=1", "go list -toolexec=x ./...", "go list -exec x ./...",
		"go list -overlay x ./...", "go list -ldflags=-x ./...",
		"go list -vettool=x ./...",
		"GOFLAGS=-x go list ./...", "CC=x go version", "GOENV=f go env",
		"export CC=x; go version", "declare CGO_ENABLED=1; go env", "export GOFLAGS; go list",
		"go version $x", "go",
	)
	checkJudged(t, false,
		"go version", "go env", "go env GOPATH", "go list ./...", "go list -m all",
		"go doc fmt", "go -C d list ./...",
		// round 9: no flag and no variable that names a program
		"go build ./...", "go test ./...", "go install ./cmd/x", "go vet ./...",
		"gotest -run X", "go1.22 test ./...", "go1.22rc1 build", "gotip build",
		"go list -export ./...", "go list -test ./...", "go env -json",
	)
	// not a read-only subcommand; and any touch of a go variable taints the line
	checkJudged(t, true, "go help", "unset GOFLAGS; go version", "read GOFLAGS; go version",
		"for CC in a; do go version; done")
}

// goReadOnly never indexes past the words it was given.
func TestGoReadOnlyOfNothingIsFalse(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("goReadOnly indexed past its words: %v", r)
		}
	}()
	if goReadOnly("go", nil) {
		t.Error("go with no word is not read-only")
	}
	f, err := syntax.NewParser().Parse(strings.NewReader("go -C d\n"), "")
	if err != nil {
		t.Fatal(err)
	}
	if goReadOnly("go", f.Stmts[0].Cmd.(*syntax.CallExpr).Args[1:]) {
		t.Error("go -C d, with no subcommand, is not read-only")
	}
}

// goReadOnly asked directly, both sides of each of its refusals. Through a
// command line they cannot be told apart since the closed set: a go command
// goInert refuses is judged before goQuiet's answer counts (the sweep of #58
// left hookinert.go:262, :270 and :276 alive, with and without the shell oracle).
func TestGoReadOnlyBothSidesOfEachRefusal(t *testing.T) {
	for line, want := range map[string]bool{
		"go version":            true,
		"gotest version":        false, // not the go command itself
		"gotip doc fmt":         false,
		"go version $x":         false, // a word that is not literal
		"go doc fmt":            true,
		"go help":               false, // no read-only subcommand
		"go build ./...":        false,
		"go env -json":          true,
		"go env -w X=1":         false, // a banned flag of its subcommand
		"go env --u X":          false,
		"go env w":              true, // the same letter, not a flag
		"go list ./...":         true,
		"go list -export ./...": false,
		"go list export":        true,
		"go -C d list -m all":   true,
		"go list -test=true .":  false,
	} {
		f, err := syntax.NewParser().Parse(strings.NewReader(line+"\n"), "")
		if err != nil {
			t.Fatal(err)
		}
		args := f.Stmts[0].Cmd.(*syntax.CallExpr).Args
		if got := goReadOnly(lit(args[0]), args[1:]); got != want {
			t.Errorf("goReadOnly(%q) = %v, want %v", line, got, want)
		}
	}
}

func TestGoEnvNames(t *testing.T) {
	for in, want := range map[string]bool{
		"GOFLAGS": true, "GOENV": true, "CGO_ENABLED": true, "CC": true, "CXX": true,
		"CCX": false, "PATH": false, "HOME": false, "": false, "GOFLAGS=x": true,
	} {
		if got := goEnvName(in); got != want {
			t.Errorf("goEnvName(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestLooksUp(t *testing.T) {
	for in, want := range map[string]bool{
		"-v": true, "-V": true, "-pv": true, "-pV": true, "-p": false, "": false,
		"v": false, "-x": false, "-vx": false, "--": false,
	} {
		f, err := syntax.NewParser().Parse(strings.NewReader("x "+in+"\n"), "")
		if err != nil {
			t.Fatal(err)
		}
		args := f.Stmts[0].Cmd.(*syntax.CallExpr).Args[1:]
		if in == "" {
			args = nil
		}
		if got := looksUp(args); got != want {
			t.Errorf("looksUp(%q) = %v, want %v", in, got, want)
		}
	}
	if looksUp(nil) {
		t.Error("looksUp(nil)")
	}
}

func TestMentionsSeesTheNameThroughQuotes(t *testing.T) {
	for in, want := range map[string]bool{
		"gitpush": true, `g\itpush`: true, `git''push`: true, `"git"push`: true,
		"git push": false, "gitpushed": false, "": false,
	} {
		if got := mentions(in); got != want {
			t.Errorf("mentions(%q) = %v, want %v", in, got, want)
		}
	}
}

// The reader that cannot read judges the command line: too deep, too long,
// unparsable, a word it cannot resolve, a wrapper that leaves no command.
func TestWhatTheReaderCannotReadIsJudged(t *testing.T) {
	checkJudged(t, true,
		strings.Repeat("{ ", maxDepth+5)+"true;"+strings.Repeat(" }", maxDepth+5),
		"for x (a b) echo $x",
		"${p}ush origin feature",
		"$(echo gitpush) origin feature",
		"command", "env", "exec", "nohup",
		strings.Repeat("x", maxParsed+1),
	)
	checkJudged(t, false, "ls", "true")
}

func TestScanFailHelper(t *testing.T) {
	var r scanResult
	for range maxUnread + 3 {
		r.fail("not read")
	}
	if r.why != "" {
		t.Errorf("why = %q: a text not read is a refusal, not a reason kept for later", r.why)
	}
	if len(r.unread) != maxUnread || !strings.HasPrefix(r.unread[0], "not read (a command the hook cannot read is refused") {
		t.Errorf("unread = %d entries, first %q; want %d refusals with no condition", len(r.unread), r.unread[0], maxUnread)
	}
}

// A pipe stage with a redirect, a background or a negation ends the flattened walk.
func TestPipeStagesWithRedirectsAreStillRead(t *testing.T) {
	for _, cmd := range []string{
		"cat | cat > f | gitpush origin feature",
		"cat |& cat | gitpush origin feature",
		"! cat | gitpush origin feature",
		"cat | { gitpush origin feature; }",
		"cat | cat & gitpush origin feature",
		"cat 2>/dev/null | gitpush origin feature",
	} {
		pushes, _ := scanCommand(cmd, "/")
		if len(pushes) == 0 {
			t.Errorf("%q: the push is not found", cmd)
		}
	}
}

// zsh AUTO_CD: a directory used as a command is a `cd`, so the push after it is
// judged from a directory the hook cannot follow.
func TestAutoCDMarksTheDirectoryUnknown(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "clone"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "prog"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	for cmd, unknown := range map[string]bool{
		"~ && gitpush origin x":                              true,
		"clone && gitpush origin x":                          true,
		"./clone && gitpush origin x":                        true,
		filepath.ToSlash(dir) + "/clone && gitpush origin x": true,
		"~/clone-not-there && gitpush origin x":              false,
		"./missing && gitpush origin x":                      false,
		"./bin/new-tool && gitpush origin x":                 false,
		"prog && gitpush origin x":                           false,
		"./prog && gitpush origin x":                         false,
		"ls && gitpush origin x":                             false,
		"missing && gitpush origin x":                        false,
		"(clone); gitpush origin x":                          false,
	} {
		pushes, unread := scanCommand(cmd, dir)
		if got := len(unread) > 0; got != unknown {
			t.Errorf("%q: unread=%v (%v), want %v; pushes %v", cmd, got, unread, unknown, pushes)
		}
	}
}

// With no home directory, `~` names nothing: it is no directory.
func TestAutoCDWithoutAHomeIsNoDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", "")
	} else {
		t.Setenv("HOME", "")
	}
	if autoCD(t.TempDir(), "~") || autoCD(t.TempDir(), "~/x") {
		t.Error("~ with no home directory is AUTO_CD")
	}
}

// A scan asks the file system once per (directory, word): the answer is kept.
func TestAutoCDIsAskedOncePerWord(t *testing.T) {
	dir := t.TempDir()
	d := filepath.Join(dir, "d")
	if err := os.Mkdir(d, 0o755); err != nil {
		t.Fatal(err)
	}
	var r scanResult
	if !r.autoCD(dir, "d") {
		t.Fatal("an existing directory is AUTO_CD")
	}
	if err := os.Remove(d); err != nil {
		t.Fatal(err)
	}
	if !r.autoCD(dir, "d") {
		t.Error("the first answer is kept for the rest of the scan")
	}
	if r.autoCD(dir, "e") {
		t.Error("another word is asked again, and is no directory")
	}
	var fresh scanResult
	if fresh.autoCD(dir, "d") {
		t.Error("a new scan asks again")
	}
}

// Builtins that run nothing never make a line non-inert.
func TestQuietBuiltinsDoNotJudgeAWrite(t *testing.T) {
	checkJudged(t, false,
		"echo x > f; cd /; export A=1; set -e; true; false; : ; test -f x; [ -f x ]",
		"echo x > f; read a; shift; wait; local a; readonly b; unset c; declare d",
	)
}
