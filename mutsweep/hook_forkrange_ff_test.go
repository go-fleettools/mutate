package main

// A branch whose history shares NO merge base with the remote's default branch
// (a fork's branches descend from an upstream tag, localhost-79) has no wide base.
// Its own remote-tracking ref is one when the push is a fast-forward.

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// addUpstream adds a second network remote, "upstream", where a fork's upstream
// tag lives: the only kind of remote that may vouch for a fork point.
func addUpstream(t *testing.T, work string) {
	t.Helper()
	bare := filepath.Join(t.TempDir(), "upstream.git")
	gitIn(t, filepath.Dir(bare), "init", "--bare", "-b", "main", bare)
	gitIn(t, work, "remote", "add", "upstream", bare)
}

// orphanPushed leaves work on an orphan branch "ob" (no common ancestor with
// main), pushed to origin, with one more commit on top adding h.go.
func orphanPushed(t *testing.T) string {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	gitIn(t, work, "checkout", "--orphan", "ob")
	gitIn(t, work, "rm", "-rf", "--quiet", ".")
	writeIn(t, work, "go.mod", "module example.com/g\n\ngo 1.27\n")
	writeIn(t, work, "g.go", guardedOne)
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "the upstream tag")
	gitIn(t, work, "push", "origin", "ob")
	addUpstream(t, work)
	gitIn(t, work, "push", "upstream", "ob:upstreamtag") // the tag commit is on ANOTHER remote: the fork point
	writeIn(t, work, "h.go", strings.Replace(upstreamGuard, "Upstream", "Mine", 1))
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "mine")
	return work
}

// ffOf is what fastForwardBase says of a push line, the way judge would ask it.
func ffOf(work, line string) string {
	dests, bad := destinations(work, line)
	return fastForwardBase(work, dests, bad, line)
}

// ⛔ A branch with no merge base with the default branch of the remote it is
// pushed to has no WIDE base, and nothing else may stand in for one: not its own
// remote-tracking ref, not a server that vouches. It is refused, as v0.21.3
// refused it.
func TestABranchWithNoMergeBaseIsRefusedWhoeverVouches(t *testing.T) {
	work := orphanPushed(t)
	if fp := forkPoint(work, "origin"); !fp.ok {
		t.Fatalf("control: upstream vouches for the tag commit: %+v", fp)
	}
	if _, err := judge(work, "origin", "ob"); err == nil || !strings.Contains(err.Error(), "origin/main") {
		t.Errorf("err = %v, want the missing-base refusal naming origin/main", err)
	}
}

// The wide base is read from the remote the push goes to, whatever it is called.
func TestTheWideBaseIsTheDefaultBranchOfTheRemoteThePushGoesTo(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	gitIn(t, work, "remote", "rename", "origin", "fork")
	if _, err := judge(work, "fork", "main"); err != nil {
		t.Errorf("a remote called fork has refs/remotes/fork/main: %v", err)
	}
	_, err := judge(work, "elsewhere", "main")
	if err == nil || !strings.Contains(err.Error(), "elsewhere/main") {
		t.Errorf("a remote with no refs here: err = %v, want the refusal naming it", err)
	}
	// a ref the pusher forges under another name is no base for this push
	gitIn(t, work, "update-ref", "refs/remotes/origin/main", "HEAD")
	if _, err := judge(work, "elsewhere", "main"); err == nil {
		t.Error("refs/remotes/origin/main served as the base of a push to elsewhere")
	}
}

