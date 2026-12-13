package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Survivors of the narrowed sweep (ledger.go:707, 727, 895 and removed.go:629),
// each asked for its EFFECT: what is returned and what is left behind, not only
// that an error came back.

// ledger.go:707. The merge-base read that goes over the bound is refused: the
// start is NOT recorded as "no common commit" (which would count every copy the
// commit holds), and the answer is the bound's error.
func TestAStartReadOverTheBoundIsRefusedAndNotRecorded(t *testing.T) {
	tr, rev := dzTrees(t)
	tr.tip, tr.from = rev, map[string]string{}
	t.Cleanup(func(old int) func() { return func() { maxWork = old } }(maxWork))
	maxWork = 5
	tr.work = maxWork

	from, err := tr.start(rev, rev)
	want := fmt.Sprintf("its commits and files take over %d git reads", maxWork)
	if err == nil || err.Error() != want || from != "" {
		t.Fatalf("start %q, error %v; want none and %q", from, err, want)
	}
	if known, said := tr.from[rev]; said {
		t.Errorf("the refused read was recorded as the start %q", known)
	}
}

// ledger.go:727. The error of the start is the error of upstream: no count, and
// the bound's message, never 0 and nil (which would say nothing came from upstream).
func TestUpstreamOverTheBoundIsAnErrorNotAZeroCount(t *testing.T) {
	tr, rev := dzTrees(t)
	tr.tip, tr.from = rev, map[string]string{}
	t.Cleanup(func(old int) func() { return func() { maxWork = old } }(maxWork))
	maxWork = 5
	tr.work = maxWork

	n, err := tr.upstream(rev, rev, "absent-from-every-commit.go\x00f", "id")
	want := fmt.Sprintf("its commits and files take over %d git reads", maxWork)
	if err == nil || err.Error() != want || n != 0 {
		t.Errorf("upstream %d, error %v; want 0 and %q", n, err, want)
	}
}

// ledger.go:895. A package that cannot be type-checked gives no call graph, and
// the error names the directory.
func TestACallGraphOfAPackageThatDoesNotCheckIsAnErrorNamingIt(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "p"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "p", "a.go"), []byte("package p\n\nfunc g[T comparable](x T) map[T]T { return nil }\n\nfunc f() { g(1) }\n\nfunc h() { g(2) }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tr := &trees{root: root, parsed: map[string]state{}}
	g, err := tr.callsOf(state{"p/a.go\x00f": nil}, true)
	if err == nil || g != nil || !strings.HasPrefix(err.Error(), "p: ") {
		t.Errorf("graph %+v, error %v; want none and an error that starts with %q", g, err, "p: ")
	}
}

// removed.go:629. A base git cannot read is an error and no trailers, never an
// empty answer (which would say nobody answered for a removed guard, or that
// nothing was removed).
func TestTrailersOfARangeGitCannotReadAreAnErrorNotNone(t *testing.T) {
	work := ciRepo(t)
	why, err := removalTrailers(work, "no-such-revision-anywhere")
	if err == nil || why != nil {
		t.Errorf("trailers %q, error %v; want none and an error", why, err)
	}
}
