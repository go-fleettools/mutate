package main

import (
	"strings"
	"testing"
)

const brokenTail = "\nfunc broken( {\n"

func TestReview52bNoOriginRef(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	gitIn(t, work, "update-ref", "-d", "refs/remotes/origin/main")
	code, out, errs := hookOn(t, work, "gitpush origin feature")
	if code == 0 {
		t.Fatalf("deleted guard ALLOWED once origin/main ref is gone: %s %s", out, errs)
	}
}

func TestReview52bConstrainedBroken(t *testing.T) {
	work := removalRepo(t, map[string]string{"g_windows.go": totalGuarded},
		map[string]string{"g_windows.go": totalUnguarded + brokenTail})
	code, out, errs := hookOn(t, work, "gitpush origin feature")
	if code == 0 {
		t.Fatalf("guard deleted from unparsable g_windows.go ALLOWED: %s %s", out, errs)
	}
}

func TestReview52bCrossFileTwin(t *testing.T) {
	twin := strings.Replace(totalGuarded, "package g", "package g\n\n// twin", 1)
	work := removalRepo(t, map[string]string{"a.go": totalGuarded, "b.go": twin},
		map[string]string{"b.go": totalUnguarded})
	code, out, errs := hookOn(t, work, "gitpush origin feature")
	if code == 0 {
		t.Fatalf("guard deleted from b.go ALLOWED while a.go holds a twin: %s %s", out, errs)
	}
}

func TestReview52bDetachedPush(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	gitIn(t, work, "checkout", "--detach")
	code, out, errs := hookOn(t, work, "gitpush origin HEAD:feature")
	if code == 0 {
		t.Fatalf("detached push of a deleted guard ALLOWED: %s %s", out, errs)
	}
}
