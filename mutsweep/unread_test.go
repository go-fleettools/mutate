package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestHelperRunsTheSuite is not a test: it is the fake test command. Its first run
// (the baseline) exits 0 and creates $UNREAD_STATE; every later run (a mutant)
// exits with $UNREAD_EXIT. If $UNREAD_BASELINE is set, even the first run exits so.
func TestHelperRunsTheSuite(t *testing.T) {
	code := os.Getenv("UNREAD_EXIT")
	if code == "" {
		t.Skip("not a test: the subprocess for the unread-exit tests")
	}
	n, _ := strconv.Atoi(code)
	state := os.Getenv("UNREAD_STATE")
	if _, err := os.Stat(state); err != nil && os.Getenv("UNREAD_BASELINE") == "" {
		os.WriteFile(state, []byte("ran"), 0o644)
		os.Exit(0)
	}
	os.Stdout.WriteString("dial tcp: host unreachable\n")
	os.Exit(n)
}

// fakeSuite is the command for the sweeps below.
func fakeSuite(t *testing.T, status int) []string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("UNREAD_EXIT", strconv.Itoa(status))
	t.Setenv("UNREAD_STATE", filepath.Join(t.TempDir(), "state"))
	return []string{self, "-test.run", "TestHelperRunsTheSuite"}
}

func recordCount(t *testing.T, store string) int {
	t.Helper()
	entries, err := os.ReadDir(store)
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}

// ⭐ The exit status of the test command, branch by branch, through the real mutate:
// 0 survived, 1 caught, anything else UNREAD -- a sweep of exit 5 that files nothing.
func TestTheSweepReadsEachExitStatusOfTheCommand(t *testing.T) {
	bin := buildMutate(t)
	for _, tt := range []struct {
		status   int
		want     int
		filed    int
		inOutput string
	}{
		{0, 1, 1, "SURVIVED"},
		{1, 0, 1, "caught"},
		{2, 5, 0, "UNREAD"},
		{64, 5, 0, "UNREAD"},
		{72, 5, 0, "UNREAD"},
		{78, 5, 0, "UNREAD"},
		{99, 5, 0, "UNREAD"},
		{137, 5, 0, "UNREAD"},
	} {
		t.Run(strconv.Itoa(tt.status), func(t *testing.T) {
			store := t.TempDir()
			t.Setenv(recordsEnv, store)
			dir := t.TempDir()
			write(t, dir, "x.go", oneGuard)
			cmd := fakeSuite(t, tt.status)
			var out, errOut bytes.Buffer
			cfg := config{dir: dir, timeout: time.Minute, mutate: bin}
			code := sweep(cfg, oneGuardOf(t, dir), cmd, &out, &errOut)
			if code != tt.want || !strings.Contains(out.String()+errOut.String(), tt.inOutput) {
				t.Fatalf("status %d: exit %d, want %d (%q)\nstdout: %s\nstderr: %s",
					tt.status, code, tt.want, tt.inOutput, out.String(), errOut.String())
			}
			if got := recordCount(t, store); got != tt.filed {
				t.Errorf("status %d filed %d record(s), want %d", tt.status, got, tt.filed)
			}
			if tt.want == 5 {
				for _, say := range []string{"::error::1 of them are UNREAD", "INCOMPLETE", "host unreachable", "x.go:6"} {
					if !strings.Contains(errOut.String(), say) {
						t.Errorf("stderr lacks %q:\n%s", say, errOut.String())
					}
				}
				if !strings.Contains(errOut.String(), "NOT filed") {
					t.Errorf("an unread sweep must say its record was not filed:\n%s", errOut.String())
				}
			}
		})
	}
}

// An -only run over an unread status files nothing either, and leaves an older
// record for the same bytes alone.
func TestAnUnreadOnlyRunLeavesTheOlderRecordAlone(t *testing.T) {
	store := t.TempDir()
	t.Setenv(recordsEnv, store)
	dir := t.TempDir()
	write(t, dir, "x.go", oneGuard)
	src, _ := os.ReadFile(filepath.Join(dir, "x.go"))
	key := contentKey(src)
	old := record{SHA256: key, File: "x.go", Guards: 1, Lines: []int{6}}
	if err := storeRecord(old); err != nil {
		t.Fatal(err)
	}
	cfg := config{dir: dir, timeout: time.Minute, mutate: buildMutate(t), only: []target{{file: "x.go", line: 6}}}
	code := sweep(cfg, oneGuardOf(t, dir), fakeSuite(t, 72), &bytes.Buffer{}, &bytes.Buffer{})
	if code != 5 {
		t.Fatalf("exit %d, want 5", code)
	}
	rec, ok, err := lookupRecord(key)
	if err != nil || !ok || len(rec.Needed) != 0 || rec.Guards != 1 {
		t.Errorf("the older record changed: %+v %v %v", rec, ok, err)
	}
}

