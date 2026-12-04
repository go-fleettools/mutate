package main

// # WRAPPERS, AND THE PUSH THE HOOK CANNOT READ
//
// pushesIn recognises a push by the first word of a segment. `brief -n 40 --
// gitpush origin x` begins with `brief`, so v0.21.3 saw no push and judged
// NOTHING (found by a reviewer of #53). Two layers close it:
//
//  1. unwrap strips a known set of wrappers (brief, env, timeout, nice, nohup,
//     command, exec, time, stdbuf) to reach the real argv.
//  2. unreadPushes covers the rest, FAIL CLOSED: a segment whose real command is
//     not gitpush, and not one known never to run its arguments, but which
//     carries the token `gitpush` or `git push` anywhere in its text (inside
//     `sh -c "…"`, `xargs gitpush`, `eval`, a script path…) is REFUSED.
//
// ⚠ A TOKEN is `gitpush` or `git push` not glued to a name character
// ([A-Za-z0-9_.-]), so `gitpush.md`, `gitpush-notes` and `TestGitpush` are not
// one, while `/x/gitpush`, `"gitpush` and `;gitpush` are. A false red costs one
// rewrite of the command; a false green is an unjudged push.

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

// refuseUnreadPush says why a command is refused and shows it.
func refuseUnreadPush(stderr io.Writer, segs []string) {
	fmt.Fprintln(stderr, "⛔ mutsweep gate: this command holds a push the hook cannot read — refused, because")
	fmt.Fprintln(stderr, "what it cannot read it cannot judge (NOT JUDGED is not a pass).")
	fmt.Fprintln(stderr)
	for _, s := range segs {
		fmt.Fprintln(stderr, "  a push the hook cannot read  "+s)
	}
	fmt.Fprintln(stderr)
	fmt.Fprintln(stderr, "Write the push as a command of its own: `gitpush <args>`, optionally behind")
	fmt.Fprintln(stderr, "brief/env/timeout/nice/nohup/command/exec/time/stdbuf, not inside sh -c, eval or xargs.")
}

// inert are the commands that never run their arguments as a command, so a
// word `gitpush` after them is text. `git` is here because plain `git push` is
// guard-bash's to refuse, and `git commit -m "… gitpush …"` is a message.
var inert = map[string]bool{
	"echo": true, "printf": true, "cat": true, "grep": true, "egrep": true, "rg": true,
	"ls": true, "head": true, "tail": true, "wc": true, "git": true, "go": true,
	"man": true, "which": true, "type": true, "less": true, "stat": true,
	"file": true, "diff": true, "cd": true,
}

// wrappers map a wrapper to the function returning the words after its own
// options: its command. nil means the command cannot be read.
var wrappers = map[string]func([]string) []string{
	"brief": func(f []string) []string {
		for i, w := range f {
			if w == "--" {
				return f[i+1:]
			}
		}
		return nil
	},
	"env": func(f []string) []string {
		f = skipFlags(f, "-u", "-C", "-S")
		for len(f) > 0 && isAssignment(f[0]) {
			f = skipFlags(f[1:], "-u", "-C", "-S")
		}
		return f
	},
	"timeout": func(f []string) []string {
		f = skipFlags(f, "-s", "-k")
		return f[min(1, len(f)):] // the duration
	},
	"nice":   func(f []string) []string { return skipFlags(f, "-n") },
	"nohup":  func(f []string) []string { return skipFlags(f) },
	"time":   func(f []string) []string { return skipFlags(f) },
	"exec":   func(f []string) []string { return skipFlags(f, "-a") },
	"stdbuf": func(f []string) []string { return skipFlags(f, "-i", "-o", "-e") },
	"command": func(f []string) []string {
		if len(f) > 0 && (f[0] == "-v" || f[0] == "-V") {
			return []string{"echo"} // `command -v x` looks x up and runs nothing
		}
		return skipFlags(f)
	},
}

// skipFlags drops the leading option words, and the value after each option
// named in valued. A lone `--` ends the options.
func skipFlags(f []string, valued ...string) []string {
	for len(f) > 0 && strings.HasPrefix(f[0], "-") && f[0] != "-" {
		if f[0] == "--" {
			return f[1:]
		}
		n := 1
		for _, v := range valued {
			if f[0] == v {
				n = 2
			}
		}
		f = f[min(n, len(f)):]
	}
	return f
}

