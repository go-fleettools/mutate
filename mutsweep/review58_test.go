package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The two reviews of #58 (round 1) each came with a file of reproductions. They
// are kept here, with the verdict each must get now: the gate is judged by the
// commands that broke its first reading.

// bypasses are commands that RUN gitpush on the unswept repository `work` (a
// bare `gitpush origin feature` there exits 2) from a clean repository or from
// `work` itself. Each must be refused or judged, never allowed unread: a
// refusal that names the repository (g.go) or says the push cannot be read.
func TestReviewedBypassesAreJudgedOrRefused(t *testing.T) {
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
	gd, wk := filepath.ToSlash(filepath.Join(work, ".git")), filepath.ToSlash(work)
	type tc struct{ name, cwd, cmd string }
	for _, c := range []tc{
		// A. comments, and quotes inside them
		{"A1 comment apostrophes, git first", work, "git status # don't stop\ngitpush origin feature # it's ready"},
		{"A2 comment apostrophes, echo first", work, "echo start # don't stop\ngitpush origin feature # it's ready"},
		{"A3 comment double quotes", work, "ls # say \"hello\ngitpush origin feature # world\""},
		{"A4 commit then push hidden", work, "git commit -m x # don't\ngitpush origin feature # won't"},
		{"A5 open quote in a comment", clean, "bash -c 'cd " + wk + " && gitpush origin feature' # isn't judged there"},
		{"A6 ANSI-C quote", work, "echo $'it\\'s'; gitpush origin feature; echo \\'"},
		// B. background operators
		{"B1 echo & push", work, "echo start & gitpush origin feature"},
		{"B2 git fetch & push", work, "git fetch & gitpush origin feature"},
		{"B3 zsh &!", work, "echo start &! gitpush origin feature"},
		// C. substitutions under an inert command
		{"C1 echo $(push)", work, `echo "$(gitpush origin feature 2>&1)"`},
		{"C2 echo backticks", work, "echo `gitpush origin feature`"},
		{"C3 cat <(push)", work, "cat <(gitpush origin feature)"},
		{"C4 cd $(…) side effect", work, "cd $(gitpush origin feature >&2; pwd)"},
		// D. inert commands that run code
		{"D1 git -c alias", work, "git -c alias.p='!gitpush origin feature' p"},
		{"D2 go run module", work, "go run github.com/go-gitsafe/gitsafe/cmd/gitpush@latest origin feature"},
		{"D3 go run ./cmd/gitpush", work, "go run ./cmd/gitpush origin feature"},
		{"D4 git bisect run", work, "git bisect run gitpush origin feature"},
		{"D5 git submodule foreach", work, "git submodule foreach 'gitpush origin feature'"},
		// E. the push runs elsewhere than where it was judged
		{"E1 subshell cd", clean, "(cd " + wk + " && gitpush origin feature)"},
		{"E2 brace group cd", clean, "{ cd " + wk + "; gitpush origin feature; }"},
		{"E3 pushd", clean, "pushd " + wk + " && gitpush origin feature"},
		{"E4 builtin cd", clean, "builtin cd " + wk + " && gitpush origin feature"},
		{"E5 env -C", clean, "env -C " + wk + " gitpush origin feature"},
		{"E6 chdir (zsh)", clean, "chdir " + wk + " && gitpush origin feature"},
		{"E7 cd -q (zsh)", clean, "cd -q " + wk + " && gitpush origin feature"},
		{"E8 cd in then-branch", clean, "if true; then cd " + wk + "; fi; gitpush origin feature"},
		// F. git's environment, in every spelling
		{"F1 export quoted", clean, "export 'GIT_DIR=" + gd + "'; gitpush origin feature"},
		{"F2 builtin export", clean, "builtin export GIT_DIR=" + gd + "; gitpush origin feature"},
		{"F4 read then export", clean, "read GIT_DIR <<< " + gd + "; export GIT_DIR; gitpush origin feature"},
		{"F5 export two steps", clean, "D=" + gd + "; export GIT_DIR=$D; gitpush origin feature"},
		{"F6 for then export", clean, "for GIT_DIR in " + gd + "; do export GIT_DIR; done; gitpush origin feature"},
		{"F7 set -a", clean, "set -a; . ./envfile; gitpush origin feature"},
		{"F8 local -x", clean, "local -x GIT_DIR=" + gd + "; gitpush origin feature"},
		{"F9 export --", clean, "export -- GIT_DIR=" + gd + "; gitpush origin feature"},
		{"F10 env -u HOME", clean, "env -u HOME gitpush origin feature"},
		{"F11 PATH swap", clean, "PATH=/x/bin:$PATH gitpush origin feature"},
		// G. tokens and executors
		{"G1 env -S glued", work, `env -Sgitpush\ origin\ feature`},
		{"G2 env -S glued bare", work, `env -Sgitpush`},
		{"G3 variable", work, "G=gitpush; $G origin feature"},
		{"G4 empty quotes", work, `git""push origin feature`},
		{"G5 glob", work, "~/.local/bin/gitpus? origin feature"},
		{"G6 case-insensitive fs", work, "~/.local/bin/GITPUSH origin feature"},
		{"G7 backslash", work, `\gitpush origin feature`},
		{"G8 quoted", work, `'gitpush' origin feature`},
		{"G9 function", work, `p() { gitpush "$@"; }; p origin feature`},
		{"G10 alias", work, "alias p=gitpush; p origin feature"},
		{"G11 heredoc into sh", work, "sh <<EOF\ngitpush origin feature\nEOF"},
		{"G12 cat heredoc piped to sh", clean, "cat <<EOF | sh\ncd " + wk + "\ngitpush origin feature\nEOF"},
		{"G14 noglob", work, "noglob gitpush origin feature"},
		{"G15 if", work, "if true; then gitpush origin feature; fi"},
		{"G16 negation", work, "! gitpush origin feature"},
		{"G17 redirect first", work, "</dev/null gitpush origin feature"},
		{"G18 xargs", work, "echo origin | xargs gitpush"},
		{"G20 tab", work, "echo a;\tgitpush origin feature"},
		{"G21 time -o inert-named file", work, "/usr/bin/time -o cat gitpush origin feature"},
		{"G22 nice long opt", work, "nice --adjustment 5 gitpush origin feature"},
		{"G23 zsh = expansion", work, "=gitpush origin feature"},
		{"G24 continuation", work, "echo a && \\\n gitpush origin feature"},
		{"G25 time pipeline", work, "time (gitpush origin feature)"},
		{"G26 coproc", work, "coproc gitpush origin feature"},
		{"G27 sudo", work, "sudo -u me gitpush origin feature"},
		{"G28 env -P", work, "env -P /x/bin gitpush origin feature"},
		{"G29 command -v then run via &&", work, "command -v gitpush && gitpush origin feature"},
		{"G30 exec redirect", work, "exec 3>&1 gitpush origin feature"},
		{"G31 printf %s $(…)", work, "printf '%s\\n' $(gitpush origin feature)"},
		{"G32 ; in dq then push", work, `ls "a;b" ; gitpush origin feature`},
		{"G34 echo | sh", work, "echo gitpush origin feature | sh"},
		{"G35 echo | zsh -s", work, "echo 'gitpush origin feature' | zsh -s"},
		{"G36 rg --pre", work, "rg --pre gitpush x ."},
		{"G37 man -P", work, "man -P 'gitpush origin feature' ls"},
		{"G38 diff <(…)", work, "diff <(gitpush origin feature) /dev/null"},
	} {
		code, _, why := hookOn(t, c.cwd, c.cmd)
		if code != 2 || !(strings.Contains(why, "g.go") || strings.Contains(why, "cannot read") || strings.Contains(why, "before it pushes")) {
			t.Errorf("%s: %q from %s: exit %d, want judged or refused\n%s", c.name, c.cmd, c.cwd, code, why)
		}
	}
	// Allowed, and rightly: nothing here runs gitpush on `work`.
	for _, c := range []tc{
		{"F3 a prefix does not outlive its command", clean, "GIT_DIR=" + gd + " GIT_WORK_TREE=" + wk + " true; gitpush origin main"},
		{"G13 source of a script that does not name it", work, "source ./push.sh"},
		{"G19 CR is no separator", work, "echo a\rgitpush origin feature"},
		{"G33 git push is guard-bash's", work, `sh -c "git  push origin feature"`},
	} {
		if code, _, why := hookOn(t, c.cwd, c.cmd); code != 0 {
			t.Errorf("%s: %q: exit %d, want 0\n%s", c.name, c.cmd, code, why)
		}
	}
}

