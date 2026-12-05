package main

// Round 11 of #53. The removals are judged exactly as v0.21.3 judged them
// (against origin's refs, run first), whatever remote, refspec, push URL or
// voucher the push involves. Vouching only narrows the coverage of added lines,
// bounded in remotes, concurrency and time.

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Every configuration the two round-10 reviews used to move the removals base
// is a push v0.21.3 refused: so it is here.
func TestNoRemoteConfigurationMovesTheRemovalsBase(t *testing.T) {
	for name, tc := range map[string]struct {
		setup func(t *testing.T, work string)
		line  string
	}{
		"plain origin": {func(t *testing.T, work string) {}, "gitpush origin feat2"},
		"pushurl": {func(t *testing.T, work string) {
			gitIn(t, work, "config", "remote.origin.pushurl", "https://github.com/example-other/repo.git")
		}, "gitpush origin feat2"},
		"pushInsteadOf": {func(t *testing.T, work string) {
			gitIn(t, work, "config", "url.https://github.com/example-other/.pushInsteadOf", "https://github.com/example-dest/")
		}, "gitpush origin feat2"},
		"push.default": {func(t *testing.T, work string) {
			gitIn(t, work, "config", "push.default", "upstream")
		}, "gitpush origin feat2"},
		"branch pushRemote": {func(t *testing.T, work string) {
			gitIn(t, work, "remote", "add", "pr", "https://github.com/example-pr/repo.git")
			gitIn(t, work, "config", "branch.feat2.pushRemote", "pr")
		}, "gitpush"},
		"fetch refspec into refs/remotes/o2/main": {func(t *testing.T, work string) {
			gitIn(t, work, "remote", "add", "o2", "https://github.com/example-o2/repo.git")
			gitIn(t, work, "config", "remote.o2.fetch", "+refs/heads/feat2:refs/remotes/o2/main")
			gitIn(t, work, "update-ref", "refs/remotes/o2/main", "HEAD")
		}, "gitpush o2 feat2"},
		"never-fetched remote": {func(t *testing.T, work string) {
			gitIn(t, work, "remote", "add", "fresh", "https://github.com/example-fresh/repo.git")
		}, "gitpush fresh feat2"},
		"a bare URL":   {func(t *testing.T, work string) {}, "gitpush https://github.com/example-url/repo.git feat2"},
		"the scp form": {func(t *testing.T, work string) {}, "gitpush git@github.com:example-scp/repo.git feat2"},
	} {
		t.Run(name, func(t *testing.T) {
			work, _ := removalRepoFor(t)
			realHostRules(t)
			tc.setup(t, work)
			code, msg, why := hookOn(t, work, tc.line)
			if code != 2 || !strings.Contains(why, "refusal removed") {
				t.Errorf("exit %d, want the removal refused:\nstdout: %s\nstderr: %s", code, msg, why)
			}
		})
	}
}

// Many remotes that never answer, a spent vouching budget and MUTSWEEP_SKIP=1
// leave the removals refused: they run first, before any of it.
func TestManyMuteRemotesAndTheSkipFlagDoNotWaiveARemoval(t *testing.T) {
	work, _ := removalRepoFor(t)
	realHostRules(t)
	for i := range 60 {
		gitIn(t, work, "remote", "add", fmt.Sprintf("m%02d", i), fmt.Sprintf("https://m%02d.example.org/me/x", i))
	}
	oldLs, oldBudget := lsRemote, vouchBudget
	t.Cleanup(func() { lsRemote, vouchBudget = oldLs, oldBudget })
	lsRemote = func(root, remote string) ([]string, error) {
		time.Sleep(50 * time.Millisecond)
		return nil, errDeadline
	}
	vouchBudget = time.Millisecond
	for _, skip := range []string{"", "1"} {
		t.Setenv("MUTSWEEP_SKIP", skip)
		code, msg, why := hookOn(t, work, "gitpush origin feat2")
		if code != 2 || !strings.Contains(why, "refusal removed") {
			t.Errorf("MUTSWEEP_SKIP=%q: exit %d, want the removal refused:\nstdout: %s\nstderr: %s", skip, code, msg, why)
		}
	}
}

