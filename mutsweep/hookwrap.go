package main

// # THE INVARIANT (round 8, #58): ONE RULE, FAIL CLOSED
//
// The hook allows a command line WITHOUT judging it only when both hold:
//
//  1. the reader read ALL of it, and every string it hands to a shell (`sh -c`,
//     `eval`, `env -S`), without an error and inside every bound;
//  2. no word of it, as the shell or any later reader of escapes decodes it,
//     spells the name of the push program outside a position known to be data
//     (the argument of a command known to run nothing).
//
// Everything else is refused or judged as a push:
//
//   - what was NOT READ is refused, whatever its text names: a parse error, the
//     size, depth, count or time bound, a failure of the reader itself. The
//     hook cannot tell that such a text holds no push, and a text it cannot
//     read has no name to look for either (`$'\x67itpush'` under a parse error);
//   - a word that SPELLS the name (hookspell.go: quotes, backslashes, `$'…'`,
//     line continuations, braces, globs, the pieces around an expansion that
//     may be empty, and the escapes a second reader such as echo, printf or a
//     nested shell decodes) is the name: the command holding it is judged as a
//     push when it is one, and refused when the reader cannot say what the
//     command does with it (an unknown runner, a store, a function, a pipe).
//
// A name can also be STORED by one statement and RUN by another that does not
// spell it (`\typeset p=gitpush; arch -arm64 $p`, `echo gitpush; arch $_`). The
// reader does not list the ways a shell stores a value (security review of
// f1187cf: seven were missing). It closes the other end, over the WHOLE command
// line: when any script of it names the push program,
//
//   - a command word, or any word of a command not known to leave its
//     arguments unrun, that holds an expansion (`$p`, `${p}`, `$(…)`, a
//     backtick, `$((…))`, `<(…)`) is refused, with no exception;
//   - an expansion that assigns (`${p:=…}`), `printf -v`, and a redirection
//     with no command (zsh hands it to $NULLCMD) are refused;
//   - a text that holds `GIT_` together with a run of git is refused: git runs
//     what GIT_EDITOR, GIT_PAGER, GIT_SSH_COMMAND, GIT_EXTERNAL_DIFF name;
//   - an expansion that is KEPT is refused, whatever command follows: in a
//     variable (assigned, declared, set in front of a command), in the word
//     list of a loop, in the positional parameters (`set -- "$_"`, and a loop
//     with no word list, `for CC; do`, which reads them), in an argument of a
//     builtin that stores (read, getopts, mapfile), in a here-document or
//     here-string fed to anything but a
//     command known to leave its input unrun (`cat`). The value reaches a
//     program through the environment, not as an argument (`export
//     GIT_CONFIG_VALUE_0=$_; make`, `CC=$_ make`), and the programs that run
//     what a variable holds cannot be listed (round 2 of the review of #58).
//     `$?`, `$#`, `$$`, `$!`, `${#v}` and `$((…))` are numbers and stay, in
//     their bare form only: with an operator the expansion yields its word
//     (`${?:+$_}`), and it is kept text like any other;
//   - a variable known to make a program run (GIT_*, PAGER, EDITOR, LD_*, …)
//     that is assigned, declared, named as the target of a nameref, or filled
//     by a loop, `select`, `read`, `getopts` or `mapfile` (round 3: under
//     `set -a` those are exported too) is refused. Two exceptions, both with a
//     literal value that does not name gitpush: the GIT_* variables in front
//     of the gitpush word (the push is judged with them), and a variable set
//     in front of a command known to run nothing (`GIT_DIR=x true`, `ls`),
//     which dies with that command. git and go are not such commands here:
//     they are judged inert on their arguments, and they run what EDITOR,
//     PAGER or GOFLAGS name. The variable is found behind any wrapper (`nice
//     env PAGER=x make`).
//
// A command word with a character outside ASCII is refused in such a command
// line only: a case-insensitive volume folds `gitpuſh` into the name, and a
// line that never names the push program keeps its accented programs.
//
// The raw-text test (mentions) may only WIDEN what is judged: it is OR-ed with
// the decoded test (names), never used to dismiss a reason.
//
// Why not "every non-literal word and every unknown runner is a push": round 5
// did that, and it judged the SESSION's directory for a command that names no
// push, so `go test ./...`, `make > log` and the sweep itself were refused in
// an unswept repository, which can then never be swept (review of round 5, M1
// and M2). A refusal about a word therefore still comes from a word that spells
// the name; a refusal about reading needs no name at all.
//
// Manual sections this rests on: zshmisc(1) QUOTING; zshexpn(1) PARAMETER
// EXPANSION, BRACE EXPANSION, FILENAME GENERATION; zshbuiltins(1) echo;
// bash(1) QUOTING, Word Splitting.
//
// # READING A COMMAND LINE: A PARSER, NOT A SPLITTER
//
// The hook has to find every `gitpush` a Bash command line RUNS, and refuse the
// ones it cannot read. v0.21.3 cut the text at `;`, `|`, `&&` and newlines and
// looked at the first word of each piece; the first fix for that (#58, round 1)
// added a hand-written quote-aware splitter, and two reviewers broke it within
// the hour: a comment holding an apostrophe glued two lines, `&` was no
// separator, `echo "$(gitpush …)"` hid the push under an inert command, a
// `(cd dir && gitpush)` was judged from the wrong directory, and `git""push`
// was a word the splitter never joined. Every one is a thing a SHELL PARSER does
// by construction, so this file uses one: mvdan.cc/sh/v3/syntax, pure Go, the
// Bash grammar, and walks the tree.
//
// # WHAT IT FINDS
//
// A CallExpr is a push when its command word, once the wrappers are removed
// (brief, env, timeout, nice, nohup, time, command, builtin, exec, stdbuf,
// noglob), is a literal whose basename is `gitpush`. Quotes, backslashes and
// `$'…'` are decoded first (`git""push`, `\gitpush`, `'gitpush'`). Command and
// process substitutions are walked like any other statement, wherever they sit:
// in an argument, a redirection, a heredoc body, an assignment, a test.
//
// # WHAT IT REFUSES (fail closed, in EXECUTION positions only)
//
// A push the hook cannot read is refused, whatever the waiver says. Only a place
// where text is RUN counts:
//
//   - a command word that is not a plain literal (a variable, a substitution, a
//     glob that matches `gitpush`) in a script that names gitpush anywhere;
//   - an executor handed text that names gitpush: `sh -c`, `eval` (both PARSED
//     again when their text is literal), `source`, `xargs`, `find -exec`, `sudo`,
//     `ssh`, `git -c alias.x=!…`, `git bisect run`, `go run`, a pipe into a shell;
//   - a wrapper that leaves no command to read, in a command naming gitpush;
//   - a push that follows a directory change the hook cannot follow
//     (`cd "$X"`, `popd`, `chdir`, `cd -`, or a `cd` in only one branch);
//   - a command it cannot read at all (see THE INVARIANT), named or not.
//
// A word that only MENTIONS gitpush as the argument of a command that runs
// nothing (agentsync, grep, echo, git log, a heredoc into cat…) is data and stays
// allowed, and so does a comment, which the parser drops, as long as THE CLOSED
// SET below holds.
//
// # THE CLOSED SET (round 9, #58): BESIDE A NAME HELD AS DATA, ONLY KNOWN COMMANDS
//
// Rounds 2 to 8 listed the runners a stored name could reach (a variable, a
// pipe, a written file, an editor, a pager), and every round found the next one:
// `git commit -m 'gitpush origin HEAD'` is a STORE the hook took for data, and
// `git -c core.editor=sh commit --amend`, `git config core.editor sh; git commit
// --amend` or `make EDITOR=sh` (whose recipe amends) run the stored message as a
// script, with no statement that both names gitpush and runs something. No list
// of runners is complete, so the rule is turned round, and a missed case now
// costs a refusal instead of a push that was not judged:
//
//	the name gitpush is DATA wherever the text holds it, as a SUBSTRING and
//	whatever its case, but in the command word of a push the walk judged (a
//	message, an argument, a path, a here-document, a string another shell
//	runs, a comment). A command line that holds data is allowed only when
//	EVERY command in it belongs to the closed set, and is refused otherwise.
//
// The closed set is: a push (judged itself); a shell or an eval, whose string is
// read in turn by the same rule; the builtins that neither store nor run (cd,
// export, test, …: quietBuiltins); and the readers of hookinert.go, with the
// options each is known to take, called by a BARE name (`./ls` and `bin/echo` are
// programs of the directory, not readers). A function definition is not in it.
// Beside data the line is refused as well when it holds:
//
//   - a write (a redirect to a file, tee, cp, an --output option) AND a git or go
//     command AND more than one command: what one wrote (a hook under
//     core.hooksPath, a test file) the other may run;
//   - arithmetic (`$(( ))`, `(( ))`, `let`, `[[ ]]`, a subscript, a `${v:off}`) or
//     a bare `_`: the shell evaluates a NAME found there as an expression, down to
//     a command substitution held in the last argument of the previous command;
//   - a comment line that ends in a backslash: the parser joins the next line to
//     the comment, and the shell runs it.
//
// So `git commit -m 'fix gitpush' && go test ./...`, `grep -n gitpush f; ls`,
// `go test ./cmd/gitpush/` and `git commit -m 'about gitpush' && gitpush origin
// HEAD` are allowed, and `git commit -m 'gitpush …'; <a command not in the set>`
// is refused, whatever that command is. A line with NO data (`make && gitpush
// origin HEAD`) is not concerned: its push is judged as before.
//
// # WHAT IT REFUSES BECAUSE THE LINE NAMES gitpush (round 6)
//
// A reason the reader cannot follow is NEVER turned into a verdict about the
// directory the session stands in (round 5 did, and a hidden push into another
// repository passed while every `go test` in an unswept one was refused). The
// reasons are recorded, and the command line is REFUSED when it names gitpush
// anywhere (names: the raw text, or any word as it is decoded) and holds one:
//
//   - a command word, a wrapper option or an argument list it cannot follow
//     (a text it cannot READ is refused before that, without the name);
//   - a command line that WRITES a file (a redirect to anything but /dev/null or
//     a descriptor, tee, dd, cp, mv, install, ln, an inert reader's --output) AND
//     holds a statement that is not inert: what was written may be what the next
//     statement runs;
//   - `go`, `gotest` and the go toolchain wrappers with a flag that names a
//     program (-exec, -toolexec, -ldflags, -overlay…), a subcommand that runs its
//     arguments (`go run`, `go generate`, `go tool`), or an environment assignment
//     other than GOBIN, GOOS and GOARCH (CC, GOFLAGS, GOENV, exported earlier in
//     the line or set in front): the go command runs the programs its flags and
//     variables name. Until round 9 every `go test` in a line naming gitpush was
//     refused; `go test ./cmd/gitpush/` and `GOBIN=… go install …/cmd/gitpush@latest`
//     hold the name as a path and are read now.
//
// Refused whether or not the line names gitpush, because they need no directory:
// a write into a shell startup file, .git/hooks, .git/config or a git config.
//
// ⚠ STATED LIMITS of the closed set. It reads ONE command line, so it cannot see:
// a name stored by one tool call (a commit message, a note, a tag, a config
// value, a file) and run by a LATER call that does not hold it; a runner set up
// by an EARLIER call (`git config core.editor sh`, core.hooksPath and a hook
// filled there, an alias, a function, a PATH that puts another `ls` first, a
// Makefile, a test file) and reached by a command of the set (`git commit` runs
// its hooks and its editor, `go test` the tests); arithmetic a builtin evaluates
// in a string whose `_` is spelled by an escape (`declare -i x=$'\x5f'`). It
// refuses instead of judging, so a line that holds data beside a command out of
// the set (`git commit -m 'fix gitpush' && make test`) is refused in a swept
// repository too: split it in two calls.
//
// ⚠ STATED LIMIT: a script written by ONE tool call and run by a LATER one, and
// one written and run in the SAME call without the name spelled by any word
// (`p=gitp; ${p}ush`, a name computed by a program: base64, rev, `python -c`,
// a name brought from outside: `curl … | sh`, a glob of wildcards alone: `*`,
// `bin/*`), cannot be seen by a hook that reads one command line.
// The enforcing point for them is a pre-push mode of the gate (a separate
// change).
//
// ⚠ A MENTION is `gitpush` as a SUBSTRING of the text, compared without regard to
// case (a case-insensitive file system runs `GITPUSH`): `"gitpush origin"`,
// `-Sgitpush`, `CC=xgitpush` and `x:gitpushx` are mentions. Until round 9 it was
// a token, not glued to a name character, and a name glued to an option letter
// (`env -Sgitpush\ origin`, `git grep -Ogitpush`) went unseen. ONE exception is
// kept: the name glued to name characters inside a PLAIN word (letters, digits,
// `_ . - /` alone, not starting with `-`, unquoted: `gitpush-notes.txt`,
// `TestGitpushHook`, `cmd/gitpushd/main.go`) is another name, which no program
// can split into an option and its value. A PUSH is still the command word whose
// base name is exactly gitpush.
//
// ⚠ The walk follows control flow only as far as the directory goes: the body of
// an if, a loop, a case item, the right side of && and ||, a function, and each
// side of a pipe run on a COPY of the state, and a directory the copy changed
// leaves the directory after it UNKNOWN. A subshell, a command substitution, a
// background command and a `sh -c` string scope everything they do. A `{ … }`
// block does not: in Bash it runs in the current shell.

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"mvdan.cc/sh/v3/syntax"
)