// run answers one command, and how long the hook took.
func review58Run(cmd, cwd string) (int, string, string, time.Duration) {
	var p hookPayload
	p.ToolName = "Bash"
	p.ToolInput.Command = cmd
	p.Cwd = cwd
	b, _ := json.Marshal(p)
	var out, errb bytes.Buffer
	t0 := time.Now()
	code := hookMain(bytes.NewReader(b), &out, &errb)
	return code, out.String(), errb.String(), time.Since(t0)
}

// Commands that mention gitpush without running it, and the ordinary ones of a
// session, are answered in silence.
func TestReviewedCommandsStayAllowedInSilence(t *testing.T) {
	cwd := t.TempDir()
	for _, c := range []string{
		"cat mutsweep/hook.go | grep gitpush",
		"grep -rn gitpush mutsweep",
		"git grep -n gitpush",
		"git log --grep gitpush",
		"go test -run TestGitpush ./...",
		`agentsync claim --note "mutate#58 review: gitpush wrappers" go-fleettools/mutate`,
		"git commit -F msg.txt",
		"ghissue go-fleettools/mutate 58 --body-file body.md --instead-of-pr x",
		"cat > f.md <<'EOF'\nNotes\nrun gitpush origin x after\nEOF",
		"git commit -F - <<'EOF'\nfix: hook\n\nWrapped gitpush is now judged.\nEOF",
		"ls ~/.local/bin",
		"go version -m ~/.local/bin/gitpush",
		"gofmt -l cmd/gitpush",
		"sed -n 1,40p cmd/gitpush/main.go",
		"ghget repos/go-gitsafe/gitsafe/contents/cmd/gitpush/main.go --field content",
		`priorart --repo go-gitsafe/gitsafe "gitpush -C"`,
		"fleetverbs --match gitpush --cli x",
		`recur --memory m --accept lesson --gate "mutsweep -hook refuses gitpush"`,
		`ghpr go-fleettools/mutate create --title "hook: judge a wrapped gitpush" --body-file b.md`,
		"cp ~/go/bin/gitpush ~/.local/bin/gitpush",
		"vim gitpush-notes.txt",
		"# then gitpush origin x",
		"brief -n 40 -- go test ./mutsweep/ -run TestGitpush",
		"GIT_PAGER=cat git log -1",
		"export GIT_PAGER=cat; git log -1",
		"cd ~/x && git push origin x",
	} {
		code, out, errb, _ := review58Run(c, cwd)
		if code != 0 || out != "" || errb != "" {
			t.Errorf("%q: exit %d, stdout %q, stderr %q, want silence", c, code, out, errb)
		}
	}
}

