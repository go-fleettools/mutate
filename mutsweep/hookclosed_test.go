package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const cannotRead = "a push the hook cannot read"

// The commands the round-3 reviews showed to run gitpush while the hook let
// them pass. Each is run by hookMain in a repository where a bare push exits 2
// (unswept): exit 0 would be a push nobody judged. The ones in unreadable are
// also refused with the message, not merely judged.
func TestEveryReviewedRepro(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	if code, _, _ := hookOn(t, work, "gitpush origin feature"); code != 2 {
		t.Fatalf("control: a bare push exits %d, want 2", code)
	}
	unreadable := []string{
		// the closed list: options that run an argument
		"git fetch --upload-pack='gitpush origin feature; git-upload-pack' ../origin.git",
		"git ls-remote --upload-pack='gitpush origin feature; git-upload-pack' ../origin.git",
		"git fetch --upload-pack 'gitpush origin feature' .",
		"git clone -u 'gitpush origin feature' . ../x",
		"git grep -O'gitpush origin feature #' x",
		"git grep --open-files-in-pager='gitpush origin feature #' x",
		"git grep --open-files-in-pager=gitpush TODO",
		"git --git-dir .git rebase -x 'gitpush origin feature' HEAD~1",
		"git --work-tree . bisect run gitpush origin feature",
		"git --namespace x submodule foreach 'gitpush origin feature'",
		"git --git-dir=.git rebase -x 'gitpush origin feature' HEAD~1",
		"git -c core.editor='gitpush origin feature #' commit --allow-empty",
		"E='gitpush origin feature #'; git --config-env=core.editor=E commit --allow-empty",
		"X='gitpush origin feature #' git --config-env=core.fsmonitor=X status",
		"git diff --ext-diff --upload gitpush",
		"git log --textconv gitpush",
		"git archive --exec 'gitpush origin feature' HEAD",
		// environment that executes
		"GIT_EDITOR='gitpush origin feature #' git commit --allow-empty -q",
		"export GIT_EDITOR='gitpush origin feature #'; git commit --allow-empty -q",
		"GIT_SEQUENCE_EDITOR='gitpush origin feature #' git rebase -i HEAD~1",
		"GIT_EXTERNAL_DIFF='gitpush origin feature #' git diff",
		"GIT_SSH_COMMAND='gitpush origin feature #' git fetch ssh://h/r",
		"LESSOPEN='|gitpush origin feature #%s' less README",
		"PAGER='gitpush origin feature' git log",
		"env EDITOR='gitpush origin feature' git commit",
		"declare -x BASH_ENV=gitpush; sh -c true",
		"LD_PRELOAD=x echo gitpush",
		"GOFLAGS=-toolexec=gitpush go build ./...",
		// process substitution
		"tee >(sh) <<<'gitpush origin feature'",
		"echo 'gitpush origin feature' > >(sh)",
		"echo 'gitpush origin feature' | tee >(sh)",
		"diff <(git show a:cmd/gitpush/main.go) <(git show b:cmd/gitpush/main.go)",
		// the go toolchain
		"go test --exec='gitpush origin feature' ./...",
		"go test --exec 'gitpush origin feature' ./...",
		"go test -exec 'gitpush origin feature' ./...",
		"go vet --vettool=gitpush ./...",
		"go vet -vettool gitpush ./...",
		"go build --toolexec gitpush ./...",
		"go build -toolexec=gitpush ./...",
		"gotest -exec 'gitpush origin feature' ./...",
		"gotest --exec=gitpush ./...",
		"go run gitpush",
		"go tool gitpush",
		// other readers that run an argument
		"sed '1e gitpush origin feature' README",
		"sed -n '1e gitpush origin feature' README.md",
		"sort -S 1 --compress-program=gitpush README",
		"sort --compress-program=gitpush -S 1k big.txt",
		"rg --pre=gitpush x",
		"rg --hostname-bin gitpush --hyperlink-format 'x://{host}{path}' TODO",
		"grep --pre gitpush x",
		"man -P 'gitpush origin feature #' ls",
		"find . -maxdepth 0 -execdir gitpush origin feature \\;",
		"find . -maxdepth 0 -fprintf p.sh 'gitpush origin feature\\n'; sh p.sh",
		"printf 'gitpush origin feature' | sh",
		"command -p gitpush origin feature",
		"cp ~/.local/bin/gitpush ./gp && ./gp origin feature",
		"mv ~/.local/bin/gitpush ./gp; ./gp origin feature",
		"ln -sf ~/go/bin/gitpush ./gp; ./gp origin feature",
		"install -m 0755 ~/go/bin/gitpush ./gp",
		"less README gitpush",
		// the literal stored, then handed to an unlisted runner
		"p=gitpush; caffeinate -i $p origin feature",
		`GP=~/.local/bin/gitpush; caffeinate -i "$GP" origin feature`,
		`sh -c 'caffeinate -i "$@"' _ gitpush origin feature`,
		"for t in gitpush; do caffeinate -i $t origin feature; done",
		`set -- gitpush origin feature; caffeinate -i "$@"`,
		"export T=gitpush; sh -c 'caffeinate -i $T origin feature'",
		`p=gitpush; xargs $p <<< "origin feature"`,
		`a=(gitpush origin feature); caffeinate -i "${a[@]}"`,
		`read -r p <<< gitpush; caffeinate -i $p origin feature`,
		"p=gitpush; nohup $p origin feature",
		"grep -rl gitpush . | xargs wc -l",
		// zsh reads it otherwise than the Bash grammar
		"ls *(+gitpush)",
		"ls *(e:'gitpush origin feature':)",
		"echo /tmp/*(e:'gitpush origin feature':)",
		"echo +(gitpush)",
		"cat =(gitpush origin feature)",
		"echo ${ gitpush origin feature; }",
		"echo ${| gitpush origin feature; }",
		"echo ${$(gitpush origin feature)}",
		"echo $[ $(gitpush origin feature) ]",
		"time -o x gitpush origin feature",
		"f() gitpush origin feature; f",
		"() { gitpush origin feature }",
		"brief -n 40 gitpush origin feature",
		"echo \"$(cat <<EOF\n$(gitpush origin feature)\nEOF\n)\"",
		"case $(gitpush origin feature) in x) ;; esac",
		"{ : } always { gitpush origin feature }",
		"echo x >& $(gitpush origin feature)",
		"echo $(< $(gitpush origin feature))",
		// the wrappers of round 2
		"arch -arm64 gitpush origin feature",
		"xcrun gitpush origin feature",
		"sandbox-exec -p '(version 1)(allow default)' gitpush origin feature",
		"mise exec -- gitpush origin feature",
		"direnv exec . gitpush origin feature",
		"uv run gitpush origin feature",
		"nix-shell --run 'gitpush origin feature'",
		"hyperfine 'gitpush origin feature'",
	}
	for _, c := range unreadable {
		code, out, errb := hookOn(t, work, c)
		if code != 2 {
			t.Errorf("exit %d, want 2 (a push nobody judged): %q", code, c)
			continue
		}
		if !strings.Contains(out+errb, cannotRead) && !strings.Contains(out+errb, "gitpush") {
			t.Errorf("refused without naming the push: %q: %s %s", c, out, errb)
		}
	}
}

