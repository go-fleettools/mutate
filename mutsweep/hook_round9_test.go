package main

// Round 9 (mutate#53): a voucher narrows which added lines are judged for
// COVERAGE and never the removals check (git-rev-list(1) `HEAD --not <tips>`
// reads a range; the deleted guards are read against the wide base); a server on
// this machine or its local network never vouches; a remote that does not answer
// git ls-remote (git-ls-remote(1)) in its own, shorter, budget simply does not.

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// deletedGuardRepo is a clone whose branch feat2 holds one commit (A) that deletes
// the guard of g2.go, which origin/main has. It returns the clone and A's id.
func deletedGuardRepo(t *testing.T) (work, commitA string) {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	work = newPushRepo(t)
	gitIn(t, work, "checkout", "main")
	writeIn(t, work, "g2.go", strings.ReplaceAll(guardedU, "Total", "Total2"))
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "g2 guard")
	gitIn(t, work, "push", "origin", "main")
	gitIn(t, work, "checkout", "-b", "feat2")
	writeIn(t, work, "g2.go", "package g\n\nfunc Total2(xs []int) (int, error) {\n\treturn len(xs), nil\n}\n")
	gitIn(t, work, "commit", "-am", "drop the guard (A)")
	commitA = strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	return work, commitA
}

// addHarmlessCommit is commit B on top of A: no guard anywhere in it.
func addHarmlessCommit(t *testing.T, work string) {
	t.Helper()
	writeIn(t, work, "h.go", "package g\n\nfunc H() int { return 1 }\n")
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "harmless (B)")
}

// A second fork the pusher owns holds the commit that deletes a guard: it narrows
// the coverage range, said, and the deleted guard is still read and refused.
func TestASecondForkNarrowsCoverageNeverRemovals(t *testing.T) {
	work, a := deletedGuardRepo(t)
	if v, err := judge(work, "origin", "feat2"); err != nil || len(removedOf(v)) != 1 {
		t.Fatalf("control: the deletion is not seen without a second fork: %v, %v", removedOf(v), err)
	}
	fork2 := filepath.Join(t.TempDir(), "fork2.git")
	gitIn(t, filepath.Dir(fork2), "init", "--bare", "-b", "main", fork2)
	gitIn(t, work, "remote", "add", "fork2", fork2)
	gitIn(t, work, "push", "fork2", "feat2")
	addHarmlessCommit(t, work)
	v, err := judge(work, "origin", "feat2")
	if err != nil {
		t.Fatal(err)
	}
	if got := removedOf(v); len(got) != 1 || !strings.Contains(got[0], "Total2") {
		t.Errorf("removed = %v: a second fork excused a deleted guard", got)
	}
	n := strings.Join(v.notes, "\n")
	for _, want := range []string{"1 commit(s)", "vouched by remote fork2, tip " + a[:10]} {
		if !strings.Contains(n, want) {
			t.Errorf("the note does not say %q: %q", want, n)
		}
	}
	code, _, why := hookOn(t, work, "gitpush origin feat2")
	if code != 2 || !strings.Contains(why, "refusal removed") || !strings.Contains(why, "vouched by remote fork2") {
		t.Errorf("the hook exit %d, want a removal refusal that names the voucher:\n%s", code, why)
	}
}

// The same laundering through a server that is on this machine: it never vouches.
func TestAServerOnThisMachineNeverVouches(t *testing.T) {
	work, a := deletedGuardRepo(t)
	addHarmlessCommit(t, work)
	gitIn(t, work, "remote", "add", "lan", "git://127.0.0.1:9/me/fork")
	realIs, realPub, realLs := isNetworkURL, publicHost, lsRemote
	t.Cleanup(func() { isNetworkURL, publicHost, lsRemote = realIs, realPub, realLs })
	isNetworkURL = func(u string) bool { return realNetworkURL(u) || filepath.IsAbs(u) }
	asked := 0
	lsRemote = func(root, remote string) ([]string, error) {
		asked++
		return []string{a}, nil
	}
	publicHost = func(string) bool { return true }
	if fp := forkPoint(work, "origin"); !fp.ok {
		t.Fatalf("control: with the host rule off, the server vouches: %+v", fp)
	}
	asked = 0
	publicHost = realPublicHost
	if fp := forkPoint(work, "origin"); fp.ok || asked != 0 {
		t.Errorf("a loopback remote vouched or was asked: %+v, asked %d", fp, asked)
	}
	v, err := judge(work, "origin", "feat2")
	if err != nil {
		t.Fatal(err)
	}
	if got := removedOf(v); len(got) != 1 {
		t.Errorf("removed = %v, want the deleted guard", got)
	}
	if n := strings.Join(v.notes, "\n"); strings.Contains(n, "vouched by") {
		t.Errorf("a loopback remote is named as a voucher: %q", n)
	}
}