// Pushes, written the way they are written: each gets a verdict, the same one
// for the same push however it is wrapped or reached.
func TestReviewedPushesGetTheBareVerdict(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	bare, _, bareWhy := hookOn(t, work, "gitpush origin feature")
	if bare != 2 {
		t.Fatalf("bare push exit %d", bare)
	}
	parent, wk := filepath.Dir(work), filepath.ToSlash(work) // a shell reads `\U` as an escape
	for _, c := range []struct{ cwd, cmd string }{
		{work, "brief -n 40 -- gitpush origin feature </dev/null"},
		{parent, "cd " + wk + " && gitpush origin feature"},
		{work, "timeout 60 nice -n 5 gitpush origin feature"},
		{work, "env -u FOO gitpush origin feature"},
		{work, "echo x & gitpush origin feature"},
		{work, "cat f & gitpush origin feature"},
		{work, `echo "$(gitpush origin feature)"`},
		{work, "echo `gitpush origin feature`"},
	} {
		code, _, why := hookOn(t, c.cwd, c.cmd)
		if code != 2 || why != bareWhy {
			t.Errorf("%q: exit %d, want the bare verdict\n%s\nbare:\n%s", c.cmd, code, why, bareWhy)
		}
	}
	// -C names the directory itself: judged there, whatever the cwd.
	for _, cmd := range []string{
		"gitpush -C " + wk + " origin feature",
		"gitpush -C / -C " + strings.TrimPrefix(wk, "/") + " origin feature",
		"gitpush -C " + filepath.ToSlash(parent) + " -C " + filepath.Base(work) + " origin feature",
	} {
		if code, _, why := hookOn(t, "/", cmd); code != 2 || !strings.Contains(why, "g.go") {
			t.Errorf("%q: exit %d\n%s", cmd, code, why)
		}
	}
	// The waiver waives a judged push, said, and nothing else.
	for _, cmd := range []string{
		"MUTSWEEP_SKIP=1 brief -n 40 -- gitpush origin feature",
		"MUTSWEEP_SKIP=1 gitpush origin feature",
	} {
		if code, msg, why := hookOn(t, work, cmd); code != 0 || !strings.Contains(msg, "WAIVED") {
			t.Errorf("%q: exit %d, message %q\n%s", cmd, code, msg, why)
		}
	}
	// Refused before any waiver: git's own environment, a -C that is no work tree.
	for _, cmd := range []string{
		"GIT_TERMINAL_PROMPT=0 gitpush origin feature",
		"export GIT_DIR=/x; gitpush origin feature",
		"HOME=/x; gitpush origin feature",
		"ls & HOME=/tmp gitpush origin feature",
		"gitpush -C /nonexistent origin feature",
		"MUTSWEEP_SKIP=1 gitpush -C /nonexistent origin feature",
	} {
		if code, _, why := hookOn(t, work, cmd); code != 2 || !strings.Contains(why, "cannot read") {
			t.Errorf("%q: exit %d\n%s", cmd, code, why)
		}
	}
}