// The limits: a payload that holds the token and exceeds a bound is refused.
func TestBoundsRefuseWithTheToken(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	for name, c := range map[string]string{
		"oversize":    "gitpush origin feature #" + strings.Repeat("x", maxScript),
		"too deep":    strings.Repeat("(", maxDepth+1) + "gitpush origin feature" + strings.Repeat(")", maxDepth+1),
		"600 and":     strings.Repeat("true && ", 600) + "gitpush origin feature",
		"600 semi":    strings.Repeat("true; ", 600) + `git""push origin feature`,
		"nested eval": strings.Repeat("eval ", 500) + "gitpush origin feature " + strings.Repeat("a b c ", 150_000),
	} {
		start := time.Now()
		code, _, _ := hookOn(t, work, c)
		if code != 2 {
			t.Errorf("%s: exit %d, want 2", name, code)
		}
		if el := time.Since(start); el > 5*time.Second {
			t.Errorf("%s: took %v", name, el)
		}
	}
}

// 500 nested evals over 900 KB of words are refused at once, not re-parsed 500
// times.
func TestNestedEvalIsRefusedFast(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	cmd := strings.Repeat("eval ", 500) + "gitpush origin feature " + strings.Repeat("a b c ", 150_000)
	start := time.Now()
	code, _, errb := hookOn(t, work, cmd)
	if code != 2 || !strings.Contains(errb, cannotRead) {
		t.Errorf("exit %d, want 2 with %q: %s", code, cannotRead, errb)
	}
	// 0.3 s on a laptop, 1.9 s on a Windows runner before the budget check moved
	// ahead of the join; the bound is 5 s, far under what 500 re-parses of 900 KB
	// would cost and under the 30 s the hook is given.
	if el := time.Since(start); el > 5*time.Second {
		t.Errorf("refused in %v, want under 5 s", el)
	}
}

