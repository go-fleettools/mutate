package main

import (
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"mvdan.cc/sh/v3/syntax"
)

// The hook reads a command the way a shell would, and a command naming gitpush
// is allowed only when the walk PROVED it harmless: the push itself is judged,
// and a command from a closed list of readers may carry the name as text.
// Everything else holding the name is refused. These are the commands that
// reviewers showed running gitpush on the repository `work` (a bare push there
// exits 2), or after a state change the hook did not see: each must be judged or
// refused, never allowed unread.
func TestUnknownRunnersAndStateChangesAreRefused(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	root := filepath.Dir(work)
	clean := filepath.Join(root, "clean")
	gitIn(t, root, "clone", "-q", filepath.Join(root, "origin.git"), clean)
	if code, _, _ := hookOn(t, work, "gitpush origin feature"); code != 2 {
		t.Fatalf("control: bare push in work exits %d, want 2", code)
	}
	if code, _, why := hookOn(t, clean, "gitpush origin main"); code != 0 {
		t.Fatalf("control: bare push in clean exits %d, want 0\n%s", code, why)
	}
	// A shell reads `\U` as an escape: a path inside a command uses slashes.
	wk, gd := filepath.ToSlash(work), filepath.ToSlash(filepath.Join(work, ".git"))
	cb, wb := filepath.Base(clean), filepath.Base(work)
	type tc struct{ name, cwd, cmd string }
	for _, c := range []tc{
		// a command no list knows, running its arguments
		{"arch", work, "arch -arm64 gitpush origin feature"},
		{"gtimeout", work, "gtimeout 60 gitpush origin feature"},
		{"zsh repeat", work, "repeat 1 gitpush origin feature"},
		{"zsh precommand modifier", work, "- gitpush origin feature"},
		{"env lone dash", work, "env - gitpush origin feature"},
		{"zsh emulate -c", work, "emulate sh -c 'gitpush origin feature'"},
		{"busybox sh -c", work, "busybox sh -c 'gitpush origin feature'"},
		{"symlink then run", work, "ln -s ~/.local/bin/gitpush ./gp && ./gp origin feature"},
		{"sandbox-exec", work, "sandbox-exec -n no-network gitpush origin feature"},
		{"op run", work, "op run -- gitpush origin feature"},
		{"direnv exec", work, "direnv exec . gitpush origin feature"},
		{"mise exec", work, "mise exec -- gitpush origin feature"},
		{"xcrun", work, "xcrun gitpush origin feature"},
		{"nix-shell", work, "nix-shell --run 'gitpush origin feature'"},
		{"hyperfine", work, "hyperfine 'gitpush origin feature'"},
		{"unshare", work, "unshare gitpush origin feature"},
		{"uv run", work, "uv run gitpush origin feature"},
		{"xargs", work, "echo origin | xargs gitpush"},
		{"watch", work, "watch -n 5 gitpush origin feature"},
		{"nohup sudo", work, "nohup sudo -u me gitpush origin feature"},
		{"make with a comment-free recipe", work, "make gitpush"},
		{"mksh -c", work, "mksh -c 'gitpush origin feature'"},
		{"vim -c !", work, "vim -c '!gitpush origin feature' -c q"},
		{"trap", work, "trap 'gitpush origin feature' EXIT"},
		{"hash alias", work, "hash gp=~/.local/bin/gitpush; gp origin feature"},
		{"alias", work, "alias p=gitpush; p origin feature"},
		{"awk system", work, `awk 'BEGIN{system("gitpush origin feature")}'`},
		{"git -c core.fsmonitor", work, "git -c core.fsmonitor='gitpush origin feature' status"},
		{"git -c core.pager", work, "git -c core.pager='gitpush origin feature' -p log"},
		{"git -c unreadable value", work, `git -c "core.pager=$P" log gitpush`},
		{"git rebase --exec", work, "git rebase --exec 'gitpush origin feature' main"},
		{"git rebase -x", work, "git rebase -x 'gitpush origin feature' main"},
		{"go tool", work, "go tool gitpush origin feature"},
		{"go -C run", work, "go -C . run ./cmd/gitpush origin feature"},
		{"go test -exec", work, "go test -exec gitpush ./..."},
		{"find -execdir", work, "find . -maxdepth 0 -execdir gitpush origin feature ;"},
		{"eval --", work, "eval -- 'gitpush origin feature'"},
		{"eval unreadable", work, `eval "$PREP gitpush"`},
		{"brace expansion", work, "{gitpush,origin,feature}"},
		{"brace expansion in a path", work, "~/.local/bin/{gitpush,} origin feature"},
		{"brace range", work, "~/.local/bin/gitpush{1..2} origin feature"},
		{"escaped brace", work, `\{gitpush origin feature`},
		{"unreadable command word", work, "$X gitpush origin feature"},
		{"sh -c passing the name", work, `sh -c '"$@"' _ gitpush origin feature`},
		{"sh -c $0", work, `sh -c '$0 origin feature' gitpush`},
		// env options, exactly
		{"env --", work, "env -- gitpush origin feature"},
		{"env -vS cluster", work, "env -vS 'gitpush origin feature'"},
		{"env -vC cluster", clean, "env -vC " + wk + " gitpush origin feature"},
		{"env -i", clean, "env -i ~/.local/bin/gitpush origin main"},
		{"env --ignore-environment", clean, "env --ignore-environment ~/.local/bin/gitpush origin main"},
		{"env abbreviated --chd", clean, "env --chd=" + wk + " gitpush origin feature"},
		{"env --chdir two words", clean, "env --chdir " + wk + " gitpush origin feature"},
		{"env -P", clean, "env -P /x/bin gitpush origin main"},
		{"env -P unreadable", clean, "env -P $D gitpush origin main"},
		{"env -u unreadable", clean, "env -u $N gitpush origin main"},
		{"env -u HOME clustered", clean, "env -vu HOME gitpush origin main"},
		{"env unknown option", work, "env -Z x gitpush origin feature"},
		{"env unknown long option", work, "env --nope x gitpush origin feature"},
		{"env ambiguous long option", work, "env --i x gitpush origin feature"},
		{"env option leaving no command", work, "env -C gitpush"},
		{"env option glued to a variable", work, "env -C$D gitpush origin feature"},
		{"exec -c", clean, "exec -c ~/.local/bin/gitpush origin main"},
		// a push in a function is judged where it is called
		{"function called after cd", clean, "p() { gitpush origin feature; }; cd " + wk + " && p"},
		{"function in a subshell", clean, "p() { gitpush origin feature; }; (cd " + wk + "; p)"},
		{"function called after a commit", clean, "p() { gitpush origin main; }; git commit -q --allow-empty -m x; p"},
		{"function called after an export", clean, "p() { gitpush origin feature; }; export GIT_DIR=" + gd + "; p"},
		{"function keyword", work, "function f { gitpush origin feature; }; f"},
		{"function that cds", clean, "p() { cd " + wk + "; }; p; gitpush origin feature"},
		{"function named cd", clean, "cd() { builtin cd " + wk + "; }; cd " + filepath.ToSlash(clean) + "; gitpush origin feature"},
		{"function with an unreadable body", work, `p() { $X gitpush; }; p`},
		// zsh runs the last element of a pipeline in the current shell
		{"pipe cd", clean, "true | cd " + wk + "; gitpush origin feature"},
		{"pipe export", clean, "true | export GIT_DIR=" + gd + "; gitpush origin feature"},
		{"pipe commit", clean, "true | git commit -q --allow-empty -m x; gitpush origin main"},
		// state the hook cannot follow
		{"cd with two operands", clean, "cd " + cb + " " + wb + " && gitpush origin feature"},
		{"CDPATH prefix", clean, "CDPATH=" + filepath.ToSlash(root) + " cd work && gitpush origin feature"},
		{"CDPATH exported", clean, "export CDPATH=" + filepath.ToSlash(root) + "; cd work && gitpush origin feature"},
		{"source", clean, "source ./go.sh; gitpush origin feature"},
		{"dot", clean, ". ./go.sh; gitpush origin feature"},
		{"alias on an earlier line", clean, "alias go2='cd " + wk + "'\ngo2\ngitpush origin feature"},
		{"cd -", clean, "cd " + wk + "; cd /; cd -; gitpush origin feature"},
		{"popd", clean, "pushd " + wk + "; pushd /; popd; gitpush origin feature"},
		{"eval of a variable", clean, `eval "$PREP"; gitpush origin feature`},
		{"unset HOME", clean, "unset HOME; gitpush origin main"},
		{"read HOME", clean, "read -r HOME <<< /nonexistent; gitpush origin main"},
		{"for HOME", clean, "for HOME in /nonexistent; do gitpush origin main; done"},
		{"export of an unreadable name", clean, "N=GIT_DIR; export $N=" + gd + "; gitpush origin feature"},
		{"declare of an unreadable name", clean, "N=GIT_DIR; declare -x $N=" + gd + "; gitpush origin feature"},
		// text reaching a shell on stdin
		{"pipe into (sh)", work, "echo gitpush origin feature | (sh)"},
		{"pipe into { sh; }", work, "echo gitpush origin feature | { sh; }"},
		{"pipe into tee >(sh)", work, "echo gitpush origin feature | tee >(sh)"},
		{"pipe into if sh", work, "echo gitpush origin feature | if true; then sh; fi"},
		{"pipe into while $a", work, `echo gitpush origin feature | while read -r a b c; do "$a" "$b" "$c"; done`},
		{"pipe into time sh", work, "echo gitpush origin feature | time sh"},
		{"pipe into arch sh", work, "echo gitpush origin feature | arch -arm64 sh"},
		{"pipe into xargs in a block", work, "echo origin feature | { xargs gitpush; }"},
		{"here-string into { sh; }", work, `{ sh; } <<< "gitpush origin feature"`},
		{"heredoc into (sh)", work, "(sh) <<EOF\ngitpush origin feature\nEOF"},
		{"sh -c sh <<<", work, `sh -c 'sh' <<< "gitpush origin feature"`},
		{"sh < <(…)", work, "sh < <(echo gitpush origin feature)"},
		{"bash heredoc", work, "bash <<'EOF'\ngitpush origin feature\nEOF"},
		{"bash -s here-string", work, "bash -s <<<'gitpush origin feature'"},
		// substitutions and compound commands
		{"${X:-$(…)}", work, `: "${X:-$(gitpush origin feature)}"`},
		{"for in $(…)", work, "for x in $(gitpush origin feature); do :; done"},
		{"[[ $(…) ]]", work, "[[ -n $(gitpush origin feature) ]]"},
		{"a=($(…))", work, "a=($(gitpush origin feature))"},
		{"heredoc body $(…)", work, "cat <<EOF\n$(gitpush origin feature)\nEOF"},
		{"until", work, "until gitpush origin feature; do sleep 1; done"},
		{"case", work, "case x in x) gitpush origin feature;; esac"},
		{"redirect target", work, `echo hi > "$(gitpush origin feature)"`},
		{"select", work, "select x in a; do gitpush origin feature; done"},
		{"declare x=$(…)", work, `declare x="$(gitpush origin feature)"`},
		{"coproc block", work, "coproc p { gitpush origin feature; }"},
		{"done < <(…)", work, "while read l; do :; done < <(gitpush origin feature)"},
		{"time -p", work, "time -p gitpush origin feature"},
		{"C-style for", work, "for ((i=0;i<1;i++)); do gitpush origin feature; done"},
		{"exec", work, "exec gitpush origin feature"},
		{"command", work, "command gitpush origin feature"},
		{"builtin command exec", work, "builtin command exec gitpush origin feature"},
		{"env --chdir=", work, "env --chdir=" + wk + " gitpush origin feature"},
		{"gitpush --dir", work, "gitpush --dir " + wk + " origin feature"},
		{"ANSI-C name", work, `$'\x67itpush' origin feature`},
		{"cd and commit", clean, "cd " + wk + " && git commit -m x; gitpush origin feature"},
	} {
		code, _, why := hookOn(t, c.cwd, c.cmd)
		if code != 2 || !(strings.Contains(why, "g.go") || strings.Contains(why, "cannot read") || strings.Contains(why, "before it pushes")) {
			t.Errorf("%s: %q: exit %d, want judged or refused\n%s", c.name, c.cmd, code, why)
		}
	}
}

