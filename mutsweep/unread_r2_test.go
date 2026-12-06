package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func stubVerdict(t *testing.T, status, out string) result {
	t.Helper()
	bin := stubMutate(t)
	t.Setenv("STUB_EXIT", status)
	t.Setenv("STUB_OUT", out)
	dir := t.TempDir()
	write(t, dir, "x.go", oneGuard)
	return oneMutation(config{dir: dir, timeout: time.Minute, mutate: bin}, oneGuardOf(t, dir)[0], []string{"true"})
}

// ⛔ mutate's own status 5 (UNREAD) is read BEFORE the "DID NOT COMPILE" text: the
// text may be what an infrastructure failure printed.
func TestMutateStatusFiveOutranksBuildFailureText(t *testing.T) {
	got := stubVerdict(t, "5", "UNREAD x\nDID NOT COMPILE\n")
	if got.verdict != unread {
		t.Errorf("verdict %q (%s), want unread", got.verdict, got.note)
	}
}

// A status mutate never defined is not a mutant, whatever it printed.
func TestAnUndefinedMutateStatusIsUnread(t *testing.T) {
	got := stubVerdict(t, "130", "whatever\n")
	if got.verdict != unread || !strings.Contains(got.note, "undefined status 130") {
		t.Errorf("verdict %q, note %q", got.verdict, got.note)
	}
	// Status 2 from mutate itself (its `mutate:` line) stays "not a mutant".
	if got := stubVerdict(t, "2", "mutate: x.go:3:1: broken\n"); got.verdict != noBuild {
		t.Errorf("status 2: verdict %q", got.verdict)
	}
	// ⛔ A status 2 that mutate did not print is a usage error or a foreign
	// binary: no verdict, and never "not a mutant".
	if got := stubVerdict(t, "2", "x.go:3:1: broken\n"); got.verdict != unread {
		t.Errorf("status 2 without the mutate: prefix: verdict %q", got.verdict)
	}
}

// report: an unread guard beside a refusal nothing holds says both and exits 5.
func TestAnUnreadSweepStillSaysWhatNothingHolds(t *testing.T) {
	var out, errOut bytes.Buffer
	code := report([]result{
		{verdict: unread, guard: guard{file: "b.go", line: 4, cond: "y"}, note: "host down"},
	}, time.Minute, &out, &errOut)
	if code != 5 {
		t.Errorf("exit %d, want 5", code)
	}
	code = report([]result{
		{verdict: caught, guard: guard{file: "a.go", line: 3, cond: "x"}},
		{verdict: unrun, guard: guard{file: "b.go", line: 4, cond: "y"}},
		{verdict: unread, guard: guard{file: "c.go", line: 5, cond: "z"}},
	}, time.Minute, &out, &errOut)
	if code != 5 {
		t.Errorf("unrun beside unread: exit %d, want 5", code)
	}
}

func sweptRecord(t *testing.T, args ...string) (record, string) {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	var out, errOut bytes.Buffer
	cmd := append([]string{"-dir", work, "-mutate-bin", buildMutate(t)}, args...)
	cmd = append(cmd, "--", "go", "test", "./...")
	if c := run(cmd, &out, &errOut); c != 0 {
		t.Fatalf("sweep exited %d:\n%s", c, errOut.String())
	}
	src, err := os.ReadFile(filepath.Join(work, "g.go"))
	if err != nil {
		t.Fatal(err)
	}
	rec, ok, err := lookupRecord(contentKey(src))
	if err != nil || !ok {
		t.Fatalf("no record: %v %v", ok, err)
	}
	return rec, work
}

func TestAFreshRecordCarriesItsVersionAndLists(t *testing.T) {
	rec, _ := sweptRecord(t)
	if rec.Version != recordVersion || !slices.Equal(rec.Caught, []int{1}) || len(rec.Unread) == 0 {
		t.Errorf("version %d caught %v unread %v", rec.Version, rec.Caught, rec.Unread)
	}
}