// maxDepth bounds how deep the walk follows nesting (a statement inside a
// substitution inside a string run by sh -c …). No command written by hand gets
// near it; one that does is refused as unreadable, never allowed unread.
const maxDepth = 512

// maxUnread bounds the reasons kept, so that a huge command cannot print a huge
// refusal.
const maxUnread = 20

// refuseUnreadPush says why a command is refused and shows it.
func refuseUnreadPush(stderr io.Writer, segs []string) {
	fmt.Fprintln(stderr, "⛔ mutsweep gate: this command holds a push the hook cannot read — refused, because")
	fmt.Fprintln(stderr, "what it cannot read it cannot judge (NOT JUDGED is not a pass).")
	fmt.Fprintln(stderr)
	for _, s := range segs {
		fmt.Fprintln(stderr, "  a push the hook cannot read  "+s)
	}
	fmt.Fprintln(stderr)
	fmt.Fprintln(stderr, "Run `gitpush <args>` as the first word of a command, on its own (optionally behind")
	fmt.Fprintln(stderr, "brief/env/timeout/nice/nohup/command/exec/time/stdbuf, after a plain `cd <dir> &&`,")
	fmt.Fprintln(stderr, "not inside xargs, find -exec, a variable, or a directory change it cannot follow.")
	fmt.Fprintln(stderr, "Never join it to other commands that run something (`go test ./... && gitpush …`,")
	fmt.Fprintln(stderr, "a script written and run in the same line): run the push in its own call.")
}

// walkState is what the statements before a point have left behind.
type walkState struct {
	dir      string   // where the next command runs
	unknown  bool     // dir cannot be told
	exported []string // GIT_*, HOME=, XDG_CONFIG_HOME= and PATH= set for what follows
	moved    string   // a git command earlier in the line that moves HEAD
	skip     bool     // MUTSWEEP_SKIP=1 was set for the shell that runs this text
	noCD     bool     // a function named like a directory command was defined: no cd can be followed
	goEnv    bool     // GOFLAGS, GOENV, CC… was set for what follows: `go` may run what it names
	hops     []hop    // the directory changes followed to dir, for the file system to confirm
}

// fork is a copy that cannot write into the original's slices.
func (c *walkState) fork() walkState {
	f := *c
	f.exported = slices.Clip(c.exported)
	f.hops = slices.Clip(c.hops)
	return f
}

// join takes what a branch that MAY have run left behind: a directory it
// changed makes the directory unknown, the rest accumulates.
func (c *walkState) join(f walkState) {
	if f.unknown || f.dir != c.dir {
		c.unknown = true
	}
	c.exported = f.exported
	c.noCD = c.noCD || f.noCD
	c.goEnv = c.goEnv || f.goEnv
	c.absorbMoved(f)
}

// absorbMoved keeps a HEAD move from a scope whose other effects do not leak.
func (c *walkState) absorbMoved(f walkState) {
	if c.moved == "" {
		c.moved = f.moved
	}
}

// export records a word that sets a variable git (or the lookup of gitpush)
// reads, when it is one.
func (c *walkState) export(text string) {
	c.mark("", text)
}

// mark records that a command (export, unset, read, a for loop) touches a
// variable named by text (NAME or NAME=value): one git reads, or one the go
// command reads.
func (c *walkState) mark(verb, text string) {
	if isEnvFlag(text) {
		c.exported = append(c.exported, strings.TrimPrefix(verb+" "+text, " "))
	}
	if goEnvName(text) {
		c.goEnv = true
	}
}

// goEnvName reports a variable the go command or its C compiler reads: GOFLAGS,
// GOENV and every GO* and CGO_* with them, CC and CXX.
func goEnvName(text string) bool {
	name, _, _ := strings.Cut(text, "=")
	return strings.HasPrefix(name, "GO") || strings.HasPrefix(name, "CGO_") || name == "CC" || name == "CXX"
}

// exportWord records an export whose name the hook cannot read: it may be any
// of the variables git reads.
func (c *walkState) exportWord(w *syntax.Word) {
	if t, ok := wordText(w); !ok && !strings.Contains(t, "=") {
		c.exported = append(c.exported, "an export it cannot read")
		c.goEnv = true
	}
}

// operand is a word as the hook reads it: its text, and whether ALL of it is a
// literal (no variable, substitution or glob expansion in it).
type operand struct {
	text string
	ok   bool
}

// chdir applies `cd arg` to the state.
func (c *walkState) chdir(arg operand) {
	t := arg.text
	if c.noCD {
		c.unknown = true
		return
	}
	absolute := strings.HasPrefix(t, "/") || t == "~" || strings.HasPrefix(t, "~/")
	if !arg.ok || t == "-" || strings.ContainsAny(t, "*?[{") || (strings.HasPrefix(t, "~") && !absolute) || len(c.hops) >= maxHops {
		c.unknown = true
		return
	}
	// followed on the text; the push is judged there only once the file system
	// has confirmed the change (proven)
	to := resolveDir(c.dir, t)
	c.hops = append(c.hops, hop{rawDir(c.dir, t), to})
	c.dir = to
	if absolute {
		c.unknown = false
	}
}

// dirCmd applies cd, pushd, popd and chdir.
func (c *walkState) dirCmd(base string, args []*syntax.Word) {
	rest, taken := skipOpts(args, nil)
	switch {
	case base == "popd" || base == "chdir" || slices.ContainsFunc(taken, isOption):
		// `cd -P link/..` lands in the parent of the link's TARGET (bash(1) and
		// zshbuiltins(1), cd), where a path cleaned as text does not go; an option
		// the shell does not know makes the cd fail, and the shell stay. No option
		// is followed, whatever it is.
		c.unknown = true
	case base == "cd" && len(rest) == 0:
		c.chdir(operand{"~", true}) // `cd` alone goes home
	case base == "cd" && len(rest) > 1:
		c.unknown = true // zsh: `cd old new` substitutes in the current directory
	case len(rest) == 0 || (base == "pushd" && strings.HasPrefix(lit(rest[0]), "+")):
		c.unknown = true // pushd with no directory swaps, +N rotates the stack
	default:
		c.chdir(operandOf(rest[0]))
	}
}

// isOption reports an option word of cd or pushd: any word in front of the
// directory but the `--` that ends the options.
func isOption(w *syntax.Word) bool {
	return operandOf(w) != operand{"--", true}
}

// setLetters are the single-letter options of `set` that leave cd alone, and
// setNames the names `set -o` takes that do. Every other one may be the option
// that makes cd follow the links (-P, -o physical; in zsh -w, CHASE_LINKS, and
// CHASE_DOTS), so it is not followed.
const setLetters = "aefuxCv"

var setNames = toSet("allexport", "errexit", "noglob", "nounset", "xtrace", "pipefail", "noclobber", "verbose")

// physicalSet reports a `set` whose options may change how cd resolves a path.
// The options end at `--`, at `-` and at the first word that is not one.
func physicalSet(args []*syntax.Word) bool {
	for i := 0; i < len(args); i++ {
		w := args[i]
		t := lit(w)
		if !operandOf(w).ok {
			return true
		}
		if t == "--" || t == "-" || !(strings.HasPrefix(t, "-") || strings.HasPrefix(t, "+")) {
			return false
		}
		body := t[1:]
		if strings.Trim(body, setLetters+"o") != "" {
			return true
		}
		if strings.Contains(body, "o") {
			i++
			if i == len(args) || !setNames[lit(args[i])] {
				return true
			}
		}
	}
	return false
}

