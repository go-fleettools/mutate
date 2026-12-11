package main

import (
	"errors"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// blackHoles adds two remotes whose server accepts the connection and never
// answers: a git call to either waits until it is killed.
func blackHoles(t *testing.T, work string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	conns := make(chan net.Conn, 16)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			conns <- c
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		for len(conns) > 0 {
			(<-conns).Close()
		}
	})
	for _, n := range []string{"bh1", "bh2"} {
		gitIn(t, work, "remote", "add", n, "http://"+ln.Addr().String()+"/"+n)
	}
}

// The whole judgement has ONE deadline, shared by every call: two silent
// remotes are asked at once, and the hook refuses, naming them, instead of
// outliving the 30 s after which Claude Code lets the tool call through.
func TestTwoBlackHoledRemotesRefuseWithinTheDeadline(t *testing.T) {
	work, _ := orphanDeleted(t)
	blackHoles(t, work)
	old := hookDeadline
	hookDeadline = time.Now().Add(2 * time.Second)
	t.Cleanup(func() { hookDeadline = old })
	start := time.Now()
	fp := forkPoint(work, "origin")
	if d := time.Since(start); d > 6*time.Second {
		t.Errorf("forkPoint took %v with a 2 s deadline: the calls are not parallel or not bounded", d)
	}
	if fp.ok || !strings.Contains(fp.said, "bh1") || !strings.Contains(fp.said, "bh2") || !strings.Contains(fp.said, "deadline") {
		t.Errorf("fp = %+v, want a refusal naming bh1, bh2 and the deadline", fp)
	}
}

// The hook itself sets the deadline: a refusal (exit 2) well inside the budget.
func TestTheHookRefusesWhenItsBudgetRunsOut(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t) // a merge base exists: the remotes are asked, for the range
	blackHoles(t, work)
	old := hookBudget
	hookBudget = 2 * time.Second
	t.Cleanup(func() { hookBudget = old })
	start := time.Now()
	code, _, why := hookOn(t, work, "gitpush origin feature")
	if d := time.Since(start); d > 8*time.Second {
		t.Errorf("the hook took %v with a 2 s budget", d)
	}
	if code != 2 || !strings.Contains(why, "deadline") {
		t.Errorf("exit %d, %q: want a refusal naming the deadline", code, why)
	}
	if !hookDeadline.IsZero() {
		t.Errorf("the deadline outlived the hook")
	}
}

// A call that fails once the deadline passed is a refusal too, not a pass.
func TestAGitCallAfterTheDeadlineFails(t *testing.T) {
	work, _ := orphanDeleted(t)
	old := hookDeadline
	hookDeadline = time.Now().Add(-time.Second)
	t.Cleanup(func() { hookDeadline = old })
	if _, err := gitOut(work, "status"); !errors.Is(err, errDeadline) {
		t.Errorf("err = %v, want the deadline error", err)
	}
}

// An address git cannot read is no identity: as the destination it refuses, as
// another remote it cannot vouch.
func TestAnUnreadableAddressNeverSwitchesTheCheckOff(t *testing.T) {
	work := orphanPushed(t)
	withGit(t, func(args []string) ([]byte, error, bool) {
		if len(args) > 1 && args[0] == "remote" && args[1] == "get-url" {
			return nil, errors.New("boom"), true
		}
		return nil, nil, false
	})
	if fp := forkPoint(work, "origin"); fp.ok || !strings.Contains(fp.said, "cannot be read") {
		t.Errorf("an unreadable destination: %+v", fp)
	}
}

func TestAnUnreadableRemoteCannotVouch(t *testing.T) {
	work := orphanPushed(t)
	if fp := forkPoint(work, "origin"); !fp.ok {
		t.Fatalf("control: upstream holds the tag commit: %+v", fp)
	}
	withGit(t, func(args []string) ([]byte, error, bool) {
		if len(args) > 3 && args[0] == "remote" && args[1] == "get-url" && args[len(args)-1] == "upstream" {
			return nil, errors.New("boom"), true
		}
		return nil, nil, false
	})
	if fp := forkPoint(work, "origin"); fp.ok {
		t.Errorf("a remote whose address cannot be read vouched: %+v", fp)
	}
}

// A URL that insteadOf rewrites to a local path (or file://) is a disk, not
// "another server": it never vouches, whatever the configured URL says.
func TestAnInsteadOfToALocalPathNeverVouches(t *testing.T) {
	work, tag := orphanDeleted(t)
	old := isNetworkURL
	isNetworkURL = realNetworkURL
	t.Cleanup(func() { isNetworkURL = old })
	originBare := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	gitIn(t, work, "config", "url."+originBare+".insteadOf", "https://example.invalid/me/fork")
	gitIn(t, work, "remote", "set-url", "origin", "https://example.invalid/me/fork")
	upBare := filepath.Join(t.TempDir(), "up.git")
	gitIn(t, filepath.Dir(upBare), "init", "--bare", "-b", "main", upBare)
	gitIn(t, work, "push", upBare, tag+":refs/heads/tag")
	gitIn(t, work, "config", "url."+upBare+".insteadOf", "https://example.invalid/up/x")
	gitIn(t, work, "remote", "add", "upstream", "https://example.invalid/up/x")
	if fp := forkPoint(work, "origin"); fp.ok {
		t.Errorf("a local bare repository behind insteadOf vouched: %+v", fp)
	}
	gitIn(t, work, "config", "url.file://"+upBare+".insteadOf", "https://example.invalid/up/x")
	gitIn(t, work, "config", "--unset", "url."+upBare+".insteadOf")
	if fp := forkPoint(work, "origin"); fp.ok {
		t.Errorf("a file:// URL vouched: %+v", fp)
	}
}

func TestNormalURLRound7(t *testing.T) {
	for _, p := range [][2]string{
		{"ssh://git@ssh.github.com:443/o/r.git", "https://github.com/o/r"},
		{"git@ssh.github.com:o/r.git", "git@github.com:o/r"},
		{"https://github.com/O/R.GIT", "https://github.com/o/r"},
		{"https://ghe.corp/o/r.GIT", "https://ghe.corp/o/r"},
	} {
		if a, b := normalURL(p[0]), normalURL(p[1]); a != b {
			t.Errorf("%q -> %q, %q -> %q: want one address", p[0], a, p[1], b)
		}
	}
}
