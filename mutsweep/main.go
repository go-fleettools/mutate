// Command mutsweep deletes every refusal in a package, one at a time, and
// says which ones nothing noticed.
//
// # WHY THIS EXISTS
//
// `mutate` proves that one test can fail. This asks the same question of a
// whole package: of every guard that refuses something, which ones can be
// deleted with the suite staying green? Over five runs on go-crdt it put 574
// guards through that and found thirteen that no test held — including a
// decoder that panics on a peer's bytes once its bound is gone.
//
// It was a Python script first. It is Go now because the workshop's tools are
// Go, and because three of its lessons are worth holding in types rather than
// in care:
//
//	a mutant that does not COMPILE is not a mutant. Counting it as killed
//	flatters the suite; counting it as survived slanders it. It is a third
//	verdict, and on a real package it is often HALF of everything tried —
//	242 of 574.
//
//	a mutant can HANG. Deleting the check that a retry policy is honourable
//	does not fail a suite, it makes the suite wait out an hour somebody
//	mistyped. That is a fourth verdict: the guard is load-bearing, and
//	nothing says so. Without a timeout the sweep itself dies there.
//
//	the file must come back. Every mutation is applied by `mutate`, which
//	restores on its own exit and on a signal, so a sweep interrupted
//	half-way leaves no deliberate defect behind.
//
// # WHAT IT DOES
//
//	mutsweep [-dir .] [-files a.go,b.go] [-timeout 5m] -- go test ./...
//	mutsweep [-dir .] [-files a.go,b.go] -tally
//
// It walks the syntax tree for an `if` whose body returns a refusal, deletes
// each one in turn through `mutate`, and prints a line per guard and a summary.
// It exits non-zero when anything survived or hung, because those are the two
// answers that need somebody to read them.
//
// `-tally` stops before any of that and prints the refusals PER FILE, which is
// how a campaign too big for one run gets planned in chunks -- and how the
// chunks get checked against the package afterwards. Adding the chunks up does
// not do that: collab's root was swept in three runs of 55, 61 and 32, and
// "148, that closes the root package" was published over a package holding
// 245.
//
// # FIVE VERDICTS
//
// caught, SURVIVED, not a mutant, HUNG -- and caught by PANIC: the suite went
// red, the output holds a runtime panic and no test printed an assertion line.
// That is luck, not a test: the next change that enlarges
// the table makes the mutant survive silently. It is counted apart from caught,
// listed under "what nothing holds", and makes the exit status non-zero. A
// `go test -json` command is read from its events; any other from its text, and
// the report says which.
//
// # UNREAD: A NON-ZERO EXIT IS NOT ALWAYS A FAILED TEST
//
// `go test` prints FAIL and exits 1 when a test fails (cmd/go, "Test
// packages", gives no number; 1 is what it does in practice). A remote
// runner such as `offload test` exits 71-77 when its host is unreachable,
// overloaded, out of slots, or spoke a bad protocol (the sysexits.h range,
// 64-78). Reading those as "the suite went red" counts a mutant nobody ran
// as CAUGHT and gives a false green. -unread-exit LIST (default 64-78) names
// the statuses that say nothing about the mutation; -caught-exit LIST
// (default 1) names the ones that mean a test failed. A signal, a command
// that never started and any other status are UNREAD too. An UNREAD mutant
// makes the sweep INCOMPLETE: exit status 5, no record filed, never a pass.
// A baseline with such a status is reported as infrastructure, not as a red
// suite. HUNG keeps its own meaning (the per-mutant timeout).
//
// # A TEST THAT STOPS A PANIC IS REFUSED
//
// A test that recovers a panic and reports it with t.Errorf turns a PANIC kill
// into an assertion kill, so "caught" would be printed for a mutant that died by
// luck. The sweep exits 2 before running anything, naming every file:line, and
// files no record, when it reads in the *_test.go files of the swept directory
// and of every package of the module that reaches it and that the command runs,
// in the production helper functions only the tests use, or in a helper package
// of the same module that the tests import and production does not: a call of
// the builtin recover(); testify's or gomega's panic assertions (Panics,
// NotPanics, Panic...); or a defer or t.Cleanup function that reaches Fatal,
// Skip, Goexit, os.Exit or testify's require, followed by name through the
// module. It does NOT see a helper outside the module or a function value passed
// as a parameter. The command is read by an allowlist of go test flags, GO*
// variables and local package patterns: -overlay, -modfile, -toolexec, -exec,
// -json and GOTRACEBACK are refused, and so is a file it cannot parse or a tree
// over its read bounds. The push gate runs the same scan on
// the commit it judges. A test that deliberately asserts a production panic
// waives its own line with `// mutsweep:recover-ok <reason>` on the line of the
// call; a waiver on a line with none is refused too. There is no switch. See
// recover.go for the exact rules and limits.
//
// # BOUNDARY MUTATIONS
//
//	mutsweep -mutate boundary -- go test ./...
//
// Deleting a refusal is the wrong mutation for a range guard, whose defects are
// off-by-one ones: `x < 512` written `x <= 512`. -mutate boundary moves each
// comparison in a refusal's condition, and in a for loop's, to the other side of
// its edge: < to <=, <= to <, > to >=, >= to >. Each is addressed as a deletion
// is, widened with preceding source until it occurs once.
//
// # THE SUITE IS MEASURED ONCE FIRST
//
// Before anything is deleted, the command runs unmutated. Two wrong answers
// come from not doing that, and the first is the worse:
//
//	a sweep over an ALREADY-RED suite reports every guard as caught. The
//	command fails whatever is deleted, so every mutant looks held and the
//	summary is the strongest false reassurance there is -- "0 survived".
//
//	a HUNG verdict is a statement about the time ALLOWED. The baseline is
//	printed, and a timeout under three times it is refused, because a mutant
//	that merely makes the suite slower would be called HUNG. That floor is not
//	sufficient and the report says so: on go-crdt/collab a 60s suite under a
//	5m timeout -- five times over -- still produced six HUNG, two of which
//	were caught in seconds by their own targeted test, while a legitimate
//	survivor in the same run took 4m22s. So the report also watches the
//	timeout against the slowest mutant that FINISHED, and names the -only
//	command to re-ask about the hung ones.
//
// # TRIAGE OF A SURVIVOR
//
// Each survivor is measured (triage.go): per-test heap allocations under the
// original and under the mutant. "NOT equivalent: allocs differ in <test>" means
// the guard has a cost a test can assert with testing.AllocsPerRun; "no
// difference measured" says only what was measured. No mutant is ever called
// equivalent, and removing the guard to quiet the gate is refused practice.
//
// # THE FILE THE BUILD LEAVES OUT
//
// There is one way a sweep can report a clean package it never compiled, and it
// is silent. A `js && wasm` file is not in a native build: the command does not
// compile it, so deleting a refusal there changes nothing the command can see,
// the suite passes, and the verdict is SURVIVED -- "nothing covers this" --
// when the truth is that nothing LOOKED.
//
// So this reads GOOS and GOARCH the way the go tool does and asks the same
// question of each file. Naming a file is a claim about it, so an excluded one
// named in -files or -only is an error; a directory sweep is not a claim about
// every file in it, so those are skipped and NAMED. On go-crdt/collab that is
// 286 refusals before and 245 after, with the 41 accounted for rather than
// invented as survivors.
//
// # ANSWERING THE REPORT
//
// A sweep is the slow half. The fast half is the one that happens over and over:
// a report names a handful of survivors, tests get written for them, and the
// question is whether those tests actually kill them — which is not the same
// question as whether they pass.
//
//	mutsweep -only list.go:143,list.go:483 -- go test -count 1 ./...
//
// -only takes the targets exactly as a report prints them and sweeps those and
// nothing else: one run of the command per target, rather than one per refusal
// in the package. A target that matches
// no refusal is an error naming the target: the two ways an -only list goes
// stale are the file moving on and the line being mistyped, and both otherwise
// end as a sweep of nothing that reads like a clean one.
//
// # ONLY WHAT A CHANGE TOUCHES
//
//	mutsweep -diff main -- go test ./...
//
// -diff <base-ref> keeps a refusal when any line of its span intersects a hunk
// of git diff -U0 <base>..HEAD, or its file is new. Every summary states its
// scope, "scope: diff <sha12>..<sha12>, N of M refusals in the swept files" or
// "scope: whole files". A diff with no refusal says "0 refusals in diff" and
// files no record: it is not a clean sweep of the files, and a diff-scoped
// record never satisfies -hook for refusals outside the diff. -diff conflicts
// with -only (exit 2).
package main

