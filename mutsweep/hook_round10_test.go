package main

// Round 10 of #53 (security review of round 9). Every test here runs the REAL
// isNetworkURL, publicHost and lsRemote: nothing of the host rule is stubbed. No
// network: the "server" is a local program git is configured to run as its ssh
// (core.sshCommand, repository configuration), the route a voucher could take.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func realHostRules(t *testing.T) {
	t.Helper()
	oi, op := isNetworkURL, publicHost
	t.Cleanup(func() { isNetworkURL, publicHost = oi, op })
	isNetworkURL, publicHost = realNetworkURL, realPublicHost
}

// removalRepoFor: origin/main holds the guard of g2.go; feat2 was pushed once,
// harmless (H0), then commit A deletes the guard and commit B is harmless. No ref
// is forged. The destination's URL is then a github.com address nobody contacts.
func removalRepoFor(t *testing.T) (work, commitA string) {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	work = newPushRepo(t)
	gitIn(t, work, "checkout", "main")
	writeIn(t, work, "g2.go", strings.ReplaceAll(guardedU, "Total", "Total2"))
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "g2 guard")
	gitIn(t, work, "push", "origin", "main")
	gitIn(t, work, "checkout", "-b", "feat2")
	writeIn(t, work, "h0.go", "package g\n\nfunc H0() int { return 0 }\n")
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "harmless (H0)")
	gitIn(t, work, "push", "origin", "feat2")
	writeIn(t, work, "g2.go", "package g\n\nfunc Total2(xs []int) (int, error) {\n\treturn len(xs), nil\n}\n")
	gitIn(t, work, "commit", "-am", "drop the guard (A)")
	commitA = strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	addHarmlessCommit(t, work)
	gitIn(t, work, "remote", "set-url", "origin", "https://github.com/example-dest/repo.git")
	return work, commitA
}

// diskVoucher adds remote fork2 at a github.com ssh address, and makes git's ssh a
// local program that serves a bare repository of this disk holding A.
func diskVoucher(t *testing.T, work, commitA string) {
	t.Helper()
	dir := t.TempDir()
	bare := filepath.Join(dir, "vouch.git")
	gitIn(t, dir, "init", "--bare", "-b", "main", bare)
	gitIn(t, work, "push", bare, commitA+":refs/heads/x")
	script := filepath.Join(dir, "fakessh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexec git upload-pack '"+bare+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "remote", "add", "fork2", "ssh://git@github.com/example-fork/repo.git")
	gitIn(t, work, "config", "core.sshCommand", script)
}

// ⛔ A deleted refusal is read against the merge base with the default branch of
// the remote the push goes to, whatever that remote is called, and nothing a
// pusher configures replaces it: a remote that is not called origin, plus a
// program on this disk behind a github.com ssh URL, must not excuse it.
func TestARenamedRemoteAndADiskVoucherDoNotExcuseADeletedRefusal(t *testing.T) {
	work, a := removalRepoFor(t)
	realHostRules(t)

	code, _, why := hookOn(t, work, "gitpush origin feat2")
	if code != 2 || !strings.Contains(why, "refusal removed") {
		t.Fatalf("control (origin, no voucher): exit %d, want the removal refused:\n%s", code, why)
	}
	diskVoucher(t, work, a)
	code, _, why = hookOn(t, work, "gitpush origin feat2")
	if code != 2 || !strings.Contains(why, "refusal removed") {
		t.Fatalf("origin + disk voucher: exit %d, want the removal refused:\n%s", code, why)
	}
	if strings.Contains(why, "vouched by remote fork2") {
		t.Errorf("a bare repository of THIS DISK vouched as github.com, through core.sshCommand:\n%s", why)
	}
	gitIn(t, work, "remote", "rename", "origin", "up")
	if mb := strings.TrimSpace(gitIn(t, work, "merge-base", "HEAD", "up/main")); mb == "" {
		t.Fatal("fixture: no merge base with up/main")
	}
	code, msg, why := hookOn(t, work, "gitpush up feat2")
	// As in v0.21.3: with no origin refs left the removals cannot be read, so the
	// push is refused (exit 2), vouched or not.
	if code != 2 || !strings.Contains(why, "origin/main") {
		t.Errorf("renamed remote + disk voucher: exit %d, want the refusal:\nstdout: %s\nstderr: %s", code, msg, why)
	}
}

