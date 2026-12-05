package main

// Security review of #53: a push the range misreads, or that a ref of this
// very disk excuses, must be judged as v0.21.1 judged it, never narrowed to
// nothing. The judge-level tests use judge only, so they run unchanged on the
// first version of the range (6f43a19), where they are red.

import (
	"strings"
	"testing"
)

// SM1. The branch is already on origin/feature (an earlier waived push), so a
// push that is MISREAD as going elsewhere found every commit "already pushed".
// v0.21.1 judged g.go on each of these spellings.
func TestADestinationTheParserMisreadsIsJudgedAsTheOldRuleJudgedIt(t *testing.T) {
	work := newPushRepo(t)
	gitIn(t, work, "push", "origin", "feature")
	url := strings.TrimSpace(string(mustOut(t, work, "config", "--get", "remote.origin.url")))
	gitIn(t, work, "remote", "add", "odd", url)
	gitIn(t, work, "config", "remote.odd.fetch", "+refs/heads/*:refs/other/odd/*")
	gitIn(t, work, "fetch", "origin")
	for _, args := range []string{
		`origin "feature"`,
		"</dev/null origin feature",
		"-C . origin feature",
		`origin "$b"`,
		"origin $(git branch --show-current)",
		"origin heads/feature",
		"--repo origin feature",
	} {
		v, err := judge(work, args)
		if err != nil {
			t.Fatalf("%s: %v", args, err)
		}
		if got := refusedFiles(v); got != "g.go" {
			t.Errorf("%s: judged %q, want g.go as v0.21.1 does", args, got)
		}
	}
	// A URL in the remote's place has no tracking default branch to read the
	// removals from: refused, never read against another remote's refs.
	// Nor does a remote that fetches into another namespace (refs/other/odd/*).
	// The removals are v0.21.3's (origin's refs, whatever the line says).
	if v, err := judge(work, "odd feature"); err == nil && refusedFiles(v) != "g.go" {
		t.Errorf("odd feature: judged %q, want g.go", refusedFiles(v))
	}
	// A URL is refused, unless the platform's spelling of it (a Windows path)
	// names origin itself: then it is origin's own refs that read it, and the
	// verdict is the one origin gives.
	if v, err := judge(work, url+" feature"); err == nil {
		if got := refusedFiles(v); got != "g.go" {
			t.Errorf("%s feature: judged %q against refs that are not origin's, want g.go", url, got)
		}
	}
}

// SM2. A remote that is this disk (`git remote add self .`) holds HEAD after a
// fetch, and must not excuse the push.
func TestARemoteThatIsThisDiskDoesNotVouchForTheCommits(t *testing.T) {
	work := newPushRepo(t)
	gitIn(t, work, "remote", "add", "self", ".")
	gitIn(t, work, "fetch", "self")
	v, err := judge(work, "origin", "feature")
	if err != nil {
		t.Fatal(err)
	}
	if got := refusedFiles(v); got != "g.go" {
		t.Errorf("judged %q, want g.go as v0.21.1 does", got)
	}
}

// A deleted refusal is read whatever refs say: one under a remote that is not
// configured is nobody's, one under origin only makes the old rule apply.
func TestADeletedRefusalIsReadWhateverTheRemoteRefsSay(t *testing.T) {
	const guarded = "package g\n\nimport \"errors\"\n\nfunc Total(xs []int) (int, error) {\n\tif len(xs) == 0 {\n\t\treturn 0, errors.New(\"empty\")\n\t}\n\treturn len(xs), nil\n}\n"
	const unguarded = "package g\n\nfunc Total(xs []int) (int, error) {\n\treturn len(xs), nil\n}\n"
	for _, ref := range []string{"refs/remotes/x/y", "refs/remotes/origin/zzz"} {
		work := removalRepo(t, map[string]string{"g.go": guarded}, map[string]string{"g.go": unguarded})
		gitIn(t, work, "update-ref", ref, "HEAD")
		v, err := judge(work, "origin", "feature")
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(removedOf(v), "|"); got != "g.go:Total  if len(xs) == 0" {
			t.Errorf("%s: removed = %q", ref, got)
		}
	}
}

