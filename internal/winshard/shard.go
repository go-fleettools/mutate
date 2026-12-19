// Package winshard splits the tests of this module into shards that run in
// separate CI jobs, so that no job gets near the 30-minute `go test` bound
// (mutate#93: the Windows -race lane of ./mutsweep hit it with no failed
// assertion).
//
// ⛔ THE PLAN IS DERIVED FROM `go test -list`, never from a hand-kept list: a
// test added tomorrow is in exactly one shard with no manual step. Three
// refusals keep that true -- a plan that leaves a listed test out or puts it
// twice (Verify), a shard that is empty (Verify), and a shard whose assigned
// test never started (Run, which reads the "=== RUN" lines of its own output,
// because `go test -run` exits 0 when the regexp matched nothing).
//
// The partition is a pure function of (listed tests, costs file, shard count),
// so every shard job computes the same plan from the same checkout. That is
// not taken on trust: each shard writes the Digest of the WHOLE plan it
// computed, and `winshard agree` (the windows-all job) is red unless every
// shard sent one and they are all equal.
//
// Known, and red rather than green: a package whose init prints, or a TestMain
// that never calls m.Run, fails the listing or the start check.
package winshard

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Shards is the number of Windows shards. It is the ONLY place the count is
// written: the workflow reads it back through `winshard matrix`.
//
// Sized for headroom, not for the minimum: the unsharded suite took 30+ minutes
// on a Windows runner (mutate#93), and several open PRs add tests to mutsweep.
// Six shards put about a third of the bound on each.
const Shards = 6

// Item is one top-level test of one package.
type Item struct{ Pkg, Name string }

func (i Item) key() string { return i.Pkg + "\t" + i.Name }

//go:embed costs.txt
var embeddedCosts string

