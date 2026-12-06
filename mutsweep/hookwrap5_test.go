package main

import (
	"strings"
	"testing"
	"time"
)

// Round 5 (#58): the repros of the round-4 correctness review. Each command RUNS
// gitpush on the unswept repository `work` (a bare `gitpush origin feature`
// there exits 2): the hook has to judge it as a push.
func TestRound4BypassesAreJudgedAsPushes(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	if code, _, _ := hookOn(t, work, "gitpush origin feature"); code != 2 {
		t.Fatalf("control: bare push exits %d, want 2", code)
	}
	deep := strings.Repeat("{ ", 600)
	for _, c := range []struct{ name, cmd string }{
		// 1. an inert reader WRITES the push to a file; a statement that does not
		//    name gitpush runs it
		{"1a heredoc to file, sh", "cat > p.sh <<'EOF'\ngitpush origin feature\nEOF\nsh p.sh"},
		{"1b echo > file, bash", "echo 'gitpush origin feature' > p.sh && bash p.sh"},
		{"1c printf > file, source", "printf 'gitpush origin feature\\n' > p.sh; . ./p.sh"},
		{"1d sed -n 1p > file, sh", "sed -n 1p notes.txt > p.sh; sh < p.sh # notes.txt: gitpush origin feature"},
		{"1e echo >> startup file", "echo 'gitpush origin feature' >> ~/.zshenv"},
		// 2. `go` runs the programs named by variables and flags
		{"2a CC runs gitpush (cgo build)", `CC='sh -c "gitpush origin feature; exit 1" sh' go build ./cgo`},
		{"2b -extld", "go build -ldflags=-linkmode=external -ldflags=-extld=gitpush ./cgo"},
		{"2c GOENV file", "GOENV=./goenv go test ./... # goenv: GOFLAGS=-toolexec=gitpush"},
		// 3. the fail-closed paths do not read the NAME from the raw text
		{"3a past maxDepth", deep + `g\itpush origin feature;` + strings.Repeat(" }", 600)},
		{"3a' same nesting, plain spelling", deep + `gitpush origin feature;` + strings.Repeat(" }", 600)},
		{"3b zsh syntax mvdan rejects", "g\\itpush origin feature\nfor x (a b) echo $x"},
	} {
		code, _, why := hookOn(t, work, c.cmd)
		if code != 2 {
			t.Errorf("%s: %q: exit %d, want refused or judged\n%s", c.name, c.cmd, code, why)
		}
	}
}

// The recover path, with the other spellings: the command line is refused,
// named or not, and is no push to judge in the session's directory.
func TestTheReaderFailingRefusesEverySpelling(t *testing.T) {
	scanFault = func() { panic("injected") }
	defer func() { scanFault = nil }()
	for cmd, want := range map[string]int{
		"gitpush origin feature": 1, `g\itpush origin feature`: 1, `git''push origin feature`: 1, "ls": 1,
		`$'\x67itpush' origin feature`: 1,
	} {
		pushes, unread := scanCommand(cmd, "/")
		if len(pushes) != 0 || len(unread) != want {
			t.Errorf("%q: pushes %+v, unread %v, want %d refusal(s)", cmd, pushes, unread, want)
		}
	}
}

// A long pipeline naming gitpush costs its length, not its square, and answers
// before the deadline.
func TestALongPipelineIsReadInTimeAndRefused(t *testing.T) {
	for _, n := range []int{20000, 80000} {
		cmd := strings.Repeat("cat|", n) + "cat; gitpush origin feature"
		t0 := time.Now()
		pushes, _ := scanCommand(cmd, "/")
		// 0.1 s on a laptop; the bound is the deadline plus a second of slack for a
		// slow runner, far under what the quadratic walk took.
		if d := time.Since(t0); d > scanTime+time.Second {
			t.Errorf("%d pipes: %v, past the deadline", n, d)
		}
		if len(pushes) == 0 {
			t.Errorf("%d pipes: the push at the end was not found or judged", n)
		}
	}
}

// Everyday commands of a push line are allowed in silence.
func TestEverydayCommandsNamingGitpushAreAllowed(t *testing.T) {
	cwd := t.TempDir()
	for _, cmd := range []string{
		"which gitpush", "which -a gitpush", "type gitpush", "type -a gitpush", "command -pv gitpush", "command -v gitpush",
		"file ~/.local/bin/gitpush", "file -bL ~/.local/bin/gitpush",
		"shasum -a 256 ~/.local/bin/gitpush", "sha256sum ~/.local/bin/gitpush", "sha256sum -c gitpush.sum",
		"git log --oneline -5 -- cmd/gitpush", "git diff --stat main -- cmd/gitpush",
		"git show HEAD:cmd/gitpush/main.go", "git blame cmd/gitpush/main.go",
		"git rev-parse HEAD && git ls-files cmd/gitpush", "git ls-tree HEAD cmd/gitpush",
		"go doc ./cmd/gitpush", "head -n 20 cmd/gitpush/main.go", "tail -n +3 cmd/gitpush/main.go",
		"mv gitpush.old gitpush-old",
		"diff cmd/gitpush/a.go cmd/gitpush/b.go", "diff -u cmd/gitpush/a.go cmd/gitpush/b.go",
		"cmp cmd/gitpush/a.go cmd/gitpush/b.go", "cmp -s cmd/gitpush/a.go cmd/gitpush/b.go",
	} {
		code, out, errb, _ := review58Run(cmd, cwd)
		if code != 0 || out != "" || errb != "" {
			t.Errorf("%q: exit %d, %q, %q: want allowed in silence", cmd, code, out, errb)
		}
	}
	// and the look-ups with an option that is not known stay refused
	for _, cmd := range []string{"which --exec gitpush", "file -m gitpush x", "diff -l gitpush x", "command -p gitpush"} {
		if code, _, _, _ := review58Run(cmd, cwd); code != 2 {
			t.Errorf("%q: exit %d, want refused", cmd, code)
		}
	}
}
