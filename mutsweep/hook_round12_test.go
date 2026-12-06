package main

// Round 12 of #53. A push that only deletes remote refs sends no commit, so the
// hook has nothing to judge: HEAD's own deleted guard is not its business.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestADeleteOnlyPushIsNotJudged(t *testing.T) {
	for _, line := range []string{
		"gitpush origin --delete a b",
		"gitpush origin -d a",
		"gitpush --delete origin a",
		"gitpush origin :a :b",
		"gitpush -q origin :a",
		"gitpush -o ci.skip origin --delete a",
	} {
		t.Run(line, func(t *testing.T) {
			work, _ := removalRepoFor(t)
			realHostRules(t)
			code, msg, why := hookOn(t, work, line)
			if code != 0 {
				t.Errorf("exit %d, want the delete allowed:\nstdout: %s\nstderr: %s", code, msg, why)
			}
		})
	}
}

// The control, and every line that is not exactly a deletion, is judged as
// before: the clone's deleted guard is refused.
func TestAnythingButADeleteOnlyPushIsStillJudged(t *testing.T) {
	for _, line := range []string{
		"gitpush origin feat2",
		"gitpush origin :a feat2",
		"gitpush origin -df a",
		"gitpush origin --del a",
		"gitpush origin --delete",
		"gitpush origin -d",
		"gitpush origin :",
		"gitpush :a",
		"gitpush origin --delete --all",
		"gitpush origin --delete a --mirror",
		"gitpush origin --delete a --tags",
		"gitpush -C other origin --delete a",
		"gitpush origin --delete $x",
		"gitpush origin --delete a:b",
	} {
		t.Run(line, func(t *testing.T) {
			work, _ := removalRepoFor(t)
			realHostRules(t)
			code, msg, why := hookOn(t, work, line)
			if code != 2 || !strings.Contains(why, "refusal removed") {
				t.Errorf("exit %d, want the removal refused:\nstdout: %s\nstderr: %s", code, msg, why)
			}
		})
	}
}

// A configured push refspec or mirror of any remote keeps the line judged, and so
// does a repository whose configuration git cannot list.
func TestAConfiguredPushOrMirrorKeepsADeleteJudged(t *testing.T) {
	for _, key := range []string{"remote.origin.push", "remote.origin.mirror"} {
		t.Run(key, func(t *testing.T) {
			work, _ := removalRepoFor(t)
			realHostRules(t)
			gitIn(t, work, "config", key, "true")
			code, _, why := hookOn(t, work, "gitpush origin --delete a")
			if code != 2 || !strings.Contains(why, "refusal removed") {
				t.Errorf("exit %d, want the removal refused: %s", code, why)
			}
		})
	}
	bad := t.TempDir()
	gitIn(t, bad, "init", "-q")
	if err := os.WriteFile(filepath.Join(bad, ".git", "config"), []byte("[[[ not a config\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if deletesOnly(bad, "gitpush origin --delete a") {
		t.Error("an unreadable configuration was read as a delete-only push")
	}
	if vouchBlocked(bad) != nil {
		t.Error("an unreadable configuration must leave every remote asked (nil)")
	}
}

// TestDeletesOnlyReadsItsWordsDirectly calls deletesOnly itself: the hook
// refuses most of these lines earlier, so only a direct call sees the guards
// inside it.
func TestDeletesOnlyReadsItsWordsDirectly(t *testing.T) {
	root := t.TempDir()
	gitIn(t, root, "init", "-q")
	for args, want := range map[string]bool{
		"origin --delete a":    true,
		"origin :a :b":         true,
		"--delete":             false, // no word at all
		"":                     false,
		"origin":               false, // a remote and no refspec
		"origin --delete":      false,
		":a :b":                false, // the first positional is the remote, never ":x"
		":a origin --delete":   false,
		"origin --delete $x":   false, // a word a shell may expand
		"origin --delete $x a": false,
		"origin :a $x":         false,
		"GIT_DIR=x origin :a":  false,
		"origin --delete a:b":  false,
		"origin a :b":          false,
		"origin :":             false,
	} {
		// A guard removed from deletesOnly makes it index past its words and
		// panic: recover, so that the failure is an assertion about the value and
		// not a crash of the whole test binary.
		got := func() (got bool) {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("deletesOnly(%q) panicked: %v", args, r)
					got = !want
				}
			}()
			return deletesOnly(root, args)
		}()
		if got != want {
			t.Errorf("deletesOnly(%q) = %v, want %v", args, got, want)
		}
	}
}
