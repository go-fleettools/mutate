package main

import (
	"strings"
	"testing"
)

func TestDestinationsNamesTheRefsAPushOverwrites(t *testing.T) {
	work := newPushRepo(t)
	gitIn(t, work, "remote", "add", "fork", "/nonexistent/fork.git")
	gitIn(t, work, "remote", "add", "self", ".")
	gitIn(t, work, "remote", "add", "odd", "/nonexistent/odd.git")
	gitIn(t, work, "config", "remote.odd.fetch", "+refs/heads/*:refs/other/odd/*")
	gitIn(t, work, "config", "remote.nofetch.url", "/nonexistent/nofetch.git")
	for _, tc := range []struct{ args, want string }{
		{"origin HEAD:arm64", "origin/arm64"},
		{"-u fork +feature:refs/heads/b", "fork/b"},
		{"-o opt origin feature", "origin/feature"},
		{"--force origin feature", "origin/feature"},
		{"origin HEAD", "origin/feature"},
		{"origin HEAD:b feature:d", "origin/b,origin/d"},
		{"", "origin/feature"},
		// SM1: what a shell would unquote or drop is read, not misnamed.
		{`origin "feature"`, "origin/feature"},
		{`'origin' 'feature'`, "origin/feature"},
		{"</dev/null origin feature", "origin/feature"},
		{"origin feature >/dev/null", "origin/feature"},
		{"2>&1 origin feature", "origin/feature"},
		{"< /dev/null origin feature", "origin/feature"},
		{"origin feature 2> err", "origin/feature"},
	} {
		got, bad := destinations(work, tc.args)
		if bad != "" || strings.Join(got, ",") != tc.want {
			t.Errorf("%q: %q (%s), want %q", tc.args, got, bad, tc.want)
		}
	}
	// What cannot be named <remote>/<branch> is refused with a reason, never
	// silently dropped from the exclusion.
	for _, args := range []string{
		// A refspec that sends another ref than HEAD is not described by HEAD's range.
		"origin v4-new:arm64", "-u fork +a:refs/heads/b", "-o opt origin x", "origin :gone", "origin a:b c:d",
		"origin v1:refs/tags/t", "--all origin", "--mirror origin",
		"https://example.invalid/x.git a:b", "origin @", "origin a:@{u}", "origin a:b*",
		// SM1: words whose value is not their text, or that move the push elsewhere.
		"-C . origin feature", "-c push.default=nothing origin feature", "--repo=origin feature", "--repo origin feature",
		`origin "$b"`, "origin $(git branch --show-current)", "origin `x`", `origin 'a b'`, `origin "a`,
		"origin heads/feature", "origin tags/t", "origin remotes/x",
		// SM2: a remote at a local path is this disk; one whose fetch refspec does not fill
		// refs/remotes/<name>/* has no <name>/<branch> to exclude.
		"self feature", "odd feature", "nofetch feature", "ghost feature",
	} {
		if got, bad := destinations(work, args); got != nil || bad == "" {
			t.Errorf("%q: %q, %q: want a reason", args, got, bad)
		}
	}
	gitIn(t, work, "config", "branch.feature.pushRemote", "fork")
	if got, _ := destinations(work, ""); strings.Join(got, ",") != "fork/feature" {
		t.Errorf("pushRemote ignored: %q", got)
	}
	// No refspec: the branch's push ref, which git resolves from its config.
	gitIn(t, work, "config", "branch.feature.pushRemote", "origin")
	gitIn(t, work, "branch", "--set-upstream-to=origin/main")
	gitIn(t, work, "config", "push.default", "upstream")
	if got, _ := destinations(work, ""); strings.Join(got, ",") != "origin/main" {
		t.Errorf("@{push} ignored: %q", got)
	}
	// A push ref under another remote than the one pushed to is not that remote's.
	if got, _ := destinations(work, "fork"); strings.Join(got, ",") != "fork/feature" {
		t.Errorf("a foreign @{push} was taken: %q", got)
	}
	gitIn(t, work, "checkout", "--detach")
	if got, bad := destinations(work, "origin"); got != nil || bad == "" {
		t.Errorf("detached HEAD: %q, %q", got, bad)
	}
}
