package main

// # THE PUSH GATE
//
//	mutsweep -hook      (a Claude Code PreToolUse hook on Bash)
//
// reads the hook payload, and when the command pushes with `gitpush`, refuses
// the push if it SENDS a non-test Go file holding refusals that no recorded
// sweep has covered at exactly those bytes -- or that a sweep left SURVIVED or
// HUNG. Everything else is allowed without a word, and cheaply: the hook runs
// before every Bash call, and a command that does not push costs one JSON decode
// and a scan of its text.
//
// ⛔ WHY A HOOK AND NOT ANOTHER NOTE. This tool was a gate that nothing called.
// The lesson it exists for (a-break-check-that-did-not-break) recorded its
// SEVENTH occurrence on 2026-11-19 with mutsweep already installed and already
// named as the lesson's gate: two sessions hand-mutated, wrote "break-checked",
// and never ran it. A tool one has to remember to run is a note with a binary
// attached. The user chose this refusal on 2026-11-19 over "warn only" and over
// "do nothing" -- and "warn only" is what cmd/guards did, whose README said "an
// analysis tool, not a gate: nothing fails when it is not run".
//
// # WHAT IT JUDGES, AND WHAT IT DOES NOT
//
// It judges the files changed between HEAD and its merge base with the remote's
// default branch, at the bytes COMMITTED at HEAD -- what the push sends, not the
// working tree, so an uncommitted edit cannot decide whether a commit is
// covered. Test files, testdata/ and vendor/ are not judged. A file the native
// build excludes is not judged either, because a native sweep could not have
// judged it (guards.go's excludedError says why).
//
// Three outcomes per file, and only the first two refuse:
//
//	no record for these bytes   refused: never swept as it is now
//	a record with SURVIVED/HUNG refused: a sweep found refusals nothing holds
//	caught by PANIC only         allowed, and said: for an INDEXING guard
//	                             (deleting it makes the next line index out of
//	                             range) PANIC is the only red any test can
//	                             produce, so refusing it would make the gate
//	                             impassable for correct code -- and a gate that
//	                             must always be waived teaches waiving.
//
// ⚠ It judges what HEAD is, so `gitpush origin other-branch` from a checkout of
// a different branch is judged by the wrong commit. ⚠ It does not see `ghmerge`,
// which merges by number with no tree here to hash; a branch merged that way
// was pushed, and the push is where it was judged. ⚠ For each file it judges it
// also runs the recover() scan (recover.go) on the commit's tree and refuses a
// tree whose tests stop a panic, whatever the record says; a push that changes
// only tests, with no refusal changed in a non-test file, is not judged at all.
// ⚠ A record is keyed by the
// guarded file only (record.go says why): deleting the test that held a guard
// does not invalidate the record.
//
// # WHEN IT CANNOT READ
//
// A payload it cannot parse ALLOWS, and SAYS SO to the user through the hook's
// systemMessage: there is no push it can name to refuse. About twenty-five
// sessions share this machine, and an allowance it does not announce would be the
// gate-that-does-nothing again. "Not judged" is printed every time it happens.
//
// A push it CAN see but cannot find a base for REFUSES, as unread: the remote
// cannot be read, its tip is not in the clone, the clone is shallow, there is no
// history in common, or the line has an option whose effect on the destination
// the gate does not model (freshbase.go). Only the waiver passes that.
//
// # THE WAIVER
//
//	MUTSWEEP_SKIP=1 gitpush ...
//
// allows the push and prints, to the user, which files went out unswept. A
// waiver is made in public or not at all.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// skipEnv is the waiver's variable, as a command prefix.
const skipEnv = "MUTSWEEP_SKIP"

type hookPayload struct {
	ToolName  string `json:"tool_name"`
	ToolInput struct {
		Command string `json:"command"`
	} `json:"tool_input"`
	Cwd string `json:"cwd"`
}

// push is one `gitpush` found in a command, and where it would run.
type push struct {
	dir  string
	skip bool
	// moved names a git command earlier in the same line that moves HEAD
	// (`git commit`, …). The hook runs BEFORE the line, so it would judge the
	// HEAD from before that commit: an empty diff, allowed in silence. #26.
	moved string
	// remote is the remote the line names (`gitpush -u fork x`: fork), empty when
	// it names none. The base of the judgment is read from THAT remote.
	remote string
	// remoteErr is why the line's destination cannot be read the way git reads it
	// (an option the gate does not model): the push is refused as unread.
	remoteErr error
	// unknownDir is set on a floor push whose directory the reader lost (a `cd`
	// it cannot follow): refused, never guessed.
	unknownDir bool
	// floor marks the push the line was judged as because it names gitpush through
	// a form pushesIn does not parse.
	floor bool
}

// headMovers are the git subcommands after which HEAD is not what the hook read.
var headMovers = map[string]bool{
	"commit": true, "merge": true, "cherry-pick": true, "rebase": true, "am": true,
	"revert": true, "reset": true, "checkout": true, "switch": true, "pull": true,
}

// headMover returns the subcommand when the words are a git invocation that
// moves HEAD, skipping git's own leading options (-C dir, -c key=value, --flags).
func headMover(f []string) string {
	if len(f) == 0 || filepath.Base(f[0]) != "git" {
		return ""
	}
	for i := 1; i < len(f); i++ {
		switch {
		case f[i] == "-C" || f[i] == "-c":
			i++ // the option's value
		case strings.HasPrefix(f[i], "-"):
		default:
			if headMovers[f[i]] {
				return f[i]
			}
			return ""
		}
	}
	return ""
}

// pushesIn finds the gitpush invocations in a Bash command line.
//
// The command is split on && || ; | and newlines, and a `cd` earlier in the
// chain moves where later segments run, because `cd <clone> && gitpush ...` is
// how nearly every push on this machine is written. Leading VAR=value words are
// skipped, and MUTSWEEP_SKIP=1 among them is the waiver.
//
// ⚠ This is a reading of the text, not a shell. A push it does not parse (behind
// a wrapper, in a quoted string, re-cased) is caught by the FLOOR, see readLine,
// which judges the segment as a push; what no text matching can reach (${E},
// $(…), variables, globs, aliases, symlinks, scripts, plain `git push`) is
// ALLOWED, and is a stated limit, not a claim.
func pushesIn(command, cwd string) []push {
	out, _ := readLine(command, cwd)
	return out
}