// A command that only reads, or writes text, may carry the name: nothing in it
// runs what the name stands for.
func TestReadersMayCarryTheName(t *testing.T) {
	cwd := t.TempDir()
	for _, c := range []string{
		"git log --oneline | grep -i gitpush | head",
		"case $x in gitpush) echo y;; esac",
		"echo $((1+2)) gitpush",
		// the go command with no flag and no variable that names a program (round 9)
		"go -C sub test ./cmd/gitpush",
		"GOBIN=~/.local/bin go install github.com/go-gitsafe/gitsafe/cmd/gitpush@latest",
		"gotest -run TestRemoteFrom ./cmd/gitpush",
		"time grep gitpush f",
		"! grep -q gitpush f",
		`echo $'it\'s gitpush'`,
		`echo $'\e[1m' gitpush`,
		"cat <<'EOF' > f\nuse `gitpush -C dir`\nEOF",
		"git commit -F - <<EOF\nfix gitpush\nEOF",
		"[[ $x == gitpush ]] && echo y",
		`ghissue o/r 1 --body "see gitpush -C"`,
		"set -euxo pipefail; grep gitpush f",
		"env --unset=FOO --null --debug grep gitpush f",
		"env --argv0 x --block-signal=INT grep gitpush f",
		"env -a x -P /bin grep gitpush f",
		"rg gitpush .",
		"env -u FOO -i ls cmd/gitpush",
		"env -S'ls cmd/gitpush' -v",
		"env FOO=1 grep gitpush f",
		"unset FOO; grep gitpush f",
		"read -r line; grep gitpush f",
		"x=1 true; grep gitpush f",
		"exec -a name grep gitpush f",
		"cd a b; grep gitpush f",
		"cd; grep gitpush f",
		"CDPATH=x cd a; grep gitpush f",
		"eval -- echo gitpush",
		"eval echo gitpush",
		"printf '%s\\n' gitpush | grep -c gitpush",
		"for HOME in a; do grep gitpush f; done",
		"for X in a; do grep gitpush f; done",
		"declare -x FOO=bar; grep gitpush f",
		"export -n; grep gitpush f",
		"sh -c 'grep gitpush f'",
		"sh -c 'echo hi' <<< 'no mention'",
		"echo ok; echo {a,b} gitpush; true",
	} {
		code, out, errb, _ := review58Run(c, cwd)
		if code != 0 || out != "" || errb != "" {
			t.Errorf("%q: exit %d, stdout %q, stderr %q, want silence", c, code, out, errb)
		}
	}
}