func TestStampKeepsTheWidestReadingAndNeverVouchesForAnOldRecord(t *testing.T) {
	cfg := config{caughtExit: "1", unreadExit: "64-78"}
	r := record{Version: recordVersion, Caught: []int{3}}
	r.stamp(cfg, false)
	if !slices.Equal(r.Caught, []int{1, 3}) {
		t.Errorf("caught %v, want [1 3]", r.Caught)
	}
	old := record{}
	old.stamp(cfg, false)
	if old.Version != 0 || old.Caught != nil || old.Unread != nil {
		t.Errorf("an unversioned record was stamped: %+v", old)
	}
	old.stamp(cfg, true)
	if old.Version != recordVersion {
		t.Errorf("a fresh record is not versioned: %+v", old)
	}
	// A config that cannot be read leaves empty lists, not a panic.
	bad := record{}
	bad.stamp(config{caughtExit: "x"}, true)
	if len(bad.Caught) != 0 {
		t.Errorf("caught %v", bad.Caught)
	}
}

func TestSuspectCaughtBounds(t *testing.T) {
	for n, want := range map[int]bool{1: false, 63: false, 64: true, 78: true, 79: false, 125: false, 126: true, 137: true} {
		if got := len((record{Caught: []int{n}}).suspectCaught()) == 1; got != want {
			t.Errorf("%d: %v, want %v", n, got, want)
		}
	}
}

// A status in both lists would be caught and unread at once: refused, naming it.
func TestAStatusInBothListsIsRefused(t *testing.T) {
	_, _, err := config{caughtExit: "1,3", unreadExit: "3,4"}.exitSets()
	if err == nil || !strings.Contains(err.Error(), "exit status 3 is in both") {
		t.Fatalf("overlap 3: %v, want a refusal naming status 3", err)
	}
	if _, _, err := (config{caughtExit: "1,3", unreadExit: "4"}).exitSets(); err != nil {
		t.Errorf("disjoint lists refused: %v", err)
	}
}

func TestTheGateRefusesWhatItCannotTrust(t *testing.T) {
	for _, tt := range []struct {
		name string
		edit func(*record)
		want string
	}{
		{"caught 72", func(r *record) { r.Caught = append(r.Caught, 72) }, "64-78"},
		{"caught 137", func(r *record) { r.Caught = append(r.Caught, 137) }, "126"},
		{"newer schema", func(r *record) { r.Version = recordVersion + 1 }, "newer than this mutsweep"},
		{"unknown verdict", func(r *record) {
			r.Needed = append(r.Needed, entry{Line: 10, Verdict: "mystery", Cond: "n > 100"})
		}, "unknown verdict"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rec, work := sweptRecord(t)
			tt.edit(&rec)
			if err := storeRecord(rec); err != nil {
				t.Fatal(err)
			}
			code, _, why := hookOn(t, work, "gitpush")
			if code != 2 || !strings.Contains(why, tt.want) {
				t.Errorf("exit %d, want a refusal naming %q:\n%s", code, tt.want, why)
			}
		})
	}
}

// The transition: a record written before versions existed is still accepted.
func TestAnUnversionedRecordIsStillAccepted(t *testing.T) {
	rec, work := sweptRecord(t)
	if code, _, why := hookOn(t, work, "gitpush"); code != 0 {
		t.Fatalf("a versioned clean record: exit %d:\n%s", code, why)
	}
	rec.Version, rec.Caught, rec.Unread = 0, nil, nil
	if err := storeRecord(rec); err != nil {
		t.Fatal(err)
	}
	if code, _, why := hookOn(t, work, "gitpush"); code != 0 {
		t.Errorf("an unversioned record: exit %d:\n%s", code, why)
	}
}

// The totals on stdout add up: UNREAD is counted on the summary line, not only
// on stderr, so 2 mutations that are both UNREAD do not read as 0 of everything.
func TestSummaryLineCountsUnread(t *testing.T) {
	var out, errOut bytes.Buffer
	report([]result{{verdict: unread}, {verdict: unread}}, time.Minute, &out, &errOut)
	want := "2 mutations: 0 caught, 0 caught by PANIC, 0 not mutants, 0 survived, 0 hung, 2 unread\n"
	if !strings.Contains(out.String(), want) {
		t.Errorf("summary line: %q, want it to hold %q", out.String(), want)
	}
}