// readLine is pushesIn plus the floor: for every segment that names gitpush more
// often than the push the reader found in it, a floor push, carrying the directory
// and the HEAD-moving command the reader had reached AT THAT SEGMENT (a `cd` and a
// `git commit` earlier in the chain apply to a wrapped push as to a plain one).
// A directory it cannot follow (anything outside modelledForms) is marked
// unknown, and the floor refuses it instead of guessing.
func readLine(command, cwd string) (out, floors []push) {
	dir := cwd
	// known: the directory exists now; lost: the reader cannot follow where the
	// line is (a form outside modelledForms). A plain push is refused when the
	// place is lost; a floor push when it is lost or does not exist yet.
	known := true
	moved := ""
	// A backslash-newline is a line continuation: `git\<nl>push` is `gitpush`.
	command = joinContinuations(command)
	// ⛔ The place is followed only on a line whose every token the reader lexes
	// (see lexable): a comment or a here-document makes it read text the shell
	// never runs, or skip text it does.
	lost := !lexable(command)
	for _, sg := range splitOps(command) {
		seg := sg.text
		f := words(seg)
		named := namesGitpush(seg)
		skip := false
		assigned := false
		gitEnv := false
		for len(f) > 0 && isAssignment(f[0]) {
			assigned = true
			if strings.HasPrefix(strings.ToUpper(f[0]), "GIT_") {
				gitEnv = true
			}
			if f[0] == skipEnv+"=1" {
				skip = true
			}
			f = f[1:]
		}
		read := 0
		isCd := false
		if len(f) > 0 {
			eff, onlyTime := unwrap(f)
			switch {
			case len(eff) > 0 && eff[0] == "cd" && onlyTime:
				isCd = true
				if len(eff) > 1 {
					dir = resolveDir(dir, eff[1])
				}
				// A cd moves the shell only when it runs unconditionally in the
				// current shell: not the right side of `&&` or `||` (it may not
				// run), not in a pipeline, not backgrounded with `&` (subshells).
				if assigned || len(eff) != 2 || !followable(eff[1]) || !runsInThisShell(sg) {
					lost = true
				}
				// A directory that does not exist YET is not a lost one: the
				// push is judged there and git says so.
				if !isDir(dir) {
					known = false
				}
			case filepath.Base(f[0]) == "gitpush":
				read = 1
				remote, rerr := remoteOf(f)
				// A plain push is judged where the reader thinks it is, and the
				// reader may have lost the place (a subshell, pushd, a quoted
				// `cd`, GIT_DIR=…): then it is refused like a floor push, never
				// judged in the directory of the hook.
				out = append(out, push{dir: dir, skip: skip, moved: moved, remote: remote, remoteErr: rerr, unknownDir: lost || gitEnv})
			default:
				if m := headMover(eff); m != "" && moved == "" {
					moved = "git " + m
				}
			}
		}
		// ⛔ A WHITELIST, not a list of forms to refuse: the directory stays known
		// only while every segment of the line is a form the reader models (see
		// modelledForms). Anything else (a subshell, pushd, env, GIT_DIR=…, bash -c,
		// a `cd` to a directory that does not exist yet) loses it for the rest of the
		// line, and a floor push whose directory is lost is refused.
		if !isCd && (assigned || !modelled(seg, f)) {
			lost = true
		}
		if named > read {
			floors = append(floors, push{dir: dir, moved: moved, floor: true, unknownDir: lost || !known || !runsGitpush(f) || selectsDir(f)})
		}
	}
	return out, floors
}

// runsGitpush reports whether the segment's program, once runner wrappers are
// stripped, IS gitpush. A WHITELIST: any other segment that merely mentions
// the word (an argument of git, make, find, xargs, echo, ...) may run it anywhere
// (`git -c alias.p='!cd r && gitpush' p`, `make --dir=r`, `rebase --exec`), so
// its directory is unknown and a floor push there is refused.
func runsGitpush(f []string) bool {
	eff, _ := unwrap(f)
	if len(eff) == 0 {
		return false
	}
	// The empty ANSI-C and locale quotes spell nothing (see modelled).
	first := strings.NewReplacer(`$''`, "", `$""`, "").Replace(eff[0])
	return filepath.Base(wordOf(first)) == "gitpush"
}

// floorDirs names the directories the floor pushes were judged in (the cwd of
// the hook is not one of them after a `cd`), each once, in line order.
func floorDirs(floors []push) string {
	var dirs []string
	for _, f := range floors {
		seen := false
		for _, d := range dirs {
			seen = seen || d == f.dir
		}
		if !seen {
			dirs = append(dirs, f.dir)
		}
	}
	return strings.Join(dirs, ", ")
}

// runsInThisShell reports whether a segment surely runs, in the current shell:
// not after `&&` or `||` (conditional), not next to a pipe (a subshell) and not
// followed by `&` (background).
func runsInThisShell(s segment) bool {
	return s.before != "&&" && s.before != "||" && s.before != "|" && s.after != "|" && s.after != "&"
}

// followable reports whether a `cd` argument is a path the reader can resolve
// from the text: no expansion, substitution, glob or `cd -` in it.
func followable(arg string) bool {
	return arg != "-" && !strings.ContainsAny(arg, "$`*?[{(")
}