// ParseList reads the output of `go test -list . <pkgs>`: names, then an
// "ok  \t<pkg>\t<time>" line closing each package. Benchmarks are dropped (go
// test does not run them without -bench). Any other line is an error: a
// listing that cannot be read must not become a plan that is short.
func ParseList(out []byte) ([]Item, error) {
	var items, pending []Item
	var names []string
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		switch {
		case line == "":
		case strings.HasPrefix(line, "ok  \t"):
			f := strings.Split(line, "\t")
			if f[1] == "" {
				return nil, fmt.Errorf("unreadable package line %q", line)
			}
			for _, n := range names {
				pending = append(pending, Item{Pkg: f[1], Name: n})
			}
			items = append(items, pending...)
			pending, names = nil, nil
		case strings.HasPrefix(line, "?   \t"):
			// a package without test files
		case isTestName(line):
			if !strings.HasPrefix(line, "Benchmark") {
				names = append(names, line)
			}
		default:
			return nil, fmt.Errorf("unexpected line in the test listing: %q", line)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(names) != 0 {
		return nil, fmt.Errorf("%d test name(s) after the last package line: the listing was cut short", len(names))
	}
	if len(items) == 0 {
		return nil, errors.New("the test listing holds no test at all")
	}
	return items, nil
}

var nameRE = regexp.MustCompile(`^(Test|Example|Fuzz|Benchmark)[^\s/]*$`)

func isTestName(s string) bool { return nameRE.MatchString(s) }

// ParseCosts reads "pkg<TAB>Name<TAB>seconds" lines ('#' starts a comment).
func ParseCosts(s string) (map[string]float64, error) {
	costs := map[string]float64{}
	for n, line := range strings.Split(s, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 3 {
			return nil, fmt.Errorf("costs line %d: want pkg<TAB>Name<TAB>seconds, got %q", n+1, line)
		}
		sec, err := strconv.ParseFloat(f[2], 64)
		if err != nil || sec < 0 || math.IsNaN(sec) || math.IsInf(sec, 0) {
			return nil, fmt.Errorf("costs line %d: %q is not a duration in seconds", n+1, f[2])
		}
		costs[f[0]+"\t"+f[1]] = sec
	}
	return costs, nil
}

// EmbeddedCosts is the committed costs file.
func EmbeddedCosts() (map[string]float64, error) { return ParseCosts(embeddedCosts) }

// ParseLog extracts per-test costs from a `go test -v` log: the top-level
// "--- PASS|FAIL: Name (1.23s)" lines, assigned to the package whose
// "ok  \t<pkg>" line follows them. A timestamp prefix (GitHub job logs) is
// stripped. Output is a costs file, sorted.
func ParseLog(log []byte) (string, error) {
	re := regexp.MustCompile(`^--- (?:PASS|FAIL|SKIP): (\S+) \(([0-9.]+)s\)$`)
	tsRE := regexp.MustCompile(`^\d{4}-\d\d-\d\dT[0-9:.]+Z `)
	rows := map[string]float64{}
	var pend []string
	pendCost := map[string]float64{}
	sc := bufio.NewScanner(bytes.NewReader(log))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimRight(tsRE.ReplaceAllString(sc.Text(), ""), "\r")
		if m := re.FindStringSubmatch(line); m != nil {
			sec, _ := strconv.ParseFloat(m[2], 64)
			pend = append(pend, m[1])
			pendCost[m[1]] = sec
		} else if strings.HasPrefix(line, "ok  \t") || strings.HasPrefix(line, "FAIL\t") {
			f := strings.Split(line, "\t")
			if len(f) >= 2 {
				for _, n := range pend {
					rows[f[1]+"\t"+n] = pendCost[n]
				}
			}
			pend, pendCost = nil, map[string]float64{}
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "", errors.New("no per-test time in the log (was it a `go test -v` log?)")
	}
	keys := make([]string, 0, len(rows))
	for k := range rows {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("# pkg<TAB>Name<TAB>seconds -- measured by `winshard costs <go test -v log>`.\n")
	b.WriteString("# A test missing here costs the mean of those present; the file only balances\n")
	b.WriteString("# the shards, it never decides which tests run.\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "%s\t%.2f\n", k, rows[k])
	}
	return b.String(), nil
}

// Plan distributes items over n shards, longest first onto the least loaded
// shard (ties: lowest index, then name), so it is deterministic.
//
// ⛔ The mean is summed in SORTED key order: float64 addition is not
// associative and Go randomises map order, so a plain range gave each process
// a mean that differed in its last bits, and six jobs six plans (mutate#108).
func Plan(items []Item, costs map[string]float64, n int) ([][]Item, error) {
	if n < 1 {
		return nil, fmt.Errorf("shard count %d: need at least 1", n)
	}
	keys := make([]string, 0, len(costs))
	for k := range costs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sum float64
	for _, k := range keys {
		sum += costs[k]
	}
	def := 1.0
	if len(costs) > 0 {
		def = sum / float64(len(costs))
	}
	cost := func(i Item) float64 {
		if c, ok := costs[i.key()]; ok {
			return c
		}
		return def
	}
	sorted := append([]Item(nil), items...)
	sort.Slice(sorted, func(a, b int) bool {
		ca, cb := cost(sorted[a]), cost(sorted[b])
		if ca != cb {
			return ca > cb
		}
		return sorted[a].key() < sorted[b].key()
	})
	shards := make([][]Item, n)
	load := make([]float64, n)
	for _, it := range sorted {
		best := 0
		for s := 1; s < n; s++ {
			if load[s] < load[best] {
				best = s
			}
		}
		shards[best] = append(shards[best], it)
		load[best] += cost(it)
	}
	for s := range shards {
		sort.Slice(shards[s], func(a, b int) bool { return shards[s][a].key() < shards[s][b].key() })
	}
	return shards, Verify(items, shards)
}

// Digest is a hash of the whole plan: which test is in which shard.
func Digest(shards [][]Item) string {
	h := sha256.New()
	for s, sh := range shards {
		fmt.Fprintf(h, "shard %d\n", s+1)
		for _, it := range sh {
			fmt.Fprintf(h, "%s\n", it.key())
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// DigestFile is what a shard publishes for `winshard agree`.
func DigestFile(shard, n int, digest string) string {
	return fmt.Sprintf("winshard-plan shard=%d shards=%d digest=%s\n", shard, n, digest)
}

var digestRE = regexp.MustCompile(`^winshard-plan shard=(\d+) shards=(\d+) digest=([0-9a-f]{64})$`)

// Agree refuses unless every one of the n shards sent exactly one digest file
// and all the digests are equal: the shards then ran one plan, which Verify
// has shown to be a partition. A missing or unreadable file is a refusal.
func Agree(files map[string]string, n int) error {
	if n < 1 {
		return fmt.Errorf("shard count %d: need at least 1", n)
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	digest := map[int]string{}
	var bad []string
	for _, name := range names {
		m := digestRE.FindStringSubmatch(strings.TrimSpace(files[name]))
		if m == nil {
			bad = append(bad, fmt.Sprintf("%s: not a plan digest file", name))
			continue
		}
		s, _ := strconv.Atoi(m[1])
		total, _ := strconv.Atoi(m[2])
		switch {
		case total != n:
			bad = append(bad, fmt.Sprintf("%s: written for %d shards, expected %d", name, total, n))
		case s < 1 || s > n:
			bad = append(bad, fmt.Sprintf("%s: shard %d is outside 1..%d", name, s, n))
		default:
			if _, dup := digest[s]; dup {
				bad = append(bad, fmt.Sprintf("%s: shard %d sent a second digest", name, s))
			}
			digest[s] = m[3]
		}
	}
	distinct := map[string]bool{}
	for s := 1; s <= n; s++ {
		d, ok := digest[s]
		if !ok {
			bad = append(bad, fmt.Sprintf("shard %d sent no plan digest", s))
			continue
		}
		distinct[d] = true
	}
	if len(distinct) > 1 {
		for s := 1; s <= n; s++ {
			bad = append(bad, fmt.Sprintf("shard %d computed plan %.12s", s, digest[s]))
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("the shards did not run one plan:\n  %s", strings.Join(bad, "\n  "))
	}
	return nil
}

// Verify refuses a plan in which a listed test is in no shard, in two, a
// shard holds something that was not listed, or a shard is empty.
func Verify(items []Item, shards [][]Item) error {
	want := map[string]int{}
	for _, it := range items {
		want[it.key()]++
	}
	got := map[string]int{}
	for s, sh := range shards {
		if len(sh) == 0 {
			return fmt.Errorf("shard %d of %d is empty: it would run nothing and report green", s+1, len(shards))
		}
		for _, it := range sh {
			got[it.key()]++
		}
	}
	var bad []string
	for k, w := range want {
		if got[k] != w {
			bad = append(bad, fmt.Sprintf("%s: listed %d, planned %d", strings.ReplaceAll(k, "\t", " "), w, got[k]))
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			bad = append(bad, fmt.Sprintf("%s: planned but never listed", strings.ReplaceAll(k, "\t", " ")))
		}
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		return fmt.Errorf("the plan is not a partition of the listing:\n  %s", strings.Join(bad, "\n  "))
	}
	return nil
}

// RunRegexp is the -run argument selecting exactly the named tests.
func RunRegexp(names []string) string {
	q := make([]string, len(names))
	for i, n := range names {
		q[i] = regexp.QuoteMeta(n)
	}
	return "^(?:" + strings.Join(q, "|") + ")$"
}

// Started returns the set of tests whose "=== RUN" line is in a -v output.
func Started(out []byte) map[string]bool {
	set := map[string]bool{}
	// Split, not a Scanner: a Scanner stops at a line over its buffer and the
	// tests after it would read as "never started".
	for _, line := range bytes.Split(out, []byte("\n")) {
		if name, ok := strings.CutPrefix(strings.TrimRight(string(line), "\r"), "=== RUN   "); ok && !strings.Contains(name, "/") {
			set[name] = true
		}
	}
	return set
}

// Matrix is the workflow matrix JSON and the shard count, for $GITHUB_OUTPUT.
func Matrix(n int) (string, error) {
	if n < 1 {
		return "", fmt.Errorf("shard count %d: need at least 1", n)
	}
	var b strings.Builder
	b.WriteString("matrix={\"shard\":[")
	for i := 1; i <= n; i++ {
		if i > 1 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(i))
	}
	fmt.Fprintf(&b, "]}\nshards=%d\n", n)
	return b.String(), nil
}

// Runner runs `go <args>`, writing its stdout to w.
type Runner func(args []string, w io.Writer) error

// Run lists the tests of pkgs, plans, verifies, and runs shard (1-based) with
// goflags, then checks that every assigned test started. It returns the Digest
// of the plan it computed ("" if it got no further than the plan).
//
// ⛔ The listing gets the SAME go flags as the run: a test under
// `//go:build race` (or any -tags) is in the run's build and not in a plain
// listing, so it would be assigned to no shard and reported by none.
func Run(run Runner, pkgs []string, shard, n int, goflags []string, costs map[string]float64, out io.Writer) (string, error) {
	if shard < 1 || shard > n {
		return "", fmt.Errorf("shard %d is outside 1..%d", shard, n)
	}
	var listing bytes.Buffer
	listArgs := append([]string{"test", "-list", "."}, goflags...)
	if err := run(append(listArgs, pkgs...), &listing); err != nil {
		return "", fmt.Errorf("go test -list failed: %w\n%s", err, listing.String())
	}
	items, err := ParseList(listing.Bytes())
	if err != nil {
		return "", err
	}
	plan, err := Plan(items, costs, n)
	if err != nil {
		return "", err
	}
	digest := Digest(plan)
	mine := plan[shard-1]
	fmt.Fprintf(out, "winshard: %d tests listed, shard %d of %d runs %d of them, plan %s\n", len(items), shard, n, len(mine), digest)
	byPkg := map[string][]string{}
	var order []string
	for _, it := range mine {
		if _, ok := byPkg[it.Pkg]; !ok {
			order = append(order, it.Pkg)
		}
		byPkg[it.Pkg] = append(byPkg[it.Pkg], it.Name)
	}
	var failed []string
	for _, pkg := range order {
		var buf bytes.Buffer
		// -v always: "=== RUN" lines are the witness that the shard ran what
		// it was given.
		args := append([]string{"test", "-v"}, goflags...)
		args = append(args, "-run", RunRegexp(byPkg[pkg]), pkg)
		err := run(args, io.MultiWriter(out, &buf))
		if err != nil {
			failed = append(failed, pkg+": "+err.Error())
		}
		started := Started(buf.Bytes())
		for _, name := range byPkg[pkg] {
			if !started[name] {
				failed = append(failed, fmt.Sprintf("%s: %s was assigned to this shard and never started", pkg, name))
			}
		}
	}
	if len(failed) > 0 {
		return digest, fmt.Errorf("shard %d of %d failed:\n  %s", shard, n, strings.Join(failed, "\n  "))
	}
	return digest, nil
}
