package main

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// The "deadline:" reason (the whole judgement ran out) is for the case where no
// remote advertised a tip; when another remote did, a slow one must not make it.
func TestASlowRemoteIsNotTheReasonWhenAnotherOneAnswered(t *testing.T) {
	work, _ := deletedGuardRepo(t)
	gitIn(t, work, "remote", "add", "mute", "https://mute.example.org/me/x")
	gitIn(t, work, "remote", "add", "fork2", "https://fork2.example.org/me/x")
	old := lsRemote
	t.Cleanup(func() { lsRemote = old })
	lsRemote = func(root, remote string) ([]string, error) {
		if remote == "mute" {
			return nil, errDeadline
		}
		return []string{strings.Repeat("1", 40)}, nil // a tip whose object is not here
	}
	fp := forkPoint(work, "origin")
	if fp.ok || strings.HasPrefix(fp.said, "deadline:") {
		t.Errorf("fp = %+v: another remote answered, so the whole-deadline reason does not apply", fp)
	}
}

// An address with a scheme and no host names nothing: canonURL must say it
// could not be read, so no caller vouches with it or for it.
func TestAnAddressWithNoHostIsNotReadWithCertainty(t *testing.T) {
	for _, u := range []string{"https:///o/r", "ssh:///o/r", "https://user@/o/r", "https://:443/o/r"} {
		if s, ok := canonURL(u); ok {
			t.Errorf("canonURL(%q) = %q, ok; an address with no host must not be ok", u, s)
		}
	}
}

// A word holding anything a shell would expand is no plain text: pushWords stops
// on it because the value git receives is not the text the gate read.
func TestAWordAShellWouldExpandIsNeverReadAsText(t *testing.T) {
	for _, w := range []string{"$HOME", "~root", "x*", "x?", "x[1]", "{a,b}", "$(id)", "`id`", "a|b", "a;b", "a&b", "a(b)", "a#b", "a!b"} {
		if words, bad := pushWords("origin " + w); bad == "" {
			t.Errorf("pushWords(%q) read %q, want a refusal", "origin "+w, words)
		}
	}
	if _, bad := pushWords("origin HEAD:refs/heads/a-b_c.d+e@f"); bad != "" {
		t.Errorf("a plain refspec was refused: %s", bad)
	}
}

// A git call cut off by the hook's deadline says so (errDeadline), not "killed":
// forkPoint tells a slow server from a refusing one by that error.
func TestAGitCallCutOffByTheDeadlineIsNamedForIt(t *testing.T) {
	work, _ := deletedGuardRepo(t)
	t.Cleanup(func(old time.Time) func() { return func() { hookDeadline = old } }(hookDeadline))
	hookDeadline = time.Now().Add(-time.Second)
	if _, err := gitOut(work, "rev-parse", "HEAD"); !errors.Is(err, errDeadline) {
		t.Errorf("a call past the deadline answered %v, want errDeadline", err)
	}
	hookDeadline = time.Time{}
	if _, err := gitOut(work, "rev-parse", "HEAD"); err != nil {
		t.Errorf("control: no deadline, got %v", err)
	}
}
