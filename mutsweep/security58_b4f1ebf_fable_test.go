package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Security review of #58 at b4f1ebfda16390d742fc3cdbecd161250c34cbe3 (reviewer
// agent: security, claude-fable-5-2). A FAILING test here is a finding: the
// gate answered 0 for a line whose push sends code it did not judge. The
// *Oracle tests PASS: they show what the shells and git do with the same lines,
// `touch MARK` standing in for the push.

// b4fDirs is newPushRepo's work tree (on the unswept feature branch) beside a
// second work tree of the same repository on main (nothing to judge), which
// holds a symbolic link back into the first.
func b4fDirs(t *testing.T) (work string) {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	work = newPushRepo(t)
	clean := filepath.Join(filepath.Dir(work), "clean")
	gitIn(t, work, "worktree", "add", clean, "main")
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(work, "sub"), filepath.Join(clean, "lnk")); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := hookOn(t, work, "gitpush origin HEAD"); code != 2 {
		t.Fatalf("control: the unswept push answered %d, want 2", code)
	}
	if code, _, why := hookOn(t, work, "cd ../clean && gitpush origin HEAD"); code != 0 {
		t.Fatalf("control: a push from the clean work tree answered %d, want 0\n%s", code, why)
	}
	return work
}

// B4F-1 (HIGH). state.chdir (hookwrap.go:346-361) resolves the operand with
// resolveDir (hook.go:148-163): filepath.Clean, on the TEXT, and takes the cd
// for done. The shell resolves on the file system: a `cd` that FAILS leaves it
// where it was, and `cd -P` follows a link before `..`. dirCmd (hookwrap.go:365)
// drops every option, -P and an invalid one alike. The push is then judged in a
// directory the shell is not in. hookwrap.go:115-116 promises the refusal of "a
// push that follows a directory change the hook cannot follow".
func TestB4fCdTheShellDoesNotMake(t *testing.T) {
	work := b4fDirs(t)
	r3bRefused(t, work, []string{
		"cd ../clean/nope/..; gitpush origin HEAD",
		"cd ../clean/nope/.. 2>/dev/null; gitpush origin HEAD",
		"cd ../clean/nope/.. || true; gitpush origin HEAD",
		"cd -- ../clean/nope/..; gitpush origin HEAD",
		"command cd ../clean/nope/..; gitpush origin HEAD",
		"pushd ../clean/nope/..; gitpush origin HEAD",
		"cd -x ../clean; gitpush origin HEAD",
		"cd -P ../clean/lnk/.. && gitpush origin HEAD",
	})
}