func TestWhichHostsMayVouch(t *testing.T) {
	for url, want := range map[string]bool{
		"https://github.com/o/r":               true,
		"https://gitlab.example.org/o":         true,
		"https://example.org./o/r":             true,
		"https://git.company.dev/o/r.git":      true,
		"git@github.com:o/r.git":               false,
		"ssh://git@git.example.org:2222/o/r":   false,
		"ssh://git@github.com/o/r":             false,
		"git://github.com/o/r":                 false,
		"http://github.com/o/r":                false,
		"file:///srv/git/r":                    false,
		"HTTPS://github.com/o/r":               false,
		"https://user:pw@gitlab.example.org/o": false,
		"https://github.com:8443/o/r":          false,
		"https://github.com/o/r?x=1":           false,
		"https://github.com/o/r#f":             false,
		"https://git%68ub.com/o/r":             false,
		"https://8.8.8.8/o/r":                  false,
		"https://[2606:4700::1]:8443/o/r":      false,
		"https://10.0.0.5.nip.io/o":            false,
		"https://x.sslip.io/o":                 false,
		"https://10-0-0-5.example.org/o":       false,
		"https://git.corp.lan/o":               false,
		"https://nas.local/o":                  false,
		"https://nas.internal/o":               false,
		"https://nas.home.arpa/o":              false,
		"https://-a.example.org/o":             false,
		"https://a..example.org/o":             false,
		"https://127.0.0.1/o/r":                false,
		"git://127.0.0.1:9418/o/r":             false,
		"http://127.255.255.254/o":             false,
		"https://localhost/o/r":                false,
		"https://LOCALHOST:3000/o/r":           false,
		"https://git.localhost/o/r":            false,
		"git@localhost:o/r":                    false,
		"ssh://[::1]/o/r":                      false,
		"git@[::1]:o/r":                        false,
		"https://[::ffff:127.0.0.1]/o":         false,
		"https://169.254.169.254/o":            false,
		"https://[fe80::1]/o":                  false,
		"https://10.0.0.5/o":                   false,
		"https://172.16.0.1/o":                 false,
		"https://172.31.255.255/o":             false,
		"https://192.168.1.2/o":                false,
		"https://[fc00::1]/o":                  false,
		"https://[fd12:3456::1]/o":             false,
		"https://100.64.0.1/o":                 false,
		"https://100.127.255.255/o":            false,
		"https://0.0.0.0/o":                    false,
		"https://224.0.0.1/o":                  false,
		"https://nas/o/r":                      false,
		"git@nas:o/r":                          false,
		"https://nas./o/r":                     false,
		"https://2130706433/o":                 false,
		"https://0x7f.1/o":                     false,
		"https://127.1/o":                      false,
		"https://[fe80::1%25eth0]/o":           false,
		"https://[fe80::1%eth0]/o":             false,
		"https://a@127.0.0.1@example.org/o":    false,
		"https://example.org@127.0.0.1/o":      false,
		"https://[::1/o":                       false,
		"https:///o/r":                         false,
		"":                                     false,
		"/srv/git/repo.git":                    false,
		"https://exa mple.org/o":               false,
		"https://example.org\\@127.0.0.1/o":    false,
		"https://example.org?x@127.0.0.1/o":    false,
		"https://100.128.0.1/o":                false,
		"https://172.32.0.1/o":                 false,
		"https://example.0/o":                  false,
	} {
		if got := realPublicHost(url); got != want {
			t.Errorf("realPublicHost(%q) = %v, want %v", url, got, want)
		}
	}
}

// A voucher the 200-tip probe cannot name is still named, by its remote.
func TestAVoucherTheProbeCannotFindIsStillNamed(t *testing.T) {
	work, a := deletedGuardRepo(t)
	if got := voucher(work, a, nil, []string{"x"}); !strings.Contains(got, "remote x") {
		t.Errorf("voucher = %q", got)
	}
	old := maxVouchProbe
	maxVouchProbe = 0
	t.Cleanup(func() { maxVouchProbe = old })
	if got := voucher(work, a, []string{a}, []string{"fork2"}); got != "remote fork2 (or another that answered)" {
		t.Errorf("voucher past the bound = %q", got)
	}
	maxVouchProbe = 5
	if got := voucher(work, a, []string{strings.Repeat("ab", 20), a}, []string{"fork1", "fork2"}); got != "remote fork2, tip "+a[:10] {
		t.Errorf("voucher = %q: a tip whose object is not here must be skipped", got)
	}
}

