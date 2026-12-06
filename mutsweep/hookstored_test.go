package main

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// The whole-script clauses of the invariant (security review of f1187cf): each
// refusal names its reason, so that a refusal for another reason does not pass.
func TestAStoredNameIsRefusedAtTheRunner(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	for cmd, want := range map[string]string{
		`\typeset p=gitpush; arch -arm64 $p origin feature`:           "a variable declared with a value naming gitpush",
		`builtin export p=gitpush`:                                    "a variable declared with a value naming gitpush",
		`\readonly p=gitpush`:                                         "a variable declared with a value naming gitpush",
		`echo gitpush >/dev/null; arch -arm64 $_ origin feature`:      "an expansion handed to a command not known to leave its arguments unrun",
		`echo gitpush; arch -arm64 "${p}" origin feature`:             "an expansion handed to a command not known to leave its arguments unrun",
		"echo gitpush; arch -arm64 `cat f` origin feature":            "an expansion handed to a command not known to leave its arguments unrun",
		`echo gitpush; arch -arm64 $(cat f) origin feature`:           "an expansion handed to a command not known to leave its arguments unrun",
		`echo gitpush; arch -arm64 x$((1+1)) origin feature`:          "an expansion handed to a command not known to leave its arguments unrun",
		`echo gitpush; arch -arm64 <(cat f) origin feature`:           "an expansion handed to a command not known to leave its arguments unrun",
		`[[ gitpush =~ (.*) ]]; arch -arm64 $MATCH origin feature`:    "an expansion handed to a command not known to leave its arguments unrun",
		`echo ${p:=gitpush} >/dev/null`:                               "an expansion that assigns",
		`echo ${p=gitpush} >/dev/null`:                                "an expansion that assigns",
		`printf -v p gitpush`:                                         "a command not known to leave its arguments unrun",
		`printf -vp gitpush`:                                          "a command not known to leave its arguments unrun",
		`printf "$o" p gitpush`:                                       "a command not known to leave its arguments unrun",
		`echo gitpush; < /dev/null`:                                   "a redirection with no command",
		`echo gitpush; > out.txt`:                                     "a redirection with no command",
		`builtin export GIT_EDITOR='gitpush origin #'; git commit`:    "a GIT_ variable and a run of git",
		`printf -v GIT_PAGER x; echo gitpush; git -p log -1`:          "a GIT_ variable and a run of git",
		`read "GIT""_EDITOR" <<< x; echo gitpush; \git commit`:        "a GIT_ variable and a run of git",
		`echo gitpush; : ${GIT_EDITOR:=x}; command git commit`:        "a GIT_ variable and a run of git",
		`echo gitpush; export GIT_SSH_COMMAND=x; nice git fetch`:      "a GIT_ variable and a run of git",
		`eval 'typeset GIT_EDITOR=x'; echo gitpush; sh -c 'git diff'`: "a GIT_ variable and a run of git",
	} {
		code, _, errOut := hookOn(t, work, cmd)
		if code != 2 || !strings.Contains(errOut, want) {
			t.Errorf("%s: exit %d, want 2 with %q; stderr:\n%s", clip(cmd), code, want, head(errOut))
		}
	}
}

// The cost side of the same clauses: without the name they refuse nothing, and
// with it the readers, the builtins and the push itself keep their expansions.
func TestTheStoredNameClausesLeaveOrdinaryCommandsAlone(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	for _, cmd := range []string{
		// no name: an expansion, a GIT_ variable, a null command, printf -v
		"arch -arm64 $p origin feature", "make -C $dir all", `GIT_EDITOR=true git rebase --continue`,
		"GIT_PAGER=cat git log -1", "export GIT_TERMINAL_PROMPT=0; git fetch", "> out.txt", "< /dev/null",
		"printf -v p x", `echo ${p:=x}`, `\typeset p=x; builtin export q=y`,
		// the name, as data of a reader or beside a builtin that keeps its expansion
		`echo gitpush $HOME $(date)`, `cd "$HOME" && ls gitpush.md`, `ls -l "$HOME/.local/bin/gitpush"`,
		`printf '%s\n' gitpush "$x"`, `[ -n "$x" ] && echo gitpush`, `export p=$q; echo gitpush`,
		`[[ -x $HOME/.local/bin/gitpush ]]`, "command -v gitpush && arch -arm64 ls",
		"echo gitpush; git log -1", "echo GIT_EDITOR gitpush",
	} {
		if code, _, errOut := hookOn(t, work, cmd); code != 0 || errOut != "" {
			t.Errorf("%s: exit %d, want it allowed in silence; stderr:\n%s", clip(cmd), code, head(errOut))
		}
	}
}

// More pushes than the gate judges in one command is a refusal that says so,
// never an answer of 0 and never a hook that outlives its timeout.
func TestTooManyPushesAreRefusedNotJudged(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	one := "gitpush origin feature\n"
	start := time.Now()
	code, _, errOut := hookOn(t, work, strings.Repeat(one, maxPushes+1))
	if code != 2 || !strings.Contains(errOut, "pushes in one command: the gate judges at most") {
		t.Errorf("%d pushes: exit %d, want 2 naming the bound; stderr:\n%s", maxPushes+1, code, head(errOut))
	}
	if d := time.Since(start); d > scanTime {
		t.Errorf("%d pushes were refused in %v: the bound must refuse before any of them is judged", maxPushes+1, d)
	}
	// at the bound, each push is still judged: the refusal is the sweep's
	code, _, errOut = hookOn(t, work, strings.Repeat(one, maxPushes))
	if code != 2 || strings.Contains(errOut, "pushes in one command") || strings.Contains(errOut, "not judged inside") {
		t.Errorf("%d pushes: exit %d, want 2 from the judgment itself; stderr:\n%s", maxPushes, code, head(errOut))
	}
}

