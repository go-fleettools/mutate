package main

import (
	"strings"
	"testing"
)

// A commit of base..HEAD that started from an OLDER default branch holds that
// day's copies: what upstream held there is not the branch's (go-fleettools
// mutate#53, a guard main moved into a helper before the branch merged main).

const (
	kuMoved = "package g\n\nimport \"errors\"\n\nfunc O(x int) (int, error) {\n\treturn check(x)\n}\n\nfunc check(x int) (int, error) {\n\tif x < 0 {\n\t\treturn 0, errors.New(\"neg\")\n\t}\n\treturn x, nil\n}\n"
	kuTwice = "package g\n\nimport \"errors\"\n\nfunc O(x int) (int, error) {\n\tif x < 0 {\n\t\treturn 0, errors.New(\"neg\")\n\t}\n\tif x < 0 {\n\t\treturn 0, errors.New(\"neg\")\n\t}\n\treturn x, nil\n}\n"
	kuMore  = "\nfunc P() int { return 2 }\n"
	// Condition and body both changed: nothing of the new guard answers the old.
	kuEdited = "package g\n\nimport \"errors\"\n\nfunc O(x int) (int, error) {\n\tif x < 1 {\n\t\treturn -1, errors.New(\"low\")\n\t}\n\treturn x, nil\n}\n"
)

// kuOld is feature restarted from a default branch whose O holds the swept guard,
// before that default branch moves on.
func kuOld(t *testing.T) (work string) {
	t.Helper()
	work = ciRepo(t)
	gitIn(t, work, "checkout", "-q", "main")
	ciCommit(t, work, "o.go", ciBaseDraft)
	ciFiled(t, work, "o.go", ciBaseDraft)
	gitIn(t, work, "push", "-q", "origin", "main")
	gitIn(t, work, "checkout", "-q", "feature")
	gitIn(t, work, "reset", "-q", "--hard", "main")
	return work
}

// kuMerge moves the default branch to o.go as src and merges it into feature.
func kuMerge(t *testing.T, work, src string) {
	t.Helper()
	gitIn(t, work, "checkout", "-q", "main")
	ciCommit(t, work, "o.go", src)
	gitIn(t, work, "push", "-q", "origin", "main")
	gitIn(t, work, "checkout", "-q", "feature")
	gitIn(t, work, "merge", "-q", "--no-edit", "main")
}

// What main held where the branch's commit started, and moved or edited since, is
// no removal of the branch.
func TestAKeptCommitFromAnOlderUpstreamRemovesNothingOfUpstreams(t *testing.T) {
	for name, tc := range map[string]struct{ mine, now string }{
		"moved into a helper, the file the branch edited":  {ciBaseDraft + kuMore, kuMoved},
		"edited, the file the branch edited":               {ciBaseDraft + kuMore, kuEdited},
		"moved into a helper, a file the branch never had": {"", kuMoved},
		"edited, a file the branch never had":              {"", kuEdited},
	} {
		t.Run(name, func(t *testing.T) {
			work := kuOld(t)
			if tc.mine != "" {
				ciCommit(t, work, "o.go", tc.mine)
			} else {
				ciCommit(t, work, "k.go", "package g\n"+kuMore)
			}
			kuMerge(t, work, tc.now)
			ciWant(t, judged(t, work))
		})
	}
}

// ⛔ Beside it, a guard the branch added in such a commit and deleted since is
// still a removal: upstream never held it.
func TestAGuardOfTheBranchInAKeptCommitFromAnOlderUpstreamIsStillRefused(t *testing.T) {
	work := kuOld(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciCommit(t, work, "n.go", ciNone)
	ciCommit(t, work, "o.go", ciBaseDraft+kuMore)
	kuMerge(t, work, kuMoved)
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// ⛔ Only a DROPPED commit is excused by what a pushed one removed: a guard the
// branch added and deleted in commits the push still holds is its removal, even
// once both are on the remote.
func TestAGuardRemovedInPushedKeptCommitsIsStillRefused(t *testing.T) {
	work := kuOld(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciCommit(t, work, "n.go", ciNone)
	gitIn(t, work, "push", "-q", "-f", "origin", "feature")
	kuMerge(t, work, kuMoved)
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// The start of a commit: the base itself without a git process for a commit of
// base..HEAD that reaches it, one process for each set of commits the others
// leave the walk at, and the merge base for a dropped commit whatever its
// parents are.
func TestTheStartOfAKeptCommitCostsOneReadPerSetOfEdges(t *testing.T) {
	var asked []string
	withGit(t, func(a []string) ([]byte, error, bool) {
		asked = append(asked, strings.Join(a, " "))
		return []byte("from-" + a[1] + "\n"), nil, true
	})
	tr := &trees{tip: "tip", from: map[string]string{},
		kept: map[string][]string{
			"onbase": {"base"}, "child": {"onbase", "main2"},
			"a": {"old"}, "a2": {"a"},
			"m": {"a2", "main2"}, "m2": {"m"},
			"root": nil,
		},
		parents: map[string][]string{"gone": {"base"}},
	}
	for _, c := range []struct {
		rev, from string
		reads     int
	}{
		{"onbase", "base", 0},
		{"child", "base", 0},
		{"a2", "from-old", 1},
		{"a", "from-old", 1},
		{"m", "from-m", 2},
		{"m2", "from-m", 2},
		{"root", "from-root", 3},
		{"gone", "from-base", 4},
	} {
		from, err := tr.start(c.rev, "base")
		if err != nil || from != c.from || len(asked) != c.reads {
			t.Errorf("%s: start %q, error %v, reads %q; want %q after %d", c.rev, from, err, asked, c.from, c.reads)
		}
	}
}

// ⛔ A second copy of upstream's guard is the branch's own: one removal, not the
// two copies the commit held.
func TestASecondCopyTheBranchAddedToUpstreamsGuardIsStillRefused(t *testing.T) {
	work := kuOld(t)
	ciCommit(t, work, "o.go", kuTwice)
	ciSweep(t, work, "o.go", kuTwice)
	ciCommit(t, work, "o.go", ciBaseDraft)
	ciCommit(t, work, "k.go", "package g\n"+kuMore)
	kuMerge(t, work, kuMoved)
	ciWant(t, judged(t, work), "o.go:O  if x < 0")
	root, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	gone, err := sweptRemovals(root, base, false)
	if err != nil || len(gone) != 1 {
		t.Errorf("%d removals %q, error %v; want the branch's one copy", len(gone), gone, err)
	}
}