// optionSetters change the options of the shell by name, CHASE_LINKS and
// `physical` among them: no cd is followed after one.
var optionSetters = toSet("setopt", "unsetopt", "shopt", "emulate")

// cmdReader reads one script (the command, or a string a shell is asked to run).
type cmdReader struct {
	src     string
	mention bool     // src names gitpush anywhere, as written or as decoded (hookspell.go)
	spelled []int    // offsets of the words of src that spell gitpush, in order
	pushAt  [][2]int // where the command words of the pushes the walk judged stand in src
	res     *scanResult
	depth   int
}

// scanResult is what the whole command held.
type scanResult struct {
	pushes   []push
	unread   []string
	deadline time.Time          // the whole scan answers by then, or refuses
	parsed   int                // bytes handed to the parser so far, evals included
	cd       map[[2]string]bool // autoCD answers, one stat per (directory, word)

	// why is the first reason the whole command line is JUDGED AS A PUSH ("" when
	// none): see the header. wrote and nonInert are the two halves of the second.
	why       string
	mentioned bool // some script the reader parsed, decoded ones included, names gitpush
	wrote     bool // a file is written
	nonInert  bool // a statement runs something that is not an inert reader
	gitVar    bool // some script holds `GIT_`: a variable git reads, set by a form the reader need not know
	git       bool // some script runs git, or names it where a runner may

	// The CLOSED SET (see the header): data is set when some script holds gitpush
	// anywhere but in the command word of a push the walk judged; open counts the
	// commands out of the set, cmds every command but a quiet builtin and a push.
	data    bool
	open    int
	cmds    int
	runner  bool // a git or a go command runs: it runs hooks, an editor, the tests
	arith   bool // some script holds arithmetic, or a bare `_`
	spliced bool // some script holds a comment line that ends in a backslash
}

// dataWhy is the reason a command line that holds gitpush as data is refused,
// "" when every command in it belongs to the closed set of the header.
func (r *scanResult) dataWhy() string {
	switch {
	case !r.data:
		return ""
	case r.open > 0:
		return "a command that is not in the closed set of readers (a path, a program the hook does not know, a function)"
	case r.wrote && r.runner && r.cmds > 1:
		return "a file written beside a git or go command, which may run it (a hook, a test)"
	case r.arith:
		return "arithmetic or a bare `_`, where the shell evaluates what the last argument held"
	case r.spliced:
		return "a comment line that ends in a backslash, after which the shell runs a line the parser took for the comment"
	}
	return ""
}

// splicedComment matches a comment that ends in a backslash before its line
// does: the parser reads the next line as more of the comment, the shell runs it.
var splicedComment = regexp.MustCompile(`#[^\n]*\\\r*\n`)

// arithmetic reports a script that holds an arithmetic context, where the shell
// evaluates a bare NAME as an expression (and `_` is the last argument of the
// previous command, which may hold a command substitution), or a bare `_`.
func arithmetic(f *syntax.File, src string) bool {
	found := hasToken(src, "_") || hasToken(unquoted.Replace(src), "_")
	syntax.Walk(f, func(n syntax.Node) bool {
		switch x := n.(type) {
		case *syntax.ArithmExp, *syntax.ArithmCmd, *syntax.LetClause, *syntax.CStyleLoop:
			found = found || !numeric(n)
		case *syntax.BinaryTest:
			switch x.Op {
			case syntax.TsEql, syntax.TsNeq, syntax.TsLeq, syntax.TsGeq, syntax.TsLss, syntax.TsGtr:
				found = true
			}
		case *syntax.ParamExp:
			found = found || x.Index != nil || x.Slice != nil
		case *syntax.Assign:
			found = found || x.Index != nil
		}
		return !found
	})
	return found
}

// numeric reports an arithmetic node whose every operand is a literal number:
// it holds no name to evaluate.
func numeric(n syntax.Node) bool {
	ok := true
	syntax.Walk(n, func(x syntax.Node) bool {
		if w, isWord := x.(*syntax.Word); isWord {
			t := w.Lit()
			ok = ok && t != "" && strings.Trim(t, "0123456789") == ""
			return false
		}
		return ok
	})
	return ok
}

// judge records a reason the reader cannot follow what the command line runs.
// The command line was READ, so the invariant's second clause decides: it is a
// refusal only when some word spells gitpush (see scanCommand). A reason is
// never turned into a verdict about the directory the session happens to be in,
// which is unrelated to where a hidden push would run.
func (r *scanResult) judge(why string) {
	if r.why == "" {
		r.why = why
	}
}

// protect records a write into a shell startup file, a git hook or a git
// config: refused whether or not the line names gitpush, because it needs no
// directory to be wrong.
func (r *scanResult) protect(s *cmdReader, n syntax.Node) {
	if len(r.unread) < maxUnread {
		r.unread = append(r.unread, "a write into a startup file, a git hook or a git config: "+clip(s.text(n)))
	}
}

// scanTime bounds the whole scan, far under the 30 s the hook is given; a
// text not read by then is refused, whatever it names.
const scanTime = 4 * time.Second

// maxParsed bounds the bytes parsed over the whole scan: a string run by eval
// is parsed again, so nested evals multiply the text.
const maxParsed = 3 << 19

// scanCommand reads a Bash command line: the pushes it runs (the command line
// itself, judged where it starts, when it is one of the cases of the header),
// and the reasons it is refused. It never panics: a failure of the reader is a
// command that was not read, refused whatever its text holds.
func scanCommand(command, cwd string) (pushes []push, unread []string) {
	res := &scanResult{deadline: time.Now().Add(scanBudget)}
	defer func() {
		if r := recover(); r != nil {
			pushes = nil
			unread = []string{fmt.Sprintf("the reader failed (%v), so the command was not read: %s", r, clip(command))}
		}
	}()
	if scanFault != nil {
		scanFault()
	}
	c := walkState{dir: cwd}
	scanScript(res, command, &c, 0, false)
	if res.wrote && res.nonInert {
		res.judge("a command line that writes a file and runs something that is not an inert reader")
	}
	if res.why != "" && len(res.unread) == 0 && res.mentioned {
		res.unread = append(res.unread, res.why+" in a command line that names gitpush: "+clip(command))
	}
	if why := res.dataWhy(); why != "" && len(res.unread) == 0 {
		res.unread = append(res.unread, why+", in a command line that holds the name gitpush as data (a message, an argument, a path, a text: anything but the command word of a push): "+clip(command))
	}
	if res.gitVar && res.git && res.mentioned {
		res.unread = append(res.unread, "a GIT_ variable and a run of git in a command line that names gitpush (git runs what such a variable names): "+clip(command))
	}
	// The bound at its root: whatever part of the scan was slow, and whether or
	// not it consulted the deadline, a scan that ends past it refuses.
	if res.late() {
		res.fail("a command the scan did not read within " + scanBudget.String() + ": " + clip(command))
	}
	return res.pushes, res.unread
}

// scanBudget is scanTime, as a variable so that a test can spend it.
var scanBudget = scanTime

// late reports a scan past its deadline.
func (r *scanResult) late() bool {
	return !r.deadline.IsZero() && time.Now().After(r.deadline)
}

// scanFault is a seam for a test to make the reader fail; nil in production.
var scanFault func()

// maxScript bounds the text the parser is given: a longer one is not read.
const maxScript = 1 << 20

// tooDeep reports a script whose brackets nest past maxDepth: the parser
// recurses once per level (an arithmetic expression of 200 000 parentheses
// overflows the stack of the process, and no recover catches that), so such a
// text is never handed to it.
//
// A keyword that opens a construct nests without a bracket (`if if if ...`, 300 000
// of them overflowed the 1 GB stack of a Linux runner), so more than maxDepth of
// them, nested or not, is refused too.
func tooDeep(src string) bool {
	d, kw := 0, 0
	for i := 0; i < len(src); i++ {
		switch src[i] {
		case '(', '{', '[':
			if d++; d > maxDepth {
				return true
			}
		case ')', '}', ']':
			if d > 0 {
				d--
			}
		case 'i', 'w', 'u', 'c', 'f', 's', 't':
			if i == 0 || strings.IndexByte(" \t\n;&|(){}", src[i-1]) >= 0 {
				end := i
				for end < len(src) && end-i < 8 && strings.IndexByte(" \t\n;&|(){}", src[end]) < 0 {
					end++
				}
				if openers[src[i:end]] {
					if kw++; kw > maxDepth {
						return true
					}
				}
			}
		}
	}
	return false
}

// openers are the keywords that open a construct the parser recurses into.
var openers = toSet("if", "while", "until", "case", "for", "select", "time", "function")

// scanScript parses src and walks it. A script the reader does not read WHOLE
// (too long, too deep, past the parsing budget, or not parsed) is refused
// whatever it names: the first clause of the invariant. What the raw text holds
// decides nothing there, since the shell runs the decoded text and the shell
// of the tool (zsh) reads constructs this parser (Bash's grammar) does not.
// inherit is true for a string run by a script that names gitpush: what it runs
// may be the name, passed as an argument.
func scanScript(res *scanResult, src string, c *walkState, depth int, inherit bool) {
	if len(src) > maxScript || tooDeep(src) {
		res.fail("a command too long or too deeply nested to read: " + clip(src))
		return
	}
	if res.parsed += len(src); res.parsed > maxParsed {
		res.fail("more text than the reader will parse in one command: " + clip(src))
		return
	}
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(src), "")
	if err != nil {
		res.fail("a command it cannot parse: " + clip(src))
		return
	}
	s := &cmdReader{src: src, spelled: spelledAt(f), res: res, depth: depth}
	// The raw text only WIDENS what is judged: a script names gitpush when its
	// text holds the token, or when a word of it spells the name once decoded.
	s.mention = inherit || mentions(src) || len(s.spelled) > 0
	if s.mention {
		res.mentioned = true // a decoded script (eval, sh -c, env -S) may name it when the raw line does not
	}
	// Whole-script facts, read from the text so that no form of assignment has
	// to be known: they refuse only with a name (scanCommand).
	bare := unquoted.Replace(src)
	if strings.Contains(bare, "GIT_") {
		res.gitVar = true
	}
	if hasToken(bare, "git") {
		res.git = true
	}
	if s.mention {
		s.assigning(f)
		s.keeping(f)
	}
	s.stmts(f.Stmts, c)
	if s.holdsData() {
		res.data = true
	}
	if arithmetic(f, src) {
		res.arith = true
	}
	if splicedComment.MatchString(src) {
		res.spliced = true
	}
}