// A guard-deleting commit pushed once with the "no base" waiver is on origin/ob
// afterwards: the next push must still read the deletion, from the fork point
// (the tag commit) and not from its own ref.
func TestAWaivedNoBasePushDoesNotHideItsDeletionFromTheNextOne(t *testing.T) {
	const guarded = "package g\n\nimport \"errors\"\n\nfunc Total(xs []int) (int, error) {\n\tif len(xs) == 0 {\n\t\treturn 0, errors.New(\"empty\")\n\t}\n\treturn len(xs), nil\n}\n"
	const unguarded = "package g\n\nfunc Total(xs []int) (int, error) {\n\treturn len(xs), nil\n}\n"
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	gitIn(t, work, "checkout", "--orphan", "ob")
	gitIn(t, work, "rm", "-rf", "--quiet", ".")
	writeIn(t, work, "go.mod", "module example.com/g\n\ngo 1.27\n")
	writeIn(t, work, "g.go", guarded)
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "the upstream tag")
	addUpstream(t, work)
	gitIn(t, work, "push", "upstream", "ob:upstreamtag")
	writeIn(t, work, "g.go", unguarded)
	gitIn(t, work, "commit", "-am", "drop the guard")
	gitIn(t, work, "push", "origin", "ob") // the waived push
	writeIn(t, work, "h.go", "package g\n\nfunc H() int { return 1 }\n")
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "on top")
	// Whatever holds the commit, a server that vouches included, the removals have
	// no wide base: the refusal stands at every step.
	refused := func(step string) {
		t.Helper()
		if _, err := judge(work, "origin", "ob"); err == nil || !strings.Contains(err.Error(), "origin/main") {
			t.Errorf("%s: err = %v, want the missing-base refusal", step, err)
		}
	}
	refused("after the waived push")
	gitIn(t, work, "push", "origin", "HEAD~1:refs/heads/throwaway")
	refused("with a throwaway of the destination")
	gitIn(t, work, "push", "upstream", "--delete", "upstreamtag")
	gitIn(t, work, "fetch", "--prune", "upstream")
	gitIn(t, work, "push", "origin", "HEAD~1:refs/heads/upstreamtag")
	refused("with no other remote holding the fork point")
}

func TestOnlyTheDestinationsOwnRemoteIsNeverAForkPoint(t *testing.T) {
	work := orphanPushed(t)
	if fp := forkPoint(work, "origin"); !fp.ok {
		t.Errorf("the other remote holds the tag commit: %+v", fp)
	}
	if fp := forkPoint(work, "upstream"); !fp.ok {
		t.Errorf("seen from upstream, origin is the other remote and holds the tag commit: %+v", fp)
	}
	if fp := forkPoint(work, "nobody"); !fp.ok {
		t.Errorf("a name that is no remote skips nothing: %+v", fp)
	}
	if got := destRemote(work, "-u upstream ob"); got != "upstream" {
		t.Errorf("destRemote = %q", got)
	}
	gitIn(t, work, "config", "branch.ob.pushRemote", "upstream")
	if got := destRemote(work, ""); got != "upstream" {
		t.Errorf("bare push: destRemote = %q", got)
	}
}

func TestAFastForwardBaseNeedsExactlyOneCleanDestination(t *testing.T) {
	work := orphanPushed(t)
	if got := fastForwardBase(work, []string{"origin/ob"}, "", "origin ob"); got == "" {
		t.Fatal("one destination, a fast-forward: no base")
	}
	// The gate judges HEAD: a push of anything else was never read.
	for _, args := range []string{"origin evil:ob", "origin --branches", "origin other", "origin +x:ob", "origin --all"} {
		if got := fastForwardBase(work, []string{"origin/ob"}, "", args); got != "" {
			t.Errorf("%q: base %q for a push that is not HEAD's", args, got)
		}
	}
	for _, args := range []string{"origin", "origin ob", "origin HEAD:ob", "-u origin refs/heads/ob:ob", "origin +ob"} {
		if got := fastForwardBase(work, []string{"origin/ob"}, "", args); got == "" {
			t.Errorf("%q: no base for a push of HEAD", args)
		}
	}
	gitIn(t, work, "checkout", "--quiet", "--detach")
	if sendsHead(work, "origin ob") || !sendsHead(work, "origin HEAD:ob") {
		t.Error("a detached HEAD is no branch name, HEAD is still HEAD")
	}
	for name, tc := range map[string]struct {
		dests []string
		bad   string
	}{
		"none":      {nil, ""},
		"two":       {[]string{"origin/ob", "origin/fresh"}, ""},
		"two, last": {[]string{"origin/fresh", "origin/ob"}, ""},
		"misread":   {[]string{"origin/ob"}, "a reason"},
		"no such":   {[]string{"origin/fresh"}, ""},
		"misread 0": {nil, "a reason"},
	} {
		// A refusal that is only a panic after its guard is gone is no refusal: the
		// panic is turned into the assertion.
		got, panicked := "", any(nil)
		func() {
			defer func() { panicked = recover() }()
			got = fastForwardBase(work, tc.dests, tc.bad, "origin ob")
		}()
		if panicked != nil || got != "" {
			t.Errorf("%s: base %q (panic %v), want none", name, got, panicked)
		}
	}
}

