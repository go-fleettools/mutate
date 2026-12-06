package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"mvdan.cc/sh/v3/syntax"
)

// pushesIn is the pushes scanCommand finds, from /a unless told otherwise.
func pushesIn(command, cwd string) []push {
	p, _ := scanCommand(command, cwd)
	return p
}

// unreadPushes is the reasons scanCommand gives for refusing a command.
func unreadPushes(command string) []string {
	_, u := scanCommand(command, "/a")
	return u
}

// Each wrapper spelling must reach the push: v0.21.3 judged NOTHING for these
// (a reviewer of #53 found `brief -n 40 -- gitpush …` going through).
func TestWrappedPushesAreFound(t *testing.T) {
	for _, cmd := range []string{
		"brief -n 40 -- gitpush origin x </dev/null",
		"brief -- gitpush origin x",
		"env FOO=1 gitpush origin x",
		"env -i -u A FOO=1 gitpush origin x",
		"timeout 60 gitpush origin x",
		"timeout -s KILL -k 5 60 gitpush origin x",
		"nice -n 5 gitpush origin x",
		"nice -5 gitpush origin x",
		"nohup gitpush origin x",
		"command gitpush origin x",
		"command -p gitpush origin x",
		"exec gitpush origin x",
		"exec -a n gitpush origin x",
		"time gitpush origin x",
		"time -p gitpush origin x",
		"stdbuf -oL gitpush origin x",
		"stdbuf -o L -- gitpush origin x",
		"/abs/path/gitpush origin x",
		"brief -n 3 -- env A=1 timeout 9 nice nohup /abs/gitpush x",
		"eval gitpush origin x",
		`sh -c "gitpush origin x"`,
		`bash -lc 'gitpush origin x'`,
		`env -S "gitpush origin x"`,
		`env --split-string=gitpush`,
		`env -Sgitpush\ origin\ x`,
		`git""push origin x`,
		`\gitpush origin x`,
		`'gitpush' origin x`,
		`$'gitpush' origin x`,
		`$'\x67itpush' origin x`,
		"=gitpush origin x",
		"GITPUSH origin x",
		"/usr/local/bin/gitpush.exe origin x",
		"! gitpush origin x",
		"</dev/null gitpush origin x",
		"echo start & gitpush origin x",
		"echo start &! gitpush origin x",
		"time (gitpush origin x)",
		"coproc gitpush origin x",
		"if true; then gitpush origin x; fi",
		"for i in 1; do gitpush origin x; done",
		"while false; do :; done; gitpush origin x",
		"case x in x) gitpush origin x;; esac",
		"echo a && \\\n gitpush origin x",
		"echo a;\tgitpush origin x",
		"nice --adjustment 5 gitpush origin x",
		"env -P /x/bin gitpush origin x",
		"exec 3>&1 gitpush origin x",
		"noglob gitpush origin x",
		"echo start # don't stop\ngitpush origin x # it's ready",
		"ls # say \"hello\ngitpush origin x # world\"",
		"[[ -n $(gitpush origin x) ]]",
		"echo $(( $(gitpush origin x) ))",
		"case $(gitpush origin x) in *) ;; esac",
		"cat <<EOF\n$(gitpush origin x)\nEOF",
		"cat > $(gitpush origin x)",
		"if gitpush origin x; then :; fi",
		"echo `gitpush origin x`",
		`echo "$(gitpush origin x 2>&1)"`,
	} {
		got, unread := scanCommand(cmd, "/a")
		if len(got) != 1 || got[0].dir != "/a" {
			t.Errorf("%q: pushes %+v, want one in /a", cmd, got)
		}
		if len(unread) != 0 {
			t.Errorf("%q: also reported unreadable %q", cmd, unread)
		}
	}
	// A push whose OUTPUT is kept (a variable, the word list of a loop) is found
	// and judged, and the line is refused as well: what is kept may be handed to
	// a program by a form the reader does not list (keeping).
	for _, cmd := range []string{
		"x=$(gitpush origin x)",
		"x=( $(gitpush origin x) )",
		"for i in $(gitpush origin x); do :; done",
	} {
		got, unread := scanCommand(cmd, "/a")
		if len(got) != 1 || got[0].dir != "/a" {
			t.Errorf("%q: pushes %+v, want one in /a", cmd, got)
		}
		if len(unread) != 1 || !strings.Contains(unread[0], "an expansion kept in") {
			t.Errorf("%q: unreadable %q, want the kept expansion alone", cmd, unread)
		}
	}
	// A directory change that stays inside its scope does not leak out of it.
	for _, cmd := range []string{
		"(cd /x); gitpush", "echo $(cd /x); gitpush", "cd /x & gitpush",
		"env -C /x true; gitpush", "cd /x </dev/null | cat; gitpush",
	} {
		if got := pushesIn(cmd, "/a"); len(got) != 1 || got[0].dir != "/a" {
			t.Errorf("%q: %+v, want one push in /a", cmd, got)
		}
	}
	// zsh runs the last element of a pipeline in the current shell: its cd leaks,
	// so the push after it is in a directory the hook cannot follow.
	if got, unread := scanCommand("echo a | cd /x; gitpush", "/a"); len(got) != 0 || len(unread) == 0 {
		t.Errorf("a cd ending a pipeline: %+v, unread %q", got, unread)
	}
	// And one that does leaks: a block runs in the current shell.
	if got := pushesIn("{ cd /x; }; gitpush", "/a"); len(got) != 1 || got[0].dir != filepath.FromSlash("/x") {
		t.Errorf("a block's cd was lost: %+v", got)
	}
	if got := pushesIn(`gitpush -C "$X"`, "/a"); len(got) != 1 || got[0].dir != "" || !got[0].viaC {
		t.Errorf("an unreadable -C value: %+v", got)
	}
	if got := pushesIn(`env -C /x gitpush`, "/a"); len(got) != 1 || got[0].dir != filepath.FromSlash("/x") {
		t.Errorf("env -C: %+v", got)
	}
	// The waiver survives a wrapper, and a wrapped git commit still moves HEAD.
	if got := pushesIn("env MUTSWEEP_SKIP=1 gitpush", "/a"); len(got) != 1 || !got[0].skip {
		t.Errorf("waiver lost behind env: %+v", got)
	}
	if got := pushesIn(`sh -c "MUTSWEEP_SKIP=1 gitpush"`, "/a"); len(got) != 1 || !got[0].skip {
		t.Errorf("waiver lost inside sh -c: %+v", got)
	}
	if got := pushesIn(`MUTSWEEP_SKIP=1 sh -c "gitpush"`, "/a"); len(got) != 1 || !got[0].skip {
		t.Errorf("waiver lost in front of sh -c: %+v", got)
	}
	if got := pushesIn(`MUTSWEEP_SKIP=1 env -S gitpush`, "/a"); len(got) != 1 || !got[0].skip {
		t.Errorf("waiver lost in front of env -S: %+v", got)
	}
	if got := pushesIn("brief -- git commit -m x && gitpush", "/a"); len(got) != 1 || got[0].moved != "git commit" {
		t.Errorf("wrapped commit not seen: %+v", got)
	}
	if got := pushesIn("(git commit -m x); gitpush", "/a"); len(got) != 1 || got[0].moved != "git commit" {
		t.Errorf("a commit in a subshell is not seen: %+v", got)
	}
	if got := pushesIn("git commit -m x & gitpush", "/a"); len(got) != 1 || got[0].moved != "git commit" {
		t.Errorf("a background commit is not seen: %+v", got)
	}
	if got := pushesIn("git commit -m x && git reset x && gitpush", "/a"); len(got) != 1 || got[0].moved != "git commit" {
		t.Errorf("the first move is the one named: %+v", got)
	}
	if got := pushesIn(`eval "git commit -m x; gitpush"`, "/a"); len(got) != 1 || got[0].moved != "git commit" {
		t.Errorf("a commit inside eval is not seen: %+v", got)
	}
}

