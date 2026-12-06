package main

import (
	"strings"
	"testing"
)

// go-authn bridge, 2026-12-06 (reported by another session): a NEW guard of
// device.go:server.deviceAuthorization was rewritten twice, each form swept with
// `mutsweep -only` before any commit. The push was refused "refusal removed" for
// `if len(v) > 1` and `if len(r.PostForm[k]) > 1`, two drafts no commit ever held,
// and a full sweep of the committed file did not clear them.

func draftDevice(guard string) string {
	return "package g\n\nimport \"errors\"\n\ntype request struct{ PostForm map[string][]string }\n\ntype server struct{}\n\n" +
		"func (s *server) deviceAuthorization(r *request) error {\n\tfor k, v := range r.PostForm {\n\t\t_, _ = k, v\n\t\t" +
		guard + "\n\t}\n\t_ = errors.New\n\treturn nil\n}\n"
}

var (
	draftDeviceBase = "package g\n\ntype request struct{ PostForm map[string][]string }\n\ntype server struct{}\n\n" +
		"func (s *server) deviceAuthorization(r *request) error {\n\treturn nil\n}\n"
	draftDeviceOne   = draftDevice("if len(v) > 1 {\n\t\t\treturn errors.New(\"repeated\")\n\t\t}")
	draftDeviceTwo   = draftDevice("if len(r.PostForm[k]) > 1 {\n\t\t\treturn errors.New(\"repeated parameter\")\n\t\t}")
	draftDeviceThree = draftDevice("if n := len(v); n > 1 {\n\t\t\treturn errors.New(\"parameter \" + k + \" repeated\")\n\t\t}")
)

// End to end: a new guard, two swept drafts, the third form committed. No commit of
// the push and no base held the drafts, so nothing is removed.
func TestTwoSweptDraftsOfANewGuardNoCommitHeldRemoveNothing(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"device.go": draftDeviceBase}, map[string]string{"h.go": "package g\n"})
	for _, draft := range []string{draftDeviceOne, draftDeviceTwo, draftDeviceThree} {
		ciPut(t, work, "device.go", draft)
		ciSweep(t, work, "device.go", draft)
	}
	ciClean(t, "device.go", draftDeviceThree)
	ciCommit(t, work, "device.go", draftDeviceThree)
	ciWant(t, judged(t, work))
	code, msg, why := hookOn(t, work, "gitpush -u origin feature")
	if code != 0 || strings.Contains(why, "refusal removed") {
		t.Errorf("exit %d\nstdout %s\nstderr %s", code, msg, why)
	}
}

// The other side: the same history, but a commit of the push DID hold the second
// form. Rewriting it is a removal, refused whatever the waiver.
func TestADraftOfANewGuardACommitHeldIsStillRefused(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"device.go": draftDeviceBase}, map[string]string{"h.go": "package g\n"})
	ciPut(t, work, "device.go", draftDeviceOne)
	ciSweep(t, work, "device.go", draftDeviceOne)
	ciPut(t, work, "device.go", draftDeviceTwo)
	ciSweep(t, work, "device.go", draftDeviceTwo)
	ciCommit(t, work, "device.go", draftDeviceTwo)
	ciCommit(t, work, "device.go", draftDeviceThree)
	ciWant(t, judged(t, work), "device.go:server.deviceAuthorization  if len(r.PostForm[k]) > 1")
	code, msg, why := hookOn(t, work, "MUTSWEEP_SKIP=1 gitpush -u origin feature")
	if code != 2 || !strings.Contains(why, "refusal removed") {
		t.Errorf("exit %d\nstdout %s\nstderr %s", code, msg, why)
	}
}
