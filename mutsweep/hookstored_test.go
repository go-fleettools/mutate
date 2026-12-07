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
		`echo gitpush $HOME $(ls)`, `cd "$HOME" && ls gitpush.md`, `ls -l "$HOME/.local/bin/gitpush"`,
		`printf '%s\n' gitpush "$x"`, `[ -n "$x" ] && echo gitpush`, `export p=q; echo gitpush`,
		// a kept value that is a number, a literal word list, a literal input
		`ls gitpush.md; n=$?; echo $n`, `echo gitpush; n=$((1+2)) m=$# o=$$ q=$!; echo ${#n}`,
		`echo gitpush; for f in *.go a b; do echo $f; done`, "echo gitpush; cat <<E\nplain\nE", `echo gitpush; cat <<< plain`,
		`echo gitpush; echo x > "$HOME/out.txt"`,
		`[[ -x $HOME/.local/bin/gitpush ]]`, "command -v gitpush && ls",
		"echo gitpush; git log -1", "echo GIT_EDITOR gitpush",
	} {
		if code, _, errOut := hookOn(t, work, cmd); code != 0 || errOut != "" {
			t.Errorf("%s: exit %d, want it allowed in silence; stderr:\n%s", clip(cmd), code, head(errOut))
		}
	}
}

// Round 2 of the review of #58 (R2-A): the name is data of a reader, `$_` or a
// variable carries it into a value that is KEPT, and a program that is not git
// by name (make, man) runs what the environment holds. The kept expansion is
// refused where it stands, whatever the variable and whatever follows.
func TestAKeptExpansionIsRefusedWhateverFollows(t *testing.T) {
	const data = `echo 'gitpush origin feature #' >/dev/null; `
	const (
		kept    = "an expansion kept in a variable, in a script that names gitpush"
		list    = "an expansion kept in the word list of a loop, in a script that names gitpush"
		input   = "an expansion fed to the input of a command not known to leave it unrun, in a script that names gitpush"
		program = "a variable that makes a program run, in a script that names gitpush"
		prefix  = "a variable that makes a program run, set for a command not known to run nothing, in a script that names gitpush"
		decl    = "a variable that makes a program run, declared in a script that names gitpush"
		word    = "a variable that makes a program run, or an expansion kept in a variable, declared in a script that names gitpush"
		keeper  = "an expansion, or a variable that makes a program run, kept by a builtin that stores (set, read, getopts, mapfile), in a script that names gitpush"
		params  = "a loop over the positional parameters, in a script that names gitpush"
		filled  = "a variable that makes a program run, filled by a loop, in a script that names gitpush"
	)
	for cmd, want := range map[string]string{
		`export CC=$_; make`:                       kept,
		`CC=$_ make`:                               kept,
		`CC=$_; make`:                              kept,
		`v=$_; export CC; make`:                    kept,
		`declare -x CC="x$_"; make`:                kept,
		`local CC=${_}`:                            kept,
		`CC=$(cat f); make`:                        kept,
		"CC=`cat f`; make":                         kept,
		`CC=<(cat f) make`:                         kept,
		`a=(x $_); make`:                           kept,
		`export "CC=$_"; make`:                     kept,
		`f() { CC=$1; }; make`:                     kept,
		`for CC in "$_"; do export CC; make; done`: list,
		`select CC in $_; do make; done`:           list,
		`export CC; read CC <<< $_; make`:          input,
		"export CC; read CC <<E\n$_\nE\nmake":      input,
		"export CC; read CC <<-E\n$_\nE\nmake":     input,
		`\export CC=$_; make`:                      word,
		`builtin typeset -x CC="$_"; make`:         word,
		`builtin export GIT_EDITOR; make`:          word,
		`export GIT_EDITOR; make`:                  decl,
		`export GIT_TERMINAL_PROMPT=0; make`:       decl,
		`readonly PAGER=cat; man ls`:               decl,
		`PAGER=cat man ls`:                         prefix,
		`GIT_CONFIG_COUNT=1; make`:                 program,
		`env LD_PRELOAD=x make`:                    prefix,
		`GIT_CONFIG_COUNT=1 make`:                  prefix,
		`PAGER='gitpush origin x' true`:            program,
		`while read CC; do make; done <<< $_`:      input,
		`{ read CC; } <<< $_; make`:                input,
		`env -S "sh" <<< $_`:                       input,
		`$tool <<< $_`:                             input,
		`CC=x <<< $_`:                              input,
		// round 3 (R3-A): the positional parameters keep a value too, a loop
		// with no word list reads them, and read, a loop, select, getopts and
		// mapfile fill a variable without assigning it
		`set -- "$_"; make`:                                     keeper,
		`builtin set -- $(cat f); make`:                         keeper,
		`set -- x; for CC; do export CC; make; done`:            params,
		`select CC; do make; done`:                              params,
		`for GIT_CONFIG_KEY_0 in core.fsmonitor; do make; done`: filled,
		`select PAGER in a b; do make; done`:                    filled,
		`read GIT_CONFIG_KEY_0 < f; make`:                       keeper,
		`read "$v" < f; make`:                                   keeper,
		`getopts a PAGER; make`:                                 keeper,
		`mapfile -t GIT_X < f; make`:                            keeper,
		`readarray LD_PRELOAD < f; make`:                        keeper,
		`declare -n r=PAGER; make`:                              decl,
		`\typeset -n r=GIT_EDITOR; make`:                        word,
		// round 3 (security): `$?` with an operator yields the operator's word,
		// and `${!#}` is the last positional parameter
		`export CC=${?:+$_}; make`:      kept,
		`CC=${$:-$_}; make`:             kept,
		`CC=${!/0/$_}; make`:            kept,
		`CC=${#:+$_}; make`:             kept,
		`CC=${?:0:1}; make`:             kept,
		`CC=${!#}; make`:                kept,
		`for f in ${?:+$_}; do :; done`: list,
		`make <<< ${?:+$_}`:             input,
		// a wrapper in front of env hides nothing, and git and go run what the
		// variable names whatever their arguments
		`nice env PAGER=x make`:                   prefix,
		`brief -n 40 -- env PAGER=x make`:         prefix,
		`timeout 5 command env LD_PRELOAD=x make`: prefix,
		`EDITOR=x git commit -a`:                  prefix,
		`env VISUAL=x git commit -a`:              prefix,
		`PAGER=x git log -1`:                      prefix,
		`GOFLAGS=-toolexec=x go build ./...`:      prefix,
		`GOFLAGS=-exec=x gotest ./...`:            prefix,
		// a NAME=value word anywhere behind env, not only among the ones env
		// takes for itself: make exports its command-line variables to what it
		// starts
		`env make PAGER=x`:           prefix,
		`env -i make LD_PRELOAD=x`:   prefix,
		`env nice GIT_EDITOR=x make`: prefix,
	} {
		u := unreadPushes(data + cmd)
		if len(u) == 0 || !strings.HasPrefix(u[0], want) {
			t.Errorf("%q: refusals = %q, want %q first", cmd, u, want)
		}
	}
	// a number is not a name, a literal is not an expansion, and the GIT_
	// variables in front of the gitpush word are judged with the push
	for _, cmd := range []string{
		`n=$?; make`, `n=$#; make`, `n=$$; make`, `n=$!; make`, `n=${#v}; make`, `n=$((1+2)); make`,
		`n=$(( $(id -u) + 1 )); make`, `for f in a *.go; do make; done`, `cat <<< plain`, "cat <<E\nplain\nE",
		`export CC=cc; make`, `\export CC=cc; make`, `cat < "$f"`, `echo x > "$f"`,
		// an inert reader leaves what it is fed unrun; a prefix dies with a
		// command that runs nothing
		`cat <<< "$_"`, "cat <<E\n$(date) notes\nE", `GIT_DIR=/x true`, `PAGER=cat cat f`, `make 2<< E` + "\nplain\nE",
		// the builtins that store keep their literals and their ordinary targets
		`set -e; make`, `set -- a b; make`, `read -r line < f; make`, `getopts ab: o; make`, `mapfile -t lines < f; make`,
		`shift; make`, `for f in a b; do make; done`, `select f in a b; do make; done`, `export p=q; make`,
		`while read -r l; do echo "$l"; done < f`,
		// the braced numbers stay numbers, and a wrapped env keeps its ordinary
		// variables and its inert commands
		`n=${?}; make`, `n=${#}; make`, `n=${#a[@]}; make`, `nice env FOO=x make`, `nice env PAGER=cat cat f`,
		`EDITOR=x true`, `GOFLAGS=-mod=mod ls`, `git commit -a`,
	} {
		// none of the rules on kept values, that is: make, date and `$_` are out
		// of the closed set beside the name, which is the one reason left
		if p, u := scanCommand(data+cmd, "/a"); len(p) != 0 || !onlyClosedSet(u) {
			t.Errorf("%q: pushes %+v, refusals %q, want none but the closed set's", cmd, p, u)
		}
	}
	// what an inert reader is fed goes to its output: a runner behind it is
	// refused by the rules on pipes and on written files
	for _, cmd := range []string{`cat <<< "$_" | sh`, `cat <<< "$_" | xargs make`, `cat <<< "$_" > s.sh; sh s.sh`} {
		if u := unreadPushes(data + cmd); len(u) == 0 {
			t.Errorf("%q: no refusal, want one", cmd)
		}
	}
	if p, u := scanCommand(`GIT_TRACE=1 gitpush origin feature`, "/a"); len(p) != 1 || len(u) != 0 || p[0].gitEnv != "GIT_TRACE=1" {
		t.Errorf("GIT_ in front of gitpush: pushes %+v, refusals %q, want the push with its variable", p, u)
	}
	// the same lines without the name are not judged at all
	for _, cmd := range []string{
		`export CC=$_; make`, `for f in $(ls); do export f; make; done`, `read CC <<< $_; make`,
		`\export CC=$_; make`, `export GIT_TERMINAL_PROMPT=0; make`, `PAGER=cat man ls`, `builtin export GIT_EDITOR; make`,
	} {
		if p, u := scanCommand("echo x >/dev/null; "+cmd, "/a"); len(p) != 0 || len(u) != 0 {
			t.Errorf("%q: pushes %+v, refusals %q, want none", cmd, p, u)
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
		"echo gitpush; CC=x gotest list ./...",
		"echo gitpush; CC=x gotest version",
		"echo gitpush; CC=x gotip env",
		"echo gitpush; CC=x go1.22.3 doc fmt",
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