// Commands the closed list does not know are refused when they carry the name,
// even when they are readers: the cost of a closed list, accepted. A reader
// that is an interpreter (awk, xargs, sudo, ssh, watch) runs what it is given.
func TestUnlistedCommandsCarryingTheNameAreRefused(t *testing.T) {
	cwd := t.TempDir()
	for _, c := range []string{
		"grep -rl gitpush . | xargs wc -l",
		"find . -name '*.go' | xargs grep -l gitpush",
		"awk '/gitpush/' f",
		`"$GO" test ./cmd/gitpush`,
		// the go command runs what its variables and flags name, and a wrapper
		// option it cannot read hides the command: beside the name, refused (round 6)
		"export PATH=$HOME/go/bin:$PATH; go test ./cmd/gitpush",
		"env -S; grep gitpush f",
		"env --unset; grep gitpush f",
		"env; echo gitpush",
		// beside the name, a command out of the closed set (round 9): arithmetic on
		// a name, a command substitution, a program in a comment's line, a sourced
		// file, a function
		"(( n = 1 )); grep gitpush f",
		"cat <<EOF\n$(date) gitpush notes\nEOF",
		"python3 -c 'print(1)' # gitpush",
		"source ~/.zshrc; ls cmd/gitpush",
		"p() { cd x; }; grep gitpush f",
		"sudo ls /usr/local/bin/gitpush",
		"ssh host ls ~/.local/bin/gitpush",
		"watch -n 5 ls cmd/gitpush",
		"echo gitpush )",
	} {
		code, _, errb, _ := review58Run(c, cwd)
		if code != 2 || !strings.Contains(errb, "gitpush") {
			t.Errorf("%q: exit %d, want a refusal naming the push\n%s", c, code, errb)
		}
	}
}

