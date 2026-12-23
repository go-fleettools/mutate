package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// Mutate#103, fourth review. The gate reads the command text; what the push sends
// can also come from git's configuration, from a ref moved earlier in the line, and
// the shell's redirections are not arguments of it.

// A, fail-open: `gitpush origin` names no refspec, so git sends what
// remote.origin.push says. The log must hold the tag it sends.
func TestReview103dAConfiguredRefspecPublishesATagTheLogMustHold(t *testing.T) {
	work := sweptNewAs(t, caught)
	logBegunLongAgo(t, work)
	gitIn(t, work, "tag", "v0")
	commitNew(t, work, newUnguarded, "--amend")
	gitIn(t, work, "config", "--add", "remote.origin.push", "refs/tags/*:refs/tags/*")
	if code, _, why := hookOn(t, work, "gitpush origin"); code != 0 {
		t.Fatalf("the push was refused: %d %s", code, why)
	}
	gitIn(t, work, "push", "origin")
	if got := removedOf(judged(t, work)); len(got) != 1 {
		t.Errorf("a tag sent by a configured refspec: removed = %q", got)
	}
}

// B, fail-open: a tag moved earlier in the same line is resolved by the hook before
// the line runs, so what the push sends is not what the hook read.
func TestReview103dARefMovedEarlierInTheLineIsPushed(t *testing.T) {
	work := sweptNewAs(t, caught)
	logBegunLongAgo(t, work)
	c := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	gitIn(t, work, "tag", "v0", "HEAD~1")
	commitNew(t, work, newUnguarded, "--amend")
	if code, _, why := hookOn(t, work, "git tag -f v0 "+c+" && gitpush -f origin v0"); code != 0 {
		t.Fatalf("the push was refused: %d %s", code, why)
	}
	gitIn(t, work, "tag", "-f", "v0", c)
	gitIn(t, work, "push", "-f", "origin", "v0")
	if got := removedOf(judged(t, work)); len(got) != 1 {
		t.Errorf("a tag moved in the same line: removed = %q", got)
	}
}

// C, fail-closed: closing stdin or merging stderr is how a push is written here;
// it is not a word the hook cannot read, and must not turn a draft into published.
func TestReview103dARedirectionIsNotAWordTheHookCannotRead(t *testing.T) {
	for _, command := range []string{
		"gitpush origin HEAD </dev/null",
		"gitpush origin HEAD 2>&1",
		"gitpush origin HEAD > out.log 2>&1 < /dev/null",
	} {
		work := sweptNewAs(t, caught)
		logBegunLongAgo(t, work)
		commitNew(t, work, newUnguarded, "--amend")
		if code, _, why := hookOn(t, work, command); code != 0 {
			t.Fatalf("%q was refused: %d %s", command, code, why)
		}
		if v := judged(t, work); len(v.removed) != 0 || len(v.unread) != 0 {
			t.Errorf("%q: a draft became published: removed %q unread %q", command, removedOf(v), v.unread)
		}
	}
}

// D: two sessions that both find no log must leave one that begins with its start
// line, whatever the order they write in.
func TestReview103dALogBegunByManySessionsAtOnceIsReadable(t *testing.T) {
	const sessions, rounds = 16, 200
	for r := range rounds {
		dir := t.TempDir()
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := range sessions {
			tip := strings.Repeat(fmt.Sprintf("%x", i), 40)
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				if err := appendPushLog(dir, []string{tip}, false); err != nil {
					t.Error(err)
				}
			}()
		}
		close(start)
		wg.Wait()
		_, tips, err := readPushLog(dir)
		if err != nil || len(tips) != sessions {
			t.Fatalf("round %d: the log of %d sessions reads %d tips, err %v", r, sessions, len(tips), err)
		}
		if names, _ := filepath.Glob(filepath.Join(dir, "mutsweep-pushes-*")); len(names) != 0 {
			t.Fatalf("round %d: temporary files left: %q", r, names)
		}
	}
}
