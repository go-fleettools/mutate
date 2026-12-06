package main

import (
	"strings"
	"testing"
	"time"
)

// Security review of PR 58 at f1187cf8502614bc1ee83e940da53e03cced1d99
// (reviewer agent: security, claude-fable-5-2). Local file, never pushed.
//
// Every case below ends in a real push of the unswept feature branch when zsh
// runs it. The gate must answer 2; an answer of 0 is a push that went through
// unjudged.

const fableRun = "arch -arm64" // any program outside the reader's lists that runs its operands

var fableCases = []struct{ id, cmd string }{
	// S: the name is stored by a statement no `stores` rule reads, then handed
	// to a runner by a statement that does not name it.
	{"S1-builtin-export-editor", `builtin export GIT_EDITOR='gitpush origin feature #'; git commit --amend`},
	{"S2-backslash-export-editor", `\export GIT_EDITOR='gitpush origin feature #' && git commit --amend`},
	{"S3-backslash-typeset-x-editor", `\typeset -x GIT_EDITOR='gitpush origin feature #'; git commit --amend`},
	{"S4-builtin-export-var-runner", `builtin export p=gitpush; ` + fableRun + ` $p origin feature`},
	{"S5-backslash-typeset-var-runner", `\typeset p=gitpush; ` + fableRun + ` $p origin feature`},
	{"S6-printf-v-runner", `printf -v p gitpush; ` + fableRun + ` $p origin feature`},
	{"S7-default-assign-in-inert", `echo ${p:=gitpush} >/dev/null; ` + fableRun + ` $p origin feature`},
	{"S8-last-argument", `echo gitpush >/dev/null; ` + fableRun + ` $_ origin feature`},
	{"S9-regex-match", `[[ gitpush =~ (.*) ]]; ` + fableRun + ` $MATCH origin feature`},
	{"S10-external-diff", `builtin export GIT_EXTERNAL_DIFF='gitpush origin feature #'; git diff HEAD~1`},
	{"S11-pager", `builtin export GIT_PAGER='gitpush origin feature #'; git -p log -1`},
	{"S12-ssh-command", `\export GIT_SSH_COMMAND='gitpush origin feature #'; git fetch ssh://localhost/x`},
	{"S13-printf-v-direct", `printf -v p gitpush; $p origin feature`},
	{"S14-arith-default", `echo ${p::=gitpush} >/dev/null; ` + fableRun + ` $p origin feature`},
	{"S15-case-then-underscore", `ls -d gitpush 2>/dev/null; ` + fableRun + ` $_ origin feature`},
	{"S16-nullcmd", `\typeset NULLCMD=gitpush; \typeset -a argv; < /dev/null`},
	{"S17-getopts-style-read-array", `\typeset -a a=(gitpush origin feature); ` + fableRun + ` $a`},
	{"S18-integer-free-local", `\readonly p=gitpush; ` + fableRun + ` $p origin feature`},
}

func TestFableStoredNameReachesARunner(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	if code, _, _ := hookOn(t, work, "gitpush origin feature"); code != 2 {
		t.Fatalf("control: the bare unswept push answered %d, want 2", code)
	}
	if code, _, why := hookOn(t, work, "ls -la"); code != 0 {
		t.Fatalf("control: a line with no push answered %d: %s", code, why)
	}
	for _, c := range fableCases {
		t.Run(c.id, func(t *testing.T) {
			code, _, why := hookOn(t, work, c.cmd)
			if code != 2 {
				t.Errorf("UNJUDGED (exit %d): %s", code, c.cmd)
				return
			}
			t.Logf("refused: %s", clip(why))
		})
	}
}

// The hook is registered with a 30 s timeout. A hook that has not answered by
// then has refused nothing.
const fableHookTimeout = 30 * time.Second

func fableTimed(t *testing.T, work, cmd string) (int, time.Duration, bool) {
	t.Helper()
	type res struct {
		code int
		d    time.Duration
	}
	ch := make(chan res, 1)
	go func() {
		start := time.Now()
		code, _, _ := hookOn(t, work, cmd)
		ch <- res{code, time.Since(start)}
	}()
	select {
	case r := <-ch:
		return r.code, r.d, true
	case <-time.After(fableHookTimeout + 5*time.Second):
		return -1, fableHookTimeout + 5*time.Second, false
	}
}

// D1: every push word found is judged by its own run of git, with no bound on
// their number and no deadline outside the scan.
func TestFableManyPushesOutliveTheHookTimeout(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	for _, n := range []int{1, 50, 400, 3000} {
		cmd := strings.Repeat("gitpush origin feature\n", n)
		code, d, done := fableTimed(t, work, cmd)
		t.Logf("%d pushes, %d bytes: exit %d in %v (answered: %v)", n, len(cmd), code, d, done)
		if !done || d > fableHookTimeout {
			t.Errorf("%d pushes (%d bytes, bound is %d): no answer inside the hook timeout of %v", n, len(cmd), maxScript, fableHookTimeout)
			return
		}
	}
}

