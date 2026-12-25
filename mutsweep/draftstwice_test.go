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

// go-authn oidc, 2026-12-06 (reported by the same session), branch
// fix/jwt-strictness: three commits wrote the unreadable-exp refusal of
// verifier.go:Verifier.check three ways, around a base guard `if !ok` that the
// push leaves as it was. v0.22.0 refused the push for `if !ok`, `if tok.Has("exp")`
// and `if !ok && tok.Has("exp")`, while the push only ADDS refusals there: each
// form the head no longer spells is answered by the one that took its place.
// The same push did drop two `err != nil` guards of jose.go:checkHeaderNames, and
// that one stays refused.

func oidcCheck(body string) string {
	return "package g\n\nimport \"errors\"\n\ntype token struct{}\n\nfunc (token) Expiry() (int, bool) { return 0, false }\n\n" +
		"func (token) Has(string) bool { return false }\n\ntype Verifier struct{}\n\n" +
		"func (v *Verifier) check(tok token) error {\n" + body + "\t_ = exp\n\treturn nil\n}\n"
}

func oidcHeader(tail string) string {
	return "package g\n\nfunc next() (string, error) { return \"\", nil }\n\n" +
		"func checkHeaderNames(n int) error {\n\tfor range n {\n\t\t_, err := next()\n\t\tif err != nil {\n\t\t\treturn err\n\t\t}\n" +
		tail + "\t}\n\treturn nil\n}\n"
}

var (
	oidcNoExpiry  = "\tif !ok {\n\t\treturn errors.New(\"no expiry\")\n\t}\n"
	oidcCheckBase = oidcCheck("\texp, ok := tok.Expiry()\n" + oidcNoExpiry)
	// The first commit: the new refusal nested in the base guard.
	oidcCheckOne = oidcCheck("\texp, ok := tok.Expiry()\n\tif !ok {\n\t\tif tok.Has(\"exp\") {\n\t\t\treturn errors.New(\"exp is not a date\")\n\t\t}\n" +
		"\t\treturn errors.New(\"no expiry\")\n\t}\n")
	// The third: beside it, the base guard back to its bytes.
	oidcCheckTwo = oidcCheck("\texp, ok := tok.Expiry()\n\tif !ok && tok.Has(\"exp\") {\n\t\treturn errors.New(\"exp is not a date\")\n\t}\n" + oidcNoExpiry)
	// The head: before it, under an inner `!ok` of its own.
	oidcCheckThree = oidcCheck("\tif tok.Has(\"exp\") {\n\t\tif _, ok := tok.Expiry(); !ok {\n\t\t\treturn errors.New(\"exp is not a date\")\n\t\t}\n\t}\n" +
		"\texp, ok := tok.Expiry()\n" + oidcNoExpiry)

	// Both spellings at once: two refusals, not one written twice.
	oidcCheckBoth = oidcCheck("\texp, ok := tok.Expiry()\n\tif !ok && tok.Has(\"exp\") {\n\t\treturn errors.New(\"exp is not a date\")\n\t}\n" +
		"\tif !ok {\n\t\tif tok.Has(\"exp\") {\n\t\t\treturn errors.New(\"exp is not a date\")\n\t\t}\n\t\treturn errors.New(\"no expiry\")\n\t}\n")

	oidcHeaderTwice = oidcHeader("\t\tif _, err := next(); err != nil {\n\t\t\treturn err\n\t\t}\n")
	oidcHeaderOnce  = oidcHeader("\t\tnext()\n")
)

// End to end: the three committed forms, each swept, around the base's own guard.
//
// #119: this test used to assert that the push removes nothing. The head's
// `if tok.Has("exp") { if _, ok := tok.Expiry(); !ok {...} }` answered the lost
// `if !ok && tok.Has("exp")` by body alone, but its `ok` is a DIFFERENT binding,
// from a second call to Expiry(): they are equivalent only if Expiry is pure, which
// the gate cannot prove from syntax. The loss is reported (nothing else is lost:
// `if !ok` is the base's own guard, kept, and the nested form is answered by the
// head's `if tok.Has("exp")` of the same condition), and a true per-condition
// Refusal-Removed trailer is the way through.
func TestARefusalWrittenThreeWaysAroundABaseGuardIsOneRemovalAnsweredByItsTrailer(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"verifier.go": oidcCheckBase}, map[string]string{"h.go": "package g\n"})
	for _, form := range []string{oidcCheckOne, oidcCheckTwo, oidcCheckThree} {
		ciPut(t, work, "verifier.go", form)
		ciSweep(t, work, "verifier.go", form)
		if form == oidcCheckThree {
			ciClean(t, "verifier.go", form)
		}
		ciCommit(t, work, "verifier.go", form)
	}
	// #119 (second round): the nested form of the first commit, `if !ok { if
	// tok.Has("exp") {...} ... }`, no longer rides the chain to `if !ok &&
	// tok.Has("exp")`: a chain links ONE condition, and the two spell different ones.
	// They agree only if Has is pure, which the gate cannot prove from syntax, so
	// each is reported, and each is answered by its own line.
	ciWant(t, judged(t, work), oidcBeside, oidcNested)
	code, msg, why := hookOn(t, work, "gitpush -u origin feature")
	if code != 2 || !strings.Contains(why, "Refusal-Removed: verifier.go:Verifier.check: !ok && tok.Has(\"exp\"): <reason>") {
		t.Errorf("exit %d, want 2 and the per-condition remedy line\nstdout %s\nstderr %s", code, msg, why)
	}

	// The remedy: the exact lines the hook printed, with a reason, in a commit of the push.
	gitIn(t, work, "commit", "-q", "--allow-empty", "-m", "reviewed", "-m",
		"Refusal-Removed: verifier.go:Verifier.check: !ok && tok.Has(\"exp\"): Expiry is pure, reviewed\n"+
			"Refusal-Removed: verifier.go:Verifier.check: tok.Has(\"exp\"): Has is pure, reviewed")
	v := judged(t, work)
	if len(v.removed) != 0 || len(v.allowed) != 2 {
		t.Errorf("with the trailer: removed %q allowed %q", removedOf(v), v.allowed)
	}
	if code, msg, why := hookOn(t, work, "gitpush -u origin feature"); code != 0 {
		t.Errorf("the trailer does not clear the push: exit %d\nstdout %s\nstderr %s", code, msg, why)
	}
}