// Guards that stand between the walker and a nil or empty value: each input
// below reaches one, and the answer is asserted, not merely survived.
func TestGuardsAgainstEmptyValuesAnswerRatherThanCrash(t *testing.T) {
	cwd := t.TempDir()
	// A pipe whose right side holds nodes that are not commands (allInert).
	noPanic(t, "pipe into a statement list", func() {
		if code, _, errb, _ := review58Run("echo gitpush | cat | cat", cwd); code != 0 {
			t.Errorf("a pipe of readers: exit %d, want 0\n%s", code, errb)
		}
	})
	// A call with no command word: an assignment alone, and one beside a name.
	noPanic(t, "a bare assignment", func() {
		if code, _, errb, _ := review58Run("X=1; echo gitpush", cwd); code != 0 {
			t.Errorf("a bare assignment: exit %d, want 0\n%s", code, errb)
		}
	})
	noPanic(t, "a bare assignment in a pipe", func() {
		if code, _, errb, _ := review58Run("echo gitpush | X=1", cwd); code != 0 {
			t.Errorf("an assignment after a pipe: exit %d, want 0\n%s", code, errb)
		}
	})
	// A wrapper that leaves no command: nothing to judge, so nothing refused;
	// a command word must not be read from an empty argv.
	noPanic(t, "a wrapper with no command", func() {
		for _, c := range []string{"env", "nohup", "time", "env X=1", "nice -n 5"} {
			if code, _, errb, _ := review58Run(c, cwd); code != 0 {
				t.Errorf("%q: exit %d, want 0\n%s", c, code, errb)
			}
		}
	})
	noPanic(t, "wordText of no word", func() {
		if got, whole := wordText(nil); got != "" || !whole {
			t.Errorf("wordText(nil) = %q %v, want \"\" true", got, whole)
		}
	})
	noPanic(t, "a double-quoted word with an expansion", func() {
		got, whole := wordText(firstWord(t, `"a$X" y`))
		if got != "a" || whole {
			t.Errorf(`wordText("a$X") = %q %v, want "a" false`, got, whole)
		}
	})
	noPanic(t, "braces of a word without a brace", func() {
		if braces("abc") || braces("") {
			t.Error("braces of a word with no brace is true")
		}
	})
}

