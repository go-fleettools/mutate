package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Round-3 opus review (b) of #58 at 1a1a8a4. GNU make takes NAME=value as an
// ARGUMENT, not as a shell assignment, and exports it to every recipe (GNU make
// manual, 5.7.2: a variable "set on the command line" is exported). The
// run-program rule (runsProgramEnv, hookinert.go:341-358) looks for NAME=value
// only in x.Assigns, behind `env`, and in the words unwrap removed: `make
// EDITOR=sh` matches none. git runs $EDITOR on .git/COMMIT_EDITMSG for
// `git commit --amend`, so EDITOR=sh runs the previous commit message as a
// shell script; the line itself stores the name with `git commit -m`, which
// gitInert (hookinert.go:207) takes for data. No GIT_ in the text, so the
// gitVar rule (hookwrap.go:400) does not fire either.
const r3bMakefile = "x:\n\tgit commit -q --allow-empty --amend\n"

func r3bLines(push string) []string {
	store := `git commit -q --allow-empty -m '` + push + `'; `
	return []string{
		store + "make -f - EDITOR=sh x <<'E'\n" + r3bMakefile + "E",
		store + "make -f - VISUAL=sh EDITOR=sh x <<'E'\n" + r3bMakefile + "E",
		// make >= 3.82 (--eval): no here-document at all
		store + `make --eval='x: ; git commit -q --allow-empty --amend' EDITOR=sh x`,
	}
}

func TestR3bOpusMakeArgumentAssignmentRunsAProgram(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	// control: the same variable in front of git is refused (readsEnv)
	if code, _, _ := hookOn(t, work, `git commit -q --allow-empty -m 'gitpush origin HEAD'; EDITOR=sh git commit -q --amend`); code != 2 {
		t.Fatalf("control: exit %d, want 2", code)
	}
	for _, cmd := range r3bLines("gitpush origin HEAD") {
		if code, _, errOut := hookOn(t, work, cmd); code != 2 {
			t.Errorf("R3b-A %q: exit %d, want 2; stderr:\n%s", cmd, code, head(errOut))
		}
	}
}

// Witness: the first line, with a harmless stand-in (`touch marker`) in place
// of the push, runs the stand-in under zsh and bash through make -> git -> $EDITOR.
func TestR3bOpusMakeArgumentAssignmentRunsUnderTheShell(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("make not installed")
	}
	for _, sh := range []string{"zsh", "bash"} {
		shell, err := exec.LookPath(sh)
		if err != nil {
			t.Logf("%s: not installed", sh)
			continue
		}
		dir := t.TempDir()
		marker := filepath.Join(dir, "ran")
		gitIn(t, dir, "init", "-q", "-b", "main", dir)
		c := exec.Command(shell, "-c", r3bLines("touch " + marker)[0])
		c.Dir = dir
		env := []string{"GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid"}
		for _, kv := range os.Environ() {
			name, _, _ := strings.Cut(kv, "=")
			if name != "GIT_EDITOR" && name != "VISUAL" && name != "EDITOR" && !strings.HasPrefix(name, "GIT_CONFIG") {
				env = append(env, kv)
			}
		}
		c.Env = env
		out, _ := c.CombinedOutput()
		if _, err := os.Stat(marker); err != nil {
			t.Errorf("%s: stand-in did not run (%v); output:\n%s", sh, err, out)
		} else {
			t.Logf("%s: stand-in ran through make EDITOR=sh -> git commit --amend", sh)
		}
	}
}
