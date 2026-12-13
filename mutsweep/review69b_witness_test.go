package main

// Witnesses of the adversarial review of go-fleettools/mutate#69 at a55d9d7.
// Each test asserts the property the PR claims; a red one is a defect.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// W1. citation.go:93-95 says "the running time of the hook is not the author's to
// choose". One survivor with one 16-citation proof, pushed with 32 refs that carry
// HEAD, costs git processes the author multiplies at will (and survivors are not
// bounded). The hook runs under a 30 s timeout.
func TestWitness69bCitationCostIsTheAuthorsToChoose(t *testing.T) {
	work := newPushRepo(t)
	if err := os.MkdirAll(filepath.Join(work, "a", "b", "c", "d"), 0o755); err != nil {
		t.Fatal(err)
	}
	var tips []string
	for i := 0; i < maxPushedTips; i++ {
		gitIn(t, work, "branch", fmt.Sprintf("t%02d", i))
		tips = append(tips, strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD")))
	}
	oldCache := modCacheDir
	t.Cleanup(func() { modCacheDir = oldCache })
	cache := t.TempDir()
	modCacheDir = func() string { return cache }
	old := gitOut
	t.Cleanup(func() { gitOut = old })
	calls := 0
	gitOut = func(dir string, args ...string) ([]byte, error) {
		calls++
		return old(dir, args...)
	}
	proof := strings.Repeat("no.such:1  ", maxCitations)
	start := time.Now()
	if citationsOK(work, tips, "a/b/c/d/g.go", proof) {
		t.Fatal("bogus citations accepted")
	}
	took := time.Since(start)
	t.Logf("ONE survivor: %d git processes, %v", calls, took)
	if calls > 64 {
		t.Errorf("one declaration cost %d git processes (%v); 30 s of hook timeout is reached by ~%d such survivors",
			calls, took, int(30*time.Second/took)+1)
	}
}

// W2. A graft file gives HEAD a local parent carrying the declaration: git log reads
// it, git push never sends it.
func TestWitness69bDeclarationThroughAGraft(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	panicRecord(t, work, review69Survivor)
	head := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	parent := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD~1"))
	tree := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD^{tree}"))
	decl := strings.TrimSpace(gitIn(t, work, "commit-tree", tree, "-p", parent, "-m", "local\n\n"+review69Trailer))
	if err := os.WriteFile(filepath.Join(work, ".git", "info", "grafts"), []byte(head+" "+parent+" "+decl+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, msg, why := hookOn(t, work, "gitpush")
	if code != 2 {
		t.Errorf("exit %d, want 2: the declaration lives in a commit only a local graft reaches:\n%s\n%s", code, msg, why)
	}
}

// W3. The repository's own config decides which lines are trailers: with
// core.commentChar the paragraph that default git (and the remote) reads as prose is
// read by the gate as a trailer block.
func TestWitness69bLocalCommentCharMakesProseATrailerBlock(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	panicRecord(t, work, review69Survivor)
	gitIn(t, work, "commit", "--allow-empty", "--cleanup=verbatim", "-m", "declare\n\nThe reason is here.\n"+review69Trailer)
	gitIn(t, work, "config", "core.commentChar", "T")
	code, msg, why := hookOn(t, work, "gitpush")
	if code != 2 {
		t.Errorf("exit %d, want 2: under default config the last paragraph is not a trailer block:\n%s\n%s", code, msg, why)
	}
}

// W3 control: the same message under default config is refused.
func TestWitness69bControlSameMessageDefaultConfigIsRefused(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	panicRecord(t, work, review69Survivor)
	gitIn(t, work, "commit", "--allow-empty", "--cleanup=verbatim", "-m", "declare\n\nThe reason is here.\n"+review69Trailer)
	if code, msg, why := hookOn(t, work, "gitpush"); code != 2 {
		t.Errorf("control: exit %d, want 2:\n%s\n%s", code, msg, why)
	}
}

// W4. A commit's encoding header: git log re-encodes, so the gate reads a trailer
// the stored bytes do not spell.
func TestWitness69bReencodedMessage(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	panicRecord(t, work, review69Survivor)
	gitIn(t, work, "-c", "i18n.commitEncoding=UTF-7", "commit", "--allow-empty", "-m", "declare",
		"-m", "Mutant-Equivalent+ADo- g.go+ADo-Check+ADo- n +AD4- 100+ADo- see g.go+ADo-5-8")
	raw := gitIn(t, work, "cat-file", "commit", "HEAD")
	if strings.Contains(raw, "Mutant-Equivalent:") {
		t.Fatalf("the stored message spells the key: %q", raw)
	}
	code, msg, why := hookOn(t, work, "gitpush")
	if code != 2 {
		t.Errorf("exit %d, want 2: the stored message holds no Mutant-Equivalent trailer:\n%s\n%s", code, msg, why)
	}
}
