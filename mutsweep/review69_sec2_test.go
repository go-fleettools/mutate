package main

// Second security review of go-fleettools/mutate#69. Each test states the
// property equivalent.go promises ("read only from the commits the push SENDS",
// "a citation names a file of the pushed tree or of a required module") and
// FAILS on the reviewed head.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// localOnlyDeclaration leaves HEAD on feature (no trailer) and puts the
// declaration in a commit held only by the local branches named.
func localOnlyDeclaration(t *testing.T, branches ...string) string {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	panicRecord(t, work, review69Survivor)
	gitIn(t, work, "checkout", "-b", "scratch")
	gitIn(t, work, "commit", "--allow-empty", "-m", "local only", "-m", review69Trailer)
	for _, b := range branches {
		gitIn(t, work, "branch", b)
	}
	gitIn(t, work, "checkout", "feature")
	return work
}

// S1. The refspec words are read from the TEXT of the command, not from what the
// shell hands to gitpush nor from what git takes as a refspec. A word the shell
// drops (a comment, a redirection target) or that git consumes as an option's
// value is resolved as a pushed tip, and its trailers exempt the survivor: the
// declaration is in a commit that never leaves the machine.
func TestReview69Sec2AWordThatIsNotARefspecIsNotAPushedTip(t *testing.T) {
	for _, tc := range []struct{ name, branch, command string }{
		{"shell comment", "decl", "gitpush origin feature # decl"},
		{"redirection target", "decl", "gitpush origin feature > decl"},
		{"value of --recurse-submodules", "check", "gitpush origin feature --recurse-submodules check"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := localOnlyDeclaration(t, tc.branch)
			code, msg, why := hookOn(t, work, tc.command)
			if code != 2 {
				t.Errorf("exit %d, want 2: `%s` sends feature only, and the declaration is in local branch %s:\n%s\n%s", code, tc.command, tc.branch, msg, why)
			}
		})
	}
}

// S2. The declaration rides a second refspec to a throwaway ref: the branch that
// carries the survivor holds no declaration in its history.
func TestReview69Sec2ADeclarationOnAnotherPushedRef(t *testing.T) {
	work := localOnlyDeclaration(t, "decl")
	code, msg, why := hookOn(t, work, "gitpush origin feature decl:refs/heads/tmp")
	if code != 2 {
		t.Errorf("exit %d, want 2: refs/heads/feature is sent without any declaration, only refs/heads/tmp holds one:\n%s\n%s", code, msg, why)
	}
}

// S3. The version of a require directive is joined into the cache path as
// written: "v1/../../../outside" walks out of GOMODCACHE, and a citation is
// "valid" against a file that belongs to no module.
func TestReview69Sec2ARequiredVersionDoesNotLeaveTheModuleCache(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	if err := os.WriteFile(filepath.Join(work, "go.mod"), []byte("module example.com/g\n\ngo 1.27\n\nrequire example.com/m v1/../../../outside\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "commit", "-am", "a version with dot-dot elements")
	root := t.TempDir()
	cache := filepath.Join(root, "cache")
	outside := filepath.Join(root, "outside")
	for _, d := range []string{cache, outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("a\nb\nc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := modCacheDir
	defer func() { modCacheDir = old }()
	modCacheDir = func() string { return cache }
	if citedInModule(work, []string{"HEAD"}, "g.go", cite{path: "example.com/m/secret.txt", from: 3, to: 3}) {
		t.Errorf("a citation was validated against %s, a file outside GOMODCACHE %s", filepath.Join(outside, "secret.txt"), cache)
	}
}

// S4. Nothing bounds the citations of one proof: each costs at least one git
// process per pushed tip, so one trailer decides how long the hook runs.
func TestReview69Sec2TheCitationsOfAProofAreBounded(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	old := modCacheDir
	defer func() { modCacheDir = old }()
	modCacheDir = func() string { return "" }
	calls := 0
	withGit(t, func(args []string) ([]byte, error, bool) {
		calls++
		return nil, os.ErrNotExist, true
	})
	const n = 5000
	if citationsOK(work, nil, "g.go", strings.Repeat("no.such:1 ", n)) {
		t.Fatal("a proof of files that do not exist was accepted")
	}
	if calls > 256 {
		t.Errorf("%d git processes for one proof of %d citations: the hook's running time is the author's to choose", calls, n)
	}
}