// isDir reports whether path is a directory NOW. The hook runs before the line,
// so a `cd` to what an earlier segment creates (`git clone u d && cd d`) names a
// directory that does not exist yet: its place is unknown, not "not a repository".
func isDir(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

// modelledForms is the CLOSED set of forms the reader can follow through a line
// (POSIX Shell Command Language 2.9: a simple command only changes the shell's
// own directory or environment through a special builtin or an assignment, and a
// subshell or compound list scopes them; git(1): GIT_DIR, GIT_WORK_TREE, -C,
// --git-dir and --work-tree choose the repository whatever the directory is):
//
//   - `cd <literal path>` to a directory that exists now, alone on its segment;
//   - a simple command whose FIRST word is in modelledFirst, with no assignment
//     before it, quotes balanced inside the segment, none of $ ` ( ) { }, and no
//     word that selects a directory or repository (-C…, --git-dir…, --work-tree…,
//     --chdir…, --cwd…).
//
// Everything else (pushd, popd, env, eval, exec, source, export, bash -c, a
// subshell, a group, an assignment, an unknown command) makes the directory
// UNKNOWN for the rest of the line, and an unknown directory is refused.
var modelledFirst = map[string]bool{
	"git": true, "go": true, "gofmt": true, "gotest": true, "ls": true, "cat": true,
	"echo": true, "pwd": true, "true": true, "test": true, "grep": true, "make": true,
	"mkdir": true, "brief": true, "time": true, "nice": true, "nohup": true, "timeout": true,
}

// wrappers run the command that follows them: their own words (options, a
// count, `--`) are skipped, and what they run is judged in turn. ⛔ A wrapper
// is TRANSPARENT, never a licence: `brief -- find r -execdir gitpush o x \;`
// and `timeout 60 make --directory=r …` run their programs somewhere the
// reader cannot see, and the program behind the wrapper must be modelled.
var wrappers = map[string]bool{"brief": true, "time": true, "nice": true, "nohup": true, "timeout": true}

// wordOf is the word as the shell spells it once quotes and backslashes go,
// lower-cased (APFS is case-insensitive).
func wordOf(w string) string {
	return strings.NewReplacer(`"`, "", `'`, "", `\`, "").Replace(strings.ToLower(w))
}

// unwrap strips the leading wrappers and their options. onlyTime reports that
// every wrapper was `time`, a shell keyword: the shell itself runs what follows,
// so a `cd` behind it still moves the shell. Behind any other wrapper a `cd` is
// a child process and moves nothing the line can use, which is not modelled.
func unwrap(f []string) (eff []string, onlyTime bool) {
	onlyTime = true
	for len(f) > 0 && wrappers[wordOf(f[0])] {
		if wordOf(f[0]) != "time" {
			onlyTime = false
		}
		isTime := wordOf(f[0]) == "time"
		f = f[1:]
		// ⛔ `time` options are NOT skipped: zsh runs `-p` as a command and
		// `time -- cd C` leaves the shell where it was, so the words after `time`
		// stay in eff and a `-p` or `--` there is an unmodelled first word.
		for len(f) > 0 && !isTime {
			w := f[0]
			if w != "--" && !strings.HasPrefix(w, "-") && (w == "" || w[0] < '0' || w[0] > '9') {
				break
			}
			f = f[1:]
			if w == "--" {
				break
			}
		}
	}
	return f, onlyTime
}

func modelled(seg string, f []string) bool {
	if len(f) == 0 {
		return len(words(seg)) == 0
	}
	// The empty ANSI-C and locale quotes spell nothing: they are not an expansion.
	empty := strings.NewReplacer(`$''`, "", `$""`, "")
	seg = empty.Replace(seg)
	if strings.Count(seg, `'`)%2 != 0 || strings.Count(seg, `"`)%2 != 0 || strings.ContainsAny(seg, "$`(){}") {
		return false
	}
	eff, _ := unwrap(f)
	if len(eff) == 0 {
		return false
	}
	first := wordOf(empty.Replace(eff[0]))
	if (!modelledFirst[first] || wrappers[first]) && filepath.Base(first) != "gitpush" {
		return false
	}
	return true
}

// selectsDir reports whether a word of the segment makes the program run
// somewhere else than the shell's directory (-C…, --git-dir…, --work-tree…,
// --chdir…, --cwd…, --directory…). It concerns THAT segment only: `git -C r
// commit` leaves the shell where it was, so a later plain push is not lost by
// it, but a wrapped push in the same segment is.
func selectsDir(f []string) bool {
	for _, w := range f[1:] {
		for _, sel := range []string{"-C", "--git-dir", "--work-tree", "--chdir", "--cwd", "--directory"} {
			if strings.HasPrefix(w, sel) {
				return true
			}
		}
	}
	return false
}

// namesGitpush counts how many times a command line names gitpush, in any case
// (APFS is case-insensitive: GITPUSH runs it) and with quote and backslash
// characters removed, so `git""push`-style splits are read as the word they spell.
// The empty ANSI-C and locale quotes ($” and $"") go first: they spell nothing.
// It parses no shell grammar: it is a floor under the reader, not a reader.
func namesGitpush(command string) int {
	plain := strings.NewReplacer(`$''`, "", `$""`, "", `"`, "", `'`, "", `\`, "").Replace(strings.ToLower(command))
	return strings.Count(plain, "gitpush")
}

// segment is a simple command of a line with the control operator on each side
// of it ("" at the ends of the line; a newline is spelled ";").
type segment struct {
	text, before, after string
}

// splitSegments cuts a command at its control operators (see splitOps).
func splitSegments(command string) []string {
	var texts []string
	for _, s := range splitOps(command) {
		texts = append(texts, s.text)
	}
	return texts
}

// splitOps cuts a command at its control operators: `;` `|` `|&` `&&` `||` `&`
// and a newline. The two-character operators are one cut, so `||` is not two
// pipes. A `&` that belongs to a redirection (`2>&1`, `>&2`, `&>f`) is not one.
//
// ⛔ An operator inside quotes is text, not an operator: `sh -c 'cd W && gitpush o x'`
// is ONE segment (the old cut made `cd W` and ` gitpush o x'` of it, and the
// second looked like a plain push in the directory the reader still had). A
// quote left open runs to the end of the line, and modelled refuses it.
func splitOps(command string) []segment {
	var segs []segment
	var cur strings.Builder
	var quote byte
	before := ""
	for i := 0; i < len(command); i++ {
		c := command[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			} else if c == '\\' && quote == '"' && i+1 < len(command) {
				cur.WriteByte(c)
				i++
				c = command[i]
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '\\' && i+1 < len(command):
			cur.WriteByte(c)
			i++
			c = command[i]
		case c == ';' || c == '|' || c == '\n' || c == '&':
			prev := byte(' ')
			if s := cur.String(); s != "" {
				prev = s[len(s)-1]
			}
			next := byte(' ')
			if i+1 < len(command) {
				next = command[i+1]
			}
			if c == '&' && (prev == '>' || prev == '<' || next == '>') {
				break // a redirection, not an operator
			}
			op := string(c)
			if c == '\n' {
				op = ";"
			}
			// The two-character operators are one cut: `||` is not two pipes.
			if (c == '|' || c == '&') && next == c {
				op += string(c)
				i++
			} else if c == '|' && next == '&' {
				i++
			}
			segs = append(segs, segment{text: cur.String(), before: before, after: op})
			before = op
			cur.Reset()
			continue
		}
		cur.WriteByte(c)
	}
	return append(segs, segment{text: cur.String(), before: before})
}

// isAssignment reports whether a word is a shell variable assignment prefix.
func isAssignment(w string) bool {
	name, _, ok := strings.Cut(w, "=")
	if !ok || name == "" {
		return false
	}
	for i, c := range name {
		letter := c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		if !letter && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// resolveDir is where `cd arg` leaves a shell that was in dir.
func resolveDir(dir, arg string) string {
	arg = strings.Trim(arg, `"'`)
	if arg == "~" || strings.HasPrefix(arg, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			arg = filepath.Join(home, strings.TrimPrefix(arg, "~"))
		}
	}
	// A leading slash is absolute in the SHELL this command was written for,
	// whatever filepath thinks: on Windows `/b` has no drive and IsAbs says
	// no, so `cd /b` was read as a subdirectory of where the shell already was.
	// Windows CI found it.
	if !filepath.IsAbs(arg) && !strings.HasPrefix(arg, "/") {
		arg = filepath.Join(dir, arg)
	}
	return filepath.Clean(arg)
}

// gitCmd is the one place a git process is built. ⛔ The bytes git reads are the
// repository's, never a replace ref's, and the way it reads paths is ours, never
// the environment's: GIT_LITERAL_PATHSPECS turns `:(literal)f` into a file name,
// and a config injected through GIT_CONFIG_* can swap any behaviour.
func gitCmd(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", append([]string{"--no-replace-objects", "-C", dir}, args...)...)
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if !gitEnvDropped(name) {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	return cmd
}

// gitEnvDropped says whether an environment variable changes what git reads.
func gitEnvDropped(name string) bool {
	switch name {
	case "GIT_LITERAL_PATHSPECS", "GIT_GLOB_PATHSPECS", "GIT_NOGLOB_PATHSPECS", "GIT_ICASE_PATHSPECS",
		"GIT_REPLACE_REF_BASE", "GIT_NO_REPLACE_OBJECTS", "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE",
		"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE", "GIT_COMMON_DIR",
		"GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS":
		return true
	}
	return strings.HasPrefix(name, "GIT_CONFIG_KEY_") || strings.HasPrefix(name, "GIT_CONFIG_VALUE_")
}

// gitOut runs git in dir and returns its standard output UNMODIFIED: the blob
// `git show` prints is hashed, and a trimmed blob is a different file.
//
// It is a variable so a test can make ONE git step fail: the diff that follows a
// merge-base that worked, or a file the diff just listed that HEAD does not
// hold, cannot be arranged in a real repository.
var gitOut = func(dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := gitCmd(ctx, dir, args...)
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	out := &capped{left: maxGitOut, cancel: cancel}
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		if out.over {
			return nil, fmt.Errorf("git %s: output over %d bytes", strings.Join(args, " "), maxGitOut)
		}
		return nil, fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(errBuf.String()))
	}
	return out.buf.Bytes(), nil
}

// maxGitOut bounds what gitOut reads: a blob or diff larger than this is an error
// that refuses, never a truncated answer.
var maxGitOut = 256 << 20

// verdictOf is what the gate concluded about one pushed repository.
type verdictOf struct {
	root      string
	refused   map[string][]string // repo-relative file -> why
	only      map[string][]string // repo-relative file -> the -only targets that clear it
	panics    []string            // allowed, said
	unjudged  []string            // could not read: allowed, said
	generated []string            // generated code: skipped, said
	removed   []removal           // refusals of the base this push deletes, unanswered: refused, whatever the waiver
	allowed   []string            // removals a Refusal-Removed trailer answers, with the reason: said
	broken    []string            // a file the build includes that does not parse at HEAD: refused, whatever the waiver
	failed    []string            // git could not be read for the removal check: refused, unless MUTSWEEP_SKIP=1 says so
	unread    []string            // the branch's ledger of swept refusals cannot be read: refused, whatever the waiver
	unmatched []string            // Refusal-Removed lines that name no removed condition: they answer nothing, said on every path
	stray     []string            // removals whose Refusal-Removed line sits outside the last paragraph: git does not read it, said with the refusal
	scan      *recScan            // the recover() scan of the commit: one listing and one read budget for the push
}

// judgedFiles are the Go files of a `git diff --name-only` that the gate reads:
// not tests, not testdata/ or vendor/.
func judgedFiles(list []byte) []string {
	var out []string
	for _, f := range strings.Split(strings.TrimSpace(string(list)), "\n") {
		if f != "" && !strings.HasSuffix(f, "_test.go") && !underSkippedDir(f) {
			out = append(out, f)
		}
	}
	return out
}

// judge reads what a push from dir would send and decides each file.
func judge(dir, remote string) (verdictOf, error) {
	v := verdictOf{refused: map[string][]string{}, only: map[string][]string{}}
	root, base, err := hookBaseOf(dir, remote)
	v.root = root
	if err != nil {
		return v, err
	}
	list, err := gitOut(v.root, "diff", "--name-only", "--diff-filter=AMR", base, "HEAD", "--", "*.go")
	if err != nil {
		return v, err
	}
	for _, f := range judgedFiles(list) {
		judgeFile(&v, base, f)
	}
	judgeRemoved(&v, base, false)
	return v, nil
}

// baseOf is the repository's root and the merge base of HEAD with the LOCAL
// memory of the remote's default branch (origin/HEAD, origin/main, origin/master).
//
// ⚠ It is NOT what the gate judges a push against: hookBaseOf is (fresh, from the
// remote the push goes to). It is kept for the SWEEP side (noteBranch), which runs
// offline and files, in the branch ledger, the refusals of the lines a sweep asked
// about. A memory older than the remote's true tip only moves the base back, so
// more lines count as the branch's and MORE are filed: a superset of what the gate
// will ask, never fewer. The remaining direction (a local ref AHEAD of the remote,
// which needs the remote rewound) is not covered, and is stated here, not hidden.
func baseOf(dir string) (root, base string, err error) {
	top, err := gitOut(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", "", err
	}
	root = strings.TrimSpace(string(top))
	for _, ref := range []string{"origin/HEAD", "origin/main", "origin/master"} {
		if out, err := gitOut(root, "merge-base", "HEAD", ref); err == nil {
			return root, strings.TrimSpace(string(out)), nil
		}
	}
	return root, "", fmt.Errorf("no origin/HEAD, origin/main or origin/master in %s to compare HEAD with", root)
}

// judgeRemovals is the removal check alone, for a push that comes after a commit
// of the same command: the commit it sends does not exist yet, so the HEAD side is
// the working tree (what `git commit -a` would take). The trailers are the ones of
// base..HEAD, so a trailer written by that same command's commit is not seen: the
// remedy is to commit first and push as a command of its own.
func judgeRemovals(dir, remote string) (verdictOf, error) {
	v := verdictOf{}
	root, base, err := hookBaseOf(dir, remote)
	v.root = root
	if err != nil {
		return v, err
	}
	judgeRemoved(&v, base, true)
	return v, nil
}

// changedLines is the set of HEAD-side lines of f that the push adds or
// rewrites against base: the new side of each hunk of a zero-context diff.
//
// ⚠ A guard is judged where its condition STARTS (guard.line). A change inside
// the body of an if, leaving its condition alone, does not make that guard
// "changed": what the record vouches for is the refusal, and its deletion is
// the condition, so the condition's line is the one that has to be in the diff.
func changedLines(root, base, f string) (map[int]bool, error) {
	hs, err := hunksOf(root, base, f)
	if err != nil {
		return nil, err
	}
	lines := map[int]bool{}
	for _, h := range hs {
		for i := h.start; i < h.start+h.count; i++ {
			lines[i] = true
		}
	}
	return lines, nil
}

// newSide reads "+c,d" (or "+c", meaning one line) from a hunk header
// "@@ -a,b +c,d @@ …". d is 0 for a pure deletion, which changes no HEAD line.
func newSide(header string) (start, count int, err error) {
	fields := strings.Fields(header)
	if len(fields) < 3 || !strings.HasPrefix(fields[2], "+") {
		return 0, 0, fmt.Errorf("not a hunk header: %q", header)
	}
	spec := strings.TrimPrefix(fields[2], "+")
	count = 1
	if c, n, ok := strings.Cut(spec, ","); ok {
		spec = c
		if count, err = strconv.Atoi(n); err != nil {
			return 0, 0, fmt.Errorf("hunk header %q: %v", header, err)
		}
	}
	if start, err = strconv.Atoi(spec); err != nil {
		return 0, 0, fmt.Errorf("hunk header %q: %v", header, err)
	}
	if start < 0 || count < 0 {
		return 0, 0, fmt.Errorf("hunk header %q: a negative line number or count", header)
	}
	return start, count, nil
}

// underSkippedDir reports a path under testdata/ or vendor/, which the go tool
// itself does not build as part of the package.
func underSkippedDir(f string) bool {
	for _, seg := range strings.Split(filepath.ToSlash(f), "/") {
		if seg == "testdata" || seg == "vendor" {
			return true
		}
	}
	return false
}

// markerAdded says whether the generated-code marker of f at HEAD is the push's own:
// the base held the file without it. A file the push creates already marked is
// generated here; the swept guards a commit of the push held in it before the marker
// are the removal side's to report (ledger.go: a generated file holds no copy).
func (v *verdictOf) markerAdded(base, f string) bool {
	was, err := gitOut(v.root, "show", base+":"+f)
	return err == nil && !isGenerated(was)
}

// judgeFile decides one pushed file, on the refusals the push CHANGED (#24): a
// guard whose condition line is in the diff against base. The others were there
// before this push and are not its to answer for -- they are judged when their
// own lines change, and a full sweep remains the way to audit them all.
func judgeFile(v *verdictOf, base, f string) {
	src, err := gitOut(v.root, "show", "HEAD:"+f)
	if err != nil {
		v.unjudged = append(v.unjudged, f+": "+err.Error())
		return
	}
	// ⛔ A marker the push ADDS to a file the base held unmarked does not switch the
	// gate off: the removal side reads a file as generated only when both sides are
	// (removalsIn), and the sweep side must not be quieter.
	if isGenerated(src) && !v.markerAdded(base, f) {
		v.generated = append(v.generated, f)
		return
	}
	d, name := filepath.Join(v.root, filepath.Dir(f)), filepath.Base(f)
	in, _, err := partitionByBuild(d, []string{name})
	if err != nil {
		v.unjudged = append(v.unjudged, f+": "+err.Error())
		return
	}
	if len(in) == 0 {
		return // the native build leaves it out, so no native sweep could judge it
	}
	gs, err := guardsIn(d, name, src, false)
	if err != nil {
		v.unjudged = append(v.unjudged, f+": "+err.Error())
		return
	}
	changed, err := changedLines(v.root, base, f)
	if err != nil {
		// ⛔ Fail closed: a diff the gate cannot read (a line over the bound, say)
		// is not "no change", and one long line must not switch the judgement off.
		v.failed = append(v.failed, "in "+v.root+": the diff of "+f+": "+err.Error())
		return
	}
	widenDefaults(gs, changed)
	var mine []guard
	for _, g := range gs {
		if changed[g.line] {
			mine = append(mine, g)
		}
	}
	if len(mine) == 0 {
		return // the push changed no refusal here: nothing of its own to cover
	}
	// The recover() scan, on the commit the push sends: a record made while the
	// tests were clean must not vouch for tests that now stop a panic. A scan that
	// cannot read refuses, like the sweep.
	if v.scan == nil {
		v.scan = newScanner(gitSource(v.root))
	}
	if err := v.scan.refuse([]guard{{dir: d, file: name}}, nil); err != nil {
		v.refused[f] = append(v.refused[f], err.Error())
		return
	}
	rec, ok, err := lookupRecord(contentKey(src))
	if err != nil {
		// Refused, not allowed: a record that cannot be read is one a re-sweep
		// replaces, and allowing on it would let a corrupt file vouch.
		v.refused[f] = append(v.refused[f], "its record cannot be read: "+err.Error())
		return
	}
	// ⛔ A record that names how its sweep read exit statuses is refused when it
	// called a runner's status a failed test: 64-78 (sysexits) and 126 and above
	// (shell codes, 128+signal) say the command or host failed, never a test.
	// Version 0, written before the lists existed, is accepted: a known transition.
	if ok && rec.Version > recordVersion {
		v.refused[f] = append(v.refused[f], fmt.Sprintf("its record has schema version %d, newer than this mutsweep reads (%d)",
			rec.Version, recordVersion))
		return
	}
	if ok {
		if bad := rec.suspectCaught(); len(bad) > 0 {
			v.refused[f] = append(v.refused[f], fmt.Sprintf("its sweep called exit status %v a failed test; "+
				"64-78 and 126+ are a runner's or a shell's statuses, not a test's: re-sweep with the default -caught-exit", bad))
			return
		}
	}
	var unswept []string
	for _, g := range mine {
		if !ok || !rec.covers(g.line, len(gs)) {
			unswept = append(unswept, fmt.Sprintf("%s:%d", name, g.line))
		}
	}
	if len(unswept) > 0 {
		v.refused[f] = append(v.refused[f], fmt.Sprintf("%d changed refusal(s) never swept as committed: %s",
			len(unswept), strings.Join(unswept, ",")))
		v.only[f] = unswept
		return
	}
	for _, e := range rec.Needed {
		if !changed[e.Line] {
			continue // a verdict on a refusal this push did not touch
		}
		switch e.Verdict {
		case caughtByPanic:
			v.panics = append(v.panics, fmt.Sprintf("%s:%d", f, e.Line))
		case survived, hung, unread, noVerdict: // a record never holds UNREAD; one that did is refused
			v.refused[f] = append(v.refused[f], fmt.Sprintf("%s %s:%d  %s", e.Verdict, name, e.Line, e.Cond))
			if e.Triage != "" {
				v.refused[f] = append(v.refused[f], "  triage: "+e.Triage)
			}
		default:
			// Default-deny: a verdict this gate does not know (a case variant, a
			// future one) is not a pass.
			v.refused[f] = append(v.refused[f], fmt.Sprintf("unknown verdict %q %s:%d  %s", string(e.Verdict), name, e.Line, e.Cond))
		}
	}
}

// widenDefaults marks the `default` of a switch as changed when any other clause of
// the switch changed: what a default refuses is whatever the other clauses do not
// take, so weakening a neighbour weakens it, on a line the diff never touched (#91 N3).
func widenDefaults(gs []guard, changed map[int]bool) {
	for _, g := range gs {
		// The whole span of the switch, its header and every clause, not only the
		// clauses that are guards: a neighbour that does not return, the tag and the
		// init statement decide what reaches the default as much as they do (#91 F3).
		for l := g.swLine; g.dflt && l <= g.swEnd; l++ {
			if changed[l] {
				changed[g.line] = true
				break
			}
		}
	}
}

// moduleRoot is the nearest directory at or above dir holding a go.mod, stopping
// at the repository root.
func moduleRoot(dir, root string) string {
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d
		}
		if d == root || d == filepath.Dir(d) {
			return root
		}
	}
}

// relPath is filepath.Rel behind a name: on Windows it fails across volumes, and
// no path a POSIX test can build makes it fail here.
var relPath = filepath.Rel

// shq is s as one word of a POSIX shell: as it is where it holds only characters a
// shell leaves alone, in single quotes otherwise. The command a refusal prints is
// built from paths of the pushed tree, which are the pusher's to name.
func shq(s string) string {
	// A word that starts with - is an option of cd, and one that starts with = is
	// zsh's command-path expansion: both are quoted.
	safe := s != "" && s[0] != '-' && s[0] != '=' && !strings.ContainsFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_@%+=:,./-", r))
	})
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// remedy is the command that clears a refusal, per package directory.
func remedy(v verdictOf) []string {
	byDir := map[string][]string{}
	for f := range v.refused {
		d := filepath.Dir(f)
		byDir[d] = append(byDir[d], filepath.Base(f))
	}
	dirs := make([]string, 0, len(byDir))
	for d := range byDir {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	var out []string
	for _, d := range dirs {
		abs := filepath.Join(v.root, d)
		mod := moduleRoot(abs, v.root)
		rel, err := relPath(mod, abs)
		if err != nil {
			rel = abs
		}
		names := byDir[d]
		sort.Strings(names)
		// Where every refused file names its unswept lines, ask about those
		// lines alone: that is the whole of what the push owes (#24). Any other
		// refusal here (a record that cannot be read) needs the full sweep.
		var targets []string
		for _, n := range names {
			t := v.only[filepath.Join(d, n)]
			if len(t) == 0 {
				targets = nil
				break
			}
			targets = append(targets, t...)
		}
		if len(targets) > 0 {
			out = append(out, fmt.Sprintf("cd %s && mutsweep -dir %s -run-in . -only %s -- go test ./...",
				shq(mod), shq(rel), shq(strings.Join(targets, ","))))
			continue
		}
		out = append(out, fmt.Sprintf("cd %s && mutsweep -dir %s -run-in . -files %s -- go test ./...",
			shq(mod), shq(rel), shq(strings.Join(names, ","))))
	}
	return out
}

// systemMessage prints text the user sees, and allows.
func systemMessage(stdout io.Writer, text string) int {
	b, _ := json.Marshal(map[string]string{"systemMessage": text})
	fmt.Fprintln(stdout, string(b))
	return 0
}

// refuseUncovered prints the refusal for what has not been swept or survived.
func refuseUncovered(stderr io.Writer, refusal []string) {
	fmt.Fprintln(stderr, "⛔ mutsweep gate: this push is refused — what it sends has not been judged covered.")
	fmt.Fprintln(stderr)
	for _, l := range refusal {
		fmt.Fprintln(stderr, l)
	}
	fmt.Fprintln(stderr)
	fmt.Fprintln(stderr, "A SURVIVED guard needs a test that fails without it; then re-ask only those")
	fmt.Fprintln(stderr, "lines with `mutsweep -only file.go:line ...`, which updates the record.")
	fmt.Fprintln(stderr, "A deliberate exception is `"+skipEnv+"=1 gitpush ...`, and it is shown to the user.")
	fmt.Fprintln(stderr)
	fmt.Fprintln(stderr, "Removing the guarded code, or asking for the waiver, to quiet this gate is refused")
	fmt.Fprintln(stderr, "practice (the standing rule: we do not go around a problem, we solve it; seven")
	fmt.Fprintln(stderr, "recurrences). A survivor is not a proof that the guard is dead: read its triage line.")
	fmt.Fprintln(stderr, "Where it says allocs differ, the guard has an observable cost -- assert it with")
	fmt.Fprintln(stderr, "testing.AllocsPerRun. Where it says no difference was measured, that covers heap")
	fmt.Fprintln(stderr, "allocations only: look for another observable (system calls, the state after the")
	fmt.Fprintln(stderr, "call, an error returned) and assert that, or add a seam so a test can force the path.")
}

// refuseRemovals prints the refusal for refusals the push deletes. It names the
// way through (a trailer with a reason, public in history) and no other: there is
// no variable for this, and the waiver above does not reach it.
func refuseRemovals(stderr io.Writer, removals []removal) {
	fmt.Fprintln(stderr, "⛔ mutsweep gate: this push is refused — it DELETES refusal(s) that its base, or a sweep of this branch, has.")
	fmt.Fprintln(stderr)
	asked := map[string]bool{}
	var lines, moved []string
	for _, r := range removals {
		fmt.Fprintln(stderr, "  refusal removed  "+r.String())
		lines = append(lines, trailerKey+": "+r.trailerKeyOf()+": "+r.cond+": <reason>")
		at := fmt.Sprintf("-dir %s -only %s", shq(path.Dir(r.unswept.file)), shq(fmt.Sprintf("%s:%d", path.Base(r.unswept.file), r.unswept.line)))
		if r.unswept != (spot{}) && !asked[at] {
			asked[at] = true
			moved = append(moved, at)
		}
	}
	fmt.Fprintln(stderr)
	if len(moved) > 0 {
		fmt.Fprintln(stderr, "A refusal that MOVED is answered by a sweep, not by a trailer: the guard named above")
		fmt.Fprintln(stderr, "answers for the one that is gone once a sweep of its file AS COMMITTED asked about its")
		fmt.Fprintln(stderr, "line and nothing survived there. Sweep from the repository root, then push again:")
		for _, at := range moved {
			fmt.Fprintln(stderr, "  mutsweep "+at+" -- <a command that exercises it>")
		}
		fmt.Fprintln(stderr)
	}
	fmt.Fprintln(stderr, "Removing a guard to quiet mutsweep is refused practice (the standing rule: we do not")
	fmt.Fprintln(stderr, "go around a problem, we solve it; ten recurrences). Instead: write the test that asserts")
	fmt.Fprintln(stderr, "BOTH sides of it, add a seam so a test can force the path, or restructure so the check")
	fmt.Fprintln(stderr, "has one home -- a refusal moved into a helper the function calls is not a removal.")
	fmt.Fprintln(stderr, "A survivor you believe unkillable goes to an independent reviewer, not to a deletion.")
	fmt.Fprintln(stderr)
	fmt.Fprintln(stderr, "A removal that is deliberate and reviewed is answered in public, by a trailer in a commit")
	fmt.Fprintln(stderr, "of this push; its reason is shown to the user and stays in git history. One line")
	fmt.Fprintln(stderr, "answers ONE removal (file, function and the removed condition, as printed above):")
	for _, l := range lines {
		fmt.Fprintln(stderr, "  "+l)
	}
	fmt.Fprintln(stderr, "There is no variable that skips this.")
}

// refuseUnreadable prints the refusal for a package the removal check cannot read:
// a file the build includes does not parse, so what the push deletes cannot be
// told. It is not waivable -- a file that does not parse is the way to switch the
// check off.
func refuseUnreadable(stderr io.Writer, broken []string) {
	fmt.Fprintln(stderr, "⛔ mutsweep gate: this push is refused — a Go file the build includes does not parse,")
	fmt.Fprintln(stderr, "so the refusals it deletes cannot be compared with the base.")
	fmt.Fprintln(stderr)
	for _, b := range broken {
		fmt.Fprintln(stderr, "  unreadable  "+b)
	}
	fmt.Fprintln(stderr)
	fmt.Fprintln(stderr, "Fix the syntax error (a file the build does NOT include is not read). There is no")
	fmt.Fprintln(stderr, "variable that skips this.")
}

// refuseFailed prints the refusal for a push whose base git could not be asked
// about: what it deletes is unknown, and unknown is not a pass.
func refuseFailed(stderr io.Writer, failed []string) {
	fmt.Fprintln(stderr, "⛔ mutsweep gate: this push is refused — git could not be read, so the refusals it")
	fmt.Fprintln(stderr, "deletes cannot be compared with the base (NOT JUDGED is not a pass).")
	fmt.Fprintln(stderr)
	for _, f := range failed {
		fmt.Fprintln(stderr, "  git said  "+f)
	}
	fmt.Fprintln(stderr)
	fmt.Fprintln(stderr, "Fix what git reports. To push anyway, knowing nothing was compared:")
	fmt.Fprintln(stderr, "  "+skipEnv+"=1 gitpush ...   (it is shown to the user)")
}

// refuseUnreadState prints the refusal for a branch ledger that cannot be read:
// what this branch's sweeps asked about is unknown, so a guard deleted since
// cannot be told. UNREAD is not a pass.
func refuseUnreadState(stderr io.Writer, unread []string) {
	fmt.Fprintln(stderr, "⛔ mutsweep gate: this push is refused — the ledger of the refusals this branch has swept")
	fmt.Fprintln(stderr, "is UNREAD, so a guard deleted since its sweep cannot be told from one never written.")
	fmt.Fprintln(stderr)
	for _, u := range unread {
		fmt.Fprintln(stderr, "  unread  "+u)
	}
	fmt.Fprintln(stderr)
	fmt.Fprintln(stderr, "Repair or remove the file named above (it lives under the user config directory,")
	fmt.Fprintln(stderr, "mutsweep/records/branches) and sweep the branch again. There is no variable that skips this.")
}

// hookBudget is how long the hook may judge before it REFUSES. The host kills a
// hook at thirty seconds and a killed hook allows the push: a judgment that runs
// that long must have answered before then, and the only answer it can give late
// is no.
var hookBudget = 25 * time.Second

// hookMain answers one PreToolUse payload, within hookBudget: a judgment that has
// not finished by then is refused (2), never left to the host's kill, which allows.
// What the judgment prints is kept apart until it is done, so a late one writes
// nothing after the refusal.
func hookMain(in io.Reader, stdout, stderr io.Writer) int {
	type answer struct {
		code        int
		out, errOut bytes.Buffer
	}
	done := make(chan *answer, 1)
	go func() {
		a := &answer{}
		a.code = hookRun(in, &a.out, &a.errOut)
		done <- a
	}()
	timer := time.NewTimer(hookBudget)
	defer timer.Stop()
	select {
	case a := <-done:
		_, _ = io.Copy(stdout, &a.out)
		_, _ = io.Copy(stderr, &a.errOut)
		return a.code
	case <-timer.C:
		fmt.Fprintf(stderr, "⛔ mutsweep gate: this push is refused — the judgment of it took over %v and was stopped, not finished.\n", hookBudget)
		fmt.Fprintln(stderr, "A hook the host kills ALLOWS the push, so this one answers no instead: what could not be read in")
		fmt.Fprintln(stderr, "time is UNREAD, and UNREAD is not a pass. Push fewer commits or files at once, or sweep and push in parts.")
		return 2
	}
}

// provenNoRepo is the ONLY way a floor push passes without being judged: it
// proves that the directory the reader reached is not inside a git repository.
// The floor cannot know which remote a wrapped push names, so "no such remote" is
// never a pass; an error of any other kind is no proof either. It answers true
// only when ALL hold:
//
//   - the hook's own environment names no repository (GIT_DIR, GIT_WORK_TREE,
//     GIT_CEILING_DIRECTORIES, GIT_DISCOVERY_ACROSS_FILESYSTEM), which would
//     change what git finds from the directory (git(1) ENVIRONMENT VARIABLES);
//   - `git rev-parse --show-toplevel` ran and exited 128 with git's own
//     "not a git repository" on stderr, read under LC_ALL=C so the words are not
//     translated. Dubious ownership ("detected dubious ownership in repository"),
//     an unreadable directory, a git that is not installed, a timeout: each is a
//     different message or no exit status, so each is "cannot prove", refused.
func provenNoRepo(dir string) bool {
	for _, v := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_CEILING_DIRECTORIES", "GIT_DISCOVERY_ACROSS_FILESYSTEM"} {
		if os.Getenv(v) != "" {
			return false
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--show-toplevel")
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANGUAGE=C")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 128 {
		return false
	}
	return strings.Contains(stderr.String(), "not a git repository")
}

// hookRun is hookMain without the budget.
func hookRun(in io.Reader, stdout, stderr io.Writer) int {
	var p hookPayload
	if err := json.NewDecoder(in).Decode(&p); err != nil {
		return systemMessage(stdout, "mutsweep gate: NOT JUDGED, the hook payload could not be read ("+
			err.Error()+") — allowed without a reading")
	}
	if p.ToolName != "" && p.ToolName != "Bash" {
		return 0
	}
	// No push in the command: the loop below has nothing to judge, and the
	// answer is the plain 0 at the end.
	pushes, floors := readLine(p.ToolInput.Command, p.Cwd)
	floored := len(floors) > 0
	pushes = append(pushes, floors...)
	var refusal, waived, said []string
	var removals []removal
	var broken, unread, failed, stray []string
	// absorb keeps what a verdict says that no waiver reaches: a deleted refusal
	// and a package that cannot be read are answered by a trailer or a fix, never
	// by the variable, so they are read BEFORE it, on every path. What git could
	// not be asked is refused too, and only the explicit waiver passes it, said.
	absorb := func(v verdictOf, skip bool) {
		if skip {
			for _, f := range v.failed {
				said = append(said, "NOT JUDGED, WAIVED by "+skipEnv+"=1: "+f)
			}
		} else {
			failed = append(failed, v.failed...)
		}
		for _, u := range v.unjudged {
			said = append(said, "NOT JUDGED "+u)
		}
		said = append(said, v.allowed...)
		removals = append(removals, v.removed...)
		stray = append(stray, v.stray...)
		said = append(said, v.unmatched...)
		broken = append(broken, v.broken...)
		unread = append(unread, v.unread...)
	}
	// ⛔ A push the gate cannot even find a base for (no origin ref, a remote not
	// named origin) is judged by nothing: refused like any git failure.
	unjudgeable := func(ps push, err error) {
		absorb(verdictOf{failed: []string{"in " + ps.dir + ": " + err.Error()}}, ps.skip)
	}
	for _, ps := range pushes {
		if ps.remoteErr != nil {
			unjudgeable(ps, ps.remoteErr)
			continue
		}
		if ps.unknownDir {
			unjudgeable(ps, errors.New("this line names gitpush where the hook cannot follow the directory it runs in (a subshell, pushd, an assignment or GIT_* variable, a program that only mentions gitpush or picks a directory, a `cd` that may not run in this shell or that it cannot resolve), so it is unknown"))
			continue
		}
		// A guess at a push passes unjudged only on a proof that nothing is there.
		if ps.floor && provenNoRepo(ps.dir) {
			continue
		}
		if ps.moved != "" {
			if v, err := judgeRemovals(ps.dir, ps.remote); err != nil {
				unjudgeable(ps, err)
			} else {
				absorb(v, ps.skip)
			}
			// Refused, not allowed: this is not a surface the hook cannot read but
			// one it would read WRONG — the HEAD it sees is not the one pushed —
			// and the remedy is free and certain.
			if ps.skip {
				waived = append(waived, "(a push after `"+ps.moved+"` in the same command, not judged)")
				continue
			}
			refusal = append(refusal, "in "+ps.dir+":",
				"  this command runs `"+ps.moved+"` before it pushes, and the gate runs BEFORE the command:",
				"  it would judge HEAD as it is now, not the commit being pushed (#26).",
				"", "Run the push as a command of its own, after the commit:",
				"  gitpush …")
			continue
		}
		v, err := judge(ps.dir, ps.remote)
		if err != nil {
			unjudgeable(ps, err)
			continue
		}
		for _, g := range v.generated {
			said = append(said, "skipped (generated): "+g)
		}
		// ⛔ ps.skip is not read for these, on purpose.
		absorb(v, ps.skip)
		if len(v.refused) == 0 {
			continue
		}
		files := make([]string, 0, len(v.refused))
		for f := range v.refused {
			files = append(files, f)
		}
		sort.Strings(files)
		if ps.skip {
			waived = append(waived, files...)
			continue
		}
		refusal = append(refusal, "in "+v.root+":")
		for _, f := range files {
			for _, why := range v.refused[f] {
				refusal = append(refusal, "  "+f+"  "+why)
			}
		}
		refusal = append(refusal, "", "Sweep them, from the module root:")
		for _, c := range remedy(v) {
			refusal = append(refusal, "  "+c)
		}
		if len(v.panics) > 0 {
			refusal = append(refusal, "", "(caught by PANIC, NOT refused — the ceiling for an indexing guard: "+
				strings.Join(v.panics, ", ")+")")
		}
	}
	if len(refusal) > 0 || len(removals) > 0 || len(broken) > 0 || len(unread) > 0 || len(failed) > 0 {
		if floored {
			fmt.Fprintln(stderr, "⛔ mutsweep gate: this line names gitpush through a form the hook does not parse (a wrapper, a")
			fmt.Fprintln(stderr, "quoted or re-cased spelling), so it was judged as a push, in "+floorDirs(floors)+". Run the push as a plain")
			fmt.Fprintln(stderr, "`gitpush …` command to be judged precisely; "+skipEnv+" does not waive this.")
			fmt.Fprintln(stderr)
		}
		if len(removals) > 0 {
			refuseRemovals(stderr, removals)
			for _, k := range stray {
				fmt.Fprintln(stderr, "⚠ a trailer outside the last paragraph is not read by git; move it into the trailer block:")
				fmt.Fprintln(stderr, "  the "+trailerKey+" line for "+k+" is in a paragraph above the last one of its message,")
				fmt.Fprintln(stderr, "  so it answers nothing (git interpret-trailers reads the LAST paragraph only).")
			}
		}
		if len(failed) > 0 {
			refuseFailed(stderr, failed)
		}
		if len(unread) > 0 {
			refuseUnreadState(stderr, unread)
		}
		if len(broken) > 0 {
			refuseUnreadable(stderr, broken)
		}
		if len(refusal) > 0 {
			refuseUncovered(stderr, refusal)
		}
		for _, s := range said {
			fmt.Fprintln(stderr, s)
		}
		return 2
	}
	var msg []string
	if len(waived) > 0 {
		msg = append(msg, "mutsweep gate WAIVED by "+skipEnv+"=1 — pushed unswept: "+strings.Join(waived, ", "))
	}
	msg = append(msg, said...)
	if len(msg) > 0 {
		return systemMessage(stdout, strings.Join(msg, "\n"))
	}
	return 0
}
