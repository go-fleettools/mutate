package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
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

// hook.go:515. The climb to the module root ends at the repository root, and at
// the top of the filesystem where the root is not above it. Without the stop the
// loop never ends, which a sweep reads as a crash of the whole run: the answer is
// asked under a clock so that a missing stop is an assertion, not a hang.
func TestTheClimbToTheModuleRootStopsAtTheRootAndAtTheTop(t *testing.T) {
	root := t.TempDir()
	deep := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	asked := func(dir, top string) (string, bool) {
		got := make(chan string, 1)
		go func() { got <- moduleRoot(dir, top) }()
		select {
		case g := <-got:
			return g, true
		case <-time.After(5 * time.Second):
			return "", false
		}
	}
	if g, ok := asked(deep, root); !ok || g != root {
		t.Errorf("no go.mod below the repository root: got %q (answered %v), want %q", g, ok, root)
	}
	const elsewhere = "/not-above-the-directory"
	if g, ok := asked(deep, elsewhere); !ok || g != elsewhere {
		t.Errorf("a root that is not above the directory: got %q (answered %v), want %q", g, ok, elsewhere)
	}
}

// removed.go:774. Where only the read of the trailers fails (the messages are
// readable), the removal is NOT JUDGED and the judgment stops there: the removed
// guard is not listed as an ordinary removal that nobody answered for, and no
// stray-trailer read goes on from a failed one.
func TestAFailedTrailerReadStopsTheJudgmentOfRemovalsAndIsSaid(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	withGit(t, func(args []string) ([]byte, error, bool) {
		if args[0] == "log" && slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "--format=%(trailers:") }) {
			return nil, errors.New("git said no"), true
		}
		return nil, nil, false
	})
	v := judged(t, work)
	said := false
	for _, f := range v.failed {
		said = said || strings.HasPrefix(f, "refusals removed: ") && strings.Contains(f, "git said no")
	}
	if !said || len(v.removed) != 0 || len(v.allowed) != 0 {
		t.Errorf("failed %q removed %q allowed %q; want the failure said and nothing judged", v.failed, removedOf(v), v.allowed)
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

// ledger.go:1266. A rename whose tie cannot be judged (the head's calls cannot be
// read: the package does not type-check) is NOT taken as a rename: the judgment
// stops and says the calls could not be read, and no removal is waved through.
func TestATieWhoseCallGraphCannotBeReadIsUnreadAndNotARename(t *testing.T) {
	bomb := "\nfunc bombG[T comparable](x T) map[T]T { return nil }\n\nfunc bomb1() { bombG(1) }\n\nfunc bomb2() { bombG(2) }\n"
	head := rngRenamed + bomb
	work := rngRepo(t, head)
	rngOnly(t, head, []int{14})
	v := judged(t, work)
	if len(v.failed)+len(v.unread) == 0 {
		t.Errorf("a tie whose calls cannot be read was judged anyway: failed %q unread %q removed %q", v.failed, v.unread, removedOf(v))
	}
	if got := removedOf(v); len(got) != 0 {
		t.Errorf("an unread tie also answered removals: %q", got)
	}
}