func TestAFastForwardBaseIsRefusedWhenThePushIsNotOne(t *testing.T) {
	work := orphanPushed(t)
	if _, err := judge(work, "origin", "fresh"); err == nil || !strings.Contains(err.Error(), "origin/main") {
		t.Errorf("new branch: err = %v, want the missing-base refusal", err)
	}
	for _, args := range [][]string{{"origin", "ob", "fresh"}, {"origin", "--all"}, {"origin", "--branches"}, {"origin", "fresh:ob"}} {
		if _, err := judge(work, args...); err == nil || !strings.Contains(err.Error(), "origin/main") {
			t.Errorf("%v: err = %v, want the missing-base refusal", args, err)
		}
	}
	// Not a fast-forward: the branch was rewritten under origin/ob.
	gitIn(t, work, "reset", "--hard", "--quiet", "HEAD~1")
	gitIn(t, work, "commit", "--amend", "--allow-empty", "-m", "rewritten the tag commit")
	if _, err := judge(work, "origin", "ob"); err == nil {
		t.Errorf("a rewritten branch was judged from origin/ob")
	}
	if got := fastForwardBase(work, []string{"origin/ob"}, "", "origin +ob"); got != "" {
		t.Errorf("origin/ob is no ancestor of the rewritten branch, base %q", got)
	}
}

// git reads any unambiguous abbreviation of a long option and bundles short ones,
// so the options are read from an allow-list of exact spellings, not refused by a
// list of them.
func TestOnlyKnownSpellingsOfAnOptionAreRead(t *testing.T) {
	work := orphanPushed(t)
	for _, line := range []string{
		"origin --al", "origin --branche", "origin --mirro", "origin -fo -o evil:ob",
		"origin --push-opt -o evil:ob", "origin ob --tags", "origin --tag", "origin --delete",
		"origin -d", "origin --receive-pack=x", "origin --exec=x", "origin --force-with-leas",
	} {
		if got := ffOf(work, line); got != "" {
			t.Errorf("%q: base %q, want none for a spelling that is not read", line, got)
		}
	}
	for _, line := range []string{
		"-f origin ob", "--force-with-lease=ob:abc origin ob", "-u -q -v origin ob", "-n origin ob",
		"--no-verify --follow-tags --atomic origin ob", "-o evil:ob origin ob", "--push-option=x origin ob",
		"--force-with-lease --force-if-includes origin ob",
	} {
		if got := ffOf(work, line); got == "" {
			t.Errorf("%q: no base, a known flag", line)
		}
	}
}

// A push refspec in the configuration decides what `gitpush origin` sends.
func TestAConfiguredPushRefspecIsNotAPushOfHead(t *testing.T) {
	for _, set := range [][]string{
		{"remote.origin.push", "refs/heads/evil:refs/heads/ob"},
		{"remote.origin.mirror", "true"},
		{"push.default", "matching"},
	} {
		work := orphanPushed(t)
		gitIn(t, work, "config", set[0], set[1])
		for _, line := range []string{"origin", ""} {
			if got := ffOf(work, line); got != "" {
				t.Errorf("%q with %v: base %q, want none", line, set, got)
			}
		}
		if got := ffOf(work, "origin ob"); got == "" && set[0] != "remote.origin.mirror" {
			t.Errorf("a refspec on the line wins over %v: no base", set)
		}
	}
	work := orphanPushed(t)
	gitIn(t, work, "config", "push.default", "simple")
	if got := ffOf(work, "origin"); got == "" {
		t.Error("push.default simple sends HEAD: no base")
	}
}

const guardedU = "package g\n\nimport \"errors\"\n\nfunc Total(xs []int) (int, error) {\n\tif len(xs) == 0 {\n\t\treturn 0, errors.New(\"empty\")\n\t}\n\treturn len(xs), nil\n}\n"

// orphanDeleted is an orphan branch "ob" whose second commit deletes a guard,
// pushed once to origin (the waived push), with a harmless commit on top. The
// tag commit is on no remote: upstream is added by the caller, and tags nothing.
func orphanDeleted(t *testing.T) (work, tag string) {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	work = newPushRepo(t)
	gitIn(t, work, "checkout", "--orphan", "ob")
	gitIn(t, work, "rm", "-rf", "--quiet", ".")
	writeIn(t, work, "go.mod", "module example.com/g\n\ngo 1.27\n")
	writeIn(t, work, "g.go", guardedU)
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "the upstream tag")
	tag = strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	writeIn(t, work, "g.go", "package g\n\nfunc Total(xs []int) (int, error) {\n\treturn len(xs), nil\n}\n")
	gitIn(t, work, "commit", "-am", "drop the guard")
	gitIn(t, work, "push", "origin", "ob") // the waived push
	writeIn(t, work, "h.go", "package g\n\nfunc H() int { return 1 }\n")
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "on top")
	return work, tag
}