func TestScanRefusesAPanicAndATimeout(t *testing.T) {
	var res scanResult
	res.deadline = time.Now().Add(-time.Second) // already past
	scanScript(&res, "true; gitpush origin feature", &walkState{}, 0, true)
	if len(res.unread) == 0 || !strings.Contains(strings.Join(res.unread, "\n"), "ran out of time") {
		t.Errorf("a scan past its deadline must refuse: %v", res.unread)
	}
	res2 := scanResult{}
	scanScript(&res2, "gitpush origin feature "+strings.Repeat("x", maxParsed+1), &walkState{}, 0, true)
	if len(res2.unread) == 0 {
		t.Error("text beyond the parse budget must be refused")
	}
}

// A failure of the reader refuses the command, whatever its text names: a
// reader that failed cannot tell that the command holds no push (the invariant
// of hookwrap.go; it asked for the name until the security review of #58).
func TestReaderFailureRefusesWhateverTheTextNames(t *testing.T) {
	scanFault = func() { panic("boom") }
	defer func() { scanFault = nil }()
	_, unread := scanCommand("gitpush origin feature", "/")
	if len(unread) != 1 || !strings.Contains(unread[0], "the reader failed") {
		t.Errorf("want a refusal: %v", unread)
	}
	// without the name too, and nothing is judged in the session's directory
	if p, u := scanCommand("ls", "/"); len(p) != 0 || len(u) != 1 || !strings.Contains(u[0], "the reader failed (boom)") {
		t.Errorf("a command the reader failed on is refused without the name: %v %v", p, u)
	}
}

// A keyword that opens a construct counts as a level, brackets or not; a word
// that merely starts like one does not.
func TestKeywordsThatOpenAConstructCountAsDepth(t *testing.T) {
	for in, want := range map[string]bool{
		strings.Repeat("if ", maxDepth+1):           true,
		strings.Repeat("if ", maxDepth):             false,
		strings.Repeat("time ", maxDepth+1):         true,
		strings.Repeat("case x in x) ", maxDepth+1): true,
		strings.Repeat("while;", maxDepth+1):        true,
		strings.Repeat("until ", maxDepth+1):        true,
		strings.Repeat("for ", maxDepth+1):          true,
		strings.Repeat("select ", maxDepth+1):       true,
		strings.Repeat("function ", maxDepth+1):     true,
		strings.Repeat("iff ", maxDepth+1):          false,
		strings.Repeat("xif ", maxDepth+1):          false,
		strings.Repeat("(if ", maxDepth+1):          true,
		strings.Repeat("(", maxDepth+1):             true,
		"echo gitpush origin feature":               false,
	} {
		if got := tooDeep(in); got != want {
			t.Errorf("tooDeep(%.30q...) = %v, want %v", in, got, want)
		}
	}
}

