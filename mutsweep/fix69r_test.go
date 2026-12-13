package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The review of 3c60491 (witnesses adapted from the reviewer's).

// Once a citation has spent the budget, a later citation is not judged from the go.mod
// memo: a proof whose read the budget cut short is refused whole.
func TestBudgetOutRefusesTheProofWholeNotFromTheMemo(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	cache := t.TempDir()
	dir := filepath.Join(cache, "example.com", "m@v1.0.0", "x")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("a\nb\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := modCacheDir
	t.Cleanup(func() { modCacheDir = old })
	modCacheDir = func() string { return cache }
	if err := os.WriteFile(filepath.Join(work, "go.mod"), []byte("module example.com/g\n\ngo 1.27\n\nrequire example.com/m v1.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "commit", "-qam", "a required module")
	// Control: with the budget to spare, the same second citation is a proof.
	if !citationsBudgeted(work, []string{"HEAD", "HEAD~1"}, "g.go", "see nope/x.go:1 and example.com/m/x/f.txt:1-2", &gitBudget{left: maxProofGit}) {
		t.Fatal("setup: the module citation is not a proof with the budget to spare")
	}
	b := &gitBudget{left: 3}
	got := citationsBudgeted(work, []string{"HEAD", "HEAD~1"}, "g.go", "see nope/x.go:1 and example.com/m/x/f.txt:1-2", b)
	if !b.out {
		t.Fatal("setup: the budget was not exhausted")
	}
	if got {
		t.Error("a proof whose read the budget cut short was accepted")
	}
}

// Once the budget is out, no further citation looks the module cache up: one
// `go env GOMODCACHE` per proof at most.
func TestBudgetOutLooksTheModuleCacheUpOncePerProof(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	old := modCacheDir
	t.Cleanup(func() { modCacheDir = old })
	calls := 0
	modCacheDir = func() string { calls++; return "" }
	citationsBudgeted(work, []string{"HEAD"}, "g.go", strings.Repeat("(no.such:1) ", maxCitations), &gitBudget{left: 0})
	if calls > 1 {
		t.Errorf("modCacheDir called %d times after the budget was spent, want at most 1", calls)
	}
}

// B: git-push(1) --follow-tags sends the annotated tags that point at what is pushed,
// and those can sit below HEAD: the push is refused like --tags.
func TestFollowTagsSendsARefBelowHEADAndIsRefused(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	panicRecord(t, work, review69Survivor)
	gitIn(t, work, "tag", "-a", "v9", "-m", "survivor, no proof")
	gitIn(t, work, "commit", "--allow-empty", "-m", "declare", "-m", review69Trailer)
	code, msg, why := hookOn(t, work, "gitpush origin HEAD --follow-tags")
	if code != 2 {
		t.Errorf("exit %d, want 2: --follow-tags publishes v9 (survivor, no declaration):\n%s\n%s", code, msg, why)
	}
}

// B: git-config(1) push.followTags makes every push behave as --follow-tags.
func TestPushFollowTagsConfigurationIsRefused(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	panicRecord(t, work, review69Survivor)
	gitIn(t, work, "tag", "-a", "v9", "-m", "survivor, no proof")
	gitIn(t, work, "commit", "--allow-empty", "-m", "declare", "-m", review69Trailer)
	gitIn(t, work, "config", "push.followTags", "true")
	code, msg, why := hookOn(t, work, "gitpush")
	if code != 2 {
		t.Errorf("exit %d, want 2: push.followTags publishes v9:\n%s\n%s", code, msg, why)
	}
}

// B: git-config(1) remote.<name>.mirror makes a push to that remote behave as --mirror.
func TestRemoteMirrorConfigurationIsRefused(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	panicRecord(t, work, review69Survivor)
	gitIn(t, work, "branch", "other") // survivor, no declaration
	gitIn(t, work, "commit", "--allow-empty", "-m", "declare", "-m", review69Trailer)
	gitIn(t, work, "config", "remote.origin.mirror", "true")
	code, msg, why := hookOn(t, work, "gitpush")
	if code != 2 {
		t.Errorf("exit %d, want 2: remote.origin.mirror pushes every ref, 'other' included:\n%s\n%s", code, msg, why)
	}
}

// B: what sendsHEAD cannot read as a boolean it does not believe, and a plain "false"
// leaves a push sending HEAD alone.
func TestSendsHEADReadsFollowTagsAndMirrorAsBooleans(t *testing.T) {
	cases := []struct {
		key, value string
		want       bool
	}{
		{"push.followTags", "false", true},
		{"push.followTags", "no", true},
		{"push.followTags", "yes", false},
		{"push.followTags", "1", false},
		{"push.followTags", "maybe", false},
		{"remote.origin.mirror", "false", true},
		{"remote.origin.mirror", "off", true},
		{"remote.origin.mirror", "on", false},
		{"remote.origin.mirror", "maybe", false},
	}
	for _, c := range cases {
		work := newPushRepo(t)
		gitIn(t, work, "config", c.key, c.value)
		if got := sendsHEAD(work); got != c.want {
			t.Errorf("%s=%s: sendsHEAD = %v, want %v", c.key, c.value, got, c.want)
		}
	}
	// A second remote that mirrors is enough, whatever the first says.
	work := newPushRepo(t)
	gitIn(t, work, "config", "remote.origin.mirror", "false")
	gitIn(t, work, "config", "remote.backup.mirror", "true")
	if sendsHEAD(work) {
		t.Error("remote.backup.mirror=true after remote.origin.mirror=false: sendsHEAD = true")
	}
}

// E: a repository commentChar must not turn a prose line into a comment so that the last
// paragraph reads as a trailer block.
func TestCommentCharDoesNotMakeAParagraphATrailerBlock(t *testing.T) {
	work := newPushRepo(t)
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	msg := filepath.Join(t.TempDir(), "m")
	if err := os.WriteFile(msg, []byte("subject\n\nSome prose that is no trailer at all\nMutant-Equivalent: a.go:F: c: d see a.go:1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "commit", "--allow-empty", "--cleanup=verbatim", "-F", msg)
	gitIn(t, work, "config", "core.commentChar", "S")
	q, err := loadEquivalents(work, base, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if len(q.decls) != 0 {
		t.Errorf("core.commentChar=S made a non-trailer paragraph declare %d", len(q.decls))
	}
}

// D: a local graft that adds a parent holding a declaration must not be read.
func TestGraftDoesNotMakeALocalOnlyCommitDeclare(t *testing.T) {
	work := newPushRepo(t)
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	head := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	gitIn(t, work, "switch", "-q", "-c", "side")
	gitIn(t, work, "commit", "--allow-empty", "-m", "decl", "-m", "Mutant-Equivalent: a.go:F: c: d see a.go:1")
	side := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	gitIn(t, work, "switch", "-q", "feature")
	parent := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD~1"))
	if err := os.WriteFile(filepath.Join(work, ".git", "info", "grafts"), []byte(head+" "+parent+" "+side+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	q, err := loadEquivalents(work, base, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if len(q.decls) != 0 {
		t.Errorf("a graft made a local-only commit declare %d", len(q.decls))
	}
}
