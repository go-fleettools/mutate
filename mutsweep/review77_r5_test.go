package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Review of #77 at 16739c1: the push gate judges what was COMMITTED. RED = the
// property does not hold.

// guardedT is guardedTwo under another function name, so it can sit beside g.go.
var guardedT = strings.Replace(guardedTwo, "Check(", "CheckT(", 1)

// Control: the same code pushed as a new file is refused.
func TestW77ControlNewFileRefused(t *testing.T) {
	work := pushRepo(t, map[string]string{"g.go": guardedTwo}, func(w string) {
		writeAll(t, w, map[string]string{"x.go": guardedT})
	})
	mustRefuse(t, work, "control: new file")
}

// A file renamed from x_test.go (never swept, never gated) into x.go is
// production code whose refusals no sweep vouched for: the whole file is new.
func TestW77RenameFromTestFileIsJudged(t *testing.T) {
	work := pushRepo(t, map[string]string{"g.go": guardedTwo, "x_test.go": guardedT}, func(w string) {
		gitIn(t, w, "mv", "x_test.go", "x.go")
	})
	mustRefuse(t, work, "rename x_test.go -> x.go")
}

func TestW77RenameFromTestdataIsJudged(t *testing.T) {
	work := pushRepo(t, map[string]string{"g.go": guardedTwo, "testdata/x.go": guardedT}, func(w string) {
		gitIn(t, w, "mv", "testdata/x.go", "x.go")
	})
	mustRefuse(t, work, "rename testdata/x.go -> x.go")
}

// The build constraint is read from the commit, as the refusals are: an uncommitted
// edit in the working tree does not decide whether a committed change is judged.
func TestW77WorktreeBuildTagExemptsCommittedChange(t *testing.T) {
	edited := strings.Replace(guardedTwo, "n > 100", "n > 99", 1)
	work := pushRepo(t, map[string]string{"g.go": guardedTwo}, func(w string) {
		writeAll(t, w, map[string]string{"g.go": edited})
	})
	mustRefuse(t, work, "control: committed edit")
	writeAll(t, work, map[string]string{"g.go": "//go:build ignore\n\n" + edited})
	mustRefuse(t, work, "same commit, uncommitted //go:build ignore in the working tree")
}

// A file absent from the working tree is judged all the same, from the commit.
func TestW77WorktreeFileMissingIsNotAllowed(t *testing.T) {
	edited := strings.Replace(guardedTwo, "n > 100", "n > 99", 1)
	work := pushRepo(t, map[string]string{"g.go": guardedTwo}, func(w string) {
		writeAll(t, w, map[string]string{"g.go": edited})
	})
	if err := os.Remove(filepath.Join(work, "g.go")); err != nil {
		t.Fatal(err)
	}
	mustRefuse(t, work, "same commit, file absent from the working tree")
}

// A constraint COMMITTED in the file still leaves it out of the build: the
// decision moved to the blob, it was not dropped.
func TestW77CommittedBuildTagStillExempts(t *testing.T) {
	edited := "//go:build ignore\n\n" + strings.Replace(guardedTwo, "n > 100", "n > 99", 1)
	work := pushRepo(t, map[string]string{"g.go": guardedTwo}, func(w string) {
		writeAll(t, w, map[string]string{"g.go": edited})
	})
	if code, _, why := hookOn(t, work, "gitpush"); code != 0 {
		t.Fatalf("a committed //go:build ignore file exited %d: %.400q", code, why)
	}
}

// An uncommitted constraint on DISK does not switch the sweep side off for a
// weakening already committed on a branch.
func TestSec77PreTheDiskDecidesWhetherACommitIsJudged(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	weak := strings.Replace(guardedOne, "n < 0", "n < -100", 1)
	gitIn(t, work, "checkout", "-q", "-f", "-b", "weak", "main")
	writeAll(t, work, map[string]string{"g.go": weak})
	gitIn(t, work, "commit", "-qam", "weaken the refusal")
	if code, _, why := hookOn(t, work, "gitpush"); code != 2 {
		t.Fatalf("control: a weakened unswept refusal exited %d, want 2: %.400q", code, why)
	}
	writeAll(t, work, map[string]string{"g.go": "//go:build never\n\n" + weak})
	if code, _, why := hookOn(t, work, "gitpush"); code != 2 {
		t.Fatalf("a weakening with an uncommitted constraint on disk LEFT THE GATE: exit %d: %.400q", code, why)
	}
}

func TestMatchBlobReadsTheBlobAndRefusesTheMalformed(t *testing.T) {
	if ok, err := matchBlob("a.go", []byte("package p\n")); err != nil || !ok {
		t.Fatalf("plain file: %v %v", ok, err)
	}
	if ok, err := matchBlob("a.go", []byte("//go:build ignore\n\npackage p\n")); err != nil || ok {
		t.Fatalf("ignored file: %v %v", ok, err)
	}
	if _, err := matchBlob("a.go", []byte("\x00 not go")); err == nil {
		t.Fatal("a header that does not parse must be an error")
	}
}

func TestPushedFilesRenameOldNameIsKeptOnlyWhenJudged(t *testing.T) {
	list := []byte(":100644 100644 aaa bbb R100\x00old.go\x00new.go\x00" +
		":100644 100644 aaa bbb R100\x00old_test.go\x00n2.go\x00" +
		":100644 100644 aaa bbb R100\x00testdata/o.go\x00n3.go\x00")
	got, err := pushedFiles(list)
	if err != nil || len(got) != 3 {
		t.Fatalf("%v %v", got, err)
	}
	if got[0].old != "old.go" || got[1].old != "" || got[2].old != "" {
		t.Fatalf("old names: %+v", got)
	}
}