// Fail closed: a push the reading cannot reach is reported, not allowed.
func TestUnreadablePushesAreReported(t *testing.T) {
	for _, cmd := range []string{
		`xargs gitpush`,
		`echo origin | xargs gitpush`,
		`sudo -u me gitpush origin x`,
		`brief -n 40 gitpush origin x`, // no `--`: the command cannot be found
		`nice -n gitpush`,              // option eating the word: nothing readable
		`find . -exec gitpush {} +`,
		`sh gitpush`,
		`sh <<EOF` + "\ngitpush origin x\nEOF",
		"cat <<EOF | sh\ngitpush origin x\nEOF",
		`echo gitpush origin x | sh`,
		`echo 'gitpush origin x' | zsh -s`,
		`G=gitpush; $G origin x`,
		`"$G" origin x # gitpush`,
		`~/.local/bin/gitpus? origin x`,
		`~/.local/bin/g*push origin x`,
		`~/.local/bin/gitpus[h] origin x`,
		`eval "$X" gitpush`,
		`eval 'gitpush origin x' "$X"`,
		`env -S "$X" gitpush`,
		`sh -c "$X" gitpush`,
		`sh -c "gitpush origin x"; sh -c "$X"`,
		`source ./gitpush`,
		`. ./gitpush`,
		`alias p=gitpush; p origin x`,
		`go run ./cmd/gitpush origin x`,
		`go run github.com/go-gitsafe/gitsafe/cmd/gitpush@latest origin x`,
		`git -c alias.p='!gitpush origin x' p`,
		`git bisect run gitpush origin x`,
		`git submodule foreach 'gitpush origin x'`,
		`rg --pre gitpush x .`,
		`man -P 'gitpush origin x' ls`,
		`less +'!gitpush origin x' f`,
		`env -u gitpush`, // an env with no command word left, naming gitpush
		`echo it's; gitpush origin x`,
		`cd "$X" && gitpush`,
		`cd - && gitpush`,
		`cd ~root && gitpush`,
		`cd /a/* && gitpush`,
		`popd && gitpush`,
		`chdir /x && gitpush`,
		`pushd && gitpush`,
		`pushd -n /x && gitpush`,
		`pushd +1 && gitpush`,
		`if true; then cd /x; fi; gitpush`,
		`true && cd /x; gitpush`,
		`while false; do cd /x; done; gitpush`,
		`case x in x) cd /x;; esac; gitpush`,
		`if false; then :; else cd /x; fi; gitpush`,
		`for i in 1; do cd /x; done; gitpush`,
		`p() { cd /x; }; gitpush`,
		`if [ -d /x ]; then cd /x; else cd /y; fi; gitpush`,
		`echo "unterminated; gitpush`, // does not parse, names gitpush
		`echo $(` + "\n" + `gitpush`,
	} {
		if u := unreadPushes(cmd); len(u) == 0 {
			t.Errorf("%q: allowed, want refused", cmd)
		}
	}
	// A reason is kept for each, but not without bound.
	many := strings.Repeat("xargs gitpush;", 3*maxUnread)
	if u := unreadPushes(many); len(u) != maxUnread {
		t.Errorf("%d reasons, want %d", len(u), maxUnread)
	}
	// And a very long one is clipped for the message.
	if u := unreadPushes("xargs gitpush " + strings.Repeat("y", 500)); len(u) != 1 || len(u[0]) > 200 {
		t.Errorf("not clipped: %q", u)
	}
}

