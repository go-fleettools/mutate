package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// zsh reads `<->` and `<N-M>` as numeric globs, which expand to file names: the
// shell hands git one more refspec than the gate read. pushWords drops a word as
// a redirection only when it is a plain redirection form.
func TestNumericGlobIsNotARedirection(t *testing.T) {
	for _, w := range []string{"<->", "<1-5>", "<-9>", "2<->", "<*", ">$x", "<(x)"} {
		if _, bad := pushWords("known :junk " + w); bad == "" {
			t.Errorf("%q was read as a redirection", w)
		}
		if deletesOnly(t.TempDir(), "known :junk "+w) {
			t.Errorf("deletesOnly accepted %q", w)
		}
	}
	for _, w := range []string{"2>&1", ">&2", "<&0", ">&-", ">out.txt", "<in.txt", ">>log", "2>err"} {
		got, bad := pushWords("known :junk " + w)
		if bad != "" || len(got) != 2 {
			t.Errorf("%q: words %v, bad %q; want a dropped redirection", w, got, bad)
		}
	}
	for _, line := range []string{"known :junk > out", "known :junk >> out", "known :junk < in"} {
		got, bad := pushWords(line)
		if bad != "" || len(got) != 2 {
			t.Errorf("%q: words %v, bad %q", line, got, bad)
		}
	}
}

// A word is literal only when every byte is in a short whitelist; the rows are
// what a blacklist forgot in turn (`<->`, then `^`).
func TestOnlyAWhitelistedWordIsLiteral(t *testing.T) {
	for _, w := range []string{"^known", "*", "?", "[a]", "{a,b}", "~", "~root", "=cmd", "$x", "`x`", "!", "#", "a#", "a^b", "x,y", "a%b", "@{u}", "<->", "> ^x", ">", "a=b", "a:=cmd", "x=:=ls", "-f=:=ls"} {
		if _, bad := pushWords("known :junk " + w); bad == "" {
			t.Errorf("%q was read as plain text", w)
		}
		if deletesOnly(t.TempDir(), "known :junk "+w) {
			t.Errorf("deletesOnly accepted %q", w)
		}
		if deletesOnly(t.TempDir(), w+" :junk") {
			t.Errorf("deletesOnly accepted %q as the remote", w)
		}
	}
	for _, w := range []string{"known", "feat/x-1.2_y", "+ref", ":junk", "a@b", "--force-with-lease=ref:abc", "--push-option=a.b", "-f"} {
		if got, bad := pushWords(w); bad != "" || len(got) != 1 {
			t.Errorf("%q: words %v, bad %q; want one literal word", w, got, bad)
		}
	}
}

func TestR13NumericGlobIsNotARedirection(t *testing.T) {
	_, zerr := exec.LookPath("zsh")
	haveZsh := zerr == nil
	work, _ := removalRepoFor(t)
	realHostRules(t)
	code, _, why := hookOn(t, work, "gitpush origin feat2")
	if code != 2 || !strings.Contains(why, "refusal removed") {
		t.Fatalf("control: exit %d, want the removal refused: %s", code, why)
	}
	dst := filepath.Join(t.TempDir(), "dst.git")
	gitIn(t, work, "init", "--bare", "-b", "main", dst)
	gitIn(t, work, "remote", "add", "known", dst)
	gitIn(t, work, "push", "known", "main:refs/heads/junk")
	gitIn(t, work, "branch", "123")
	if err := os.WriteFile(filepath.Join(work, "123"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	args := "known :junk <->"
	code, msg, why := hookOn(t, work, "gitpush "+args)
	// The gate half asserts with or without zsh.
	if code == 0 {
		t.Errorf("the hook allowed %q (%s)", "gitpush "+args, msg+why)
	}
	if deletesOnly(work, args) {
		t.Errorf("deletesOnly accepted %q", args)
	}
	if !haveZsh {
		t.Skip("zsh absent: the expansion half (git receives file 123) is not run")
	}
	sh := exec.Command("zsh", "-f", "-c", "git -c core.hooksPath="+os.DevNull+" push "+args)
	sh.Dir = work
	_, _ = sh.CombinedOutput()
	head := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	got, _ := exec.Command("git", "-C", dst, "rev-parse", "--verify", "--quiet", "refs/heads/123").Output()
	if code == 0 && strings.TrimSpace(string(got)) == head {
		t.Errorf("BYPASS: the hook allowed %q and git pushed HEAD", "gitpush "+args)
	}
}