// oidcHeld is a clone whose commits held each of forms, swept, in that order.
func oidcHeld(t *testing.T, forms ...string) string {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"verifier.go": oidcCheckBase}, map[string]string{"h.go": "package g\n"})
	for _, form := range forms {
		ciPut(t, work, "verifier.go", form)
		ciSweep(t, work, "verifier.go", form)
		ciCommit(t, work, "verifier.go", form)
	}
	return work
}

const (
	oidcNested = "verifier.go:Verifier.check  if tok.Has(\"exp\")"
	oidcBeside = "verifier.go:Verifier.check  if !ok && tok.Has(\"exp\")"
)

// Written two ways and then dropped: the last spelling answers for the first, and
// nothing answers for the last. Never the two answering for each other.
func TestARefusalWrittenTwoWaysThenDroppedIsRefusedOnce(t *testing.T) {
	work := oidcHeld(t, oidcCheckOne, oidcCheckTwo)
	ciCommit(t, work, "verifier.go", oidcCheckBase)
	// #119 (second round): the nested first form and the conjunction are two
	// conditions, equal only if Has is pure: no chain links them (see the test above).
	ciWant(t, judged(t, work), oidcBeside, oidcNested)
}

// A later commit that still holds the first spelling beside the second took
// nothing over: dropping both is two removals.
func TestTwoRefusalsHeldTogetherThenDroppedAreTwoRemovals(t *testing.T) {
	work := oidcHeld(t, oidcCheckOne, oidcCheckBoth)
	ciCommit(t, work, "verifier.go", oidcCheckBase)
	ciWant(t, judged(t, work), oidcBeside, oidcNested)
}

// A later commit that swaps the refusal for an unrelated one took nothing over
// either: neither its condition nor its body is the one that went.
func TestAnUnrelatedRefusalTakesNothingOver(t *testing.T) {
	other := oidcCheck("\texp, ok := tok.Expiry()\n" + oidcNoExpiry + "\tif exp < 0 {\n\t\treturn errors.Join(nil)\n\t}\n")
	work := oidcHeld(t, oidcCheckOne, other)
	ciCommit(t, work, "verifier.go", oidcCheckBase)
	ciWant(t, judged(t, work), "verifier.go:Verifier.check  if exp < 0", oidcNested)
}

// A commit the branch dropped has no place in the order of the push: it takes
// nothing over, and both spellings are asked for.
func TestADroppedCommitTakesNothingOver(t *testing.T) {
	work := oidcHeld(t, oidcCheckOne, oidcCheckTwo)
	ciPut(t, work, "verifier.go", oidcCheckBase)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit verifier.go")
	ciWant(t, judged(t, work), oidcBeside, oidcNested)
}

// The other side, as that push stood: a commit also held two `err != nil` guards
// of checkHeaderNames and the next one dropped one. That is the one refusal said.
func TestTheSamePushThatDropsAGuardElsewhereIsRefusedForThatOne(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"verifier.go": oidcCheckBase}, map[string]string{"h.go": "package g\n"})
	ciPut(t, work, "jose.go", oidcHeaderTwice)
	ciSweep(t, work, "jose.go", oidcHeaderTwice)
	ciCommit(t, work, "jose.go", oidcHeaderTwice)
	for _, form := range []string{oidcCheckOne, oidcCheckTwo, oidcCheckThree} {
		ciPut(t, work, "verifier.go", form)
		ciSweep(t, work, "verifier.go", form)
		ciCommit(t, work, "verifier.go", form)
	}
	ciClean(t, "verifier.go", oidcCheckThree)
	ciCommit(t, work, "jose.go", oidcHeaderOnce)
	// #119: the oidc loss is reported too, as in the test above: the head's inner
	// `ok` is another binding, from a second call to Expiry(), so nothing proves it
	// answers `if !ok && tok.Has("exp")`.
	// The nested first form is its own loss for the same reason (see above).
	ciWant(t, judged(t, work), "jose.go:checkHeaderNames  if err != nil", oidcBeside, oidcNested)
	code, msg, why := hookOn(t, work, "MUTSWEEP_SKIP=1 gitpush -u origin feature")
	if code != 2 || !strings.Contains(why, "jose.go:checkHeaderNames") || !strings.Contains(why, "verifier.go:Verifier.check") {
		t.Errorf("exit %d\nstdout %s\nstderr %s", code, msg, why)
	}
}
