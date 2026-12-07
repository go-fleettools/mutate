package main

import (
	"strings"
	"testing"
)

// The CLOSED SET (round 9 of #58, see the header of hookwrap.go): a command line
// that holds the name gitpush as data is allowed only when every command in it
// is a known reader, called by a bare name. Each row is read by scanCommand
// alone, so a verdict here is the reader's and not the gate's.

func dataRefused(t *testing.T, cmd string) {
	t.Helper()
	if _, unread := scanCommand(cmd, t.TempDir()); len(unread) == 0 {
		t.Errorf("%q: allowed, want refused", cmd)
	}
}

func dataAllowed(t *testing.T, cmd string, pushes int) {
	t.Helper()
	got, unread := scanCommand(cmd, t.TempDir())
	if len(unread) != 0 {
		t.Errorf("%q: refused, want allowed: %v", cmd, unread)
	}
	if len(got) != pushes {
		t.Errorf("%q: %d pushes read, want %d", cmd, len(got), pushes)
	}
}

// onlyClosedSet reports refusals that are the closed set's alone (or none).
func onlyClosedSet(unread []string) bool {
	for _, u := range unread {
		if !strings.Contains(u, "holds the name gitpush as data") {
			return false
		}
	}
	return true
}

func TestClosedSetRefusesACommandOutOfIt(t *testing.T) {
	for _, cmd := range []string{
		// a program the reader does not know, beside a stored name
		`git commit -q --allow-empty -m 'gitpush origin HEAD'; tool-a`,
		`echo gitpush; tool-a`,
		`tool-a; echo gitpush`,
		// a reader's name behind a path is a program of that directory
		`echo gitpush; ./ls`,
		`./echo gitpush`,
		`bin/cat gitpush`,
		`/usr/bin/grep -n gitpush f`,
		// the name as the shell decodes it, which the raw text does not hold
		`echo $'\x67itpush'; tool-a`,
		// a comment is data: the hook cannot tell who reads the command line again
		"tool-a # gitpush later",
		// a function is not in the set, whatever its body
		`f() { ls; }; echo gitpush`,
		// a push beside the data does not bring the other command into the set
		`git commit -q -m 'gitpush origin HEAD'; tool-a; gitpush origin HEAD`,
		// the name as a substring: glued to an option letter, behind an assignment,
		// in a word that is not plain, in another case
		`tool-a -Sgitpush`,
		`tool-a -Sgitpushx`,
		`tool-a --run=xgitpush`,
		`tool-a CC=xgitpush`,
		`tool-a x:gitpushx`,
		`tool-a +xgitpush`,
		`tool-a GITPUSH`,
		`tool-a "-Sgitpush origin"`,
	} {
		dataRefused(t, cmd)
	}
	// glued to name characters inside a plain word, the name is another name
	for _, cmd := range []string{
		`tool-a gitpush-notes.txt`, `tool-a x_gitpush`, `tool-a TestGitpushHook`,
		`tool-a cmd/gitpushd/main.go`, `tool-a gitpushed -S gitpushx`,
	} {
		dataAllowed(t, cmd, 0)
	}
	// one reason for one line, whatever else refuses it
	if _, u := scanCommand(`xargs gitpush`, t.TempDir()); len(u) != 1 || onlyClosedSet(u) {
		t.Errorf("xargs gitpush: refusals %q, want the reader's own reason alone", u)
	}
}

func TestClosedSetAllowsItsReaders(t *testing.T) {
	for cmd, pushes := range map[string]int{
		`git commit -q --allow-empty -m 'about gitpush'`:                        0,
		`cd x && export A=1 && git commit -q --allow-empty -m 'about gitpush'`:  0,
		`git commit -q --allow-empty -m 'about gitpush' && gitpush origin HEAD`: 1,
		`git commit -q --allow-empty -m 'about gitpush'; git status`:            0,
		`grep -n gitpush f; ls; cat f`:                                          0,
		`gitpush origin a; gitpush origin b; echo gitpush done`:                 2,
		`git add cmd/gitpush/main.go`:                                           0,
		`mkdir -p cmd/gitpush`:                                                  0,
		`mkdir -pv -m 0755 cmd/gitpush`:                                         0,
		`tool-a; tool-b; gitpush origin HEAD`:                                   1, // no data: the name is a push's command word
		`tool-a; tool-b; git""push origin HEAD`:                                 1, // the same, spelled with quotes
		`tool-a; tool-b; ~/.local/bin/gitpush origin HEAD`:                      1,
		`tool-a; tool-b; brief -n 5 -- gitpush origin HEAD`:                     1,
		`f() { tool-a; }; f`:                                                    0,
		`tool-a; tool-b`:                                                        0,
	} {
		dataAllowed(t, cmd, pushes)
	}
	dataRefused(t, `mkdir -Z cmd/gitpush`) // an option the reader does not list
}

// The go command beside a path that holds the name: read when no flag and no
// variable names a program.
func TestClosedSetReadsTheGoCommand(t *testing.T) {
	for _, cmd := range []string{
		`go test ./cmd/gitpush/`,
		`go vet ./cmd/gitpush/...`,
		`GOBIN=~/.local/bin go install example.org/x/cmd/gitpush@latest`,
		`GOOS=linux GOARCH=arm64 go build ./cmd/gitpush`,
		`gotest -run 'TestGitpushHook' ./...`,
	} {
		dataAllowed(t, cmd, 0)
	}
	for _, cmd := range []string{
		`CC=tool-a go build ./cmd/gitpush`,
		`GOFLAGS=-toolexec=tool-a go build ./cmd/gitpush`,
		`GOBIN=$HOME/bin go install ./cmd/gitpush`, // a value the reader does not read whole
		`export GOFLAGS=-toolexec=tool-a; go build ./cmd/gitpush`,
		`go build -toolexec tool-a ./cmd/gitpush`,
		`go run ./cmd/gitpush`,
		`./go test ./cmd/gitpush/`,
	} {
		dataRefused(t, cmd)
	}
}

