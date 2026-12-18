package main

import (
	"path/filepath"
	"strconv"
	"strings"
)

// This file is the hook's READING of a Bash command line: which `gitpush` it
// runs, where, and after what. It is not a shell, and it is built to fail CLOSED:
// a command it cannot follow that names gitpush is refused (push.unread), never
// allowed. 2026-12-13: `brief -n 20 -- gitpush …`, a form guard-bash itself
// recommends, was read as a command named `brief`, and went out unjudged.
//
// Reference: the Bash manual, Shell Commands (simple commands, pipelines, lists,
// compound commands) and Quoting. The reading handles: quoting (' " \ and line
// continuation), the list and pipeline operators (; & && || | |& and newlines),
// grouping ( ) { }, command and process substitution ($( ) ` ` <( ) >( )),
// `sh|bash|zsh -c STRING` and `eval`, the compound-command keywords, and the
// programs that only run another one.

// maxReadDepth bounds the recursion of nested substitutions and `-c` strings.
// Past it the command is unread: a bound on untrusted input, and a refusal.
const maxReadDepth = 12

// segment is one simple command, cut at the control operators.
type segment struct {
	words []string // after quote removal
	subs  []string // commands run inside it: $( ), backticks, <( ), >( )
	bad   bool     // an unterminated quote or substitution
}

type reader struct {
	dir   string
	moved string
	out   []push
}

// splitShell cuts a command line into segments of words. Quotes group and are
// removed; a control operator outside quotes ends a segment; text inside a
// substitution is not a word of this segment but a command of its own (subs).
func splitShell(s string) []segment {
	var segs []segment
	var cur segment
	var w strings.Builder
	inWord := false
	flushWord := func() {
		if inWord {
			cur.words = append(cur.words, w.String())
			w.Reset()
			inWord = false
		}
	}
	flushSeg := func() {
		flushWord()
		if len(cur.words) > 0 || len(cur.subs) > 0 || cur.bad {
			segs = append(segs, cur)
		}
		cur = segment{}
	}
	// sub records the command inside a substitution whose body starts at from,
	// and returns where the text goes on, or -1 when it never closes.
	sub := func(from, end int) int {
		if end < 0 {
			cur.bad = true
			return len(s)
		}
		cur.subs = append(cur.subs, s[from:end])
		w.WriteString("$()")
		inWord = true
		return end + 1
	}
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '\\':
			if i+1 < len(s) && s[i+1] != '\n' {
				w.WriteByte(s[i+1])
				inWord = true
			}
			i += 2
		case c == '\'':
			j := strings.IndexByte(s[i+1:], '\'')
			if j < 0 {
				cur.bad = true
				i = len(s)
				continue
			}
			w.WriteString(s[i+1 : i+1+j])
			inWord = true
			i += j + 2
		case c == '"':
			inWord = true
			i++
			closed := false
			for i < len(s) {
				d := s[i]
				switch {
				case d == '"':
					closed = true
				case d == '\\' && i+1 < len(s):
					if s[i+1] != '\n' {
						w.WriteByte(s[i+1])
					}
					i += 2
					continue
				case d == '$' && i+1 < len(s) && s[i+1] == '(':
					i = sub(i+2, matchParen(s, i+2))
					continue
				case d == '`':
					i = sub(i+1, indexBacktick(s, i+1))
					continue
				default:
					w.WriteByte(d)
					i++
					continue
				}
				i++
				break
			}
			if !closed {
				cur.bad = true
			}
		case c == '$' && i+1 < len(s) && s[i+1] == '(':
			i = sub(i+2, matchParen(s, i+2))
		case c == '`':
			i = sub(i+1, indexBacktick(s, i+1))
		case (c == '<' || c == '>') && i+1 < len(s) && s[i+1] == '(':
			i = sub(i+2, matchParen(s, i+2))
		case c == '(' || c == ')' || c == ';' || c == '|' || c == '\n':
			flushSeg()
			i++
		case c == '&':
			// `>&2`, `2>&1` and `&>f` are redirections, not a background operator.
			if (i > 0 && (s[i-1] == '>' || s[i-1] == '<')) || (i+1 < len(s) && s[i+1] == '>') {
				w.WriteByte(c)
				inWord = true
			} else {
				flushSeg()
			}
			i++
		case c == '#' && !inWord:
			for i < len(s) && s[i] != '\n' {
				i++
			}
		case c == ' ' || c == '\t' || c == '\r':
			flushWord()
			i++
		default:
			w.WriteByte(c)
			inWord = true
			i++
		}
	}
	flushSeg()
	return segs
}