// Nesting past the bound is refused, whether the text names gitpush or not:
// what was not read cannot be said to hold no push.
func TestDeepNestingIsBoundedAndFailsClosed(t *testing.T) {
	open, shut := strings.Repeat("( ", maxDepth+2), strings.Repeat(" )", maxDepth+2)
	deep := open + "gitpush" + shut
	if u := unreadPushes(deep); len(u) == 0 {
		t.Errorf("a push nested %d deep was allowed", maxDepth+2)
	}
	plain := open + "true" + shut
	if u := unreadPushes(plain); len(u) != 1 || !strings.Contains(u[0], "too deeply nested") {
		t.Errorf("a command too deep to read is refused without the name: %q", u)
	}
	// A string handed to sh -c at the very edge: the statement passes the bound,
	// the string it hands over does not.
	open, shut = strings.Repeat("( ", maxDepth-1), strings.Repeat(" )", maxDepth-1)
	edge := open + "sh -c 'gitpush'" + shut
	if u := unreadPushes(edge); len(u) == 0 {
		t.Errorf("a push in sh -c at the edge was allowed")
	}
	edge = open + "sh -c 'true'" + shut
	if u := unreadPushes(edge); len(u) != 1 || !strings.Contains(u[0], "nested too deeply to read") {
		t.Errorf("sh -c past the edge is refused without the name: %q", u)
	}
}

