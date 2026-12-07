package main

// # WHAT A SWEEP LEAVES BEHIND
//
// A sweep used to leave nothing but its report. That made it an ANALYSIS tool,
// not a gate: nothing failed when it was not run, so nothing could tell a change
// that had been swept from one that had not. On 2026-11-18/19 that was measured
// rather than argued -- two sessions wrote "break-checked" over hand-made
// mutations while this tool sat installed, and when it was finally run it found
// three guards no test held, all in code ALREADY MERGED:
//
//	go-tex/engine lastbox.go:75   len(*list) == 0   SURVIVED
//	go-tex/engine registers.go:56 i < len(p)        SURVIVED
//	go-tex/engine toks.go:112     name == ""        SURVIVED
//
// So a delete-mode sweep now writes a RECORD per file it swept completely, keyed
// by the SHA-256 of the file's content. The push gate (hook.go) asks for the
// record of exactly the bytes being pushed. Editing the file changes the key, so
// a record cannot vouch for code it never saw -- which is the whole property.
//
// ⚠ What the key does NOT see, said rather than implied: the TESTS. A record
// says "these were the verdicts when this file was swept". Deleting the test
// that held a guard leaves the guarded file's bytes, and so its record, intact.
// Keying on every _test.go in the module would invalidate every record on every
// test edit anywhere, and a gate that demands a full re-sweep for a typo in an
// unrelated test is one that gets waived by habit.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/go-fleettools/mutate/internal/exitset"
)

// recordsEnv overrides where records live. Tests set it so a sweep of a
// temporary package never writes into the real store.
const recordsEnv = "MUTSWEEP_RECORDS"

// recordDir is where records are kept: under the user CONFIG directory, not the
// cache one. A record is evidence that a sweep happened, and a cache is something
// the system may clear -- a cleared cache would only make the gate refuse (the
// safe direction), but evidence that vanishes on its own is not evidence.
func recordDir() (string, error) {
	if d := os.Getenv(recordsEnv); d != "" {
		return d, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "mutsweep", "records"), nil
}

// entry is one guard a sweep left unheld, as the report lists it.
type entry struct {
	Line    int     `json:"line"`
	Verdict verdict `json:"verdict"`
	Cond    string  `json:"cond"`
	// Triage is what measuring the survivor said (triage.go), shown by the gate.
	Triage string `json:"triage,omitempty"`
}

// record is what one file's sweeps established.
//
// Lines names the refusals some sweep of these bytes asked about. A FULL sweep
// leaves it empty and means every one of Guards; an -only sweep names its lines,
// and later -only sweeps of the same bytes add theirs. The gate judges the
// refusals a push CHANGES (#24), so a record that covers exactly those is enough:
// asking a one-line change to sweep the other 96 guards of its file is a price
// that gets the gate waived, and a waived gate is no gate.
//
// Version and the two lists say HOW the sweep read the command's exit status:
// Caught holds the statuses it called a failed test, Unread the ones it refused to
// read. Version 0 is a record written before they existed, when a runner's 71-77
// counted as a kill; the gate still accepts it (a known transition, see README)
// but cannot tell how it was made.
type record struct {
	Version int       `json:"version,omitempty"`
	Caught  []int     `json:"caught,omitempty"`
	Unread  []int     `json:"unread,omitempty"`
	SHA256  string    `json:"sha256"`
	File    string    `json:"file"` // where it was swept from; informational only
	Guards  int       `json:"guards"`
	Lines   []int     `json:"lines,omitempty"` // empty: a full sweep of Guards refusals
	Needed  []entry   `json:"needed"`          // SURVIVED, HUNG, caught by PANIC
	At      time.Time `json:"at"`
	// SweepMS is the wall time of the sweep that wrote this record, and Mutants
	// the time each refusal took. Both are absent from records older than #59,
	// which read as zero values; nothing judges them.
	SweepMS int64    `json:"sweep_ms,omitempty"`
	Mutants []timing `json:"mutants,omitempty"`
}

// timing is how long one refusal's mutant took.
type timing struct {
	Line int   `json:"line"`
	MS   int64 `json:"ms"`
}

func timings(rs []result) []timing {
	var out []timing
	for _, r := range rs {
		out = append(out, timing{Line: r.line, MS: r.took.Milliseconds()})
	}
	return out
}

