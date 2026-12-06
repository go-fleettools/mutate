package main

import (
	"strings"
	"testing"

	"mvdan.cc/sh/v3/syntax"
)

// inertOf parses one simple command and asks inert about it.
func inertOf(t *testing.T, cmd string) bool {
	t.Helper()
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(cmd), "")
	if err != nil || len(f.Stmts) != 1 {
		t.Fatalf("parse %q: %v", cmd, err)
	}
	call, ok := f.Stmts[0].Cmd.(*syntax.CallExpr)
	if !ok {
		t.Fatalf("%q is not a simple command", cmd)
	}
	return inert(cmdBase(lit(call.Args[0])), call.Args)
}

// Every reader is inert with the options it takes and not with any other.
func TestInertReadersTakeOnlyTheirOptions(t *testing.T) {
	yes := []string{
		"grep -rn gitpush .",
		"grep -n -- gitpush f",
		"grep --include=*.go gitpush .",
		"grep --include '*.go' gitpush .",
		"grep --line-number gitpush f",
		"grep -5 gitpush f",
		"grep -A3 gitpush f",
		"grep -A 3 gitpush f",
		"grep -e gitpush f",
		"rg -n gitpush .",
		"rg --type go gitpush .",
		"cat -n f",
		"cat f",
		"wc -l f",
		"wc --lines f",
		"head -n 5 f",
		"head -20 f",
		"head --lines=3 f",
		"tail -n5 f",
		"sed -n 1,40p f",
		"sed -n 5d f",
		"cp -f a gitpush",
		"mv a /x/gitpush",
		"git log --oneline",
		"git log -- gitpush",
		"git show HEAD",
		"git commit -m msg",
		"go test ./...",
		"go -C d test ./...",
		"gotest -count=1 ./...",
		"command -v gitpush",
		"echo gitpush",
		"agentsync claim x",
	}
	no := []string{
		"grep --pre=sh x f",
		"grep --pre sh x f",
		"grep -O x f",
		"grep --line-number=3 x f",
		"grep $o x f",
		"rg $x gitpush",
		"rg --pre sh x",
		"cat -Q f",
		"wc -Q f",
		"head -Q f",
		"sed -i 1p f",
		"sed -n 1e f",
		"sed -n",
		"cp a b",
		"cp -Q a gitpush",
		"cp a",
		"git",
		"git fetch x",
		"git -C d log",
		"git log --upload-pack=x",
		"git log --upl x",
		"git grep -Ox y",
		"git log $x",
		"go",
		"go run x",
		"go tool x",
		"go test --exec=x",
		"go test -exec x",
		"go test $x",
		"gotest -toolexec=x",
		"command gitpush",
		"command",
		"less f",
		"find . -name x",
	}
	for _, c := range yes {
		if !inertOf(t, c) {
			t.Errorf("want inert: %q", c)
		}
	}
	for _, c := range no {
		if inertOf(t, c) {
			t.Errorf("want NOT inert: %q", c)
		}
	}
}

// A variable that makes a program run is named exactly.
func TestRunsProgramNames(t *testing.T) {
	for _, n := range []string{"PAGER", "EDITOR", "VISUAL", "LESSOPEN", "LESSCLOSE", "BASH_ENV", "ENV", "ZDOTDIR",
		"PROMPT_COMMAND", "GOFLAGS", "GIT_EDITOR", "LD_PRELOAD", "DYLD_INSERT_LIBRARIES"} {
		if !runsProgram(n) {
			t.Errorf("%s runs a program", n)
		}
	}
	for _, n := range []string{"HOME", "PATH", "LANG", "GITHUB", "X", ""} {
		if runsProgram(n) {
			t.Errorf("%s does not", n)
		}
	}
}