// A word that merely contains the name, a message about it, or a command that
// never runs its arguments, stays allowed.
func TestFalsePositivesStayAllowed(t *testing.T) {
	for _, cmd := range []string{
		"cat gitpush.md",
		"ls ~/.local/bin",
		"ls ~/.local/bin/gitpush",
		"echo gitpush",
		"grep -n gitpush notes.txt",
		"git push origin x",
		`git commit -m "document gitpush"`,
		"command -v gitpush",
		"command -V gitpush",
		"vim gitpush-notes.txt",
		"vim x_gitpush",
		"echo legit push",
		"cd /x/gitpush && ls",
		"cp ~/go/bin/gitpush ~/.local/bin/gitpush",
		"# then gitpush origin x",
		"git log --grep gitpush",
		"git grep -n gitpush",
		"agentsync claim --note 'wrappers of gitpush' go-fleettools/mutate",
		"cat > f.md <<'EOF'\nrun gitpush origin x after\nEOF",
		"git commit -F - <<'EOF'\nWrapped gitpush is now judged.\nEOF",
		"cat <<EOF\nrun gitpush\nEOF",
		"cat f | grep gitpush",
		"echo a\rgitpush origin x", // CR is no separator: one word
		"source ./push.sh",
		"sh script.sh",
		`sh -c "git  push origin x"`,
		"git log gitpush",
		"git",
		"go version",
		"go list ./cmd/gitpush",
		"rg gitpush x",
		"export GIT_PAGER=cat; git log -1",
		"GIT_DIR=/x true; ls",
		"cd ~/x && git push origin x",
		"x=1 y=2",
		"ls",
		"",
		"time",
		"echo $(ls) `ls` <(ls)",
		"echo ${x:-y} $((1+2)) $'a\\nb' \"a $x\"",
	} {
		got, unread := scanCommand(cmd, "/a")
		if len(unread) != 0 {
			t.Errorf("%q: refused %q, want allowed", cmd, unread)
		}
		if len(got) != 0 {
			t.Errorf("%q: seen as a push %+v", cmd, got)
		}
	}
}

// Round 4: what the exact list no longer lets pass. Each is a false red that
// reads the name without running it, accepted so that the list stays small.
func TestTheExactListRefusesWhatItDoesNotKnow(t *testing.T) {
	for _, cmd := range []string{
		"git -c core.x=y log gitpush",
		"git -C /x -c y=z status gitpush",
		"git -C /x status gitpush",
		"git --no-pager log gitpush",
		"git rebase origin/fix/gitpush",
		"git submodule status cmd/gitpush",
		"find . -name gitpush",
		"man gitpush",
		"less cmd/gitpush/main.go",
		"ln -sf ~/go/bin/gitpush ~/.local/bin/gitpush",
		"install -m 0755 gitpush ~/.local/bin/gitpush",
		"tree cmd/gitpush",
		"codesign -dv ~/.local/bin/gitpush",
		"open https://example.org/cmd/gitpush",
		"echo gitpush | pbcopy",
		"awk '/gitpush/' f",
		"echo gitpush | tee out.txt",
		"cat ~/.local/bin/gitpush | strings",
		"diff <(gitpush origin x) f",
		"for f in cmd/gitpush/*.go; do gofmt -l \"$f\"; done",
		"f() { grep gitpush \"$1\"; }; f x",
	} {
		if _, unread := scanCommand(cmd, "/a"); len(unread) == 0 {
			t.Errorf("%q: allowed, want refused", cmd)
		}
	}
}

func TestHasToken(t *testing.T) {
	for _, tc := range []struct {
		s, tok string
		want   bool
	}{
		{"gitpush", "gitpush", true},
		{"x gitpush.md gitpush", "gitpush", true}, // the second one counts
		{"gitpush.md", "gitpush", false},
		{"agitpush", "gitpush", false},
		{"/bin/gitpush x", "gitpush", true},
		{"GitPush", "gitpush", true},
		{"legit push", "git push", false},
		{`sh -c "git push"`, "git push", true},
	} {
		if got := hasToken(tc.s, tc.tok); got != tc.want {
			t.Errorf("hasToken(%q, %q) = %v", tc.s, tc.tok, got)
		}
	}
}