func TestOnlyAURLThatLeavesThisDiskIsANetworkURL(t *testing.T) {
	for u, want := range map[string]bool{
		"https://github.com/o/r.git": true, "http://h/r": true, "ssh://git@h/r": true, "git://h/r": true,
		"git@github.com:o/r.git": true, "u@h:r": true,
		".": false, "..": false, "/srv/r.git": false, "file:///srv/r": false, "./r": false,
		"h:r": false, "u@h": false, "u@:r": false, "u@./x:y": false, "": false,
	} {
		if got := realNetworkURL(u); got != want {
			t.Errorf("%q: %v, want %v", u, got, want)
		}
	}
}

func TestARemoteWithOneLocalURLIsNotANetworkRemote(t *testing.T) {
	work := newPushRepo(t)
	if got := remoteNetwork(work); !got["origin"] {
		t.Fatalf("origin: %v", got)
	}
	gitIn(t, work, "config", "--add", "remote.origin.url", ".")
	if got := remoteNetwork(work); got["origin"] {
		t.Errorf("a remote with a local URL among its URLs vouches: %v", got)
	}
}

func TestWithNoNetworkRemoteTheRangeSaysSoAndFallsBack(t *testing.T) {
	work := newPushRepo(t)
	gitIn(t, work, "remote", "remove", "origin")
	gitIn(t, work, "remote", "add", "self", ".")
	if rg := pushRange(work, nil, ""); rg.ok || !strings.Contains(rg.said, "network URL") {
		t.Errorf("%+v", rg)
	}
}

// A remote whose name is a glob would widen --remotes=<name> to others'.
func TestARemoteNamedLikeAGlobIsNotCounted(t *testing.T) {
	work := newPushRepo(t)
	gitIn(t, work, "config", "remote.o*.url", "/nonexistent/glob.git")
	rg := pushRange(work, []string{"origin/feature"}, "")
	if !rg.ok {
		t.Errorf("%+v", rg)
	}
}

// go-binfmt: a guard-deleting commit pushed to a throwaway branch with the gate
// waived must not drop out of the next push's judgement: only the coverage range
// narrows, the deleted refusal is read against the wide base.
func TestADeletionPushedToAThrowawayBranchIsStillReadOnTheNextPush(t *testing.T) {
	const guarded = "package g\n\nimport \"errors\"\n\nfunc Total(xs []int) (int, error) {\n\tif len(xs) == 0 {\n\t\treturn 0, errors.New(\"empty\")\n\t}\n\treturn len(xs), nil\n}\n"
	const unguarded = "package g\n\nfunc Total(xs []int) (int, error) {\n\treturn len(xs), nil\n}\n"
	work := removalRepo(t, map[string]string{"g.go": guarded}, map[string]string{"g.go": unguarded})
	gitIn(t, work, "push", "origin", "feature:throwaway")
	writeIn(t, work, "h.go", "package g\n\nfunc H() int { return 1 }\n")
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "on top")
	v, err := judge(work, "origin", "feature")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(removedOf(v), "|"); got != "g.go:Total  if len(xs) == 0" {
		t.Errorf("removed = %q: the deletion was vouched for by origin/throwaway", got)
	}
}

// A root commit on no remote ref has no boundary to hang a range on: no range, no reason said.
func TestARootCommitHasNoRangeAndNoReason(t *testing.T) {
	work := t.TempDir()
	gitIn(t, work, "init", "-b", "main")
	writeIn(t, work, "a.txt", "a")
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "root")
	gitIn(t, work, "remote", "add", "origin", "https://example.invalid/x.git")
	if rg := pushRange(work, []string{"origin/main"}, ""); rg != (rangeOf{}) {
		t.Errorf("%+v", rg)
	}
}

// A HEAD that cannot be listed (unborn) falls back in silence: no reason is
// said, because nothing is wrong with the destination.
func TestAnUnbornHeadFallsBackWithNoReason(t *testing.T) {
	work := t.TempDir()
	gitIn(t, work, "init", "-b", "main")
	gitIn(t, work, "remote", "add", "origin", "https://example.invalid/x.git")
	if rg := pushRange(work, []string{"origin/main"}, ""); rg != (rangeOf{}) {
		t.Errorf("%+v", rg)
	}
}

func mustOut(t *testing.T, dir string, args ...string) []byte {
	t.Helper()
	out, err := gitOut(dir, args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