func manyRemotes(t *testing.T, work string, n int) {
	t.Helper()
	for i := range n {
		gitIn(t, work, "remote", "add", fmt.Sprintf("v%02d", i), fmt.Sprintf("https://v%02d.example.org/me/x", i))
	}
}

// At most maxVouchRemotes remotes are asked, and the cut says so.
func TestAtMostTwentyRemotesAreAsked(t *testing.T) {
	work, a := deletedGuardRepo(t)
	manyRemotes(t, work, 35)
	var mu sync.Mutex
	asked := map[string]bool{}
	old := lsRemote
	t.Cleanup(func() { lsRemote = old })
	lsRemote = func(root, remote string) ([]string, error) {
		mu.Lock()
		asked[remote] = true
		mu.Unlock()
		return []string{a}, nil
	}
	forkPoint(work, "origin")
	if len(asked) != maxVouchRemotes || maxVouchRemotes != 20 {
		t.Errorf("%d remotes asked (limit %d), want 20", len(asked), maxVouchRemotes)
	}
	if !asked["v00"] || asked["v34"] {
		t.Errorf("the first names by sort order are asked: %v", asked)
	}
}

// At most maxVouchConcurrent ls-remote calls run at once.
func TestAtMostEightLsRemotesRunAtOnce(t *testing.T) {
	work, a := deletedGuardRepo(t)
	manyRemotes(t, work, 20)
	var now, peak atomic.Int32
	old := lsRemote
	t.Cleanup(func() { lsRemote = old })
	lsRemote = func(root, remote string) ([]string, error) {
		n := now.Add(1)
		for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
		}
		time.Sleep(30 * time.Millisecond)
		now.Add(-1)
		return []string{a}, nil
	}
	forkPoint(work, "origin")
	if p := peak.Load(); p > 8 || p < 2 || maxVouchConcurrent != 8 {
		t.Errorf("peak concurrency %d, want 2..8 (limit %d)", p, maxVouchConcurrent)
	}
}

// A remote with a proxy or an external helper configured is not asked.
func TestARemoteBehindAProxyOrAHelperIsNotAsked(t *testing.T) {
	for name, set := range map[string][]string{
		"remote proxy": {"remote.p.proxy", "http://proxy.example.org:3128"},
		"remote vcs":   {"remote.p.vcs", "ext"},
		"http.proxy":   {"http.proxy", "http://proxy.example.org:3128"},
		"url proxy":    {"http.https://p.example.org/.proxy", "http://proxy.example.org:3128"},
	} {
		t.Run(name, func(t *testing.T) {
			work, a := deletedGuardRepo(t)
			gitIn(t, work, "remote", "add", "p", "https://p.example.org/me/x")
			addHarmlessCommit(t, work)
			var asked atomic.Int32
			old := lsRemote
			t.Cleanup(func() { lsRemote = old })
			lsRemote = func(root, remote string) ([]string, error) {
				asked.Add(1)
				return []string{a}, nil
			}
			if fp := forkPoint(work, "origin"); !fp.ok || asked.Load() == 0 {
				t.Fatalf("control: p vouches without the setting: %+v", fp)
			}
			asked.Store(0)
			gitIn(t, work, "config", set[0], set[1])
			if fp := forkPoint(work, "origin"); fp.ok || asked.Load() != 0 {
				t.Errorf("asked %d times, fp %+v: a proxied remote vouched", asked.Load(), fp)
			}
		})
	}
}

// The vouching phase has its own deadline: ls-remote is bounded by it.
func TestVouchingHasASubDeadline(t *testing.T) {
	if vouchBudget >= hookBudget || vouchBudget <= 0 {
		t.Errorf("vouchBudget %v inside hookBudget %v", vouchBudget, hookBudget)
	}
	vouchDeadline = time.Now().Add(-time.Second)
	t.Cleanup(func() { vouchDeadline = time.Time{} })
	start := time.Now()
	_, err := lsRemote(t.TempDir(), "nobody")
	if !errors.Is(err, errDeadline) || time.Since(start) > 3*time.Second {
		t.Errorf("err = %v after %v, want a prompt failure past the vouching deadline", err, time.Since(start))
	}
}
