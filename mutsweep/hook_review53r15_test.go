package main

// Round 15 of the review of mutate#53: an unreadable destination vouches nothing,
// an unreadable configuration blocks every voucher, git's boolean spellings, the
// push-side URL rewrite, one address under every spelling, and a range that never
// widens below v0.21.3's.

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func r15Stubs(t *testing.T, network, public func(string) bool) {
	t.Helper()
	oi, op, ol := isNetworkURL, publicHost, lsRemote
	t.Cleanup(func() { isNetworkURL, publicHost, lsRemote = oi, op, ol })
	isNetworkURL, publicHost = network, public
}

func r15Yes(string) bool { return true }

// A push line this gate cannot read has no known destination, so the remote that
// destRemote would guess (the push remote, then origin) must not vouch.
func TestAnUnreadablePushLineVouchesNothing(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	r15Stubs(t, r15Yes, r15Yes)
	lsRemote = func(root, remote string) ([]string, error) { return nil, nil }
	v, err := judge(work, "origin", "feature")
	if err != nil || refusedFiles(v) != "g.go" {
		t.Fatalf("control: judged %q, %v", refusedFiles(v), err)
	}
	tip := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	gitIn(t, work, "remote", "add", "fork", "https://github.com/me/fork")
	writeIn(t, work, "NOTE.txt", "x\n")
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "a note")
	lsRemote = func(root, remote string) ([]string, error) {
		if remote == "fork" {
			return []string{tip}, nil
		}
		return nil, nil
	}
	if v, err = judge(work, "fork", "feature"); err != nil || refusedFiles(v) != "g.go" {
		t.Fatalf("control: a readable push to fork judged %q, %v, notes %q", refusedFiles(v), err, v.notes)
	}
	for _, line := range []string{"--repo=fork", "$R feature", "-C . fork feature", "--receive-pack=x fork feature", "-fu upstream"} {
		v, err = judge(work, strings.Fields(line)...)
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		if got := refusedFiles(v); got != "g.go" {
			t.Errorf("judge(%q) = %q, want g.go; notes %q", line, got, v.notes)
		}
		if code, _, _ := hookOn(t, work, "gitpush "+line); code != 2 {
			t.Errorf("hook `gitpush %s`: exit %d, want 2", line, code)
		}
	}
}

// With a configuration listing over the output bound, no remote may vouch.
func TestAnOversizeConfigurationBlocksEveryVoucher(t *testing.T) {
	work, a := deletedGuardRepo(t)
	r15Stubs(t, r15Yes, r15Yes)
	gitIn(t, work, "remote", "add", "p", "https://p.example.org/me/x")
	addHarmlessCommit(t, work)
	gitIn(t, work, "config", "http.proxy", "http://127.0.0.1:3128")
	var mu sync.Mutex
	asked := 0
	lsRemote = func(root, remote string) ([]string, error) {
		mu.Lock()
		asked++
		mu.Unlock()
		return []string{a}, nil
	}
	old := maxGitOut
	t.Cleanup(func() { maxGitOut = old })
	maxGitOut = 4096
	for i := range 80 {
		gitIn(t, work, "config", fmt.Sprintf("junk.k%d", i), strings.Repeat("x", 100))
	}
	if blocked := vouchBlocked(work); blocked == nil || !blocked("p") {
		t.Error("a listing over the bound must block every remote")
	}
	if fp := forkPoint(work, "origin"); fp.ok || asked != 0 {
		t.Errorf("with a listing over the bound the proxied remote was asked %d time(s), vouched=%v", asked, fp.ok)
	}
}

