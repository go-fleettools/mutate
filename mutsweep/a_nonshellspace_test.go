package main

// A shell splits a command line on space, tab and newline only. A reader that
// splits on other whitespace sees a different line from the one git receives, so
// a push could be scored delete-only while git pushes the branch. These tests
// hold the gate to the shell's rule and to a configured remote.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNonShellSpaceNeverMakesAPushADeletion(t *testing.T) {
	for _, sp := range []string{" ", " ", " ", "　", "\v", "\f", "\r", "\u0085"} {
		t.Run(fmt.Sprintf("U+%04X", []rune(sp)[0]), func(t *testing.T) {
			work, _ := removalRepoFor(t)
			realHostRules(t)
			code, _, why := hookOn(t, work, "gitpush origin feat2")
			if code != 2 || !strings.Contains(why, "refusal removed") {
				t.Fatalf("control: exit %d, want the removal refused: %s", code, why)
			}
			dst := filepath.Join(t.TempDir(), "dst.git")
			gitIn(t, work, "init", "--bare", "-b", "main", dst)
			name := "evil" + sp + ":x"
			gitIn(t, work, "config", "remote."+name+".url", dst)
			line := "gitpush " + name
			code, msg, why := hookOn(t, work, line)
			if sp != " " && code == 0 {
				t.Errorf("a word holding non-shell whitespace was not judged: exit %d", code)
			}
			if _, err := exec.LookPath("zsh"); err != nil {
				t.Skip("zsh absent: the gate half ran, the expansion half did not")
			}
			sh := exec.Command("zsh", "-f", "-c", "git -c core.hooksPath="+os.DevNull+" push "+name)
			sh.Dir = work
			_, _ = sh.CombinedOutput()
			head := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
			got, _ := exec.Command("git", "-C", dst, "rev-parse", "--verify", "--quiet", "refs/heads/feat2").Output()
			if code == 0 && strings.TrimSpace(string(got)) == head {
				t.Errorf("BYPASS: the hook allowed %q (%s) and git pushed HEAD", line, msg+why)
			}
		})
	}
}