// matchParen returns the index of the `)` that closes a substitution whose body
// starts at i, or -1.
func matchParen(s string, i int) int {
	depth := 1
	for ; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '\'':
			j := strings.IndexByte(s[i+1:], '\'')
			if j < 0 {
				return -1
			}
			i += j + 1
		case '"':
			for i++; i < len(s) && s[i] != '"'; i++ {
				if s[i] == '\\' {
					i++
				}
			}
		case '(':
			depth++
		case ')':
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return -1
}

// indexBacktick returns the index of the backtick that closes one opened before
// i, or -1.
func indexBacktick(s string, i int) int {
	for ; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '`':
			return i
		}
	}
	return -1
}

// read walks a command in order, so a `cd` or a HEAD-moving git command earlier
// on the line is known when a later push is reached. skip is the waiver of an
// enclosing command (`MUTSWEEP_SKIP=1 bash -c '…'`).
func (r *reader) read(command string, depth int, skip bool) {
	if depth > maxReadDepth {
		r.unread("nested deeper than "+strconv.Itoa(maxReadDepth), skip)
		return
	}
	for _, seg := range splitShell(command) {
		for _, sub := range seg.subs {
			saved := r.dir // a substitution runs in a subshell: its cd is not ours
			r.read(sub, depth+1, skip)
			r.dir = saved
		}
		if seg.bad {
			if strings.Contains(command, "gitpush") {
				r.unread("an unterminated quote or substitution", skip)
			}
			continue
		}
		r.segment(seg.words, depth, skip)
	}
}

func (r *reader) unread(why string, skip bool) {
	r.out = append(r.out, push{dir: r.dir, skip: skip, unread: why})
}

func (r *reader) segment(words []string, depth int, skip bool) {
	f, waiver, script := unwrap(words)
	skip = skip || waiver
	if script != nil {
		saved := r.dir
		r.read(*script, depth+1, skip)
		r.dir = saved
		return
	}
	if len(f) == 0 {
		return
	}
	switch {
	case f[0] == "cd" && len(f) > 1:
		r.dir = resolveDir(r.dir, f[1])
	case filepath.Base(f[0]) == "gitpush":
		r.out = append(r.out, push{dir: r.dir, skip: skip, moved: r.moved})
	default:
		if m := headMover(f); m != "" && r.moved == "" {
			r.moved = "git " + m
		}
		if why := unreadable(f); why != "" {
			r.unread(why, skip)
		}
	}
}

// inert are commands that take a program's NAME as text, never run it.
var inert = map[string]bool{
	"echo": true, "printf": true, "grep": true, "egrep": true, "fgrep": true, "rg": true,
	"cat": true, "ls": true, "head": true, "tail": true, "man": true, "which": true,
	"type": true, "whereis": true, "wc": true, "git": true, "go": true, "cd": true,
	"test": true, "[": true, "stat": true, "cp": true, "mv": true, "rm": true,
	"mkdir": true, "chmod": true, "diff": true, "cmp": true, "file": true, "less": true,
	"more": true, "open": true, "ln": true, "readlink": true, "realpath": true,
	"sort": true, "uniq": true, "tee": true, "touch": true, "priorart": true,
}

// unreadable says why a command that is not a plain gitpush may still run one:
// its program is named by a variable, or it is a program this reading does not
// know with gitpush among its words. Empty when nothing suggests a push.
func unreadable(f []string) string {
	base := filepath.Base(f[0])
	if strings.Contains(base, "$") {
		return "the program is named by a variable (" + f[0] + ")"
	}
	if inert[base] {
		return ""
	}
	for _, w := range f[1:] {
		if filepath.Base(w) == "gitpush" {
			return "`" + base + "` runs it, and the gate does not know how"
		}
	}
	return ""
}

// runners are the programs that only run another one, with the options that take
// a value (so the value is not read as the program).
var runners = map[string]map[string]bool{
	"env":        {"-u": true, "-C": true, "-S": true, "--unset": true, "--chdir": true},
	"time":       {"-o": true, "-f": true},
	"nohup":      nil,
	"exec":       {"-a": true},
	"builtin":    nil,
	"setsid":     nil,
	"nice":       {"-n": true, "--adjustment": true},
	"ionice":     {"-c": true, "-n": true, "-p": true},
	"sudo":       {"-u": true, "-g": true, "-h": true, "-p": true, "-C": true, "-D": true, "-R": true, "-T": true, "-U": true},
	"doas":       {"-u": true, "-C": true},
	"xargs":      {"-n": true, "-I": true, "-L": true, "-P": true, "-d": true, "-E": true, "-s": true, "-a": true},
	"stdbuf":     {"-i": true, "-o": true, "-e": true},
	"caffeinate": {"-t": true, "-w": true},
}