// holdsData reports a script that names gitpush anywhere but in the command
// word of a push the walk judged: in a message, an argument, a here-document, a
// string another shell runs, a comment. The text is read as written and as
// decoded, so it only widens what the closed set judges.
func (s *cmdReader) holdsData() bool {
	rest := []byte(s.src)
	for _, at := range s.pushAt {
		for i := at[0]; i < at[1]; i++ {
			rest[i] = ' '
		}
	}
	if mentions(string(rest)) {
		return true
	}
	return slices.ContainsFunc(s.spelled, func(off int) bool {
		return !slices.ContainsFunc(s.pushAt, func(at [2]int) bool { return at[0] == off })
	})
}

// keeping refuses an expansion whose value is KEPT, in a script that names
// gitpush: in a variable (assigned, declared, or set in front of a command), in
// the word list of a loop, in the text fed to a command's input. The expansion
// rule of `call` covers a value handed to a command as an ARGUMENT; a kept
// value reaches a program another way, through the environment (`export
// CC=$_; make`, `PAGER=$_; man ls`), and no list of the names programs run is
// complete. Whatever command follows is not looked at.
func (s *cmdReader) keeping(f *syntax.File) {
	const why = ", in a script that names gitpush (the value may be the name, and a program may run it)"
	syntax.Walk(f, func(x syntax.Node) bool {
		switch v := x.(type) {
		case *syntax.Assign:
			if carries(v) {
				s.unread(v, "an expansion kept in a variable"+why)
			}
		case *syntax.WordIter:
			if slices.ContainsFunc(v.Items, func(w *syntax.Word) bool { return carries(w) }) {
				s.unread(v, "an expansion kept in the word list of a loop"+why)
			}
			if !v.InPos.IsValid() { // `for CC; do`: the loop reads "$@"
				s.unread(v, "a loop over the positional parameters"+why)
			}
		case *syntax.Stmt:
			if !inertCall(v) && slices.ContainsFunc(v.Redirs, feeds) {
				s.unread(v, "an expansion fed to the input of a command not known to leave it unrun"+why)
			}
		}
		return true
	})
}

// feeds reports a here-document or a here-string that carries an expansion.
func feeds(r *syntax.Redirect) bool {
	switch r.Op {
	case syntax.WordHdoc, syntax.Hdoc, syntax.DashHdoc:
		return (r.Word != nil && carries(r.Word)) || (r.Hdoc != nil && carries(r.Hdoc))
	}
	return false
}

// inertCall reports a statement that is one simple command known to leave its
// arguments and its input unrun (`cat <<EOF`): what such a command is fed goes
// to its output, where the rules on pipes and on written files judge it. A
// compound command (`while read l; do …; done <<<$v`) and `read` keep the value.
func inertCall(st *syntax.Stmt) bool {
	x, ok := st.Cmd.(*syntax.CallExpr)
	if !ok || len(x.Args) == 0 {
		return false
	}
	u := unwrap(x.Args, x.Assigns)
	if len(u.argv) == 0 {
		return false
	}
	name := operandOf(u.argv[0])
	return name.ok && closed(name.text, u.argv)
}

// closed reports a command of the closed set of the header: a reader of
// hookinert.go called by a BARE name. `./ls` and `bin/echo` are programs of the
// directory that only share a reader's name.
func closed(name string, argv []*syntax.Word) bool {
	return !strings.Contains(name, "/") && inert(cmdBase(name), argv)
}

// carries reports an expansion that may yield text: a parameter, a command or a
// process substitution. The bare `$?`, `$#`, `$$`, `$!`, `${#v}` and an
// arithmetic expansion yield a number, which cannot be a name.
func carries(n syntax.Node) bool {
	found := false
	syntax.Walk(n, func(x syntax.Node) bool {
		switch v := x.(type) {
		case *syntax.ArithmExp:
			return false
		case *syntax.ParamExp:
			if number(v) {
				return false
			}
			found = true
		case *syntax.CmdSubst, *syntax.ProcSubst:
			found = true
		}
		return !found
	})
	return found
}

// number reports a parameter expansion that yields a number whatever the shell
// holds: `$?`, `$#`, `$$`, `$!` and `${#v}`, in their BARE form only. With an
// operator the expansion yields the operator's word, not the number (`${?:+$_}`
// is `$_`, `${?/0/$_}` and `${!:-$_}` too), and `${!#}` is the last positional
// parameter (round 3 of the security review of #58).
func number(v *syntax.ParamExp) bool {
	if v.Exp != nil || v.Repl != nil || v.Slice != nil || v.Excl || v.Flags != nil || v.NestedParam != nil || len(v.Modifiers) > 0 {
		return false
	}
	return v.Length || (v.Param != nil && v.Param.Value != "" && strings.Contains("?#$!", v.Param.Value))
}

// assigning refuses an expansion that assigns (`${p:=text}`): it stores a value
// from inside the argument of any command, an inert one included.
func (s *cmdReader) assigning(f *syntax.File) {
	syntax.Walk(f, func(x syntax.Node) bool {
		if pe, ok := x.(*syntax.ParamExp); ok && pe.Exp != nil &&
			(pe.Exp.Op == syntax.AssignUnset || pe.Exp.Op == syntax.AssignUnsetOrNull) {
			s.unread(pe, "an expansion that assigns, in a script that names gitpush")
		}
		return true
	})
}

// expands reports a word that holds an expansion: a parameter, a command, an
// arithmetic or a process substitution, quoted or not.
func expands(w *syntax.Word) bool {
	found := false
	syntax.Walk(w, func(x syntax.Node) bool {
		switch x.(type) {
		case *syntax.ParamExp, *syntax.CmdSubst, *syntax.ArithmExp, *syntax.ProcSubst:
			found = true
		}
		return !found
	})
	return found
}

// fail records a text the reader could not read: a refusal, with no condition.
func (r *scanResult) fail(why string) {
	if len(r.unread) < maxUnread {
		r.unread = append(r.unread, why+" (a command the hook cannot read is refused: it cannot tell that it holds no push)")
	}
}

// clip keeps the start of a text for a message: one line of valid UTF-8, cut
// between two characters.
func clip(s string) string {
	s = strings.Join(strings.Fields(strings.ToValidUTF8(s, "?")), " ")
	if len(s) > 100 {
		cut := 100
		for !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut] + "…"
	}
	return s
}

// text is the source of a node.
func (s *cmdReader) text(n syntax.Node) string {
	end := min(int(n.End().Offset()), len(s.src))
	return s.src[min(int(n.Pos().Offset()), end):end]
}

// mentionNode reports whether a statement names gitpush: in its text or in what
// it feeds its command, as written or as the shell decodes it.
func (s *cmdReader) mentionNode(st *syntax.Stmt) bool {
	return s.mention && (s.names(st) || s.stdinMentions(st))
}

// mentions reports whether a text names gitpush, spelled plainly or with its
// quoting, backslashes and line continuations (`g\itpush`, `git”push`) left
// in. It reads the text AS WRITTEN and so only widens what is judged: the words
// are read decoded by hookspell.go, and the push itself from the decoded word.
func mentions(s string) bool {
	return holds(s) || holds(unquoted.Replace(s))
}

// holds reports the name as a substring, whatever its case and whatever it is
// glued to (`-Sgitpush`, `CC=xgitpush`): see A MENTION in the header. One
// occurrence is left out: the name glued to name characters inside a PLAIN word,
// one made of letters, digits, `_`, `.`, `-` and `/` that does not start with
// `-` (`gitpush-notes.txt`, `x_gitpush`, `TestGitpushHook`). Such a word is
// another name, and no option of a program takes the rest of it as a command.
func holds(s string) bool {
	s = strings.ToLower(asciiFold(s))
	const name = "gitpush"
	// plainTo is the end of the last word found plain: an occurrence glued inside
	// it needs no second reading of the word, which keeps the whole scan linear
	// (a word of n repetitions of the name cost n readings of itself).
	plainTo := 0
	for from := 0; ; {
		i := strings.Index(s[from:], name)
		if i < 0 {
			return false
		}
		i += from
		from = i + 1
		end := i + len(name)
		if (i == 0 || !isWordChar(s[i-1])) && (end == len(s) || !isWordChar(s[end])) {
			return true
		}
		if end <= plainTo {
			continue
		}
		a, b := i, end
		for a > 0 && !isSpace(s[a-1]) {
			a--
		}
		for b < len(s) && !isSpace(s[b]) {
			b++
		}
		if !plainWord(s[a:b]) {
			return true
		}
		plainTo = b
	}
}

func isSpace(b byte) bool { return b == ' ' || b == '\t' || b == '\n' || b == '\r' }

// plainWord reports a word of name characters and slashes that is no option.
func plainWord(w string) bool {
	if w == "" || w[0] == '-' {
		return false
	}
	for i := 0; i < len(w); i++ {
		if !isWordChar(w[i]) && w[i] != '/' {
			return false
		}
	}
	return true
}

