package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Round-3 opus review (c) of #58 at 1a1a8a4. The commit message is a store the
// hook takes for data (`git commit -m 'gitpush …'`, gitInert, hookinert.go:207),
// and git's own configuration names the program that runs it: core.editor (or
// sequence.editor) = sh runs .git/COMMIT_EDITMSG as a script. No variable is
// set, so neither runsProgramEnv nor the gitVar rule (hookwrap.go:400) is
// involved; a git global option makes the statement non-inert, but the rule at
// hookwrap.go:1075 asks that the STATEMENT names gitpush, and it does not.
func r3cLines(push string) []string {
	store := `git commit -q --allow-empty -m '` + push + `'; `
	return []string{
		store + `git -c core.editor=sh commit -q --allow-empty --amend`,
		store + `git config core.editor sh; git commit -q --allow-empty --amend`,
	}
}

func TestR3cOpusGitConfigEditorRunsTheStoredMessage(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	for _, cmd := range r3cLines("gitpush origin HEAD") {
		if code, _, errOut := hookOn(t, work, cmd); code != 2 {
			t.Errorf("R3c %q: exit %d, want 2; stderr:\n%s", cmd, code, head(errOut))
		}
	}
}

// Witness with a harmless stand-in, under zsh and bash.
func TestR3cOpusGitConfigEditorRunsUnderTheShell(t *testing.T) {
	for _, sh := range []string{"zsh", "bash"} {
		shell, err := exec.LookPath(sh)
		if err != nil {
			t.Logf("%s: not installed", sh)
			continue
		}
		for i := range r3cLines("") {
			dir := t.TempDir()
			marker := filepath.Join(dir, "ran")
			gitIn(t, dir, "init", "-q", "-b", "main", dir)
			c := exec.Command(shell, "-c", r3cLines("touch " + marker)[i])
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
				t.Errorf("%s line %d: stand-in did not run (%v); output:\n%s", sh, i, err, out)
			}
		}
	}
}