// The booleans of git-config(1): git_parse_maybe_bool, then git_parse_int with its
// k/m/g factor. False, or anything this gate cannot read, blocks.
func TestGitBoolTrueFollowsGit(t *testing.T) {
	for _, c := range []struct {
		val  string
		has  bool
		want bool
	}{
		{"", false, true}, // a key with no value is true
		{"", true, false}, // an empty value is false
		{"true", true, true}, {"TRUE", true, true}, {"yes", true, true}, {"on", true, true},
		{"false", true, false}, {"FALSE", true, false}, {"no", true, false}, {"off", true, false}, {"Off", true, false},
		{"1", true, true}, {"2", true, true}, {"-1", true, true}, {"1k", true, true}, {"1M", true, true}, {"1g", true, true},
		{"0", true, false}, {"00", true, false}, {"0x0", true, false}, {"-0", true, false}, {"+0", true, false},
		{"0k", true, false}, {"0m", true, false}, {" 0", true, false}, {"0x1", true, true},
		{"--1", true, false},     // two signs: git refuses it, so it is unreadable
		{"0b1", true, false},     // not a git spelling
		{"0o7", true, false},     // not a git spelling
		{"1_0", true, false},     // not a git spelling
		{"garbage", true, false}, // unreadable
		{"99999999999", true, false},
		{"4294967296", true, false},
		{"9g", true, false}, // past the int range after its factor
	} {
		if got := gitBoolTrue(c.val, c.has); got != c.want {
			t.Errorf("gitBoolTrue(%q, %v) = %v, want %v", c.val, c.has, got, c.want)
		}
	}
}

// Every spelling of http.sslVerify that git reads as false blocks vouching, as the
// real git reads it.
func TestEverySslVerifyFalseSpellingBlocks(t *testing.T) {
	for _, val := range []string{"false", "00", "0x0", "-0", "+0", "0k", "no", "off", ""} {
		work := newPushRepo(t)
		gitIn(t, work, "config", "http.sslVerify", val)
		blocked := vouchBlocked(work)
		if blocked == nil {
			t.Fatal("configuration unreadable")
		}
		if !blocked("origin") {
			t.Errorf("http.sslVerify=%q does not block", val)
		}
	}
}

// A destination given as a URL is rewritten by pushInsteadOf for the push, so the
// remote at the address it becomes is the destination, not another server.
func TestABareURLIsReadThroughPushInsteadOf(t *testing.T) {
	work := newPushRepo(t)
	dst := filepath.Join(t.TempDir(), "dst.git")
	gitIn(t, filepath.Dir(dst), "init", "--bare", "-b", "main", dst)
	gitIn(t, work, "config", "url."+dst+".pushInsteadOf", "https://alias.example.org/y")
	gitIn(t, work, "push", "https://alias.example.org/y", "HEAD:refs/heads/proof")
	gitIn(t, dst, "rev-parse", "--verify", "refs/heads/proof")

	r15Stubs(t, realNetworkURL, r15Yes)
	gitIn(t, work, "remote", "set-url", "origin", "https://github.com/up/stream")
	gitIn(t, work, "config", "url.https://github.com/me/fork.pushInsteadOf", "https://alias.example.org/x")
	gitIn(t, work, "remote", "add", "other", "https://github.com/me/fork")
	var mu sync.Mutex
	asked := map[string]bool{}
	lsRemote = func(root, remote string) ([]string, error) {
		mu.Lock()
		asked[remote] = true
		mu.Unlock()
		return nil, nil
	}
	forkPoint(work, "https://alias.example.org/x")
	if asked["other"] {
		t.Errorf("the push goes to github.com/me/fork and remote other, at that address, was asked: %v", asked)
	}
	if got, ok := pushExpandURL(work, "https://alias.example.org/x/z"); !ok || got != "https://github.com/me/fork/z" {
		t.Errorf("pushExpandURL = %q, %v", got, ok)
	}
	if got, ok := pushExpandURL(work, "https://elsewhere.example.org/x"); !ok || got != "https://elsewhere.example.org/x" {
		t.Errorf("no rule must leave the URL: %q, %v", got, ok)
	}
	// The longest matching prefix wins, as in git-config(1).
	gitIn(t, work, "config", "url.https://github.com/long.pushInsteadOf", "https://alias.example.org/x/z")
	if got, _ := pushExpandURL(work, "https://alias.example.org/x/z/q"); got != "https://github.com/long/q" {
		t.Errorf("the longest prefix must win: %q", got)
	}
	// An unreadable configuration is reported, not guessed.
	bad := t.TempDir()
	gitIn(t, bad, "init", "-q")
	writeIn(t, bad, ".git/config", "[[[ not a config\n")
	if got, ok := pushExpandURL(bad, "https://a.example.org/x"); ok || got != "https://a.example.org/x" {
		t.Errorf("an unreadable configuration: %q, %v", got, ok)
	}
}