func newEntry(r result) entry {
	return entry{Line: r.line, Verdict: recordedVerdict(r.verdict), Cond: r.cond, Triage: r.triage}
}

// recordVersion is the schema written now. 1 added Caught and Unread.
const recordVersion = 1

// sortedInts lists a set of exit statuses in order.
func sortedInts(s exitset.Set) []int {
	var out []int
	for n := range s {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

// stamp records how this sweep read exit statuses. A record that already carries
// a version keeps the union of the failure statuses every sweep of it used, so the
// gate sees the widest reading; an unversioned one stays unversioned, because
// stamping it would vouch for verdicts that were made under the old rules.
func (r *record) stamp(cfg config, fresh bool) {
	caught, unread, _ := cfg.exitSets()
	if fresh {
		r.Version = recordVersion
	}
	if r.Version == 0 {
		return
	}
	set := exitset.Set{}
	for _, n := range r.Caught {
		set[n] = true
	}
	for n := range caught {
		set[n] = true
	}
	r.Caught, r.Unread = sortedInts(set), sortedInts(unread)
}

// suspectCaught lists the statuses the record calls a failed test that a runner
// uses for something else: sysexits 64-78, and 126 and above (a shell's "cannot
// execute", "not found", and 128+signal).
func (r record) suspectCaught() []int {
	var out []int
	for _, n := range r.Caught {
		if exitset.Suspect(n) {
			out = append(out, n)
		}
	}
	return out
}

// covers reports whether some sweep of these bytes asked about the refusal on
// line, given that the file holds total refusals now.
func (r record) covers(line, total int) bool {
	if len(r.Lines) == 0 {
		// A full sweep. Fewer refusals than the walk finds now means an older
		// mutsweep made it, and the new ones were never deleted.
		return r.Guards >= total
	}
	return slices.Contains(r.Lines, line)
}

// contentKey names a file's bytes.
func contentKey(src []byte) string {
	sum := sha256.Sum256(src)
	return hex.EncodeToString(sum[:])
}

// needsReading is the set report() lists under "what nothing holds".
func needsReading(v verdict) bool {
	return v == survived || v == hung || v == caughtByPanic || v == uncovered || v == unread
}

// recordedVerdict is the verdict a record carries. A refusal no test executes is
// filed as SURVIVED: the push gate (hook.go) judges those three verdicts and
// ignores one it does not know, so "NOT COVERED" under its own name would read
// as held. The report and the triage text still say why.
func recordedVerdict(v verdict) verdict {
	if v == uncovered {
		return survived
	}
	return v
}

// lookupRecord returns the record for a content key, and whether there is one.
// A store that does not exist yet is "no record", not an error: it is the state
// of a machine where nothing has been swept.
func lookupRecord(key string) (record, bool, error) {
	dir, err := recordDir()
	if err != nil {
		return record{}, false, err
	}
	b, err := os.ReadFile(filepath.Join(dir, key+".json"))
	if errors.Is(err, fs.ErrNotExist) {
		return record{}, false, nil
	}
	if err != nil {
		return record{}, false, err
	}
	var r record
	if err := json.Unmarshal(b, &r); err != nil {
		return record{}, false, fmt.Errorf("record %s: %w", key, err)
	}
	// ⛔ A record names the bytes it was written for. One whose recorded key is
	// not the key it was filed under has been moved or edited by hand, and
	// trusting it would let a record vouch for content it never saw.
	if r.SHA256 != key {
		return record{}, false, fmt.Errorf("record %s holds a sweep of %s", key, r.SHA256)
	}
	return r, true, nil
}

// recordTemp is the part of *os.File that storeRecord uses, and createRecordTemp
// the one place it is made: a write or a close that fails on a file this very
// process just created cannot be arranged on a real filesystem, and the two
// error paths below were held by nothing.
type recordTemp interface {
	Write(p []byte) (int, error)
	Close() error
	Name() string
}

var createRecordTemp = func(dir, pattern string) (recordTemp, error) {
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return nil, err
	}
	return f, nil
}

// storeRecord writes a record atomically: about twenty-five sessions share this
// machine, and a half-written record read by a gate would be read as corrupt.
func storeRecord(r record) error {
	dir, err := recordDir()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(dir, r.SHA256+".json", b)
}

// writeAtomic files b as dir/name through a temporary file and a rename.
func writeAtomic(dir, name string, b []byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := createRecordTemp(dir, ".record-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, name))
}

// writeRecords files what a delete-mode sweep established, one record per file.
//
// A FULL sweep (no -only) ran every refusal in each file it named, so it writes
// a fresh record for each. An -only run asked about a few lines: it replaces
// those lines' verdicts in the record for the same bytes (the "write the tests,
// re-check the survivors" loop), and over bytes with no record it STARTS one
// that names exactly those lines -- which is what the gate asks of a push that
// changed them. A partial record never passes for a full one: Lines says which.
//
// ⛔ A sweep in which mutate could not be started files nothing at all: its
// verdicts are about the tool, not the code.
func writeRecords(cfg config, results []result, stderr io.Writer) error {
	for _, r := range results {
		if r.verdict == unrun {
			return errors.New("mutate could not be started for some guards, so no verdict here is about the code")
		}
		if r.verdict == unread {
			return errors.New("the command's exit status was not a test failure for some guards, so the sweep is incomplete")
		}
	}
	byFile := map[string][]result{}
	var order []string
	for _, r := range results {
		p := filepath.Join(r.dir, r.file)
		if _, seen := byFile[p]; !seen {
			order = append(order, p)
		}
		byFile[p] = append(byFile[p], r)
	}
	now := time.Now().UTC()
	for _, p := range order {
		// The bytes AFTER the sweep: mutate restores each file, and
		// ensureRestored has already refused a sweep that did not.
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		key := contentKey(src)
		rs := byFile[p]
		if len(cfg.only) == 0 {
			rec := record{SHA256: key, File: p, Guards: len(rs), At: now, SweepMS: cfg.wall.Milliseconds(), Mutants: timings(rs)}
			rec.stamp(cfg, true)
			for _, r := range rs {
				if needsReading(r.verdict) {
					rec.Needed = append(rec.Needed, newEntry(r))
				}
			}
			if err := storeRecord(rec); err != nil {
				return err
			}
			if err := noteBranch(p, src, rs); err != nil {
				return err
			}
			continue
		}
		rec, ok, err := lookupRecord(key)
		if err != nil {
			return err
		}
		if !ok {
			fmt.Fprintf(stderr, "mutsweep: %s had no record at this content; filed one for the %d "+
				"line(s) asked about, which is not a sweep of the file\n", p, len(rs))
			rec = record{SHA256: key, File: p}
		}
		rerun := map[int]result{}
		for _, r := range rs {
			rerun[r.line] = r
		}
		// ⛔ A FULL record that counts fewer refusals than the file holds now was
		// made by an older mutsweep (#30), and no -only run could ever raise its
		// Guards. Which refusals it asked about is not recorded, so it becomes a
		// partial record of exactly the lines asked now (the verdicts it holds
		// for the others are kept below); the gate then answers by membership
		// and its own advice is no longer a loop. A walk that fails counts 0,
		// which leaves the record alone.
		stale := false
		if ok && len(rec.Lines) == 0 {
			// Counted with the sites THIS sweep visits: -sites all finds more
			// than a default walk, and a record that counts fewer is stale in
			// the same way (#21).
			gs, _ := guardsInSites(filepath.Dir(p), filepath.Base(p), src, false, cfg.allSites())
			if rec.Guards < len(gs) {
				rec.Guards, stale = len(gs), true
			}
		}
		if !ok || stale || len(rec.Lines) > 0 {
			// A partial record learns which lines it now covers; a full one
			// already covers them all.
			// Membership, not covers(): a record just started has no Lines
			// yet, and covers() would read that as a full sweep.
			for _, r := range rs {
				if !slices.Contains(rec.Lines, r.line) {
					rec.Lines = append(rec.Lines, r.line)
				}
			}
			slices.Sort(rec.Lines)
		}
		var kept []entry
		for _, e := range rec.Needed {
			if _, again := rerun[e.Line]; !again {
				kept = append(kept, e)
			}
		}
		for _, r := range rs {
			if needsReading(r.verdict) {
				kept = append(kept, newEntry(r))
			}
		}
		rec.Needed, rec.At, rec.SweepMS, rec.Mutants = kept, now, cfg.wall.Milliseconds(), timings(rs)
		rec.stamp(cfg, !ok)
		if err := storeRecord(rec); err != nil {
			return err
		}
		if err := noteBranch(p, src, rs); err != nil {
			return err
		}
	}
	return nil
}
