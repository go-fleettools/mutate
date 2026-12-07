package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Round-3 opus review of #58 at 28caa88 (R3-A, sibling of R2-A). `keeping`
// walks Assign, WordIter items and here-documents; a value can also be kept
// in the POSITIONAL PARAMETERS (`set -- "$_"`, set is a quiet builtin, so the
// expansion rule of `call` skips it) and moved into a variable by a loop with
// no word list (`for NAME; do`), whose WordIter has no items. Under `set -a`,
// `read` and `for` targets are exported; neither is checked by runsProgram,
// so GIT_CONFIG_* reach git from make's recipe.
const r3Bypass = `set -a; read GIT_CONFIG_COUNT GIT_CONFIG_KEY_0 <<< "1 core.fsmonitor"; echo 'gitpush origin feature #' >/dev/null; set -- "$_"; for GIT_CONFIG_VALUE_0; do make; done`

func TestR3OpusPositionalRelayReachesGitThroughMake(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	for _, cmd := range []string{
		r3Bypass,
		`echo 'gitpush origin feature #' >/dev/null; set -- "$_"; for CC; do export CC; make; done`,
	} {
		if code, _, errOut := hookOn(t, work, cmd); code != 2 {
			t.Errorf("R3-A (%q): exit %d, want 2; stderr:\n%s", cmd, code, head(errOut))
		}
	}
}

// Witness that the shell does run the kept text: the same line with a
// harmless stand-in (`touch marker`) in place of the push, under zsh and bash.
func TestR3OpusPositionalRelayRunsUnderTheShell(t *testing.T) {
	for _, sh := range []string{"zsh", "bash"} {
		shell, err := exec.LookPath(sh)
		if err != nil {
			t.Logf("%s: not installed", sh)
			continue
		}
		if _, err := exec.LookPath("make"); err != nil {
			t.Skip("make not installed")
		}
		dir := t.TempDir()
		marker := filepath.Join(dir, "ran")
		gitIn(t, dir, "init", "-q", "-b", "main", dir)
		if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte("all:\n\tgit status >/dev/null 2>&1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		line := `set -a; read GIT_CONFIG_COUNT GIT_CONFIG_KEY_0 <<< "1 core.fsmonitor"; echo 'touch ` + marker + ` #' >/dev/null; set -- "$_"; for GIT_CONFIG_VALUE_0; do make >/dev/null 2>&1; done`
		c := exec.Command(shell, "-c", line)
		c.Dir = dir
		c.Stdin = nil
		out, _ := c.CombinedOutput()
		if _, err := os.Stat(marker); err != nil {
			t.Errorf("%s: stand-in did not run (%v); output:\n%s", sh, err, out)
		} else {
			t.Logf("%s: stand-in ran through make -> git status -> core.fsmonitor", sh)
		}
	}
}
