package main

// Review of mutate#53, round 14: a vouched base may only NARROW the range
// (git-merge-base(1) --is-ancestor); a remote spelled through url.<base>.insteadOf
// is read as git reads it (git-config(1)), in pushRange and in forkPoint alike; a
// trailing dot on a host is not another address; transport overrides block vouching.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A fork whose origin/main carries a patch (p.go, with a guard) that upstream
// lacks: a harmless branch cut from it is not asked to cover that patch, with or
// without an upstream remote. Vouching X, upstream's tip, would WIDEN the range.
func TestAVouchedBaseBelowTheMergeBaseNeverWidensTheRange(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	upstream := filepath.Join(t.TempDir(), "upstream.git")
	gitIn(t, filepath.Dir(upstream), "init", "--bare", "-b", "main", upstream)
	gitIn(t, work, "checkout", "main")
	gitIn(t, work, "remote", "add", "upstream", upstream)
	gitIn(t, work, "push", "upstream", "main") // X
	writeIn(t, work, "p.go", strings.ReplaceAll(guardedU, "Total", "Patched"))
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "the fork's own patch (P)")
	gitIn(t, work, "push", "origin", "main")
	gitIn(t, work, "checkout", "-b", "patchwork")
	addHarmlessCommit(t, work)

	v, err := judge(work, "origin", "patchwork")
	if err != nil {
		t.Fatal(err)
	}
	if got := refusedFiles(v); got != "" {
		t.Errorf("the fork's own patch was demanded: %q (notes %q)", got, v.notes)
	}
	if n := strings.Join(v.notes, "\n"); strings.Contains(n, "vouched by") {
		t.Errorf("a base that widens the range was taken: %q", n)
	}
	if code, _, why := hookOn(t, work, "gitpush origin patchwork"); code != 0 {
		t.Errorf("hook exit %d, want 0:\n%s", code, why)
	}
}

// A remote spelled as an https URL that url.<base>.insteadOf points back at this
// disk is a disk: it holds no commit for a server, so an unswept guard stays judged.
func TestADiskRemoteBehindInsteadOfNarrowsNothing(t *testing.T) {
	work := newPushRepo(t)
	old := isNetworkURL
	originPath := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	isNetworkURL = func(u string) bool { return realNetworkURL(u) || u == originPath }
	t.Cleanup(func() { isNetworkURL = old })
	v, err := judge(work, "origin", "feature")
	if err != nil {
		t.Fatal(err)
	}
	if got := refusedFiles(v); got != "g.go" {
		t.Fatalf("control: judged %q, want g.go", got)
	}
	gitIn(t, work, "branch", "parked")
	gitIn(t, work, "config", "url."+work+".insteadOf", "https://example.invalid/self")
	gitIn(t, work, "remote", "add", "self", "https://example.invalid/self")
	gitIn(t, work, "fetch", "self")
	if err := os.WriteFile(filepath.Join(work, "NOTE.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "a note")
	if v, err = judge(work, "origin", "feature"); err != nil {
		t.Fatal(err)
	}
	if got := refusedFiles(v); got != "g.go" {
		t.Errorf("a disk behind insteadOf narrowed the range: judged %q, notes %q", got, v.notes)
	}
	if nets := remoteNetwork(work); nets["self"] || !nets["origin"] {
		t.Errorf("remoteNetwork = %v, want self a disk and origin a network remote", nets)
	}
}

// A destination given as an insteadOf alias is the same address as origin's URL,
// so origin does not vouch for itself.
func TestADestinationSpelledThroughInsteadOfIsStillTheDestination(t *testing.T) {
	work := newPushRepo(t)
	oi, op, ol := isNetworkURL, publicHost, lsRemote
	t.Cleanup(func() { isNetworkURL, publicHost, lsRemote = oi, op, ol })
	isNetworkURL, publicHost = realNetworkURL, func(string) bool { return true }
	gitIn(t, work, "remote", "set-url", "origin", "https://github.com/me/fork")
	gitIn(t, work, "config", "url.https://github.com/.insteadOf", "gh:")
	gitIn(t, work, "remote", "add", "other", "https://example.org/someone/else")
	asked := map[string]bool{}
	lsRemote = func(root, remote string) ([]string, error) {
		asked[remote] = true
		return nil, nil
	}
	fp := forkPoint(work, "gh:me/fork")
	if asked["origin"] || !asked["other"] {
		t.Errorf("asked %v (%+v): origin is the destination spelled as gh:me/fork and never vouches, other does", asked, fp)
	}
}

// A trailing dot is the same host, in the host rule and in the address alike.
func TestATrailingDotHostIsOneAddress(t *testing.T) {
	for _, c := range []struct{ dotted, plain string }{
		{"https://github.com./o/r", "https://github.com/o/r"},
		{"https://github.com.:8443/o/r", "https://github.com:8443/o/r"},
		{"ssh://git@github.com./o/r", "ssh://git@github.com/o/r"},
		{"git@github.com.:o/r", "git@github.com:o/r"},
	} {
		if a, b := normalURL(c.dotted), normalURL(c.plain); a != b {
			t.Errorf("normalURL(%q) = %q, normalURL(%q) = %q", c.dotted, a, c.plain, b)
		}
	}
	if !realPublicHost("https://github.com./o/r") {
		t.Error("control: the dotted spelling is a public host")
	}
}

// A transport override that can send a public name to another machine blocks
// vouching, as a proxy does.
func TestATransportOverrideBlocksVouching(t *testing.T) {
	for _, c := range []struct {
		key, val string
		want     bool
	}{
		{"http.curloptResolve", "github.com:443:127.0.0.1", true},
		{"http.https://github.com/.curloptResolve", "github.com:443:127.0.0.1", true},
		{"http.sslVerify", "false", true},
		{"http.https://github.com/.sslVerify", "off", true},
		{"http.sslVerify", "true", false},
		{"http.postBuffer", "1048576", false},
	} {
		work := newPushRepo(t)
		gitIn(t, work, "config", c.key, c.val)
		blocked := vouchBlocked(work)
		if blocked == nil {
			t.Fatal("configuration unreadable")
		}
		if got := blocked("origin"); got != c.want {
			t.Errorf("%s=%s: blocked = %v, want %v", c.key, c.val, got, c.want)
		}
	}
}