import (
	"fmt"
	"go/build"
	"io"
	"os"
	"sort"
	"strings"
)

// active marks a sweep in progress, in the environment the command inherits.
//
// A sweep runs a command of somebody's choosing, and if that command reaches
// this tool again the second sweep runs the command again, and so on. It is not
// hypothetical: a config built without a run directory once made the command
// run in THIS tool's own directory, where `go test ./...` is this tool's own
// suite -- 10,837 processes and a load average of 532 before it was noticed.
//
// A path check would be too narrow: the recursion is about the command, not
// about a directory. This refuses the second sweep whatever it was asked to do.
const active = "MUTSWEEP_ACTIVE"

// osExit is os.Exit behind a name, so a test can drive main() itself: main's own
// three exits were held by nothing, and a survivor there is a gate that can be
// deleted without a test going red.
var osExit = os.Exit

func main() {
	// The push gate first (hook.go). It runs no command and starts no sweep, so
	// the recursion guard below has nothing to protect there -- and a stray
	// MUTSWEEP_ACTIVE in a session's environment must not refuse every push with
	// a message about sweeps inside sweeps.
	if len(os.Args) == 2 && os.Args[1] == "-hook" {
		osExit(hookMain(os.Stdin, os.Stdout, os.Stderr))
		return
	}
	if os.Getenv(active) != "" {
		fmt.Fprintln(os.Stderr, "mutsweep: refusing to run inside another sweep — "+
			"the command a sweep runs must not reach this tool, or each mutant starts a sweep of its own")
		osExit(2)
		return
	}
	osExit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(argv []string, stdout, stderr io.Writer) int {
	cfg, cmd, code := parse(argv, stderr)
	if code != 0 {
		return code
	}
	guards, excluded, generated, err := collectGen(cfg)
	if err != nil {
		fmt.Fprintln(stderr, "mutsweep:", err)
		return 2
	}
	for _, g := range generated {
		fmt.Fprintf(stderr, "mutsweep: skipped (generated): %s\n", g)
	}
	if len(excluded) > 0 {
		// Said rather than skipped quietly. A file the build leaves out is the
		// one case where a sweep can report a clean package it never compiled,
		// and the only defence is a report that names what it did not read.
		fmt.Fprintf(stderr, "mutsweep: not swept, the %s/%s build excludes them: %s\n",
			build.Default.GOOS, build.Default.GOARCH, strings.Join(excluded, ", "))
	}
	if len(guards) == 0 {
		// A sweep that found nothing to do is not a clean sweep. A changed
		// predicate, a wrong directory or a build tag that excludes everything
		// all arrive here, and all of them read as success if this returns 0.
		fmt.Fprintln(stderr, "mutsweep: no refusal found to delete — the walk is wrong, not the package")
		return 2
	}
	whole := guards
	if cfg.scope != nil {
		if guards, err = applyDiff(cfg, guards); err != nil {
			fmt.Fprintln(stderr, "mutsweep:", err)
			return 2
		}
	}
	if cfg.tally && cfg.scope != nil {
		tallyDiff(whole, guards, cfg, stdout)
		return 0
	}
	if len(guards) == 0 {
		noneInDiff(cfg, stdout)
		return 0
	}
	if cfg.tally {
		// The scope closes the tally. It is deferred, not a statement of the
		// refusal below, so that refusal keeps the body the gate knows it by.
		defer fmt.Fprintln(stdout, cfg.scope.line(cfg.noun()))
	}
	if cfg.tally {
		code := tally(guards, cfg.dir, cfg.noun(), stdout)
		if !cfg.allSites() {
			// What this walk leaves out, so a claim of covering every guard can
			// be checked against it (#21).
			all := cfg
			all.sites = sitesAll
			more, _, _ := collect(all) // the walk just succeeded on the same files
			if s := skipped(more); s != "" {
				fmt.Fprintln(stdout, s)
			}
		}
		return code
	}
	why, inScope := readCommand(cmd, cfg.runIn)
	if why == "" {
		why = runInRefusal(guards, cfg.runIn)
	}
	if why != "" {
		fmt.Fprintln(stderr, "mutsweep:", why)
		return 2
	}
	if err := newScanner(diskSource).refuse(guards, inScope); err != nil {
		fmt.Fprintln(stderr, "mutsweep:", err)
		return 2
	}
	return sweep(cfg, guards, cmd, stdout, stderr)
}

// skipped counts, by kind, the sites only -sites all visits.
func skipped(all []guard) string {
	count := map[string]int{}
	for _, g := range all {
		if g.kind != "" {
			count[g.kind]++
		}
	}
	var kinds []string
	for k := range count {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	parts := make([]string, 0, len(kinds))
	for _, k := range kinds {
		parts = append(parts, fmt.Sprintf("%d [%s]", count[k], k))
	}
	if len(parts) == 0 {
		return ""
	}
	return "not swept (add -sites all): " + strings.Join(parts, ", ")
}

// tally prints how many refusals each file holds, and stops.
//
// ⛔ IT EXISTS BECAUSE A CAMPAIGN RUN IN CHUNKS WAS AUDITED BY ADDING THE
// CHUNKS UP. go-crdt/collab's root package was swept in three runs of 55, 61
// and 32 refusals, and "148 refusals, that closes the root package" was
// published -- while the package holds 245. Ninety-seven refusals in eight
// files had been in no chunk at all, and the arithmetic could not say so
// because it never asked the package.
//
// `mutsweep -dir . -- true` already prints the TOTAL before running anything,
// which is what caught it. The total is not enough to plan with: it says how
// many and never WHICH, so a chunk list could only be checked against a grep
// of the sweep's own output -- which is why the gap survived a check that had
// already been written down as the remedy for exactly this.
func tally(guards []guard, dir, noun string, stdout io.Writer) int {
	perFile := map[string]int{}
	for _, g := range guards {
		perFile[g.file]++
	}
	names := make([]string, 0, len(perFile))
	for f := range perFile {
		names = append(names, f)
	}
	// Most refusals first, because that is the order a campaign gets planned
	// in; the name as tie-break, so two runs print the same thing.
	sort.Slice(names, func(i, j int) bool {
		if perFile[names[i]] != perFile[names[j]] {
			return perFile[names[i]] > perFile[names[j]]
		}
		return names[i] < names[j]
	})
	fmt.Fprintf(stdout, "%d %s in %d file(s) of %s\n", len(guards), noun, len(names), dir)
	for _, f := range names {
		fmt.Fprintf(stdout, "  %5d  %s\n", perFile[f], f)
	}
	return 0
}