func noVoucher(t *testing.T, work string, args ...string) {
	t.Helper()
	if fp := forkPoint(work, args[0]); fp.ok {
		t.Errorf("%v: vouched: %+v", args, fp)
	}
}

// Two names for the destination's own repository are one repository.
func TestAnotherNameForTheDestinationDoesNotVouchForIt(t *testing.T) {
	work, _ := orphanDeleted(t)
	url := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	gitIn(t, work, "remote", "add", "mirror", url)
	gitIn(t, work, "fetch", "mirror")
	noVoucher(t, work, "origin", "ob")
	// the address spelled otherwise: a trailing slash, and an insteadOf alias
	gitIn(t, work, "remote", "set-url", "mirror", url+"/")
	noVoucher(t, work, "origin", "ob")
	gitIn(t, work, "config", "url."+url+".insteadOf", url+"-alias")
	gitIn(t, work, "remote", "set-url", "mirror", url+"-alias")
	noVoucher(t, work, "origin", "ob")
	// pushurl: a remote that PUSHES to the destination is the destination
	gitIn(t, work, "remote", "set-url", "mirror", filepath.Join(t.TempDir(), "elsewhere.git"))
	gitIn(t, work, "remote", "set-url", "--push", "mirror", url)
	noVoucher(t, work, "origin", "ob")
}

// A tracking ref is written by the pusher; only what a server advertises vouches.
func TestAForgedTrackingRefDoesNotVouch(t *testing.T) {
	work, tag := orphanDeleted(t)
	addUpstream(t, work) // a server that advertises nothing
	gitIn(t, work, "update-ref", "refs/remotes/upstream/forged", tag)
	noVoucher(t, work, "origin", "ob")
	// ...and a server that fails to answer is no voucher either
	gitIn(t, work, "remote", "set-url", "upstream", filepath.Join(t.TempDir(), "gone.git"))
	if fp := forkPoint(work, "origin"); fp.ok || !strings.Contains(fp.said, "ls-remote upstream failed") {
		t.Errorf("a dead server: %+v", fp)
	}
	// the server advertises the tag commit: it vouches (for coverage; the removals
	// still have no base and the push is refused)
	gitIn(t, work, "remote", "set-url", "upstream", filepath.Join(t.TempDir(), "up2.git"))
	gitIn(t, filepath.Dir(work), "init", "--bare", "-b", "main", strings.TrimSpace(gitIn(t, work, "remote", "get-url", "upstream")))
	gitIn(t, work, "push", "upstream", tag+":refs/heads/tag")
	if fp := forkPoint(work, "origin"); !fp.ok || !strings.Contains(fp.why, "vouched by remote upstream") {
		t.Errorf("an advertised tag commit: %+v", fp)
	}
	if _, err := judge(work, "origin", "ob"); err == nil {
		t.Error("a voucher stood in for the wide base")
	}
}

func TestRemoteAddressesAreNormalised(t *testing.T) {
	same := [][]string{
		{"https://github.com/o/r.git", "HTTPS://GitHub.com/o/r/", "https://user@github.com/o/r"},
		{"git@github.com:o/r.git", "ssh://git@github.com/o/r", "github.com:o/r"},
		{"/a/b/c.git/", "/a/b/c"},
	}
	for _, g := range same {
		for _, u := range g[1:] {
			if normalURL(u) != normalURL(g[0]) {
				t.Errorf("%q = %q, but %q", u, normalURL(u), normalURL(g[0]))
			}
		}
	}
	if normalURL("https://github.com/o/r") == normalURL("https://github.com/o/q") {
		t.Error("two repositories are one")
	}
}