// unwrap returns the real argv of a segment's words: leading assignments and
// known wrappers removed. skip is true when MUTSWEEP_SKIP=1 was among the words
// removed (the shell would set it for the command either way).
//
// envs are the GIT_*, HOME= and XDG_CONFIG_HOME= assignments among those words.
func unwrap(f []string) (argv []string, skip bool, envs []string) {
	orig := f
	for len(f) > 0 {
		if isAssignment(f[0]) {
			f = f[1:]
			continue
		}
		w, ok := wrappers[filepath.Base(f[0])]
		if !ok {
			break
		}
		f = w(f[1:]) // always a suffix of its input, so the loop ends
	}
	removed := orig[:len(orig)-len(f)]
	for _, w := range removed {
		if w == skipEnv+"=1" {
			skip = true
		}
	}
	return f, skip, gitAssignments(removed)
}

// gitAssignments are the words that set a variable git reads from the
// environment (GIT_*, HOME=, XDG_CONFIG_HOME=): config, hooks, remotes and
// credentials can all be redirected by them, and the gate reads none of that.
func gitAssignments(words []string) []string {
	var out []string
	for _, w := range words {
		if isAssignment(w) && (strings.HasPrefix(w, "GIT_") || strings.HasPrefix(w, "HOME=") || strings.HasPrefix(w, "XDG_CONFIG_HOME=")) {
			out = append(out, w)
		}
	}
	return out
}

// isExporter reports whether a command puts variables in the environment of the
// commands after it: `export A=1`, `declare -x A=1`, `typeset -x`, `readonly`.
func isExporter(w string) bool {
	return w == "export" || w == "declare" || w == "typeset" || w == "readonly"
}

// splitOutsideQuotes cuts at the control operators that are not inside '…' or
// "…". ok is false when a quote is left open (an apostrophe in a word, say):
// the text is then not readable as quoted, and the caller falls back to the
// naive cut, which over-splits and so never hides a push.
func splitOutsideQuotes(command string) ([]string, bool) {
	var segs []string
	var quote byte
	start := 0
	for i := 0; i < len(command); i++ {
		c := command[i]
		switch {
		case quote != 0:
			if c == '\\' && quote == '"' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '\\':
			i++
		case c == '\'' || c == '"':
			quote = c
		case c == ';' || c == '|' || c == '&' && i+1 < len(command) && command[i+1] == '&' || c == '\n':
			segs = append(segs, command[start:i])
			if c == '&' || (c == '|' && i+1 < len(command) && command[i+1] == '|') {
				i++
			}
			start = i + 1
		}
	}
	return append(segs, command[start:]), quote == 0
}

// dirOptions reads gitpush's leading -C <dir> / --dir <dir> / --dir=<dir>
// options, repeatable like git's: each is relative to the previous. viaC is true
// when any was present; a missing value leaves dir "", which is no work tree.
func dirOptions(dir string, args []string) (d string, viaC bool) {
	d = dir
	for i := 0; i < len(args); i++ {
		switch w := args[i]; {
		case w == "-C" || w == "--dir":
			viaC = true
			prev := d
			d = "" // a missing value is no directory
			if i+1 < len(args) {
				i++
				d = resolveDir(prev, args[i])
			}
		case strings.HasPrefix(w, "--dir="):
			viaC = true
			d = resolveDir(d, strings.TrimPrefix(w, "--dir="))
		default:
			return d, viaC
		}
	}
	return d, viaC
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

// hasToken reports whether s holds tok not glued to a name character.
func hasToken(s, tok string) bool {
	for i := 0; i+len(tok) <= len(s); i++ {
		end := i + len(tok)
		if s[i:end] == tok && (i == 0 || !isWordChar(s[i-1])) && (end == len(s) || !isWordChar(s[end])) {
			return true
		}
	}
	return false
}

// unreadPushes returns the segments of a command that carry a push the hook
// cannot read as an argv: refused, never allowed in silence.
func unreadPushes(command string) []string {
	var out []string
	for _, seg := range splitSegments(command) {
		argv, _, _ := unwrap(strings.Fields(seg))
		if len(argv) > 0 && (filepath.Base(argv[0]) == "gitpush" || inert[filepath.Base(argv[0])]) {
			continue
		}
		if hasToken(seg, "gitpush") || hasToken(seg, "git push") {
			out = append(out, strings.TrimSpace(seg))
		}
	}
	return out
}