// unwrap strips what stands in front of a segment's real command: VAR=value
// words (MUTSWEEP_SKIP=1 among them is the waiver), redirections, the shell's
// grouping and control words, the runners above, `timeout`, `brief … --`, and
// the string of `sh -c` or `eval`, which comes back as script to be read as a
// command of its own.
func unwrap(f []string) (rest []string, skip bool, script *string) {
	for len(f) > 0 {
		w := f[0]
		switch {
		case isAssignment(w):
			if w == skipEnv+"=1" {
				skip = true
			}
			f = f[1:]
		case isRedirect(w):
			f = f[1:]
			if bareRedirect(w) && len(f) > 0 {
				f = f[1:] // the target is the next word
			}
		case shellOpener(w):
			f = f[1:]
		case w == "command":
			f = f[1:]
			for len(f) > 0 && strings.HasPrefix(f[0], "-") {
				if strings.ContainsAny(f[0], "vV") {
					return nil, skip, nil // `command -v gitpush` looks a program up
				}
				f = f[1:]
			}
		case w == "timeout":
			f = skipFlagged(f[1:], map[string]bool{"-k": true, "-s": true, "--kill-after": true, "--signal": true})
			if len(f) > 0 {
				f = f[1:] // the duration
			}
		case w == "brief":
			// brief's own words end at `--`; with none there is nothing it runs.
			i := 1
			for i < len(f) && f[i] != "--" {
				i++
			}
			if i >= len(f) {
				return nil, skip, nil
			}
			f = f[i+1:]
		case w == "eval":
			s := strings.Join(f[1:], " ")
			return nil, skip, &s
		case isShell(w):
			return nil, skip, shellScript(f)
		default:
			if flags, ok := runners[w]; ok {
				f = skipFlagged(f[1:], flags)
				continue
			}
			return f, skip, nil
		}
	}
	return f, skip, nil
}

// shellScript is the string of `sh -c STRING`, nil for a shell that reads a
// script file (nothing on the command line shows what it runs). Options may be
// clustered (`-lc`) and `-o name` takes a value.
func shellScript(f []string) *string {
	for i := 1; i < len(f) && (strings.HasPrefix(f[i], "-") || strings.HasPrefix(f[i], "+")); i++ {
		flag := f[i]
		switch {
		case flag == "-o" || flag == "+o" || flag == "-O" || flag == "+O":
			i++
		case flag[0] == '-' && !strings.HasPrefix(flag, "--") && strings.Contains(flag, "c"):
			if i+1 < len(f) {
				return &f[i+1]
			}
			return nil
		}
	}
	return nil
}

func isShell(w string) bool {
	switch filepath.Base(w) {
	case "sh", "bash", "zsh", "dash", "ksh", "ash":
		return true
	}
	return false
}

// isRedirect reports a redirection word: `>f`, `2>&1`, `>>log`, `<in`, `&>f`.
func isRedirect(w string) bool {
	w = strings.TrimLeft(w, "0123456789")
	return strings.HasPrefix(w, ">") || strings.HasPrefix(w, "<") || strings.HasPrefix(w, "&>")
}

// bareRedirect reports a redirection operator with no target glued to it.
func bareRedirect(w string) bool {
	w = strings.TrimLeft(w, "0123456789")
	return strings.Trim(w, "<>&|") == ""
}

// shellOpener says a word only groups or sequences commands: it is never the
// command, and the word after it is.
func shellOpener(w string) bool {
	switch w {
	case "{", "}", "!", "then", "do", "else", "elif", "if", "while", "until", "fi", "done", "esac":
		return true
	}
	return false
}

// skipFlagged drops leading flags from f; a flag named in withValue takes the
// next word as its value.
func skipFlagged(f []string, withValue map[string]bool) []string {
	for len(f) > 0 && strings.HasPrefix(f[0], "-") {
		if withValue[f[0]] && len(f) > 1 {
			f = f[1:]
		}
		f = f[1:]
	}
	return f
}
