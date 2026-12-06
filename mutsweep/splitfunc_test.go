package main

import (
	"strings"
	"testing"
)

// go-vcs gitproto, 2026-12-06 (reported by another session; branch odb-openroot at
// e2a0ebc over 38686ed). v0.22.0 refused its push for nine "refusal removed":
//
//   - five guards of odb/odb.go:checkFormat, which the push SPLIT into
//     checkAlternates and checkConfig in the same file, each guard kept as it was;
//   - four guards of internal/gitconfig, in files the push does not touch, that an
//     earlier branch had swept in another form.
//
// The same push, read by this code on that clone, is allowed.

func splitHead(alternates, config string) string {
	return "package g\n\nimport \"errors\"\n\n" +
		"func checkAlternates(a string) error {\n" + alternates + "\treturn nil\n}\n\n" +
		"func checkConfig(f string) error {\n" + config + "\t_ = errors.New\n\treturn nil\n}\n"
}

const (
	splitAlternates = "\tif a != \"\" {\n\t\treturn errors.New(\"alternates\")\n\t}\n"
	splitConfig     = "\tif f != \"sha1\" {\n\t\treturn errors.New(\"format\")\n\t}\n"
	splitBase       = "package g\n\nimport \"errors\"\n\nfunc checkFormat(a, f string) error {\n" + splitAlternates + splitConfig + "\treturn nil\n}\n"

	cfgBase  = "package g\n\nimport \"errors\"\n\nfunc Parse(b []byte, max int64) error {\n\tif int64(len(b)) > max {\n\t\treturn errors.New(\"too long\")\n\t}\n\treturn nil\n}\n"
	cfgDraft = "package g\n\nimport \"errors\"\n\nfunc Parse(b []byte, max int64) error {\n\tif len(b) > int(max) {\n\t\treturn errors.New(\"long\")\n\t}\n\treturn nil\n}\n"
)

// splitRepo is a clone on `feature` over a base that holds checkFormat, whose
// guards a sweep of an earlier day asked about.
func splitRepo(t *testing.T) string {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"odb.go": splitBase, "cfg.go": cfgBase}, map[string]string{"h.go": "package g\n"})
	ciSweep(t, work, "odb.go", splitBase)
	return work
}

// A function split in two in its file, each guard kept as it was and the file
// swept as the head has it: nothing is removed.
func TestAFunctionSplitInItsFileWithItsGuardsRemovesNothing(t *testing.T) {
	work := splitRepo(t)
	head := splitHead(splitAlternates, splitConfig)
	ciCommit(t, work, "odb.go", head)
	ciSweep(t, work, "odb.go", head)
	ciClean(t, "odb.go", head)
	ciWant(t, judged(t, work))
	code, msg, why := hookOn(t, work, "gitpush -u origin feature")
	if code != 0 || strings.Contains(why, "refusal removed") {
		t.Errorf("exit %d\nstdout %s\nstderr %s", code, msg, why)
	}
}

// The other side: the same split, but a guard went with neither half. It is
// refused, though the file was swept as the head has it.
func TestAFunctionSplitThatDropsAGuardIsRefused(t *testing.T) {
	for name, head := range map[string]string{
		"from the second half": splitHead(splitAlternates, ""),
		"from the first half":  splitHead("", splitConfig),
	} {
		t.Run(name, func(t *testing.T) {
			work := splitRepo(t)
			ciCommit(t, work, "odb.go", head)
			ciSweep(t, work, "odb.go", head)
			ciClean(t, "odb.go", head)
			want := "odb.go:checkFormat  if f != \"sha1\""
			if strings.Contains(head, splitConfig) {
				want = "odb.go:checkFormat  if a != \"\""
			}
			ciWant(t, judged(t, work), want)
			code, msg, why := hookOn(t, work, "MUTSWEEP_SKIP=1 gitpush -u origin feature")
			if code != 2 || !strings.Contains(why, "refusal removed") {
				t.Errorf("exit %d\nstdout %s\nstderr %s", code, msg, why)
			}
		})
	}
}

// The same split of a function THIS BRANCH wrote and swept: its guards are the
// ledger's, and the halves answer for them only once a sweep of the head's bytes
// holds them (invariant 4). Before that the guards moved to functions nobody asked
// about.
func TestASplitOfAFunctionOfTheBranchWaitsForItsSweep(t *testing.T) {
	work := splitRepo(t)
	ciCommit(t, work, "new.go", splitBase)
	ciSweep(t, work, "new.go", splitBase)
	head := splitHead(splitAlternates, splitConfig)
	ciCommit(t, work, "new.go", head)
	ciWant(t, judged(t, work), "new.go:checkFormat  if a != \"\"", "new.go:checkFormat  if f != \"sha1\"")
	ciSweep(t, work, "new.go", head)
	ciClean(t, "new.go", head)
	ciWant(t, judged(t, work))
}

// The stale sweep: another form of a guard, swept on an earlier day in a file this
// push does not touch, removes nothing.
func TestASweepOfAFileThePushDoesNotTouchRemovesNothing(t *testing.T) {
	work := splitRepo(t)
	ciPut(t, work, "cfg.go", cfgDraft)
	ciSweep(t, work, "cfg.go", cfgDraft)
	ciPut(t, work, "cfg.go", cfgBase)
	ciCommit(t, work, "h.go", "package g\n\nfunc H() int { return 1 }\n")
	ciWant(t, judged(t, work))
	code, msg, why := hookOn(t, work, "gitpush -u origin feature")
	if code != 0 || strings.Contains(why, "refusal removed") {
		t.Errorf("exit %d\nstdout %s\nstderr %s", code, msg, why)
	}
}