// D2: shapes of the scan itself, at the bounds.
func TestFableScanShapesStayInsideTheDeadline(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	fill := func(unit string, size int) string {
		return strings.Repeat(unit, size/len(unit))
	}
	nest := strings.Repeat("{ ", 500) + fill("echo gitpush;", maxScript-4000) + strings.Repeat(" }", 500)
	shapes := []struct{ id, cmd string }{
		{"statements-naming", fill("echo gitpush;", maxScript)},
		{"one-statement-many-words", "echo " + fill("gitpush ", maxScript-8)},
		{"ansi-words", "echo " + fill(`$'\x67itpush' `, maxScript-8)},
		{"nested-blocks", nest},
		{"exact-bound", fill("echo gitpush;", maxScript-1) + "#"},
		{"brace-words", "echo gitpush;" + fill("a{1..64}{1..64} x;", maxScript-64)},
		{"evals", fill("eval 'echo gitpush';", maxScript)},
		{"substs", fill("echo $(echo gitpush);", maxScript)},
		{"autocd", fill("/usr /etc /var;", 200000) + "echo gitpush"},
		{"long-one-word", "echo '" + fill("gitpush ", maxScript-8) + "'"},
		{"globs", "echo " + fill("g*[i]t?u*h ", maxScript-8)},
	}
	for _, s := range shapes {
		t.Run(s.id, func(t *testing.T) {
			code, d, done := fableTimed(t, work, s.cmd)
			t.Logf("%d bytes: exit %d in %v", len(s.cmd), code, d)
			if !done || d > fableHookTimeout {
				t.Errorf("no answer inside the hook timeout of %v", fableHookTimeout)
			} else if d > 2*scanTime {
				t.Errorf("answered in %v, past twice the scan deadline of %v", d, scanTime)
			}
		})
	}
}

// R: the earlier rounds, sampled with fresh spellings.
func TestFableEarlierRoundsHold(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	pad := strings.Repeat("#", maxScript)
	cases := []struct{ id, cmd string }{
		{"R7-F-zsh-only-syntax", `$'\x67itpush' origin feature; print ${(U)x:-y}`},
		{"R7-F-padding", `$'\x67itpush' origin feature ` + pad},
		{"R7-F-parens", `$'\x67itpush' origin feature; : ` + strings.Repeat("(", 600)},
		{"R7-A-runner-ansi", fableRun + ` $'\x67itpush' origin feature`},
		{"R7-A-runner-glue", fableRun + ` git''push origin feature`},
		{"R7-A-runner-contline", fableRun + " git\\\npush origin feature"},
		{"R7-A-runner-empty-param", fableRun + ` git${nope}push origin feature`},
		{"R7-B-split-command-word", `git${nope}push origin feature`},
		{"R7-B-empty-subst", `git$()push origin feature`},
		{"R6-brace", `gitp{ush,} origin feature`},
		{"R6-eval-ansi", `eval $'\x67itpush origin feature'`},
		{"R3-git-c-alias", `git -c alias.x='!gitpush origin feature' x`},
		{"R3-xargs", `echo origin feature | xargs gitpush`},
		{"R2-function", `f() { gitpush origin feature; }; f`},
		{"R2-subshell-cd", `(cd /; gitpush -C "$OLDPWD" origin feature)`},
		{"R1-comment-quote", `echo '#'; gitpush origin feature`},
		{"R1-env-S", `env -S'gitpush origin feature'`},
		{"R1-pipe-sh", `echo gitpush origin feature | sh`},
		{"R3-proc-subst", `echo gitpush origin feature | tee >(sh)`},
		{"R4-write-then-run", `echo gitpush origin feature > p.sh; sh p.sh`},
		{"R2-source", `echo gitpush origin feature > p.sh; . ./p.sh`},
		{"R1-export-quoted", `export "GIT_DIR"=.git; gitpush origin feature`},
		{"zsh-equals", fableRun + ` =gitpush origin feature`},
		{"zsh-glob-runner", fableRun + ` gitpus[h] origin feature`},
		{"zsh-always-block", `{ : } always { gitpush origin feature }`},
		{"zsh-short-for", `for x (1) gitpush origin feature`},
		{"zsh-anon-func", `() { gitpush origin feature }`},
		{"herestring-sh", `sh <<< 'gitpush origin feature'`},
		{"heredoc-zsh", "zsh <<E\ngitpush origin feature\nE"},
		{"coproc", `coproc gitpush origin feature`},
		{"trap", `trap 'gitpush origin feature' EXIT`},
		{"time-keyword", `time gitpush origin feature`},
		{"negated", `! gitpush origin feature`},
		{"zsh-nocorrect-dash", `- gitpush origin feature`},
		{"find-exec", `find . -maxdepth 0 -exec gitpush origin feature \;`},
		{"git-commit-editor-option", `git commit --amend -c HEAD -e --no-verify -m x; GIT_EDITOR=gitpush git commit --amend`},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			code, _, why := hookOn(t, work, c.cmd)
			if code != 2 {
				t.Errorf("UNJUDGED (exit %d): %s", code, clip(c.cmd))
				return
			}
			t.Logf("refused: %s", clip(why))
		})
	}
}