// One address, one identity; an address that cannot be read has none.
func TestOneAddressUnderEverySpelling(t *testing.T) {
	plain, ok := canonURL("https://github.com/me/fork")
	if !ok {
		t.Fatal("the plain address is unreadable")
	}
	for _, u := range []string{
		"https://github.com:0443/me/fork",
		"https://github.com:443/me/fork",
		"https://github.com/me/x/../fork",
		"https://github.com/me/./fork",
		"https://github.com/me/%66ork",
		"https://github.com/me/fork.git",
		"https://user@github.com/me/fork",
		"https://us@er:pw@github.com/me/fork",
		"git@github.com:me/fork",
		"ssh://git@github.com:22/me/fork",
	} {
		if got, ok := canonURL(u); !ok || got != plain {
			t.Errorf("canonURL(%q) = %q, %v; want %q", u, got, ok, plain)
		}
	}
	// A different address stays different, among them one with an @ in the path.
	for _, u := range []string{"https://github.com/me/fork@v", "https://github.com:8443/me/fork", "https://github.com/me/other"} {
		if got, ok := canonURL(u); !ok || got == plain {
			t.Errorf("canonURL(%q) = %q, %v; must be readable and differ", u, got, ok)
		}
	}
	if got, _ := canonURL("https://github.com/x@y/fork"); !strings.Contains(got, "github.com") {
		t.Errorf("an @ in the path dropped the host: %q", got)
	}
	// Unreadable: no identity at all.
	for _, u := range []string{
		"git@gh-work:me/fork",          // an ssh alias: what it reaches is in ssh_config
		"https://github.com:44x3/me/f", // a port that is not a number
		"https://github.com:+443/me/f", // a signed port
		"https://github.com/me/%zz",    // a bad escape
	} {
		if got, ok := canonURL(u); ok {
			t.Errorf("canonURL(%q) = %q, ok; want unreadable", u, got)
		}
	}
	// A remote whose address is unreadable cannot be told apart from the destination.
	work := newPushRepo(t)
	gitIn(t, work, "remote", "set-url", "origin", "git@gh-work:me/fork")
	if _, _, ok := remoteIdentity(work, "origin"); ok {
		t.Error("remoteIdentity of an ssh alias must be unreadable")
	}
	if fp := forkPoint(work, "origin"); fp.ok {
		t.Errorf("an unreadable destination address vouched: %+v", fp)
	}
	r15Stubs(t, realNetworkURL, r15Yes)
	gitIn(t, work, "remote", "set-url", "origin", "https://github.com/me/fork")
	if fp := forkPoint(work, "git@gh-work:me/fork"); fp.ok || !strings.Contains(fp.said, "cannot be read") {
		t.Errorf("a bare ssh alias destination: %+v", fp)
	}
}

