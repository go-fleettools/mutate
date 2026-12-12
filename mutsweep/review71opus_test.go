package main

import (
	"path/filepath"
	"strings"
	"testing"
)

const (
	r71TwoBar = "package g\n\nimport \"errors\"\n\nfunc Bar(a, b *int) error {\n\tif a == nil {\n\t\treturn errors.New(\"a\")\n\t}\n\tif b == nil {\n\t\treturn errors.New(\"b\")\n\t}\n\treturn nil\n}\n"
	r71OneFoo = "package g\n\nimport \"errors\"\n\nfunc Foo(a, b *int) error {\n\tif a == nil {\n\t\treturn errors.New(\"a\")\n\t}\n\treturn nil\n}\n"
	r71OneBar = "package g\n\nimport \"errors\"\n\nfunc Bar(a, b *int) error {\n\tif a == nil {\n\t\treturn errors.New(\"a\")\n\t}\n\treturn nil\n}\n"
)

// Review of #71 (opus): the dropped commit's state the caller passes in is the
// state drops() read AND rekeyed by follow's moves; the remote tip's state
// (t.at) is not rekeyed. A dropped commit that holds a function under the name
// the push renamed it to is then compared under the first name against a tip
// that holds it under the new one: the tip "holds fewer", and a removal no
// pushed commit made is excused.
//
// D (pushed, origin/feature still at D) holds Bar with guards a and b. main
// moves on; the branch is reset onto it and commits Foo (guard a), then renames
// Foo to Bar (guard a). The guard b, which origin/feature still holds, is gone
// from the push: refused.
func TestReview71ARenamedFunctionDoesNotExcuseAGuardThePushedTipStillHolds(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", r71TwoBar)
	ciSweep(t, work, "n.go", r71TwoBar)
	gitIn(t, work, "push", "-q", "origin", "feature")
	origin := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, filepath.Dir(other), "clone", "-q", origin, other)
	gitIn(t, other, "config", "user.email", "o@example.com")
	gitIn(t, other, "config", "user.name", "o")
	ciCommit(t, other, "h.go", "package g\n\nfunc H() int { return 2 }\n")
	gitIn(t, other, "push", "-q", "origin", "main")
	gitIn(t, work, "fetch", "-q", "origin")
	gitIn(t, work, "reset", "-q", "--hard", "origin/main")
	ciCommit(t, work, "n.go", r71OneFoo)
	ciCommit(t, work, "n.go", r71OneBar)
	ciWant(t, judged(t, work), "n.go:")
}