// Words that would be parsed past the budget are refused before they are joined.
func TestEvalPastTheParseBudgetIsRefusedUnjoined(t *testing.T) {
	var res scanResult
	res.deadline = time.Now().Add(time.Minute)
	res.parsed = maxParsed - 10
	scanScript(&res, "eval gitpush origin feature", &walkState{}, 0, false)
	if len(res.unread) == 0 {
		t.Error("an eval whose text would exceed the budget must be refused")
	}
	// the budget itself, for text that is not an eval: refused with its own reason
	var past scanResult
	past.deadline = time.Now().Add(time.Minute)
	past.parsed = maxParsed - 5
	scanScript(&past, "gitpush origin feature", &walkState{}, 0, false)
	if len(past.unread) != 1 || !strings.Contains(past.unread[0], "more text than the reader will parse") {
		t.Errorf("text past the parse budget: %v", past.unread)
	}
	var ok scanResult
	ok.deadline = time.Now().Add(time.Minute)
	scanScript(&ok, "eval gitpush origin feature", &walkState{}, 0, false)
	if len(ok.pushes) != 1 || len(ok.unread) != 0 {
		t.Errorf("a small eval is read: %v %v", ok.pushes, ok.unread)
	}
}

// A statement that is only a redirection has no command: the reader answers
// and does not crash. When its text names gitpush it is refused, because zsh
// hands it to $NULLCMD or $READNULLCMD, which an earlier statement may have set
// to a shell (security review of f1187cf).
func TestARedirectionAloneIsNoCommand(t *testing.T) {
	for c, unread := range map[string]int{"> f": 0, "< f": 0, ">> f &": 0, "<<E\ngitpush origin feature\nE": 1} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%q: panic %v", c, r)
				}
			}()
			p, u := scanCommand(c, "/")
			if len(p) != 0 || len(u) != unread {
				t.Errorf("%q: %v %v", c, p, u)
			}
			if unread == 1 && len(u) == 1 && !strings.Contains(u[0], "a redirection with no command") {
				t.Errorf("%q: refused for another reason: %v", c, u)
			}
		}()
	}
}

// childPayload runs the hook in a child process on a payload file, so a fatal
// stack overflow kills the child, not the suite.
func TestHookClosedChild(t *testing.T) {
	f := os.Getenv("HOOKCLOSED_PAYLOAD")
	if f == "" {
		t.Skip("child only")
	}
	in, err := os.Open(f)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	var out, errb strings.Builder
	os.Exit(100 + hookMain(in, &out, &errb)) // 102 refused; anything else is a crash or a pass
}

// Shapes that nest without a bracket, each at 900 KB, are answered in bounded
// time with a refusal. Measured in process on the ternary shape (load ~88):
// 100k, 200k, 400k, 800k bytes give 554751, 1109429, 2218805, 4437556
// allocations (exactly linear) and, under -race, 1.4 s, 2.2 s, 4.6 s, 8.6 s
// per run, about 8 times the plain run; the macOS -race runner took 15.3 s
// for the child process with its start-up.
func TestCostShapesAreRefusedInBoundedTime(t *testing.T) {
	if testing.Short() {
		t.Skip("child processes")
	}
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	dir := t.TempDir()
	const n = 900_000
	pad := func(unit string) string { return strings.Repeat(unit, n/len(unit)) }
	shapes := map[string]string{
		"f()f()":      pad("f()") + " gitpush origin feature",
		"time time":   pad("time ") + "gitpush origin feature",
		"arith minus": "((" + pad("-") + "1)); gitpush origin feature",
		"if if":       pad("if ") + "gitpush origin feature",
		"case":        pad("case x in x) ") + "gitpush origin feature",
		"eval words":  strings.Repeat("eval ", 500) + "gitpush origin feature " + pad("a b c "),
		"ternary":     "((" + pad("1?") + "1)); gitpush origin feature",
		"a=a=a=":      "((" + pad("a=") + "1)); gitpush origin feature",
	}
	for name, cmd := range shapes {
		p := filepath.Join(dir, "payload.json")
		b, _ := json.Marshal(map[string]any{"tool_name": "Bash", "cwd": work, "tool_input": map[string]string{"command": cmd}})
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		c := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHookClosedChild$")
		c.Env = append(os.Environ(), "HOOKCLOSED_PAYLOAD="+p)
		start := time.Now()
		_ = c.Run()
		cancel()
		code := c.ProcessState.ExitCode()
		if code != 102 {
			t.Errorf("%s: child exit %d, want 102 (refused)", name, code)
		}
		// The cost is linear (see the bound's note above the test): a quadratic
		// shape at this size takes minutes, far past this.
		if el := time.Since(start); el > 40*time.Second {
			t.Errorf("%s: %v", name, el)
		}
	}
}