// A baseline that exits with a status that is not a test failure is the
// infrastructure, not a red suite.
func TestABaselineThatCannotRunIsInfrastructureNotRed(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "x.go", oneGuard)
	bin := buildMutate(t)
	for _, tt := range []struct {
		status    int
		want      int
		say, deny string
	}{
		{72, 5, "infrastructure", "baseline red"},
		{99, 5, "infrastructure", "baseline red"},
		{1, 2, "FAILS with nothing mutated", "infrastructure"},
	} {
		t.Setenv("UNREAD_BASELINE", "1")
		cmd := fakeSuite(t, tt.status)
		var errOut bytes.Buffer
		cfg := config{dir: dir, timeout: time.Minute, mutate: bin}
		code := sweep(cfg, oneGuardOf(t, dir), cmd, &bytes.Buffer{}, &errOut)
		if code != tt.want || !strings.Contains(errOut.String(), tt.say) || strings.Contains(errOut.String(), tt.deny) {
			t.Errorf("baseline status %d: exit %d, want %d, %q:\n%s", tt.status, code, tt.want, tt.say, errOut.String())
		}
	}
}

// The lists reach mutate only when set, and a mutate that exits 5 gives UNREAD with
// its own line and the command's last output as the note.
func TestTheListsAreForwardedToMutateAndItsAnswerIsRead(t *testing.T) {
	bin := stubMutate(t)
	dir := t.TempDir()
	write(t, dir, "x.go", oneGuard)
	g := oneGuardOf(t, dir)[0]
	args := filepath.Join(t.TempDir(), "args")
	t.Setenv("STUB_ARGS", args)
	t.Setenv("STUB_EXIT", "5")
	t.Setenv("STUB_OUT", "mutate: x — UNREAD: the command exited with status 72, which is not a test failure\n    dial tcp: host unreachable\n")

	got := oneMutation(config{dir: dir, timeout: time.Minute, mutate: bin, unreadExit: "72,99", caughtExit: "1,9"}, g, []string{"true"})
	if got.verdict != unread || !strings.Contains(got.note, "exited with status 72") || !strings.Contains(got.note, "host unreachable") {
		t.Errorf("verdict %q, note %q", got.verdict, got.note)
	}
	b, _ := os.ReadFile(args)
	if !strings.Contains(string(b), "-unread-exit 72,99") || !strings.Contains(string(b), "-caught-exit 1,9") {
		t.Errorf("mutate was started with %q", b)
	}

	os.Remove(args)
	oneMutation(config{dir: dir, timeout: time.Minute, mutate: bin}, g, []string{"true"})
	b, _ = os.ReadFile(args)
	if strings.Contains(string(b), "-unread-exit") || strings.Contains(string(b), "-caught-exit") {
		t.Errorf("empty lists were forwarded: %q", b)
	}
}

func TestTheUnreadNoteWithoutAnythingToSay(t *testing.T) {
	if got := unreadNote(""); !strings.Contains(got, "not a test failure") || strings.Contains(got, "last output") {
		t.Errorf("note = %q", got)
	}
}

// A sweep with a survivor AND an unread mutant says both and exits 5.
func TestAnUnreadMutantOutranksASurvivorInTheExitStatus(t *testing.T) {
	var out, errOut bytes.Buffer
	code := report([]result{
		{verdict: survived, guard: guard{file: "a.go", line: 3, cond: "x"}},
		{verdict: unread, guard: guard{file: "b.go", line: 4, cond: "y"}, note: "host down"},
	}, time.Minute, &out, &errOut)
	if code != 5 {
		t.Errorf("exit %d, want 5", code)
	}
	for _, want := range []string{"UNREAD", "b.go:4", "host down", "SURVIVED", "a.go:3"} {
		if !strings.Contains(errOut.String(), want) {
			t.Errorf("stderr lacks %q:\n%s", want, errOut.String())
		}
	}
}