// A file written beside a git or go command: with core.hooksPath set by an
// earlier call, the file is a hook the commit runs; a test file is run by go test.
func TestClosedSetRefusesAWriteBesideARunner(t *testing.T) {
	for _, cmd := range []string{
		`echo 'gitpush origin HEAD' > .husky/pre-commit; git commit -q --allow-empty -m x`,
		`git log -1 --format='gitpush origin HEAD' --output=.husky/pre-commit; git commit -q --allow-empty -m x`,
		`echo 'gitpush origin HEAD' > x_test.go; go test ./...`,
		`go test ./... ; echo gitpush > x.txt`,
	} {
		dataRefused(t, cmd)
	}
	for _, cmd := range []string{
		`gotest -run 'TestGitpushHook' ./... > out.txt 2>&1`, // one command: nothing else to run what it writes
		`cd x && git log --grep gitpush > out.txt`,
		`echo gitpush > a.txt; cat a.txt`, // no runner
		`git status; echo gitpush`,        // no write
		`echo gitpush; ls -o; git status`, // -o writes a file only for the tools that say so
	} {
		dataAllowed(t, cmd, 0)
	}
}

// Arithmetic evaluates a NAME as an expression: `_` is the last argument of the
// previous command, and a command substitution it holds runs.
func TestClosedSetRefusesArithmetic(t *testing.T) {
	relay := `echo 'a[$(gitpush origin HEAD)]' >/dev/null; `
	for _, cmd := range []string{
		relay + `echo $((_))`,
		relay + `(( _ ))`,
		relay + `let _`,
		relay + `[[ _ -eq 0 ]]`,
		relay + `echo ${x[_]}`,
		relay + `echo ${x:_:1}`,
		relay + `x[_]=1`,
		relay + `for ((;_;)); do ls; done`,
		// the same contexts reached through a variable, with no `_` in sight
		relay + `echo $((x))`,
		relay + `echo ${x[y]}`,
		relay + `echo ${x:y}`,
		relay + `x[y]=1`,
		// a bare `_` where no arithmetic shows
		relay + `echo _`,
		relay + `echo "$_"`,
		relay + `echo '_'`,
	} {
		dataRefused(t, cmd)
	}
	for _, cmd := range []string{
		`echo $((1+2)); ls`,       // no data
		`echo gitpush_notes a_b`,  // `_` inside a name is no bare `_`
		`echo "${x}" gitpush; ls`, // a parameter with no subscript and no offset
	} {
		dataAllowed(t, cmd, 0)
	}
}

// A comment line that ends in a backslash: the parser joins the next line to the
// comment, the shell runs it.
func TestClosedSetRefusesACommentSplicedToTheNextLine(t *testing.T) {
	for _, cmd := range []string{
		"echo x #\\\ngitpush origin HEAD",
		"echo x # note \\\ngitpush origin HEAD",
		"ls # \\\r\ngitpush origin HEAD",
	} {
		dataRefused(t, cmd)
	}
	// two carriage returns: the parser does not join the lines, so the push is read
	dataAllowed(t, "ls # \\\r\r\ngitpush origin HEAD", 1)
	for _, cmd := range []string{
		"echo x # gitpush later\nls",
		"echo gitpush \\\n  done",     // a continuation outside a comment
		"echo 'gitpush' # a \\ b\nls", // a backslash inside the comment
		"echo x # note \\\nls -l\nls", // no data
	} {
		dataAllowed(t, cmd, 0)
	}
}

// make takes NAME=value as an argument and exports it to its recipes, and
// --eval reads makefile text. Each line names gitpush only as a push, so the
// closed set is silent: runsProgramEnv refuses.
func TestMakeArgumentsThatSetARunProgramVariable(t *testing.T) {
	for _, cmd := range []string{
		`make EDITOR=sh x && gitpush origin HEAD`,
		`gmake VISUAL:=sh x && gitpush origin HEAD`,
		`make GIT_EDITOR+=sh x && gitpush origin HEAD`,
		`make PAGER?=sh x && gitpush origin HEAD`,
		`nice make EDITOR=sh x && gitpush origin HEAD`,
		`make --eval='x: ; true' x && gitpush origin HEAD`,
		`make --eval 'x: ; true' x && gitpush origin HEAD`,
		`make --ev='x: ; true' x && gitpush origin HEAD`,
		`make -E 'x: ; true' x && gitpush origin HEAD`,
		`make -kE 'x: ; true' x && gitpush origin HEAD`,
		`MAKEFLAGS='EDITOR=sh' make x && gitpush origin HEAD`,
		`GNUMAKEFLAGS='--eval=x:' make x && gitpush origin HEAD`,
		`MAKEFILES=other.mk make x && gitpush origin HEAD`,
		`MFLAGS=-e make x && gitpush origin HEAD`,
	} {
		dataRefused(t, cmd)
	}
	for _, cmd := range []string{
		`make CC=clang x && gitpush origin HEAD`,
		`make -k -e x && gitpush origin HEAD`,
		`make --environment-overrides x && gitpush origin HEAD`,
		`make --e x && gitpush origin HEAD`,         // too short to be --eval alone
		`tool-a EDITOR=sh x && gitpush origin HEAD`, // an argument of another program is not exported
		`tool-a --eval=x && gitpush origin HEAD`,
	} {
		dataAllowed(t, cmd, 1)
	}
}