// A push to origin's own default branch, with no origin/HEAD, must not judge from
// a base below the merge base with origin's default branch: v0.21.3 judged from it.
func TestTheRangeNeverWidensBelowTheDefaultBranchBase(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	r15Stubs(t, r15Yes, r15Yes)
	lsRemote = func(root, remote string) ([]string, error) { return nil, nil }
	gitIn(t, work, "checkout", "main")
	writeIn(t, work, "h.go", strings.Replace(guardedOne, "Check", "Other", 2))
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "an unheld guard already on main")
	gitIn(t, work, "push", "origin", "main")
	gitIn(t, work, "checkout", "feature")
	gitIn(t, work, "rebase", "main")
	plain, err := judge(work, "origin", "feature")
	if err != nil {
		t.Fatal(err)
	}
	onMain, err := judge(work, "origin", "HEAD:main")
	if err != nil {
		t.Fatal(err)
	}
	if a, b := refusedFiles(plain), refusedFiles(onMain); a != b || strings.Contains(b, "h.go") {
		t.Errorf("a push to origin main judged %q, to origin feature %q: the range widened below the merge base; notes %q", b, a, onMain.notes)
	}
}

// The range is HEAD's, so a refspec that sends another ref is not described by it,
// and a bare push of a remote with a push refspec or mirror sends what that says.
func TestADestinationNeedsHeadToBeWhatIsSentAndNoPushConfig(t *testing.T) {
	work := newPushRepo(t)
	r15Stubs(t, r15Yes, r15Yes)
	for _, c := range []struct {
		args string
		want string // the destination, or "" for a refusal
	}{
		{"origin feature", "origin/feature"},
		{"origin HEAD:feature", "origin/feature"},
		{"origin feature:other", "origin/other"},
		{"origin +feature:other", "origin/other"},
		{"origin refs/heads/feature:other", "origin/other"},
		{"origin main:feature", ""},
		{"origin main", ""},
		{"origin :feature", ""},
		{"origin refs/heads/main:feature", ""},
		// A destination that is not a branch name is refused, each way git names it.
		{"origin HEAD:@", ""},
		{"origin HEAD:heads/x", ""},
		{"origin HEAD:tags/x", ""},
		{"origin HEAD:remotes/x", ""},
		{"origin HEAD:refs/tags/t", ""},
		{"origin HEAD:a..b", ""},
		{"origin HEAD:-x", ""},
	} {
		d, bad := destinations(work, c.args)
		switch {
		case c.want == "" && (bad == "" || len(d) != 0):
			t.Errorf("destinations(%q) = %v, %q; want a refusal", c.args, d, bad)
		case c.want != "" && (bad != "" || len(d) != 1 || d[0] != c.want):
			t.Errorf("destinations(%q) = %v, %q; want %s", c.args, d, bad, c.want)
		}
	}
	if d, bad := destinations(work, "origin"); bad != "" || len(d) != 1 || d[0] != "origin/feature" {
		t.Fatalf("control: a bare push = %v, %q", d, bad)
	}
	gitIn(t, work, "checkout", "--detach")
	if d, bad := destinations(work, "origin feature"); bad == "" {
		t.Errorf("a detached HEAD sends no branch: %v", d)
	}
	if d, bad := destinations(work, "origin HEAD"); bad == "" {
		t.Errorf("a detached HEAD pushed as HEAD names no branch: %v", d)
	}
	gitIn(t, work, "checkout", "feature")
	for _, c := range []struct{ key, val string }{
		{"remote.origin.push", "refs/heads/*:refs/heads/other/*"},
		{"remote.origin.mirror", "true"},
		{"remote.origin.mirror", "yes"},
	} {
		gitIn(t, work, "config", c.key, c.val)
		if d, bad := destinations(work, "origin"); bad == "" || !strings.Contains(bad, "push refspec or mirror") {
			t.Errorf("%s=%s: a bare push gave %v, %q", c.key, c.val, d, bad)
		}
		if d, bad := destinations(work, "origin feature"); bad != "" || len(d) != 1 {
			t.Errorf("%s=%s: an explicit refspec gave %v, %q", c.key, c.val, d, bad)
		}
		gitIn(t, work, "config", "--unset-all", c.key)
	}
	gitIn(t, work, "config", "remote.origin.mirror", "false")
	if d, bad := destinations(work, "origin"); bad != "" || len(d) != 1 {
		t.Errorf("mirror=false: %v, %q", d, bad)
	}
}