// ls-remote has its own budget, well inside the hook's, so a silent remote leaves
// the fallback time to run.
func TestLsRemoteHasItsOwnShorterBudget(t *testing.T) {
	if lsRemoteTimeout > 8*time.Second || lsRemoteTimeout*2 > hookBudget {
		t.Errorf("ls-remote %v inside a hook budget of %v", lsRemoteTimeout, hookBudget)
	}
}

// A remote that never answers does not vouch, and does not refuse a push that
// was fully swept: the fallback judges, finds nothing, and allows.
func TestAMuteRemoteDoesNotRefuseASweptPush(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	bin := buildMutate(t)
	var out, errOut bytes.Buffer
	if c := run([]string{"-dir", work, "-mutate-bin", bin, "--", "go", "test", "./..."}, &out, &errOut); c != 0 {
		t.Fatalf("the sweep exited %d:\n%s\n%s", c, out.String(), errOut.String())
	}
	blackHoles(t, work)
	old := lsRemoteTimeout
	lsRemoteTimeout = 2 * time.Second
	t.Cleanup(func() { lsRemoteTimeout = old })
	start := time.Now()
	code, msg, why := hookOn(t, work, "gitpush -u origin feature")
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("the hook took %v", d)
	}
	if code != 0 {
		t.Errorf("a swept push was refused because a remote is mute (exit %d): %q %q", code, msg, why)
	}
}

// A remote that does not answer still lets the others vouch.
func TestAMuteRemoteDoesNotStopAnotherFromVouching(t *testing.T) {
	work, a := deletedGuardRepo(t)
	gitIn(t, work, "remote", "add", "mute", "https://mute.example.org/me/x")
	gitIn(t, work, "remote", "add", "fork2", "https://fork2.example.org/me/x")
	old := lsRemote
	t.Cleanup(func() { lsRemote = old })
	lsRemote = func(root, remote string) ([]string, error) {
		if remote == "mute" {
			return nil, errDeadline
		}
		return []string{a}, nil
	}
	addHarmlessCommit(t, work)
	fp := forkPoint(work, "origin")
	if !fp.ok || !strings.Contains(fp.why, "vouched by remote fork2") {
		t.Errorf("fp = %+v: the answering remote did not vouch", fp)
	}
	lsRemote = func(root, remote string) ([]string, error) { return nil, errDeadline }
	if fp := forkPoint(work, "origin"); fp.ok || !strings.Contains(fp.said, "deadline") || !strings.Contains(fp.said, "mute") {
		t.Errorf("fp = %+v, want a deadline reason naming the mute remote", fp)
	}
}

// A deadline inside judgeFile refuses on its own: failed, whatever runs next.
func TestADeadlineInsideJudgeFileRefusesOnItsOwn(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	real, oldDL := gitOut, hookDeadline
	t.Cleanup(func() { gitOut, hookDeadline = real, oldDL })
	// Every git call runs with no deadline, so the removals check that follows
	// the file cannot fail for the same reason; the budget ends as `git show`
	// returns, inside judgeFile.
	hookDeadline = time.Now().Add(time.Hour)
	gitOut = func(dir string, args ...string) ([]byte, error) {
		dl := hookDeadline
		hookDeadline = time.Time{}
		defer func() { hookDeadline = dl }()
		if len(args) > 0 && args[0] == "show" {
			dl = time.Now().Add(-time.Second)
		}
		return real(dir, args...)
	}
	v, err := judge(work)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.failed) != 1 || !strings.Contains(v.failed[0], "g.go") || !strings.Contains(v.failed[0], "deadline") || len(v.removed) != 0 {
		t.Errorf("failed %v, removed %v: a deadline inside a file must be refused on its own", v.failed, v.removed)
	}
	gitOut, hookDeadline = real, time.Time{}
	if v, err = judge(work); err != nil || len(v.failed) != 0 {
		t.Errorf("no deadline set, yet failed %v (%v)", v.failed, err)
	}
}