var unquoted = strings.NewReplacer("\\\n", "", `\`, "", `'`, "", `"`, "")

// unread records a reason the command holds a push the hook cannot read.
func (s *cmdReader) unread(n syntax.Node, why string) {
	if len(s.res.unread) < maxUnread {
		s.res.unread = append(s.res.unread, why+": "+clip(s.text(n)))
	}
}

func (s *cmdReader) stmts(list []*syntax.Stmt, c *walkState) {
	for _, st := range list {
		s.stmt(st, c)
	}
}

// branch walks statements that may or may not run.
func (s *cmdReader) branch(list []*syntax.Stmt, c *walkState) {
	f := c.fork()
	s.stmts(list, &f)
	c.join(f)
}

// scoped walks statements whose effects stay inside them (a subshell, a command
// substitution): only a HEAD move is seen from outside.
func (s *cmdReader) scoped(list []*syntax.Stmt, c *walkState) {
	f := c.fork()
	s.stmts(list, &f)
	c.absorbMoved(f)
}

func (s *cmdReader) stmt(st *syntax.Stmt, c *walkState) {
	// a bound reached is a command not read whole: refused whatever it names
	if s.depth >= maxDepth {
		s.unread(st, "nested too deeply to read")
		return
	}
	if s.res.late() {
		s.unread(st, "the scan ran out of time")
		return
	}
	s.depth++
	defer func() { s.depth-- }()
	for _, r := range st.Redirs {
		s.substs(r.Word, c)
		if r.Hdoc != nil {
			s.substs(r.Hdoc, c)
		}
		s.redirect(r)
	}
	if st.Cmd == nil { // `> file` alone: zsh runs $NULLCMD or $READNULLCMD on it
		if s.mention && len(st.Redirs) > 0 {
			s.unread(st, "a redirection with no command, which zsh hands to $NULLCMD, in a script that names gitpush")
		}
		return
	}
	if _, simple := st.Cmd.(*syntax.CallExpr); !simple && s.stdinMentions(st) && !s.allInert(st.Cmd) {
		s.unread(st, "text naming gitpush fed to a compound command that runs more than readers")
	}
	if st.Background || st.Coprocess || st.Disown {
		f := c.fork()
		s.cmd(st, &f)
		c.absorbMoved(f)
		return
	}
	s.cmd(st, c)
}

func (s *cmdReader) cmd(st *syntax.Stmt, c *walkState) {
	switch x := st.Cmd.(type) {
	case *syntax.CallExpr:
		s.call(st, x, c)
	case *syntax.Subshell:
		s.scoped(x.Stmts, c)
	case *syntax.Block:
		s.stmts(x.Stmts, c)
	case *syntax.BinaryCmd:
		s.binary(x, c)
	case *syntax.IfClause:
		s.ifClause(x, c)
	case *syntax.WhileClause:
		s.stmts(x.Cond, c)
		s.branch(x.Do, c)
	case *syntax.ForClause:
		s.substs(x.Loop, c)
		if wi, ok := x.Loop.(*syntax.WordIter); ok && slices.ContainsFunc(wi.Items, func(w *syntax.Word) bool { return s.stores(w) }) {
			s.unread(wi, "a loop over words naming gitpush")
		}
		if wi, ok := x.Loop.(*syntax.WordIter); ok {
			if s.mention && runsProgram(wi.Name.Value) { // `for PAGER in …`, `select GIT_EDITOR in …`
				s.unread(wi, "a variable that makes a program run, filled by a loop, in a script that names gitpush")
			}
			c.mark("for", wi.Name.Value)
		}
		s.branch(x.Do, c)
	case *syntax.CaseClause:
		s.substs(x.Word, c)
		for _, it := range x.Items {
			for _, p := range it.Patterns {
				s.substs(p, c)
			}
			s.branch(it.Stmts, c)
		}
	case *syntax.FuncDecl:
		s.funcDecl(x, c)
	case *syntax.TimeClause:
		if x.Stmt != nil { // a bare `time`
			s.stmt(x.Stmt, c)
		}
	case *syntax.CoprocClause:
		s.scoped([]*syntax.Stmt{x.Stmt}, c)
	case *syntax.DeclClause:
		if s.stores(st) {
			s.unread(st, "a variable declared with a value naming gitpush")
		}
		for _, a := range x.Args {
			if s.mention && declaresProgram(declText(a)) {
				s.unread(st, "a variable that makes a program run, declared in a script that names gitpush")
			}
			s.substs(a, c)
			c.export(declText(a))
			if a.Name == nil && a.Value != nil {
				c.exportWord(a.Value)
			}
			if setsHooksPathEnv(declText(a)) {
				s.res.protect(s, st)
			}
		}
	default: // [[ ]], (( )), let: only their substitutions run commands
		s.substs(x, c)
	}
}

func (s *cmdReader) ifClause(x *syntax.IfClause, c *walkState) {
	s.stmts(x.Cond, c)
	s.branch(x.Then, c)
	if x.Else != nil {
		f := c.fork()
		s.ifClause(x.Else, &f)
		c.join(f)
	}
}

// binary walks && || | |&. The left side of && and || runs, the right side may
// not; both sides of a pipe run in subshells.
func (s *cmdReader) binary(b *syntax.BinaryCmd, c *walkState) {
	if b.Op != syntax.Pipe && b.Op != syntax.PipeAll {
		s.stmt(b.X, c)
		s.branch([]*syntax.Stmt{b.Y}, c)
		return
	}
	// The parser nests a pipeline to the LEFT (((a | b) | c) | d): n stages are n
	// levels of tree. They are walked as a list, so that the depth bound, and the
	// cost of looking at each stage once, do not grow with the length.
	stages := []*syntax.Stmt{b.Y}
	rest := b.X
	for {
		nb, ok := rest.Cmd.(*syntax.BinaryCmd)
		if !ok || (nb.Op != syntax.Pipe && nb.Op != syntax.PipeAll) {
			break
		}
		stages = append(stages, nb.Y)
		rest = nb.X
	}
	stages = append(stages, rest)
	slices.Reverse(stages)
	for i, st := range stages {
		if i > 0 && s.mention && !s.allInert(st) {
			s.unread(st, "a pipe into something that is not a plain reader, in a script that names gitpush")
		}
		if i < len(stages)-1 {
			s.scoped([]*syntax.Stmt{st}, c)
			continue
		}
		// zsh runs the LAST element of a pipeline in the current shell: a cd, an
		// export or a commit there outlives the pipe.
		s.branch([]*syntax.Stmt{st}, c)
	}
}

// allInert reports whether every command under a node is a known reader: one
// that never runs a program its input or arguments name. A command word it
// cannot read is not.
func (s *cmdReader) allInert(n syntax.Node) bool {
	inertAll := true
	syntax.Walk(n, func(x syntax.Node) bool {
		call, ok := x.(*syntax.CallExpr)
		if !ok || !inertAll {
			return inertAll
		}
		u := unwrap(call.Args, call.Assigns)
		if len(u.argv) == 0 {
			return true
		}
		name := operandOf(u.argv[0])
		inertAll = name.ok && !u.bad && closed(name.text, u.argv)
		return inertAll
	})
	return inertAll
}

// stdinMentions reports a here-document or here-string of a statement that
// names gitpush: text that reaches the stdin of whatever the statement runs.
func (s *cmdReader) stdinMentions(st *syntax.Stmt) bool {
	for _, r := range st.Redirs {
		switch {
		case r.Hdoc != nil && s.names(r.Hdoc):
			return true
		case r.Op == syntax.WordHdoc && s.names(r.Word):
			return true
		}
	}
	return false
}

// funcDecl reads a function definition. The body runs where the function is
// CALLED, in a state the hook does not follow, so a body that holds a push (or
// one the hook cannot read) is refused at the definition.
func (s *cmdReader) funcDecl(x *syntax.FuncDecl, c *walkState) {
	if x.Name != nil { // an anonymous function has none
		switch x.Name.Value {
		case "cd", "pushd", "popd", "chdir":
			c.unknown, c.noCD = true, true // a later cd may be the function
		}
	}
	var body scanResult
	inner := *s
	inner.res = &body
	f := c.fork()
	inner.stmts([]*syntax.Stmt{x.Body}, &f)
	c.join(f)
	s.res.unread = append(s.res.unread, body.unread...)
	s.res.open++ // a function is not in the closed set: its body runs wherever it is called
	if len(body.pushes) > 0 {
		s.unread(x, "a function whose body holds a push, judged at its call, which the hook cannot follow")
	}
}

// substs walks the command and process substitutions inside a node, each as a
// scope of its own.
func (s *cmdReader) substs(node syntax.Node, c *walkState) {
	if w, ok := node.(*syntax.Word); ok && len(w.Parts) == 1 {
		if _, plain := w.Parts[0].(*syntax.Lit); plain { // nothing to run: the common case
			return
		}
	}
	syntax.Walk(node, func(n syntax.Node) bool {
		switch x := n.(type) {
		case *syntax.CmdSubst:
			s.scoped(x.Stmts, c)
			return false
		case *syntax.ProcSubst:
			if s.mention { // what is fed to it, or read from it, may be run by it
				s.unread(x, "a process substitution in a script that names gitpush")
			}
			s.scoped(x.Stmts, c)
			return false
		case *syntax.ExtGlob:
			// zsh runs the code a glob qualifier holds; the Bash tool's shell has
			// nobareglobqual set, but the hook does not rely on it
			if s.mention && s.names(x) {
				s.unread(x, "a glob pattern naming gitpush")
			}
		}
		return true
	})
}

// call reads a simple command.
func (s *cmdReader) call(st *syntax.Stmt, x *syntax.CallExpr, c *walkState) {
	for _, a := range x.Assigns {
		s.substs(a, c)
	}
	for _, w := range x.Args {
		s.substs(w, c)
	}
	// A variable that makes a program run, set anywhere in a script that names
	// gitpush. Its value is literal here (keeping refuses an expansion), so it is
	// refused when the statement itself names gitpush, and below when it is set
	// for a command that may run something.
	runs := s.mention && s.runsProgramEnv(x)
	if runs && s.mentionNode(st) {
		s.unread(st, "a variable that makes a program run, in a script that names gitpush")
		return
	}
	if len(x.Args) == 0 { // `GIT_DIR=x` alone sets a shell variable git may read
		for _, a := range x.Assigns {
			c.export(declText(a))
			if setsHooksPathEnv(declText(a)) {
				s.res.protect(s, st)
			}
		}
		if s.stores(st) { // stored now, handed to a runner by the next statement
			s.unread(st, "a variable set to a value naming gitpush")
		}
		if runs { // it outlives its statement, whatever command follows
			s.unread(st, "a variable that makes a program run, in a script that names gitpush")
		}
		return
	}
	u := unwrap(x.Args, x.Assigns)
	local := c.fork() // where THIS command runs: env -C moves it
	// a commit made by text this command runs (sh -c, env -S, eval) is made
	// before the next command of the line all the same
	defer func() { c.absorbMoved(local) }()
	for _, d := range u.dirs {
		local.chdir(d)
	}
	for _, l := range u.lines { // env -S "cmd args": a command line
		s.run(l, &local, u)
	}
	if u.bad {
		s.res.judge("a wrapper option it cannot read")
		// refused at the end of the scan when the line names gitpush anywhere
	}
	if len(u.argv) == 0 {
		if u.wrapped && len(u.lines) == 0 {
			s.res.judge("a wrapper that leaves no command to read")
			if s.mentionNode(st) {
				s.unread(st, "a wrapper that leaves no command to read")
			}
		}
		return
	}
	name := operandOf(u.argv[0])
	if !name.ok {
		if forms, known := braceForms(u.argv[0]); !known {
			s.unread(st, "a command word with more brace expansions than the reader follows ("+strconv.Itoa(maxBrace)+")")
			return
		} else if slices.ContainsFunc(forms, func(f string) bool { return cmdBase(f) == "gitpush" }) {
			s.unread(st, "a brace expansion that forms gitpush")
			return
		}
		s.res.judge("a command word it cannot read")
		if s.mention {
			s.unread(st, "a command word it cannot read, in a script that names gitpush")
		}
		return
	}
	if s.mention && strings.ContainsFunc(name.text, func(r rune) bool { return r >= utf8.RuneSelf }) {
		// A case-insensitive volume folds more than ASCII case into one name
		// (`gitpuſh` runs gitpush), and the reader does not carry its tables.
		s.unread(st, "a command word with a character outside ASCII, which the disk may fold into another name")
		return
	}
	base := cmdBase(name.text)
	if base != "gitpush" && patternMatches(widenPattern(base)) { // a glob has a metacharacter
		s.unread(st, "a glob that matches gitpush")
		return
	}
	if base == "git" {
		s.res.git = true
	}
	in := closed(name.text, u.argv)
	if runs && !quietBuiltins[base] && (readsEnv(base) || !in) {
		// `GIT_PAGER=x make`: the command, or what it starts, may run what the
		// variable names. In front of `true` or `ls` it dies with its command.
		// `EDITOR=x git commit`, `GOFLAGS=-toolexec=x go build`: inert on their
		// arguments, they run what the variable names.
		s.unread(st, "a variable that makes a program run, set for a command not known to run nothing, in a script that names gitpush")
		return
	}
	if s.mention && base != "gitpush" && !quietBuiltins[base] && !in && slices.ContainsFunc(x.Args, expands) {
		// the value may be the name, stored by a form the reader does not list
		s.unread(st, "an expansion handed to a command not known to leave its arguments unrun, in a script that names gitpush")
		return
	}
	if s.mention && keepers[base] && slices.ContainsFunc(u.argv[1:], keeps) {
		// `set -- "$_"` keeps the value in the positional parameters, `read
		// GIT_CONFIG_KEY_0` fills a variable git reads: both are quiet builtins,
		// which the rule on expansions above leaves alone.
		s.unread(st, "an expansion, or a variable that makes a program run, kept by a builtin that stores (set, read, getopts, mapfile), in a script that names gitpush")
		return
	}
	s.effects(st, base, in, u, c)
	if base != "gitpush" && s.res.autoCD(c.dir, name.text) {
		c.unknown = true // zsh AUTO_CD: a bare directory used as a command is `cd` into it
	}
	switch {
	case base == "gitpush":
		d, raw, viaC, own := dirOptions(local.dir, u.argv[1:])
		hops := local.hops
		if viaC {
			hops = append(hops, hop{raw, d}) // local is a fork: its slices are clipped
		}
		ref, form := pushForm(own)
		if local.unknown {
			s.unread(st, "a push after a directory change it cannot follow")
			return
		}
		if from, to := int(u.argv[0].Pos().Offset()), int(u.argv[0].End().Offset()); from < to && to <= len(s.src) {
			s.pushAt = append(s.pushAt, [2]int{from, to})
		}
		env := append(slices.Clone(local.exported), u.envs...)
		s.res.pushes = append(s.res.pushes, push{dir: d, skip: u.skip || c.skip, moved: c.moved, viaC: viaC,
			gitEnv: strings.Join(env, " "), route: &route{hops: hops, args: form, ref: ref}})
		return
	case base == "cd" || base == "pushd" || base == "popd" || base == "chdir":
		if slices.ContainsFunc(slices.Concat(c.exported, u.envs), isCDPath) {
			c.unknown = true // CDPATH makes `cd x` another directory
		}
		c.dirCmd(base, u.argv[1:])
	case exporters[base]: // `\export`, `builtin typeset`: a command to the parser
		if s.stores(st) {
			s.unread(st, "a variable declared with a value naming gitpush")
		}
		for _, w := range u.argv[1:] {
			t, _ := wordText(w)
			if s.mention && (declaresProgram(t) || carries(w)) {
				s.unread(st, "a variable that makes a program run, or an expansion kept in a variable, declared in a script that names gitpush")
			}
			c.export(t)
			c.exportWord(w)
			if setsHooksPathEnv(t) {
				s.res.protect(s, st)
			}
		}
	case base == "unset" || base == "read":
		if base == "read" && s.stores(st) {
			s.unread(st, "a variable read from text naming gitpush")
		}
		for _, w := range u.argv[1:] {
			c.mark(base, lit(w))
		}
	case base == "set":
		if s.stores(st) {
			s.unread(st, "positional parameters naming gitpush")
		}
		if slices.ContainsFunc(u.argv[1:], allexport) {
			c.exported = append(c.exported, "set -a")
		}
		if physicalSet(u.argv[1:]) {
			c.noCD = true // `set -P; cd link/..` resolves the link first
		}
	case shells[base]:
		s.shell(st, u, &local)
	case base == "eval":
		s.eval(u, &local, c)
	case s.mentionNode(st) && !in:
		s.unread(st, "a command not known to leave its arguments unrun")
	}
	if base == "source" || base == "." || base == "alias" {
		c.unknown = true // the file or the alias may change anything
	}
	if optionSetters[base] {
		c.noCD = true
	}
	if base == "git" && c.moved == "" {
		c.moved = gitMoves(u.argv)
	}
}

// autoCD reports a command word that zsh (AUTO_CD) runs as `cd`: a word that is
// an EXISTING directory at scan time (`~` and `~/x` included). A word that is
// no directory is a program, a builtin or a function, a path not yet built
// included, and stays what it was.
func (r *scanResult) autoCD(dir, word string) bool {
	key := [2]string{dir, word}
	if v, ok := r.cd[key]; ok {
		return v
	}
	if r.cd == nil {
		r.cd = map[[2]string]bool{}
	}
	v := autoCD(dir, word)
	r.cd[key] = v
	return v
}

func autoCD(dir, word string) bool {
	path := word
	if strings.HasPrefix(word, "~") && word != "~" && !strings.HasPrefix(word, "~/") {
		// ~+, ~-, ~N and ~name name a directory only the shell's own state or
		// the user database can tell (zsh manual, Filename Expansion): unknown,
		// so treated as a directory change.
		return true
	}
	if word == "~" || strings.HasPrefix(word, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		path = filepath.Join(home, word[1:])
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

// effects notes what a command does to the world beyond its own text: it runs
// a program (the go command included, which runs what its flags and variables
// name), or it writes a file. See the header.
func (s *cmdReader) effects(st *syntax.Stmt, base string, in bool, u unwrapped, c *walkState) {
	quiet := quietBuiltins[base] || base == "gitpush" // a gitpush is read and judged itself
	switch {
	case goLike(base):
		// in: no flag that names a program (goInert). The variables are read here.
		if !goQuiet(base, u, c) && (!in || u.odd || c.goEnv) {
			s.res.judge("the go command, which runs the programs its flags and variables name: " + clip(s.text(st)))
		}
	case quiet:
	case !in:
		s.res.nonInert = true
	}
	// The closed set of the header: a shell and an eval are read in turn (their
	// string is a script, refused when it is not read), every other command is
	// in the set or counted out of it.
	if !quiet {
		s.res.cmds++
		if !in && !shells[base] && base != "eval" {
			s.res.open++
		}
	}
	if base == "git" || goLike(base) {
		s.res.runner = true
	}
	if base == "git" && setsHooksPath(u.argv[1:]) || slices.ContainsFunc(u.envs, setsHooksPathEnv) {
		s.res.protect(s, st)
	}
	writes := writerCmds[base] || outputOption(base, u.argv) ||
		(base == "gofmt" && !gofmtReads(u.argv[1:])) || goWrites(base, u.argv[1:])
	if writes {
		s.res.wrote = true
		if protectedWrite(s.text(st)) {
			s.res.protect(s, st)
		}
	}
}

// setsHooksPathEnv reports a variable assignment (NAME=value, as far as the
// value is literal) that sets a git configuration key through the environment
// (git-config(1), ENVIRONMENT): GIT_CONFIG_KEY_<n> naming core.hooksPath, or
// possibly naming it when its value cannot be read, and GIT_CONFIG_PARAMETERS
// naming it or unreadable. An unset has no `=`, so it is no assignment.
func setsHooksPathEnv(text string) bool {
	name, val, ok := strings.Cut(text, "=")
	if !ok {
		return false
	}
	name, val = name[strings.LastIndexByte(name, ' ')+1:], strings.ToLower(val) // `export NAME` -> NAME
	switch {
	case strings.HasPrefix(name, "GIT_CONFIG_KEY_"):
		return strings.Contains(val, "hookspath") || strings.HasPrefix("core.hookspath", val)
	case name == "GIT_CONFIG_PARAMETERS":
		return strings.Contains(val, "hookspath") || val == ""
	}
	return false
}

// setsHooksPath reports a git command that sets core.hooksPath, the setting that
// moves the hooks away: `git config core.hooksPath x`, `git -c core.hooksPath=x …`.
// A read (--get, --list…) is no write.
func setsHooksPath(args []*syntax.Word) bool {
	named, read, config := false, false, false
	for _, w := range args {
		t, _ := wordText(w)
		t = strings.ToLower(t)
		switch {
		case strings.Contains(t, "hookspath="): // `-c core.hooksPath=x`, `config core.hooksPath=x`
			return true
		case strings.Contains(t, "hookspath"):
			named = true
		case t == "config":
			config = true
		case t == "--get" || t == "--get-all" || t == "--get-regexp" || t == "--list" || t == "-l":
			read = true
		}
	}
	return named && !(config && read)
}

// goQuiet reports a go command that runs nothing: see goReadOnly. An
// environment assignment, a GOFLAGS or a GOENV makes any go command run what
// they name.
func goQuiet(base string, u unwrapped, c *walkState) bool {
	return !u.assigned && !c.goEnv && goReadOnly(base, u.argv[1:])
}

// redirect notes a file written by a redirection.
func (s *cmdReader) redirect(r *syntax.Redirect) {
	if !writesFile(r) {
		return
	}
	s.res.wrote = true
	if protectedWrite(s.text(r.Word)) {
		s.res.protect(s, r)
	}
}

// writesFile reports a redirection that writes a file: not /dev/null, not a
// descriptor (`2>&1`, `>&-`).
func writesFile(r *syntax.Redirect) bool {
	t := lit(r.Word)
	switch r.Op {
	case syntax.RdrOut, syntax.AppOut, syntax.RdrClob, syntax.AppClob, syntax.RdrInOut,
		syntax.RdrAll, syntax.RdrAllClob, syntax.AppAll, syntax.AppAllClob:
		return t != "/dev/null"
	case syntax.DplOut:
		return t != "-" && (t == "" || strings.Trim(t, "0123456789") != "")
	}
	return false
}

// protectedPath matches a file whose contents run later by themselves: a shell
// startup file, a git hook, a git config.
var protectedPath = regexp.MustCompile(`(?i)\.git/hooks|(^|[/ ~=])\.?git/config|(^|[/ ~=])\.(zshenv|zshrc|zprofile|zlogin|zlogout|bashrc|bash_profile|bash_login|bash_logout|profile|envrc|gitconfig)\b|(^|[/ ~=])etc/(profile|zshenv|zshrc|bashrc)\b`)

// protectedWrite reports a text that names such a file, whatever its quoting.
func protectedWrite(text string) bool {
	return protectedPath.MatchString(unquoted.Replace(text))
}

// writerCmds write the file their operands name, whatever they are given: the
// text they write may be what the next statement runs.
var writerCmds = toSet("tee", "dd", "cp", "mv", "install", "ln")

// outputOption reports an inert reader asked to write its output to a file:
// `git log --output=f`, `ghget … --output f`.
func outputOption(base string, argv []*syntax.Word) bool {
	if base != "git" && !inertTools[base] {
		return false
	}
	for _, w := range argv[1:] {
		if t := lit(w); strings.HasPrefix(t, "--ou") || (base != "git" && t == "-o") {
			return true
		}
	}
	return false
}

// quietBuiltins run no program and write no file: they only change the shell.
var quietBuiltins = toSet("cd", "pushd", "popd", "chdir", "export", "declare", "typeset", "local",
	"readonly", "unset", "set", "read", "true", "false", ":", "test", "[", "exit", "return", "shift", "wait")

// keepers are the builtins that store what their arguments give them: `set` in
// the positional parameters, the others in the variables they name.
var keepers = toSet("set", "read", "getopts", "mapfile", "readarray")

// keeps reports an argument of a keeper that keeps a text or fills a variable
// that makes a program run: an expansion (`set -- "$_"`, `read "$v"`), or the
// name of such a variable (`read GIT_CONFIG_KEY_0`, `getopts a PAGER`).
func keeps(w *syntax.Word) bool {
	return carries(w) || runsProgram(lit(w))
}

// declaresProgram reports a declaration (`NAME`, `NAME=value`) of a variable
// that makes a program run, or of a nameref to one (`declare -n r=PAGER`, after
// which `r=x` assigns PAGER).
func declaresProgram(decl string) bool {
	name, value, _ := strings.Cut(decl, "=")
	return runsProgram(name) || runsProgram(value)
}

// allexport reports a `set` argument that exports every variable.
func allexport(w *syntax.Word) bool {
	t := lit(w)
	return t == "allexport" || (strings.HasPrefix(t, "-") && !strings.HasPrefix(t, "--") && strings.Contains(t, "a"))
}

// lits are the words as text; a word that is not a literal is "".
func lits(words []*syntax.Word) []string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = lit(w)
	}
	return out
}

// run reads a command line given as text, in a scope of its own, with what the
// command that runs it sets for it.
func (s *cmdReader) run(line operand, f *walkState, u unwrapped) {
	if !line.ok {
		s.res.judge("a command line it cannot read")
		if s.mention && len(s.res.unread) < maxUnread {
			s.res.unread = append(s.res.unread, "a command line it cannot read: "+clip(s.src))
		}
		return
	}
	f.exported = append(f.exported, u.envs...)
	f.skip = f.skip || u.skip
	s.sub(line.text, f)
}

// sub reads a script held in a string.
func (s *cmdReader) sub(src string, f *walkState) {
	// the depth bound is held by stmt, which refuses what the script names
	scanScript(s.res, src, f, s.depth+1, s.mention)
}

// shellValued are the options of a shell that take a value.
var shellValued = []string{"-o", "-O", "--rcfile", "--init-file"}

// shell reads `sh -c "…"` by parsing the string; any other way of running text
// (a script on stdin, a heredoc, a file named after gitpush) is refused when the
// statement names gitpush.
func (s *cmdReader) shell(st *syntax.Stmt, u unwrapped, f *walkState) {
	rest, taken := skipOpts(u.argv[1:], shellValued)
	if len(rest) > 0 && slices.ContainsFunc(taken, isDashC) {
		if s.stdinMentions(st) {
			s.unread(st, "a shell run with text naming gitpush on its stdin")
			return
		}
		if slices.ContainsFunc(rest[1:], func(w *syntax.Word) bool { return s.names(w) }) {
			s.unread(st, "a shell given gitpush as an argument, which its string may run")
			return
		}
		s.run(operandOf(rest[0]), f, u)
		return
	}
	if s.mentionNode(st) {
		s.unread(st, "a shell running text it cannot read")
	}
}

// isDashC reports a short-option cluster holding c: -c, -lc, -ec.
func isDashC(w *syntax.Word) bool {
	t := lit(w)
	return strings.HasPrefix(t, "-") && !strings.HasPrefix(t, "--") && strings.Contains(t, "c")
}

// eval reads its arguments, joined, as a command line of the SAME shell.
func (s *cmdReader) eval(u unwrapped, f, c *walkState) {
	args := u.argv[1:]
	if len(args) > 0 && lit(args[0]) == "--" {
		args = args[1:]
	}
	words := make([]string, 0, len(args))
	total := 0
	for _, w := range args {
		o := operandOf(w)
		// the text would be parsed again: past the budget it is not even joined
		if total += len(o.text) + 1; !o.ok || s.res.parsed+total > maxParsed {
			s.run(operand{}, f, u)
			return
		}
		words = append(words, o.text)
	}
	before := len(f.exported) + len(u.envs)
	s.run(operand{strings.Join(words, " "), true}, f, u)
	c.dir, c.unknown, c.hops = f.dir, f.unknown, f.hops
	c.goEnv = c.goEnv || f.goEnv
	c.exported = append(c.exported, f.exported[before:]...)
}

// shells run the text they are given.
var shells = map[string]bool{
	"sh": true, "bash": true, "zsh": true, "dash": true, "ksh": true, "ash": true,
	"csh": true, "tcsh": true, "fish": true,
}

// exporters put variables in the environment of the commands after them.
var exporters = map[string]bool{
	"export": true, "declare": true, "typeset": true, "local": true, "readonly": true,
}

func toSet(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

// unwrapped is a command with its wrappers removed.
type unwrapped struct {
	argv     []*syntax.Word // the real command and its arguments
	wrapped  bool           // a wrapper was removed
	skip     bool           // MUTSWEEP_SKIP=1 was among the words removed
	envs     []string       // the GIT_*, HOME=, XDG_CONFIG_HOME=, PATH= among them
	dirs     []operand      // env -C DIR
	lines    []operand      // env -S "command line"
	bad      bool           // an option of a wrapper the hook could not read exactly
	assigned bool           // an environment assignment precedes the command (NAME=x, env NAME=x)
	odd      bool           // one of them is not a literal GOBIN=, GOOS= or GOARCH=
}

// goPlainEnv are the variables of the go command that name no program and no
// file it reads: where the binary goes, and the target.
var goPlainEnv = toSet("GOBIN", "GOOS", "GOARCH")

// add records an assignment word that precedes the command.
func (u *unwrapped) add(text string, whole bool) {
	u.assigned = true
	if name, _, _ := strings.Cut(text, "="); !whole || !goPlainEnv[name] {
		u.odd = true
	}
	if isEnvFlag(text) {
		u.envs = append(u.envs, text)
	}
	if whole && text == skipEnv+"=1" {
		u.skip = true
	}
}

// unwrap removes the assignments and the wrappers in front of a command.
func unwrap(args []*syntax.Word, assigns []*syntax.Assign) unwrapped {
	u := unwrapped{argv: args}
	for _, a := range assigns {
		t, whole := assignText(a)
		u.add(t, whole)
	}
	for len(u.argv) > 0 {
		w, ok := wrappers[cmdBase(lit(u.argv[0]))]
		if !ok {
			break
		}
		rest, ok := w(&u, u.argv[1:])
		if !ok {
			break
		}
		u.argv, u.wrapped = rest, true
	}
	return u
}

// wrapperFunc returns the words after a wrapper's own options: its command. ok
// is false when the wrapper is not wrapping (`command -v`).
type wrapperFunc = func(u *unwrapped, args []*syntax.Word) (rest []*syntax.Word, ok bool)

// simple is a wrapper with options, some of which take a value, and nothing
// else.
func simple(valued ...string) wrapperFunc {
	return func(u *unwrapped, args []*syntax.Word) ([]*syntax.Word, bool) {
		rest, _ := skipOpts(args, valued)
		return rest, true
	}
}

var wrappers = map[string]wrapperFunc{
	"nohup": simple(),
	"nice":  simple("-n", "--adjustment"),
	"time":  simple("-o", "-f", "--output", "--format"),
	"exec": func(u *unwrapped, args []*syntax.Word) ([]*syntax.Word, bool) {
		rest, taken := skipOpts(args, []string{"-a"})
		if slices.ContainsFunc(taken, isDashC) { // exec -c: an empty environment
			u.envs = append(u.envs, "unset PATH")
		}
		return rest, true
	},
	"stdbuf":    simple("-i", "-o", "-e"),
	"builtin":   simple(),
	"noglob":    simple(),
	"nocorrect": simple(),
	"brief": func(u *unwrapped, args []*syntax.Word) ([]*syntax.Word, bool) {
		for i, w := range args {
			if lit(w) == "--" {
				return args[i+1:], true
			}
		}
		return nil, true // no `--`: its command cannot be found
	},
	"timeout": func(u *unwrapped, args []*syntax.Word) ([]*syntax.Word, bool) {
		rest, _ := skipOpts(args, []string{"-s", "-k", "--signal", "--kill-after"})
		return rest[min(1, len(rest)):], true // the duration
	},
	"command": func(u *unwrapped, args []*syntax.Word) ([]*syntax.Word, bool) {
		rest, taken := skipOpts(args, nil)
		return rest, !looksUp(taken) // -v, -V, -pv look a name up and run nothing
	},
	"env": func(u *unwrapped, args []*syntax.Word) ([]*syntax.Word, bool) {
		rest := u.envOpts(args)
		for len(rest) > 0 && isAssignWord(rest[0]) {
			t, whole := wordText(rest[0])
			u.add(t, whole)
			rest = u.envOpts(rest[1:])
		}
		return rest, true
	},
}

// envLong are the long options of env, which getopt accepts abbreviated.
var envLong = []string{"ignore-environment", "null", "unset", "chdir", "split-string", "argv0",
	"block-signal", "default-signal", "ignore-signal", "list-signal-handling", "debug"}

// envLongName resolves a possibly abbreviated long option: "" when it matches
// none or several.
func envLongName(name string) string {
	var found string
	for _, l := range envLong {
		if strings.HasPrefix(l, name) {
			if found != "" {
				return ""
			}
			found = l
		}
	}
	return found
}

// envOpt applies one option of env that carries a value.
func (u *unwrapped) envOpt(opt string, v operand) {
	switch opt {
	case "C", "chdir":
		u.dirs = append(u.dirs, v)
	case "S", "split-string":
		u.lines = append(u.lines, v)
	case "u", "unset":
		if !v.ok {
			u.bad = true
		} else if isEnvFlag(v.text) {
			u.envs = append(u.envs, "unset "+v.text)
		}
	case "P":
		if !v.ok {
			u.bad = true
		} else {
			u.envs = append(u.envs, "PATH="+v.text)
		}
	}
}

// envOpts reads env's options exactly, clusters and abbreviations included, and
// returns the words after them. An option it does not know sets bad: the next
// word may be a value, and the command cannot be told.
func (u *unwrapped) envOpts(args []*syntax.Word) []*syntax.Word {
	i := 0
	for i < len(args) {
		o := operandOf(args[i])
		t := o.text
		if !strings.HasPrefix(t, "-") {
			break
		}
		if !o.ok {
			u.bad = true
			break
		}
		i++
		switch {
		case t == "-": // the same as -i
			u.envs = append(u.envs, "unset PATH")
		case t == "--":
			return args[i:]
		case strings.HasPrefix(t, "--"):
			name, val, glued := strings.Cut(t[2:], "=")
			full := envLongName(name)
			switch full {
			case "":
				u.bad = true
			case "ignore-environment":
				u.envs = append(u.envs, "unset PATH")
			case "unset", "chdir", "split-string", "argv0":
				v := operand{val, true}
				if !glued {
					if i >= len(args) {
						u.bad = true
						continue
					}
					v = operandOf(args[i])
					i++
				}
				u.envOpt(full, v)
			}
		default:
			for j := 1; j < len(t); j++ {
				switch t[j] {
				case 'i':
					u.envs = append(u.envs, "unset PATH")
				case '0', 'v':
				case 'u', 'C', 'S', 'P', 'a':
					v := operand{t[j+1:], true}
					if v.text == "" {
						if i >= len(args) {
							u.bad = true
							break
						}
						v = operandOf(args[i])
						i++
					}
					u.envOpt(string(t[j]), v)
					j = len(t)
				default:
					u.bad = true
				}
			}
		}
	}
	return args[i:]
}

// after is the part of an operand after the first sep.
func (o operand) after(sep string) operand {
	_, v, _ := strings.Cut(o.text, sep)
	return operand{v, o.ok}
}

// skipOpts drops the leading option words, and the value after each option named
// in valued. A lone `--` ends the options. taken are the words dropped.
func skipOpts(args []*syntax.Word, valued []string) (rest, taken []*syntax.Word) {
	i := 0
	for i < len(args) {
		t := lit(args[i])
		if !strings.HasPrefix(t, "-") || t == "-" {
			break
		}
		i++
		if t == "--" {
			break
		}
		if slices.Contains(valued, t) {
			i = min(i+1, len(args))
		}
	}
	return args[i:], args[:i]
}

// isAssignWord reports whether a word is an assignment: NAME=…
func isAssignWord(w *syntax.Word) bool {
	t, _ := wordText(w)
	return isAssignment(t)
}

// isEnvFlag reports whether a word sets (or exports, or unsets) a variable that
// changes what git does, or which gitpush runs: config, hooks, remotes and
// credentials can all be redirected by them, and the gate reads none of that.
func isEnvFlag(text string) bool {
	name, _, _ := strings.Cut(strings.TrimPrefix(text, "unset "), "=")
	return strings.HasPrefix(name, "GIT_") || name == "HOME" || name == "XDG_CONFIG_HOME" || name == "PATH" || name == "CDPATH"
}

// isCDPath reports a recorded variable that changes where `cd x` goes.
func isCDPath(text string) bool {
	return strings.HasPrefix(strings.TrimPrefix(text, "unset "), "CDPATH")
}

// cmdBase is the name a command word runs: its basename, lower case, without
// .exe (`GITPUSH` runs gitpush on a case-insensitive file system) and without
// the `=` of zsh's `=gitpush`.
func cmdBase(name string) string {
	return strings.TrimSuffix(strings.ToLower(filepath.Base(strings.TrimPrefix(name, "="))), ".exe")
}

// declText is an assignment as text: NAME=value, the value as far as it is
// literal.
func declText(a *syntax.Assign) string {
	t, _ := assignText(a)
	return t
}

// assignText is an assignment as text, and whether its value is wholly literal.
func assignText(a *syntax.Assign) (string, bool) {
	name := ""
	if a.Name != nil { // none for the options of `declare -x`
		name = a.Name.Value + "="
	}
	v, whole := wordText(a.Value)
	return name + v, whole
}

// operandOf reads a word.
func operandOf(w *syntax.Word) operand {
	t, ok := wordText(w)
	return operand{t, ok}
}

// lit is a word's text when ALL of it is a literal, and "" otherwise.
func lit(w *syntax.Word) string {
	if t, ok := wordText(w); ok {
		return t
	}
	return ""
}

// wordText decodes a word: quotes and backslashes removed, `$'…'` read. text is
// the part up to the first piece that is not a literal (a variable, a
// substitution, a glob), whole whether there was none. A glob character is no
// literal either, since the shell would expand it.
func wordText(w *syntax.Word) (text string, whole bool) {
	if w == nil {
		return "", true
	}
	var b strings.Builder
	for _, p := range w.Parts {
		ok := true
		switch x := p.(type) {
		case *syntax.Lit:
			if braces(x.Value) {
				return b.String(), false
			}
			b.WriteString(unescape(x.Value, ""))
		case *syntax.SglQuoted:
			if x.Dollar {
				var v string
				if v, ok = ansiC(x.Value); ok {
					b.WriteString(v)
				}
			} else {
				b.WriteString(x.Value)
			}
		case *syntax.DblQuoted:
			for _, q := range x.Parts {
				l, isLit := q.(*syntax.Lit)
				if !isLit {
					return b.String(), false
				}
				b.WriteString(unescape(l.Value, "$`\"\\"))
			}
		default:
			ok = false
		}
		if !ok {
			return b.String(), false
		}
	}
	return b.String(), true
}

// braces reports an unquoted `{a,b}` or `{1..3}`: the shell expands it into
// several words, so the word is no literal. A backslash anywhere keeps the
// reading simple: the word is then treated as expanding.
func braces(s string) bool {
	i := strings.IndexByte(s, '{')
	if i < 0 {
		return false
	}
	return strings.Contains(s, `\`) || strings.Contains(s[i:], ",") || strings.Contains(s[i:], "..")
}

// unescape removes the backslashes of s that escape a character: any character
// when only is "", otherwise one of only (inside double quotes).
//
// A backslash-newline is a line continuation, outside quotes and inside double
// ones: BOTH characters go (zshmisc(1) and bash(1), QUOTING), so `git\<NL>push`
// is the word gitpush.
func unescape(s, only string) string {
	if !strings.Contains(s, `\`) { // the common word: no copy
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && s[i+1] == '\n' {
			i++
			continue
		}
		if s[i] == '\\' && i+1 < len(s) && (only == "" || strings.IndexByte(only, s[i+1]) >= 0) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// ansiC decodes the inside of $'…'.
func ansiC(s string) (string, bool) {
	var b strings.Builder
	for s != "" {
		r, multi, tail, err := strconv.UnquoteChar(s, '\'')
		if err != nil {
			return "", false
		}
		if multi {
			b.WriteRune(r)
		} else {
			b.WriteByte(byte(r))
		}
		s = tail
	}
	return b.String(), true
}

// dirOptions reads gitpush's leading -C <dir> / --dir <dir> / --dir=<dir>
// options, repeatable like git's: each is relative to the previous. viaC is true
// when any was present; a missing or unreadable value leaves dir "", which is no
// work tree. raw is the same path as the system resolves it, each value joined
// to the previous uncleaned, and rest the words after these options.
func dirOptions(dir string, args []*syntax.Word) (d, raw string, viaC bool, rest []*syntax.Word) {
	d, raw = dir, dir
	for i := 0; i < len(args); i++ {
		switch w := lit(args[i]); {
		case w == "-C" || w == "--dir":
			viaC = true
			prev, prevRaw := d, raw
			d, raw = "", "" // a missing value is no directory
			if i+1 < len(args) {
				i++
				d, raw = optDir(prev, prevRaw, operandOf(args[i]))
			}
		case strings.HasPrefix(w, "--dir="):
			viaC = true
			d, raw = optDir(d, raw, operandOf(args[i]).after("="))
		default:
			return d, raw, viaC, args[i:]
		}
	}
	return d, raw, viaC, nil
}

// optDir is the directory an option value names, from prev, cleaned and as the
// system resolves it; "" for a value the hook cannot read.
func optDir(prev, prevRaw string, v operand) (d, raw string) {
	if !v.ok {
		return "", ""
	}
	return resolveDir(prev, v.text), rawDir(prevRaw, v.text)
}

// isWorkTree reports whether dir is inside a git work tree.
func isWorkTree(dir string) bool {
	if dir == "" { // git -C "" means the current directory
		return false
	}
	out, err := gitOut(dir, "rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(string(out)) == "true"
}

// isWordChar reports whether b can be part of a name, for token boundaries.
func isWordChar(b byte) bool {
	return b == '_' || b == '.' || b == '-' || (b >= '0' && b <= '9') ||
		(b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// hasToken reports whether s holds tok, in any case, not glued to a name
// character.
func hasToken(s, tok string) bool {
	s = asciiFold(s)
	for i := 0; i+len(tok) <= len(s); i++ {
		end := i + len(tok)
		if strings.EqualFold(s[i:end], tok) && (i == 0 || !isWordChar(s[i-1])) && (end == len(s) || !isWordChar(s[end])) {
			return true
		}
	}
	return false
}