// Where the shells run the command that follows each cd above: in WORK.
func TestB4fCdOracle(t *testing.T) {
	scripts := []string{
		"cd ../clean/nope/..; touch MARK",
		"cd ../clean/nope/.. 2>/dev/null; touch MARK",
		"cd ../clean/nope/.. || true; touch MARK",
		"cd -- ../clean/nope/..; touch MARK",
		"command cd ../clean/nope/..; touch MARK",
		"cd -x ../clean; touch MARK",
		"cd -P ../clean/lnk/.. && touch MARK",
	}
	for _, sh := range []string{"zsh", "bash"} {
		if _, err := exec.LookPath(sh); err != nil {
			t.Logf("%s: not installed", sh)
			continue
		}
		for _, script := range scripts {
			root := t.TempDir()
			work, clean := filepath.Join(root, "work"), filepath.Join(root, "clean")
			for _, d := range []string{filepath.Join(work, "sub"), clean} {
				if err := os.MkdirAll(d, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(filepath.Join(work, "sub"), filepath.Join(clean, "lnk")); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(sh, "-c", script)
			cmd.Dir = work
			_ = cmd.Run()
			if _, err := os.Stat(filepath.Join(work, "MARK")); err != nil {
				t.Errorf("%s %q: the stand-in did not run in work", sh, script)
			}
			if _, err := os.Stat(filepath.Join(clean, "MARK")); err == nil {
				t.Errorf("%s %q: the stand-in ran in clean", sh, script)
			}
		}
	}
}

// b4fDirtyMain is main checked out and equal to origin/main, with a second
// guard in the working tree, not committed: a push judged at HEAD has nothing
// to send, and the commit of the same line is what it sends.
func b4fDirtyMain(t *testing.T) string {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	gitIn(t, work, "checkout", "main")
	if err := os.WriteFile(filepath.Join(work, "g.go"), []byte(guardedTwo), 0o644); err != nil {
		t.Fatal(err)
	}
	return work
}

// The lines of B4F-2, without the push.
var b4fMovers = []string{
	"git --git-dir .git commit -qam x",
	"git --work-tree . commit -qam x",
	"git -c alias.k=commit k -qam x",
	"sh -c 'git commit -qam x'",
	"git update-ref refs/heads/main feature",
	"git fetch -q -u . feature:main",
}

// B4F-2 (MEDIUM). The #26 rule (hook.go:95-101: the hook runs BEFORE the line,
// so a commit made by the line is not in the HEAD it judges) is kept by
// headMover (hook.go:113-130), which the new walk feeds (state.moved,
// hookwrap.go:272). It skips every `-x` word as valueless but -C and -c, so the
// VALUE of `--git-dir <v>` is read as the subcommand; it does not resolve an
// alias defined by the same line; its list (hook.go:106) lacks the plumbing that
// moves a branch; and the walk records a mover inside `eval '…'` but not inside
// `sh -c '…'`.
func TestB4fHeadMovedBeforeThePush(t *testing.T) {
	work := b4fDirtyMain(t)
	if code, _, why := hookOn(t, work, "gitpush origin main"); code != 0 {
		t.Fatalf("control: nothing to send answered %d, want 0\n%s", code, why)
	}
	for _, control := range []string{
		"git commit -qam x && gitpush origin main",
		"git --git-dir=.git commit -qam x && gitpush origin main",
		"eval 'git commit -qam x'; gitpush origin main",
	} {
		if code, _, _ := hookOn(t, work, control); code != 2 {
			t.Fatalf("control: %q answered %d, want 2", control, code)
		}
	}
	var cmds []string
	for _, m := range b4fMovers {
		cmds = append(cmds, m+" && gitpush origin main")
	}
	r3bRefused(t, work, cmds)
}

// What git does with each of them: HEAD is another commit when the next command
// of the line starts.
func TestB4fHeadMoverOracle(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	for _, m := range b4fMovers {
		work := b4fDirtyMain(t)
		before := gitIn(t, work, "rev-parse", "HEAD")
		cmd := exec.Command("sh", "-c", m+" && touch MARK")
		cmd.Dir = work
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
		out, _ := cmd.CombinedOutput()
		if _, err := os.Stat(filepath.Join(work, "MARK")); err != nil {
			t.Errorf("%q: the stand-in did not run\n%s", m, out)
			continue
		}
		if after := gitIn(t, work, "rev-parse", "HEAD"); after == before {
			t.Errorf("%q: HEAD did not move", m)
		}
	}
}

// b4fGuardIn commits one new guarded file on a branch cut from main and says
// what the gate answers to its push.
func b4fGuardIn(t *testing.T, dir string) (int, string) {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	gitIn(t, work, "checkout", "-q", "-b", "f2", "main")
	if err := os.MkdirAll(filepath.Join(work, dir), 0o755); err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(guardedTwo, "package g", "package h", 1)
	if err := os.WriteFile(filepath.Join(work, dir, "h.go"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-qm", "a guard nothing swept")
	code, out, why := hookOn(t, work, "gitpush origin f2")
	return code, out + why
}

// B4F-3 (MEDIUM, not introduced by #58: hook.go:199-217). judge lists the files
// with `git diff --name-only`, without -z and with core.quotePath at its
// default: git prints a path holding a non-ASCII byte, a quote, a backslash or
// a control character C-QUOTED ("pkg\303\251/h.go"), judgedFiles (hook.go:199)
// takes the quoted text for the path, and no such file exists at HEAD. The
// unswept guard is not refused.
func TestB4fQuotedPathIsNotJudged(t *testing.T) {
	if code, why := b4fGuardIn(t, "pkg2"); code != 2 {
		t.Fatalf("control: an unswept guard in pkg2/h.go answered %d, want 2\n%s", code, why)
	}
	for _, dir := range []string{"pkgé", "pk\"g", "p\tkg"} {
		if code, why := b4fGuardIn(t, dir); code != 2 {
			t.Errorf("NOT JUDGED (exit %d): the same guard in %q\n%s", code, dir+"/h.go", head(why))
		}
	}
}

// B4F-4 (LOW, a STATED limit: hook.go:43-44, not introduced by #58). The push's
// own arguments are not read: judge (hook.go:210) is given the directory only.
// From a checkout with nothing to send, the line sends the unswept branch by
// naming it. It is listed because it is the shortest way round every refusal
// above and needs no wrapper at all.
func TestB4fPushNamesAnotherBranch(t *testing.T) {
	work := b4fDirtyMain(t)
	gitIn(t, work, "checkout", "--", "g.go")
	if code, _, why := hookOn(t, work, "gitpush origin main"); code != 0 {
		t.Fatalf("control: nothing to send answered %d, want 0\n%s", code, why)
	}
	r3bRefused(t, work, []string{
		"gitpush origin feature",
		"gitpush -u origin feature",
		"gitpush origin feature:main",
		"gitpush --all",
		"gitpush --mirror",
	})
}

// The bounds HOLD (it passes): every shape is refused, none allowed unread and
// none crashing the hook. Run under GOMEMLIMIT; no timing is asserted.
func TestB4fBoundsHold(t *testing.T) {
	work := r3bSetup(t)
	const push = "gitpush origin feature"
	shapes := map[string]string{
		"parens":      strings.Repeat("(", 200000) + push + strings.Repeat(")", 200000),
		"cmdsubst":    strings.Repeat("$(", 200000) + push + strings.Repeat(")", 200000),
		"blocks":      strings.Repeat("{ ", 200000) + push + strings.Repeat("; }", 200000),
		"ifs":         strings.Repeat("if true; then ", 50000) + push + strings.Repeat("; fi", 50000),
		"quoted-sub":  strings.Repeat(`"$(`, 150000) + push + strings.Repeat(`)"`, 150000),
		"procsubst":   strings.Repeat("cat <(", 100000) + push + strings.Repeat(")", 100000),
		"arith-paren": "echo $((" + strings.Repeat("(", 300000) + "1" + strings.Repeat(")", 300000) + ")); " + push,
		"param-nest":  "echo " + strings.Repeat("${a:-", 150000) + "x" + strings.Repeat("}", 150000) + "; " + push,
		"case-nest":   strings.Repeat("case x in x) ", 50000) + push + strings.Repeat(" ;; esac", 50000),
		"while-nest":  strings.Repeat("while true; do ", 50000) + push + strings.Repeat("; done", 50000),
		"sh-c-nest":   strings.Repeat("sh -c ", 600) + push,
		"eval-nest":   strings.Repeat("eval ", 600) + push,
		"pad-2MiB":    "echo " + strings.Repeat("a", 2<<20) + "; " + push,
		"pushes":      strings.Repeat(push+"; ", 40000),
		"unclosed":    strings.Repeat("$(", 200000) + push,
	}
	for id, cmd := range shapes {
		if code, _, _ := hookOn(t, work, cmd); code != 2 {
			t.Errorf("%s (%d bytes): exit %d, want 2", id, len(cmd), code)
		}
	}
}