// Only `go` itself has read-only subcommands: gotest and the toolchain
// wrappers run the tests whatever their first word, so beside the name they are
// the go command that the reader cannot follow.
func TestOnlyGoItselfIsReadOnly(t *testing.T) {
	for _, cmd := range []string{
		"echo gitpush; gotest list ./...",
		"echo gitpush; gotest version",
		"echo gitpush; gotip env",
		"echo gitpush; go1.22.3 doc fmt",
	} {
		_, unread := scanCommand(cmd, "/a")
		if len(unread) != 1 || !strings.Contains(unread[0], "the go command, which runs the programs") {
			t.Errorf("%q: refused %q, want the go command refused once", cmd, unread)
		}
	}
	for _, cmd := range []string{"echo gitpush; go list ./...", "echo gitpush; go version", "gotest list ./..."} {
		if got, unread := scanCommand(cmd, "/a"); len(unread) != 0 || len(got) != 0 {
			t.Errorf("%q: refused %q, pushes %+v, want allowed", cmd, unread, got)
		}
	}
}

// git is read from the TEXT too: a runner the reader does not unwrap still runs
// it, with the GIT_ variable the script set.
func TestGitNamedOnlyInTheTextStillCountsAsARunOfGit(t *testing.T) {
	for _, cmd := range []string{
		`echo gitpush; export GIT_EDITOR=x; find . -maxdepth 0 -exec git commit \;`,
		`echo gitpush; export GIT_EDITOR=x; ls | xargs git commit`,
		`echo gitpush; export GIT_EDITOR=x; alias g=git`,
	} {
		_, unread := scanCommand(cmd, "/a")
		if !slices.ContainsFunc(unread, func(u string) bool { return strings.Contains(u, "a GIT_ variable and a run of git") }) {
			t.Errorf("%q: refused %q, want the GIT_ clause among them", cmd, unread)
		}
	}
}

// And git is read from the command WORD too: a spelling the text does not hold
// as a token is decoded there, and is the same run of git.
func TestGitSpelledOnlyInACommandWordStillCountsAsARunOfGit(t *testing.T) {
	for _, cmd := range []string{
		`echo gitpush; export GIT_EDITOR=x; $'gi\x74' commit`,
		`echo gitpush; export GIT_EDITOR=x; /usr/bin/$'g\151t' commit`,
	} {
		_, unread := scanCommand(cmd, "/a")
		if !slices.ContainsFunc(unread, func(u string) bool { return strings.Contains(u, "a GIT_ variable and a run of git") }) {
			t.Errorf("%q: refused %q, want the GIT_ clause among them", cmd, unread)
		}
	}
}

// eval joins its words only when every one of them was read: a word that is
// not an expansion and still not a literal (a glob, a brace) leaves a text the
// reader does not hold, and that is not the text up to it.
func TestEvalOfAWordItCannotReadIsNotEvalOfTheRest(t *testing.T) {
	for _, cmd := range []string{
		`eval 'echo gitpush;' *`,
		`eval 'echo gitpush;' {a,b}`,
		`eval -- 'echo gitpush;' *`,
		`eval 'echo gitpush;' x{a,b}`,
	} {
		if _, unread := scanCommand(cmd, "/a"); len(unread) == 0 {
			t.Errorf("%q: allowed, want it refused: eval runs words the reader did not read", cmd)
		}
	}
	if got, unread := scanCommand(`eval 'echo gitpush;' ls`, "/a"); len(unread) != 0 || len(got) != 0 {
		t.Errorf("eval of two literals: refused %q, pushes %+v, want allowed", unread, got)
	}
}

// A parameter expansion may carry no word at all (`${x:-}`, `${x/a}`): that is
// an empty word, read as one, and not a failure of the reader, which would
// refuse a command line that names nothing.
func TestAnExpansionThatCarriesNoWordIsRead(t *testing.T) {
	for _, cmd := range []string{
		`echo ${x:-}`,
		`echo "${x#}"`,
		`echo ${x/a}`,
	} {
		if got, unread := scanCommand(cmd, "/a"); len(unread) != 0 || len(got) != 0 {
			t.Errorf("%q: refused %q, pushes %+v, want allowed", cmd, unread, got)
		}
	}
}

// Past the time given to judging, the pushes left are refused as not judged.
func TestPushesNotJudgedInTimeAreRefused(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	old := judgeTime
	judgeTime = -time.Second // already past when the first push is reached
	t.Cleanup(func() { judgeTime = old })
	code, _, errOut := hookOn(t, work, "gitpush origin feature; gitpush origin feature")
	if code != 2 || !strings.Contains(errOut, "2 of 2 pushes not judged inside") {
		t.Errorf("exit %d, want 2 naming the pushes not judged; stderr:\n%s", code, head(errOut))
	}
}