// getopt accepts an abbreviation of a long option of env only when it is
// unambiguous.
func TestEnvLongOptionsResolveOnlyWhenUnambiguous(t *testing.T) {
	for in, want := range map[string]string{
		"chd":                "chdir",
		"ignore-e":           "ignore-environment",
		"ignore-environment": "ignore-environment",
		"i":                  "",
		"ig":                 "",
		"ignore-":            "",
		"zzz":                "",
	} {
		if got := envLongName(in); got != want {
			t.Errorf("envLongName(%q) = %q, want %q", in, got, want)
		}
	}
}

// An unquoted brace expansion is not a literal word: the push it names is
// unreadable, whatever the first alternative looks like.
func TestBraceExpansionIsNotALiteralWord(t *testing.T) {
	cwd := t.TempDir()
	for _, c := range []string{
		"{gitpush,true} origin feature",
		"env {gitpush,x} origin feature",
		"{1..2}gitpush origin feature",
	} {
		code, _, errb, _ := review58Run(c, cwd)
		if code != 2 || !(strings.Contains(errb, "a command word it cannot read") || strings.Contains(errb, "a brace expansion that forms gitpush")) {
			t.Errorf("%q: exit %d, want a refusal of an unreadable command word\n%s", c, code, errb)
		}
	}
}