// record.go: UNREAD is never filed and always needs reading.
func TestNothingIsFiledForAnUnreadSweep(t *testing.T) {
	store := t.TempDir()
	t.Setenv(recordsEnv, store)
	dir := t.TempDir()
	write(t, dir, "x.go", oneGuard)
	g := oneGuardOf(t, dir)[0]
	err := writeRecords(config{dir: dir}, []result{{guard: g, verdict: caught}, {guard: g, verdict: unread}}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("error = %v", err)
	}
	if recordCount(t, store) != 0 {
		t.Error("a record was filed for an incomplete sweep")
	}
	if !needsReading(unread) {
		t.Error("UNREAD does not need reading")
	}
}

// hook.go: a record that did hold an UNREAD entry (none is written today) refuses.
func TestTheGateRefusesARecordHoldingAnUnreadEntry(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	var out, errOut bytes.Buffer
	if c := run([]string{"-dir", work, "-mutate-bin", buildMutate(t), "--", "go", "test", "./..."}, &out, &errOut); c != 0 {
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
	rec.Needed = append(rec.Needed, entry{Line: 10, Verdict: unread, Cond: "n > 100"})
	if err := storeRecord(rec); err != nil {
		t.Fatal(err)
	}
	code, _, why := hookOn(t, work, "gitpush")
	if code != 2 || !strings.Contains(why, "UNREAD g.go:10") {
		t.Errorf("exit %d:\n%s", code, why)
	}
}

// ⭐ The gate end to end: a sweep whose test command could not run files nothing,
// so the push is still refused.
func TestAnUnreadSweepDoesNotClearTheGate(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	var out, errOut bytes.Buffer
	// Through sweep, not run: run refuses a command that is not `go test` or
	// `offload test` before it sweeps (recover.go, readCommand), and the fake
	// suite is neither.
	cfg, cmd, code := parse(append([]string{"-dir", work, "-mutate-bin", buildMutate(t), "--"}, fakeSuite(t, 72)...), &errOut)
	if code != 0 {
		t.Fatalf("parse: exit %d: %s", code, errOut.String())
	}
	guards, _, _, err := collectGen(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if c := sweep(cfg, guards, cmd, &out, &errOut); c != 5 {
		t.Fatalf("an unread sweep exited %d, want 5:\n%s", c, errOut.String())
	}
	if code, _, why := hookOn(t, work, "gitpush"); code != 2 {
		t.Errorf("an unread sweep cleared the gate (exit %d):\n%s", code, why)
	}
}

// guards.go: the flags, their defaults and their refusals.
func TestTheExitListFlags(t *testing.T) {
	cfg, _, code := parse([]string{"--", "true"}, &bytes.Buffer{})
	if code != 0 || cfg.unreadExit != "64-78" || cfg.caughtExit != "1" {
		t.Errorf("defaults: %d %q %q", code, cfg.unreadExit, cfg.caughtExit)
	}
	cfg, _, code = parse([]string{"-unread-exit", "64-78,99", "-caught-exit", "1,3", "--", "true"}, &bytes.Buffer{})
	if code != 0 || cfg.unreadExit != "64-78,99" || cfg.caughtExit != "1,3" {
		t.Errorf("set: %d %q %q", code, cfg.unreadExit, cfg.caughtExit)
	}
	for _, bad := range [][]string{
		{"-unread-exit", "x"},
		{"-caught-exit", "300"},
		{"-caught-exit", "1,72"},                                // 72 is also in the default unread set
		{"-caught-exit", "1,75", "-unread-exit", "64-74,76-78"}, // 75 is a runner's, not a test's
		{"-caught-exit", "1,137"},                               // 128+SIGKILL
	} {
		var errOut bytes.Buffer
		if _, _, code := parse(append(bad, "--", "true"), &errOut); code != 2 || errOut.Len() == 0 {
			t.Errorf("%v: exit %d, %q", bad, code, errOut.String())
		}
	}
}

// sweep.go: a mutate that does not know -unread-exit would read 72 as a kill.
func TestAMutateWithoutUnreadExitIsRefusedUpFront(t *testing.T) {
	bin := stubMutate(t)
	t.Setenv("STUB_HELP", "-echo")
	err := supportsEcho(bin)
	if err == nil || !strings.Contains(err.Error(), "-unread-exit") {
		t.Errorf("error = %v", err)
	}
	t.Setenv("STUB_HELP", "-unread-exit")
	if err := supportsEcho(bin); err == nil {
		t.Error("a mutate without -echo was accepted")
	}
	t.Setenv("STUB_HELP", "-echo -unread-exit")
	if err := supportsEcho(bin); err != nil {
		t.Errorf("error = %v", err)
	}
}