// word parses one Bash word.
func word(t *testing.T, src string) *syntax.Word {
	t.Helper()
	w, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Document(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// firstWord is the command word of a parsed line.
func firstWord(t *testing.T, src string) *syntax.Word {
	t.Helper()
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(src), "")
	if err != nil {
		t.Fatal(err)
	}
	return f.Stmts[0].Cmd.(*syntax.CallExpr).Args[0]
}

func TestWordsAreDecodedLikeTheShellDoesIt(t *testing.T) {
	for src, want := range map[string]string{
		`gitpush`:          "gitpush",
		`git""push`:        "gitpush",
		`\gitpush`:         "gitpush",
		`'git'"push"`:      "gitpush",
		`"a \" b"`:         `a " b`,
		`"a \$ \\ \q"`:     `a $ \ \q`,
		`$'\x67it\160ush'`: "gitpush",
		`$'a\nb'`:          "a\nb",
		`$'it\'s'`:         "it's",
	} {
		got, whole := wordText(firstWord(t, src+" y"))
		if !whole || got != want {
			t.Errorf("%s: %q whole=%v, want %q", src, got, whole, want)
		}
	}
	for src, want := range map[string]string{
		`git$X`:       "git",
		`"git$X"`:     "git",
		`git$(x)push`: "git",
		`${X}`:        "",
		`$'\400'`:     "",
		`$'\x'`:       "",
		`a$((1))`:     "a",
		`~/x/$X`:      "~/x/",
		`"a"$X"b"`:    "a",
		`"$X"`:        "",
	} {
		got, whole := wordText(firstWord(t, src+" y"))
		if whole || got != want {
			t.Errorf("%s: %q whole=%v, want %q not whole", src, got, whole, want)
		}
	}
	if got := lit(firstWord(t, `a$X`)); got != "" {
		t.Errorf("lit of a non-literal = %q", got)
	}
	if got, whole := wordText(nil); got != "" || !whole {
		t.Errorf("wordText(nil) = %q %v", got, whole)
	}
	if w := word(t, "plain"); lit(w) != "plain" {
		t.Errorf("document word: %q", lit(w))
	}
}

// End to end: the hook exits 2 on an unreadable push, with the phrase and the
// command, even with the waiver; and stays silent on a plain command.
func TestTheHookRefusesAPushItCannotRead(t *testing.T) {
	for _, cmd := range []string{
		`xargs gitpush`,
		`MUTSWEEP_SKIP=1 xargs gitpush`,
		`ls && xargs gitpush`,
		`MUTSWEEP_SKIP=1 G=gitpush; $G origin x`,
	} {
		b, _ := json.Marshal(map[string]any{"tool_name": "Bash", "cwd": "/",
			"tool_input": map[string]string{"command": cmd}})
		var out, errOut bytes.Buffer
		code := hookMain(bytes.NewReader(b), &out, &errOut)
		if code != 2 || !strings.Contains(errOut.String(), "a push the hook cannot read") || !strings.Contains(errOut.String(), "gitpush") {
			t.Errorf("%q: exit %d, stderr %q", cmd, code, errOut.String())
		}
	}
}

// ⭐ The reproduced case, end to end against a real repository: with `brief`
// the verdict is the one the bare command gets.
func TestABriefWrappedPushIsJudgedLikeABareOne(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	bare, _, bareWhy := hookOn(t, work, "gitpush origin feature")
	if bare != 2 {
		t.Fatalf("bare push exit %d\n%s", bare, bareWhy)
	}
	for _, cmd := range []string{
		"brief -n 40 -- gitpush origin feature </dev/null",
		"timeout 60 nice -n 5 gitpush origin feature",
		"env -u FOO gitpush origin feature",
		"(gitpush origin feature)",
		`sh -c "gitpush origin feature"`,
		`echo "$(gitpush origin feature)"`,
	} {
		code, _, why := hookOn(t, work, cmd)
		if code != 2 || why != bareWhy {
			t.Errorf("%q: exit %d, want the bare verdict\n%s\nbare:\n%s", cmd, code, why, bareWhy)
		}
	}
}