// The parser recurses once per level of nesting: a text nested past the bound,
// or longer than the size bound, is never handed to it. Refused whatever it
// names (it was not read), and answered without a crash.
func TestOversizedCommandsAreRefusedBeforeParsing(t *testing.T) {
	cwd := t.TempDir()
	deep := strings.Repeat("(", 200_000)
	long := strings.Repeat("echo x; ", maxScript/8+1)
	for _, c := range []struct {
		name, cmd string
		want      int
	}{
		{"deep", deep, 2},
		{"deep, naming the push", deep + " gitpush", 2},
		{"deep braces", strings.Repeat("{ ", 2000) + "gitpush", 2},
		{"balanced and shallow", strings.Repeat("(true);", 2000) + "grep gitpush f", 0},
		{"long", long, 2},
		{"long, naming the push", long + "grep gitpush f", 2},
		{"unbalanced closers", strings.Repeat(")", 3000) + " gitpush", 2},
	} {
		code, _, errb, _ := review58Run(c.cmd, cwd)
		if code != c.want {
			t.Errorf("%s: exit %d, want %d\n%.300s", c.name, code, c.want, errb)
		}
	}
}

// FuzzScanCommand: no input makes the reader panic or run away. The corpus of
// shapes the reviewers tried is committed under testdata/fuzz.
func FuzzScanCommand(f *testing.F) {
	for _, s := range []string{
		"gitpush origin main",
		"env -vS 'gitpush origin feature'",
		"echo gitpush origin feature | (sh)",
		"p() { gitpush origin feature; }; cd /x && p",
		"true | cd /x; gitpush origin feature",
		"{gitpush,origin}",
		"sh -c '\"$@\"' _ gitpush",
		"$((" + strings.Repeat("(", 600),
		"cat <<EOF\n$(gitpush)\nEOF",
		"env -C",
		"env --chd=/x gitpush",
		"exec -c gitpush",
		"for HOME in x; do gitpush; done",
		"eval -- 'gitpush'",
		"git -c a=b rebase -x gitpush",
		"tee >(sh) <<<'gitpush origin feature'",
		"go test --exec=gitpush ./...",
		"GIT_EDITOR=gitpush git commit",
		"p=gitpush; caffeinate $p",
		"set -- gitpush; \"$@\"",
		"ls *(e:'gitpush':)",
		"for t in gitpush; do $t; done",
		strings.Repeat("f()", 2000) + " gitpush",
		strings.Repeat("time ", 2000) + "gitpush",
		"((" + strings.Repeat("-", 2000) + "1)); gitpush",
		strings.Repeat("eval ", 100) + "gitpush origin feature",
		// round 8: the name behind a decoding, and texts the reader cannot read
		`$'\x67itpush' origin feature`,
		`$'\x67itpush' origin feature; for x (a b) echo $x`,
		"git\\\npush origin feature",
		`git${nothing}push origin feature`,
		`echo '\x67itpush origin feature' | sh`,
		`arch gitp{ush,ull} origin feature`,
		`arch /usr/bin/g*h origin feature`,
		"echo 'unterminated",
		"echo ${(U)HOME}",
		"gitpush \xff\xfe origin",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		pushes, unread := scanCommand(s, "/")
		// THE INVARIANT, first half: a text the parser does not read is refused,
		// whatever it names, and a refusal is text a terminal can print.
		if _, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(s), ""); err != nil {
			if len(unread) == 0 || len(pushes) != 0 {
				t.Fatalf("%q does not parse (%v) and is not refused: pushes %+v, unread %q", s, err, pushes, unread)
			}
		}
		for _, u := range unread {
			if !utf8.ValidString(u) {
				t.Fatalf("%q: a refusal that is not valid UTF-8: %q", s, u)
			}
		}
	})
}