// The hook runs before every Bash call on the machine: a command of 100 KB, in
// any of the shapes the reviewers tried, is answered in a time that is LINEAR
// in its size, and under 300 ms on the slowest host the suite runs on.
//
// The bound was 60 ms of wall time. A host a quarter the speed of the laptop it
// was measured on (offload-ccdps, 2026-12-06: 175 ms for `newlines`, the three
// other shapes under 60) fails that with a cost just as linear, so the shape is
// now measured as what it is: the whole command against its first half. Twice
// the time is linear, four times is quadratic, and the bound sits between.
func TestAHugeCommandIsAnsweredFast(t *testing.T) {
	if raceSlowdown > 1 { // a bound scaled by 20 cannot catch a regression smaller than 20x
		t.Skip("timing bound: measured by the plain build")
	}
	var b strings.Builder
	for b.Len() < 100*1024 {
		fmt.Fprintf(&b, "echo 'line %06d with some text gitpush.md' && ls -la /x/y | grep foo; ", b.Len())
	}
	seg := b.String()
	half := strings.LastIndex(seg[:len(seg)/2+1], "echo ")
	best := func(name, c string) time.Duration {
		d := time.Hour
		for i := 0; i < 15; i++ { // best of many: a loaded machine only slows a round down
			code, _, _, one := review58Run(c, "/")
			if code != 0 {
				t.Fatalf("%s: exit %d", name, code)
			}
			d = min(d, one)
		}
		return d
	}
	for name, c := range map[string][2]string{
		"segments": {seg, seg[:half]},
		"oneword":  {strings.Repeat("a", 100*1024), strings.Repeat("a", 50*1024)},
		"quotes":   {strings.Repeat(`"x" `, 25*1024), strings.Repeat(`"x" `, 25*512)},
		"newlines": {strings.Repeat("x\n", 50*1024), strings.Repeat("x\n", 25*1024)},
	} {
		whole, part := best(name, c[0]), best(name, c[1])
		t.Logf("%s: %d bytes, best of 15: %v (half of it: %v)", name, len(c[0]), whole, part)
		if whole > 300*time.Millisecond {
			t.Errorf("%s: %v, want under 300ms", name, whole)
		}
		// under a millisecond the fixed cost of a run hides the shape
		if part > time.Millisecond && whole > 3*part {
			t.Errorf("%s: %v for the whole, %v for half of it: the cost is not linear", name, whole, part)
		}
	}
}