// git reads GIT_CONFIG_* from the command's environment; the gate does not.
func TestAGitVariableOfTheCommandIsNotReadByTheGate(t *testing.T) {
	cfg := "GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=remote.origin.push GIT_CONFIG_VALUE_0=evil:ob"
	for _, cmd := range []string{
		cfg + " gitpush origin",
		"export " + cfg + "; gitpush origin",
		cfg + "\ngitpush origin",
		"GIT_CONFIG_PARAMETERS=x gitpush origin ob",
	} {
		ps := pushesIn(cmd, "/w")
		if len(ps) != 1 || !strings.Contains(ps[0].args, "GIT_CONFIG") {
			t.Fatalf("%q: pushes %+v", cmd, ps)
		}
		if _, bad := pushWords(ps[0].args); !strings.Contains(bad, "which git reads") {
			t.Errorf("%q: bad = %q", cmd, bad)
		}
	}
	work := orphanPushed(t)
	if _, err := judge(work, "GIT_CONFIG_COUNT=1", "origin", "ob"); err == nil || !strings.Contains(err.Error(), "origin/main") {
		t.Errorf("a GIT_ variable on the line: err = %v, want the missing-base refusal", err)
	}
	if ps := pushesIn("FOO=1 MUTSWEEP_SKIP=1 gitpush origin", "/w"); len(ps) != 1 || ps[0].args != "origin" || !ps[0].skip {
		t.Errorf("other assignments stay out of the arguments: %+v", ps)
	}
}

// A server that advertises only history unrelated to HEAD vouches for nothing.
func TestAnUnrelatedAdvertisedTipDoesNotVouch(t *testing.T) {
	work, _ := orphanDeleted(t)
	addUpstream(t, work)
	gitIn(t, work, "checkout", "--orphan", "other")
	gitIn(t, work, "commit", "--allow-empty", "-m", "unrelated")
	gitIn(t, work, "push", "upstream", "other")
	gitIn(t, work, "checkout", "ob")
	if fp := forkPoint(work, "origin"); fp.ok || !strings.Contains(fp.said, "no other remote advertises") {
		t.Errorf("%+v, want no voucher: no other remote advertises", fp)
	}
}

// revLists counts the rev-list calls a test's git makes.
func revLists(t *testing.T) *int {
	t.Helper()
	n := new(int)
	withGit(t, func(args []string) ([]byte, error, bool) {
		if len(args) > 0 && args[0] == "rev-list" {
			*n++
		}
		return nil, nil, false
	})
	return n
}

// No tip, or more tips than git is handed, is no voucher and costs no rev-list.
func TestTheTipsOfAVoucherAreBounded(t *testing.T) {
	work, _ := orphanDeleted(t)
	addUpstream(t, work)
	n := revLists(t)
	if rg := forkPoint(work, "origin"); rg.ok || *n != 0 {
		t.Errorf("no tips: ok %v after %d rev-list(s)", rg.ok, *n)
	}
	gitIn(t, work, "push", "upstream", "ob:refs/heads/a", "ob:refs/heads/b")
	old := maxVouchTips
	maxVouchTips = 1
	t.Cleanup(func() { maxVouchTips = old })
	if rg := forkPoint(work, "origin"); rg.ok || *n != 0 {
		t.Errorf("2 tips over a bound of 1: ok %v after %d rev-list(s)", rg.ok, *n)
	}
	maxVouchTips = old
	if forkPoint(work, "origin"); *n != 1 {
		t.Errorf("under the bound: %d rev-list(s), want 1", *n)
	}
}

// A rev-list that fails says nothing: not the "every commit is held" reading.
func TestAFailedRangeListSaysNothing(t *testing.T) {
	work, _ := orphanDeleted(t)
	withGit(t, func(args []string) ([]byte, error, bool) {
		if len(args) > 0 && args[0] == "rev-list" {
			return nil, errors.New("boom"), true
		}
		return nil, nil, false
	})
	if rg := readRange(work, []string{"rev-list", "HEAD"}, "x"); rg != (rangeOf{}) {
		t.Errorf("readRange = %+v, want the empty range", rg)
	}
}

// pushRange does not read the range of arguments it was told it cannot read.
func TestPushRangeRefusesWhatCouldNotBeRead(t *testing.T) {
	work, _ := orphanDeleted(t)
	if rg := pushRange(work, []string{"refs/remotes/origin/ob"}, "bad words"); rg.ok || rg.said != "bad words" {
		t.Errorf("pushRange = %+v, want said \"bad words\"", rg)
	}
}