// publicHost reads a host that is not the one the transport connects to when the
// URL is ssh://: git url-decodes it and ssh splits user from host at the LAST @.
// An ssh URL never vouches, so none of these can.
func TestAnSSHURLNeverVouchesWhateverItsHostSays(t *testing.T) {
	for _, u := range []string{
		"ssh://example.org#@127.0.0.1/o/r",
		"ssh://example.org?@127.0.0.1/o/r",
		"ssh://example.org:22%40127.0.0.1/o/r",
		"ssh://example.org#@10.0.0.5:2222/o/r",
		"ssh://git@github.com/o/r",
	} {
		if realPublicHost(u) {
			t.Errorf("%s may vouch", u)
		}
	}
}

// Names and addresses that are this machine or its network, or that spell one.
func TestLocalNamesAndAddressesNeverVouch(t *testing.T) {
	for _, u := range []string{
		"https://localhost.localdomain/o/r",
		"https://nas.local/o/r",
		"https://router.lan/o/r",
		"https://gitea.internal/o/r",
		"https://host.docker.internal/o/r",
		"https://git.home.arpa/o/r",
		"https://127.0.0.1.nip.io/o/r",
		"https://localtest.me/o/r",
		"https://[::127.0.0.1]/o/r",
		"https://[64:ff9b::7f00:1]/o/r",
		"https://[::ffff:0:127.0.0.1]/o/r",
		"https://198.18.0.1/o/r",
		"https://192.0.0.8/o/r",
		"https://240.0.0.1/o/r",
		"https://255.255.255.255/o/r",
	} {
		if realPublicHost(u) {
			t.Errorf("reads as a public host that may vouch: %s", u)
		}
	}
}

// A name longer than DNS allows, and a label with a character DNS does not, never
// vouch; the same names within the limits do.
func TestOnlyANameDNSAllowsMayVouch(t *testing.T) {
	long := strings.Repeat("a.", 126) + "org" // 255 bytes
	ok := strings.Repeat("a.", 125) + "org"   // 253 bytes
	for u, want := range map[string]bool{
		"https://" + long + "/o":    false,
		"https://" + ok + "/o":      true,
		"https://a_b.example.org/o": false,
		"https://é.example.org/o":   false,
		"https://a-b.example.org/o": true,
	} {
		if got := realPublicHost(u); got != want {
			t.Errorf("realPublicHost(%.40q) = %v, want %v", u, got, want)
		}
	}
}

// Naming the voucher probes a bounded number of tips, at once, and the lowest
// index wins whatever the timing.
func TestTheVoucherProbeIsBoundedAndDeterministic(t *testing.T) {
	work, a := deletedGuardRepo(t)
	if maxVouchProbe != 20 {
		t.Errorf("maxVouchProbe = %d, want 20", maxVouchProbe)
	}
	tips := []string{a, a, a}
	owner := []string{"first", "second", "third"}
	for range 20 {
		if got := voucher(work, a, tips, owner); got != "remote first, tip "+a[:10] {
			t.Fatalf("voucher = %q, want the lowest index", got)
		}
	}
	many := make([]string, 25)
	owners := make([]string, 25)
	for i := range many {
		many[i], owners[i] = strings.Repeat("ab", 20), "r"
	}
	many[24], owners[24] = a, "late"
	if got := voucher(work, a, many, owners); got != "remote r (or another that answered)" {
		t.Errorf("a tip past the bound was probed: %q", got)
	}
}