// A remote named like an option must not turn into one: `git ls-remote --refs`
// lists the DEFAULT remote, so origin would vouch for itself.
func TestARemoteNamedLikeAnOptionIsNeverAskedAbout(t *testing.T) {
	work, _ := orphanDeleted(t)
	gitIn(t, work, "config", "remote.--refs.url", filepath.Join(t.TempDir(), "elsewhere.git"))
	gitIn(t, work, "config", "remote.-q.url", filepath.Join(t.TempDir(), "other.git"))
	noVoucher(t, work, "origin", "ob")
	for _, n := range []string{"-x", "--refs", "-"} {
		if isBranchName(work, n) {
			t.Errorf("isBranchName(%q) = true", n)
		}
	}
	if tips, err := lsRemote(work, "--refs"); err == nil {
		t.Errorf("lsRemote(--refs) listed %v: the name was read as an option", tips)
	}
	if ids, _, ok := remoteIdentity(work, "--push"); ok || len(ids) != 0 {
		t.Errorf("remoteIdentity(--push) = %v, %v: an unknown remote has no identity", ids, ok)
	}
}

func TestAdvertisedTipsAreObjectNames(t *testing.T) {
	h40 := strings.Repeat("ab", 20)
	h64 := strings.Repeat("0f", 32)
	tips, err := parseTips([]byte(h40 + "\trefs/heads/a\n" + h64 + "\trefs/tags/v\n" + h40 + "\trefs/tags/v^{}\n\n"))
	if err != nil || len(tips) != 2 || tips[0] != h40 || tips[1] != h64 {
		t.Errorf("tips %v, err %v", tips, err)
	}
	for _, bad := range []string{
		strings.Repeat("zz", 20),     // 40 characters, not hex
		strings.Repeat("a", 41),      // neither 40 nor 64
		strings.Repeat("a", 39),      // short
		"--upload-pack=x" + h40[:25], // an option in a tip's place
		strings.ToUpper(h40),         // object names are lower case
	} {
		if tips, err := parseTips([]byte(bad + "\trefs/heads/a\n")); err == nil {
			t.Errorf("%q accepted: %v", bad, tips)
		}
	}
}

func TestTheOutputOfLsRemoteIsBounded(t *testing.T) {
	work, _ := orphanDeleted(t)
	if _, err := lsRemote(work, "origin"); err != nil {
		t.Fatal(err)
	}
	old := lsRemoteMax
	lsRemoteMax = 10
	t.Cleanup(func() { lsRemoteMax = old })
	if tips, err := lsRemote(work, "origin"); err == nil || !strings.Contains(err.Error(), "more than 10 bytes") {
		t.Errorf("tips %v, err %v, want the bound refused", tips, err)
	}
}

func TestPortsAndHostsAreReadWhenAddressesAreCompared(t *testing.T) {
	same := [][]string{
		{"https://github.com/o/r", "https://github.com:443/o/r", "ssh://git@github.com:22/o/r.git", "https://www.github.com/O/R/", "https://github.com//o//r", "git@www.GitHub.com:o/r.git"},
		{"https://example.com:8443/o/r", "ssh://example.com:8443/o/r.git"},
	}
	for _, g := range same {
		for _, u := range g[1:] {
			if normalURL(u) != normalURL(g[0]) {
				t.Errorf("%q = %q, but %q", u, normalURL(u), normalURL(g[0]))
			}
		}
	}
	for _, d := range [][2]string{
		{"https://github.com:8443/o/r", "https://github.com/o/r"},
		{"https://example.com/O/R", "https://example.com/o/r"}, // only github.com is case-blind
		{"https://github.com/o/r", "https://github.com/o"},
	} {
		if normalURL(d[0]) == normalURL(d[1]) {
			t.Errorf("%q and %q are one: %q", d[0], d[1], normalURL(d[0]))
		}
	}
}

func TestHomeAndConfigHomeAreReadLikeGitVariables(t *testing.T) {
	for _, v := range []string{"HOME=/x", "XDG_CONFIG_HOME=/x"} {
		cmd := v + " gitpush origin"
		ps := pushesIn(cmd, "/w")
		if len(ps) != 1 || !strings.Contains(ps[0].args, v) {
			t.Fatalf("%q: pushes %+v", cmd, ps)
		}
		if _, bad := pushWords(ps[0].args); !strings.Contains(bad, "which git reads") {
			t.Errorf("%q: bad = %q", cmd, bad)
		}
	}
	if ps := pushesIn("HOMEX=1 XDG_CONFIG_HOME2=1 gitpush origin", "/w"); len(ps) != 1 || ps[0].args != "origin" {
		t.Errorf("look-alikes stay out: %+v", ps)
	}
}

func TestALineThatIsNotATipIsRefused(t *testing.T) {
	if tips, err := parseTips([]byte("noise\n")); err == nil {
		t.Errorf("accepted %v", tips)
	}
}
