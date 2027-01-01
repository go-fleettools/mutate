package main

// # THE REFUSALS A REPOSITORY'S SWEEPS HAVE ASKED ABOUT
//
// THE INVARIANT. It is the whole of what a ledger entry means; nothing below adds
// a case to it.
//
//  1. A guard IS its content (its normalised condition and the tokens of its body,
//     ref.id) IN ITS FUNCTION: the file and the function that hold it (state). Line,
//     branch name and the commit an entry was filed at are never part of it. A copy
//     of the content in another function, or in a file the build leaves out, is
//     another guard or none: it never stands for this one.
//  2. base is the merge base with the remote's default branch; the push is the
//     commits of base..HEAD and, before its last commit exists, the working tree.
//  3. An entry COUNTS only while a tree the push held has, in one function, more
//     copies of its content than base has there. The trees are those of the commits
//     of base..HEAD, and of the commits THIS BRANCH was at, by its reflog, that an
//     amend, a reset or a rebase took out of the push (droppedCommits), each, of
//     either kind, read over what it started from: a copy the default branch held
//     in that function at that start, or since, is not the branch's (upstream). A
//     commit upstream reaches is never one of them. Which commit an entry was
//     swept at, and which refs reach a commit, are never asked. Anything else (a
//     draft never committed, another branch's guard) removes nothing.
//  4. A content that counts is GONE from its function when the head holds fewer
//     copies there, on the platforms that built it, than the push held at its most.
//     It is answered only by a guard the head gained since then, with the same
//     condition and a body that does what the lost one did, that a sweep of the
//     head's own bytes holds (asked, nothing survived); or, for an edit of a base
//     guard's BODY taken back (the condition unchanged), by that base guard in that
//     function. A head guard with another condition answers neither way: an edit of
//     a base guard's CONDITION taken back is answered only by the draft's verdict,
//     below. Otherwise it is "refusal removed". One copy the head gained answers
//     one copy of a tree: two copies one tree held together take two, and two that
//     no tree held together may be answered by the same one, when every tree, taken
//     alone, finds a copy for each it lost.
//     A DRAFT copy (counted beyond what base has) is also answered by its own
//     verdict: every sweep that asked it, of the very tokens of the tree that held
//     it (a sum, comments counted, white space not), last found it CAUGHT, in each
//     branch and by every branch, copy by copy (a line of those tokens), and either
//     its function is gone from the head, or the head's function, or the one follow
//     ties to it, is swept whole with nothing surviving and holds a plainly caught
//     guard that replaces it (draftverdict.go). A survivor, a hang, no verdict (a
//     ledger older than verdicts) or other bytes leave it removed: a guard the
//     sweep could not kill is no refusal, and replacing it is the hole the ledger
//     exists to close.
//  5. What cannot be read (ledger, range, tree), and what would take more than
//     maxWork git processes to read, is UNREAD, and UNREAD is refused.
//
// # WHY
//
// The deleted-refusal check (removed.go) compares a push with its BASE. A guard
// written on the branch is in no base: an agent wrote `with == nil` in a new file,
// the sweep said SURVIVED, and the guard was deleted before the push (the 12th
// recurrence of the standing rule, 2026-12-01). So a sweep that files its records
// also files, in a ledger under the user config directory (never inside the
// repository, keyed by the git COMMON directory so every worktree finds it), the
// condition and body of each refusal it asked about.
//
// Five rounds of review then showed that every rule about WHO an entry belongs to
// (the branch's name, the commit it was seen at, its function, the shape of its new
// body) has a neighbour that slips past it: `branch -m`, `checkout -b`, a detached
// HEAD, `return e` for `return nil`. And each such rule also refused pushes that
// removed nothing: a draft never committed, a body a later commit extended. The
// invariant asks one question of the push's own trees, and no other.
//
// The copies are counted per function, over the Go files the push names
// (touchedFiles) and those a dropped commit holds otherwise than the head. The
// second review of #57 showed why a dropped commit is found by the branch's
// REFLOG and not by what reaches it: "no ref reaches it" let `git branch bak`, a
// tag or a stash hide an amend, and refused a new branch for the commits of a
// deleted one. The first showed why not over the push as a whole: a copy
// pasted into a dead function, or into a file under `//go:build ignore`, kept the
// count while the guard was gone. A function that MOVES (another name, another
// file) keeps its guards under its first name when it arrives whole, on at least
// the platforms that built it (follow). A generated file, a file that does not
// parse and a file no platform builds hold no copy (builtOn).
//
// THE COST. One `git ls-tree` per commit of the push and lsChunk files, one `git
// cat-file` per distinct blob; the reflogs, and three reads of refs. The DROPPED commits are read in bulk,
// whatever their number, because every rebase of a branch drops all its commits
// once more (the third review of #57: 24 commits rebased ten times were UNREAD):
// a `rev-list` and a `log` per hundred of them, and ONE `cat-file --batch-check`
// for all their files (drops). Which of them a remote-tracking tip holds is one
// `rev-list --stdin` per tip (has). Only a commit that holds a swept guard the
// head and the base both lack costs more: a `merge-base` per set of commits its
// line started from (none for a commit of the push that reaches the base), and
// the upstream commits that touched that file
// since (upstream). It is bounded by maxWork processes and maxLook lookups, far
// under the hook's timeout; a push over a bound is UNREAD. The ledger is never
// pruned: an old entry costs a map key and no git process.
//
// ⚠ LIMITS, stated because a gate that overstates itself is the next lie:
//
//   - a guard swept and deleted WITHOUT ever being committed is not seen (3).
//   - a commit amended or reset away is read only while git has it and one of
//     THREE reflogs names it: HEAD's, back to its last checkout from another
//     commit; the checked-out branch's; and that of each local branch standing on
//     a commit of the push (the same work under another name). Nothing else is
//     read. So it is no longer seen once `git reflog expire` or `git gc` ran
//     (ninety and thirty days by default), once the branch that was at it is
//     deleted or stands outside the push, or when reflogs were switched off
//     (core.logAllRefUpdates) while it was made. A HEAD with no reflog at all is
//     UNREAD. This is a guard against a mistake and a shortcut, not against
//     someone who arranges the refs of a clone.
//     ⚠ "Stands outside the push" is reached by everyday work, with nothing
//     deleted (the fourth review of #57): work carried on under a SECOND branch
//     or in a second working tree (`git worktree add -b`), and amended or rebased
//     there once more, leaves the first branch behind, and its reflog is then no
//     longer read. The set of branches is not closed over the reflogs read.
//   - what the remote's default branch reaches is upstream's (defaultTip): a branch
//     rebased onto it or reset to it, and then put back, held nothing of its own
//     there.
//   - the reflog is read back to the checkout that brought HEAD here from another
//     commit: a commit made on a detached HEAD, left for another commit, and then
//     taken up by a new branch (`reset --hard`, `cherry-pick`) or checked out
//     again as it is, is not followed: a detached HEAD has no reflog but HEAD's.
//   - a function the push renames or moves is followed into the dropped commits by
//     the moves the commits of the PUSH show (follow): one renamed only in a
//     commit since dropped, and named back, is a removal under the dropped name.
//   - a branch made by `checkout -b` AT a commit holds what that commit holds: the
//     guards its first branch swept there are its own.
//   - a branch reset to another branch's commit and back was at that commit: its
//     swept guards count, and are answered by a Refusal-Removed trailer.
//   - the reflog of EVERY local branch standing on a commit of the push is read
//     WHOLE, not only since it joined this work: a stacked branch, or a scratch
//     branch reset onto a commit of the push, brings its own old commits in as
//     dropped commits of this push. Meant that way, since the opposite reading
//     lets a removal through (the third review of #57), and it costs two things:
//     a swept guard that only that other branch dropped is refused here, and
//     answered by a Refusal-Removed trailer; and such a branch whose reflog holds
//     over maxReflog entries makes the push UNREAD, which no trailer lifts, until
//     that branch is moved off the push or its reflog expires. Not bounded here,
//     and not measured (the fourth review of #57 inferred it): a follow-up.
//   - a branch whose dropped commits, times the files they changed, take over
//     maxLook lookups is UNREAD until its reflog expires: two thousand dropped
//     commits of a hundred files. A file whose name holds a line break cannot be
//     looked up in a dropped commit: UNREAD as well.
//   - a dropped commit is read over the files the dropped commits CHANGED: a file
//     none of them touched is as the upstream commit they started from left it.
//   - a copy a commit holds, dropped or of the push, and that UPSTREAM held in the
//     same function at the commit it started from or since, is upstream's: a branch
//     squash-merged, then reset to a main that deleted the guard, removed nothing,
//     nor did one whose commit predates main moving it. A branch that re-adds such
//     a guard in a commit started from the base of today holds it again.
//   - a build constraint is evaluated for every GOOS/GOARCH pair, with and without
//     cgo, under the gc toolchain, every go1.N set and NO custom tag: a file behind
//     a custom tag holds no copy, a guard moved there is a removal, and a guard
//     swept there (which takes a -tags of the sweep's own command) is not followed.
//   - a function that moves AND has a guard edited in the same commit is not
//     followed: its old guards are removals, answered as any other (4).
//   - a guard added and deleted inside one push is a removal as soon as ANY sweep
//     of this repository asked about that content.
//   - a deleted guard is answered by any gained guard that shares its condition or
//     its body and that the sweep holds (4): which one "replaced" it is not known.
//   - a guard whose condition AND body both changed is another guard: the old one
//     is a removal, answered by a Refusal-Removed trailer.
//   - a push of more than maxRange commits is UNREAD while the ledger holds entries.
//   - two sessions sweeping the same repository at the same instant can lose one's
//     entries (read, add, rename).
//   - a ledger that cannot be READ is not a pass: it is a refusal of its own. A
//     marker in the git common directory holds the hash of the ledger written, so a
//     ledger that was deleted or altered is UNREAD. Deleting the MARKER too (or the
//     git directory) switches that off: this is a guard against a mistake and
//     against a shortcut, not against someone who edits the repository's internals.

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/build/constraint"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// ledgerEntry is one refusal a sweep asked about. Cond and Body are what it is;
// the rest is where and when it was seen, kept for a reader and never compared.
type ledgerEntry struct {
	File   string `json:"file"` // repo-relative, slash-separated
	Fn     string `json:"fn"`
	Cond   string `json:"cond"`
	Body   string `json:"body"`
	Commit string `json:"commit"` // HEAD when it was swept
	Base   string `json:"base"`   // the merge base then
	// What the sweep found for this copy (verdict), at which line, in a file of which
	// token sum (sum): read only by draftJudged, and absent from a ledger an older
	// mutsweep wrote, whose copies are then unjudged.
	Verdict string `json:"verdict,omitempty"`
	Line    int    `json:"line,omitempty"`
	Sum     string `json:"sum,omitempty"`
	// Nth is which copy of (cond, body) in Fn it is, from 1 (draftCopy).
	Nth int `json:"nth,omitempty"`
}

// ledger is what the sweeps of one repository have asked about. The branch a sweep
// ran on names its entries for a reader; the gate reads them all alike.
type ledger struct {
	Repo     string                   `json:"repo"` // the git common directory
	Branches map[string][]ledgerEntry `json:"branches"`
}

// branchOf is the checked-out branch of root, or "" on a detached HEAD.
func branchOf(root string) string {
	out, err := gitOut(root, "symbolic-ref", "--short", "-q", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// commonDir is the absolute git common directory of root: the same for every
// worktree of a repository.
func commonDir(root string) (string, error) {
	out, err := gitOut(root, "rev-parse", "--git-common-dir")
	if err != nil {
		return "", err
	}
	d := strings.TrimSpace(string(out))
	if !filepath.IsAbs(d) {
		d = filepath.Join(root, d)
	}
	return filepath.Clean(d), nil
}

// ledgerAt is where the ledger of the repository with this common directory lives.
func ledgerAt(common string) (dir, name string, err error) {
	d, err := recordDir()
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256([]byte(common))
	return filepath.Join(d, "branches"), hex.EncodeToString(sum[:]) + ".json", nil
}

// markerAt is the file in the git common directory that holds the hash of the
// ledger last written.
func markerAt(common string) string { return filepath.Join(common, "mutsweep-ledger") }

func hashOf(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// ledgerFile is where the ledger of the repository at root lives. The branch is
// not part of it.
func ledgerFile(root, _ string) (dir, name string, err error) {
	common, err := commonDir(root)
	if err != nil {
		return "", "", err
	}
	return ledgerAt(common)
}

// readLedger reads the ledger of the repository at root. None yet is no entries,
// not an error.
func readLedger(root string) (ledger, error) {
	common, err := commonDir(root)
	if err != nil {
		return ledger{}, err
	}
	dir, name, err := ledgerAt(common)
	if err != nil {
		return ledger{Repo: common}, err
	}
	return readLedgerAt(dir, name, common)
}

// maxLedgerBytes bounds the ledger file the gate reads: a larger one is an error
// that refuses the push, it is never read whole.
var maxLedgerBytes int64 = 64 << 20

// readBounded is os.ReadFile that refuses a file over max bytes.
func readBounded(p string, max int64) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, fmt.Errorf("%s is over %d bytes", p, max)
	}
	return b, nil
}

// readLedgerAt is readLedger for a ledger whose file is already named.
func readLedgerAt(dir, name, common string) (ledger, error) {
	l := ledger{Repo: common}
	b, err := readBounded(filepath.Join(dir, name), maxLedgerBytes)
	marked, merr := os.ReadFile(markerAt(common))
	if merr != nil && !errors.Is(merr, fs.ErrNotExist) {
		return l, merr
	}
	if errors.Is(err, fs.ErrNotExist) {
		// ⛔ Some platforms (Windows) say "not found" for a path under a FILE: only a
		// directory that is, or could be made, is a ledger not yet written.
		if !underADirectory(dir) {
			return l, fmt.Errorf("branch ledger %s: %s is under something that is not a directory", name, dir)
		}
		if merr == nil {
			// ⛔ A ledger was written for this repository and is gone.
			return l, fmt.Errorf("branch ledger %s is missing, yet %s says one was written: "+
				"it was deleted (remove the marker to start again)", name, markerAt(common))
		}
		return l, nil
	}
	if err != nil {
		return l, err
	}
	if merr == nil && string(marked) != hashOf(b) {
		return l, fmt.Errorf("branch ledger %s is not what was written (%s): it was altered", name, markerAt(common))
	}
	var got ledger
	if err := json.Unmarshal(b, &got); err != nil {
		return l, fmt.Errorf("branch ledger %s: %w", name, err)
	}
	// ⛔ Like a record, a ledger names what it was written for.
	if got.Repo != common {
		return l, fmt.Errorf("branch ledger %s holds %s", name, got.Repo)
	}
	return got, nil
}

// statPath is os.Stat, replaceable by a test.
var statPath = os.Stat

// underADirectory says whether the nearest existing ancestor of dir (dir itself
// included) is a directory.
func underADirectory(dir string) bool {
	for {
		if st, err := statPath(dir); err == nil {
			return st.IsDir()
		}
		up := filepath.Dir(dir)
		if up == dir {
			return false
		}
		dir = up
	}
}

// addToLedger files the refusals a sweep asked about, under the name of the branch
// it ran on.
func addToLedger(root, branch string, add []ledgerEntry) error {
	common, err := commonDir(root)
	if err != nil {
		return err
	}
	dir, name, err := ledgerAt(common)
	if err != nil {
		return err
	}
	l, err := readLedgerAt(dir, name, common)
	if err != nil {
		return err
	}
	if l.Branches == nil {
		l.Branches = map[string][]ledgerEntry{}
	}
	for _, e := range add {
		// The order is what was said last: an entry said again moves to the end.
		l.Branches[branch] = append(slices.DeleteFunc(l.Branches[branch], func(old ledgerEntry) bool { return old == e }), e)
	}
	b, _ := json.MarshalIndent(l, "", "  ") // strings and slices of them always marshal
	if err := writeAtomic(dir, name, b); err != nil {
		return err
	}
	return os.WriteFile(markerAt(common), []byte(hashOf(b)), 0o644)
}

// noteBranch files what a sweep of the file at p asked about, in the ledger of p's
// repository: every refusal asked, whatever is checked out. Where there is no
// origin to take a base from, the gate judges no push either, so there is nothing
// to file, and that is no error.
func noteBranch(p string, src []byte, swept []result) error {
	dir := filepath.Dir(p)
	root, base, err := baseOf(dir)
	if err != nil {
		return nil
	}
	where, err := gitOut(dir, "rev-parse", "--show-prefix", "HEAD")
	if err != nil {
		return err
	}
	prefix, commit, _ := strings.Cut(strings.TrimSuffix(string(where), "\n"), "\n")
	file := path.Join(prefix, filepath.Base(p))
	fns, err := funcsOf(".", filepath.Base(p), src)
	if err != nil {
		return err
	}
	asked := map[int]verdict{}
	for _, r := range swept {
		// Verdicts are told apart by line only: of those on one line, one that is not
		// caught stands for all.
		if old, ok := asked[r.line]; !ok || old == caught {
			asked[r.line] = r.verdict
		}
	}
	sum := sourceSum(file, src)
	// Judged HERE too, where the swept bytes are at hand: the commit the gate
	// reads may differ from them by white space.
	if distrusted(src) {
		for line, v := range asked {
			if v == caught {
				asked[line] = unread
			}
		}
	}
	var add []ledgerEntry
	for _, key := range slices.Sorted(maps.Keys(fns)) {
		nth := map[string]int{}
		for _, r := range fns[key].refs {
			nth[r.id()]++
			if v, ok := asked[r.line]; ok {
				add = append(add, ledgerEntry{file, key, r.cond, r.body, commit, base, string(v), r.line, sum, nth[r.id()]})
			}
		}
	}
	return addToLedger(root, branchOf(root), add)
}

// distrusted says whether the record of exactly these bytes calls a failed test
// a status a runner uses for something else, or cannot be read: a "caught" of
// them is then no verdict. Bytes with no record are not distrusted here.
func distrusted(src []byte) bool {
	rec, found, err := lookupRecord(contentKey(src))
	return err != nil || found && (rec.Version > recordVersion || len(rec.suspectCaught()) > 0)
}

// capped is a writer that refuses what exceeds its limit, and stops git then.
type capped struct {
	buf    bytes.Buffer
	left   int
	cancel func()
	over   bool
}

func (c *capped) Write(p []byte) (int, error) {
	if len(p) > c.left {
		c.over = true
		c.cancel()
		return 0, errors.New("output over its bound")
	}
	c.left -= len(p)
	return c.buf.Write(p)
}

// maxRange bounds the commits of a push the ledger is read against: one tree
// listing each. A longer push is UNREAD, never read in part.
var maxRange = 2000

// lsChunk is how many paths one `git ls-tree` is asked about.
const lsChunk = 100

// place is where one tree holds a guard, and what a sweep record needs to find it:
// the key of its file's bytes and how many refusals that file holds.
type place struct {
	file, fn string
	line     int
	key      string
	total    int
	on       []bool // the platforms that build its file (builtOn)
	in       string // the statements it sits in (ref.in): tells copies of one guard apart
	clause   string // "", "case" or "default": what the refusal is (ref.clause)
	shape    string // the function's text from its parameters on (fnRefusals.shape): tells a function moved intact
	sig      string // its parameters and results alone (fnRefusals.sig): tells a function renamed from a helper that took its guards
	ref      ref    // the guard itself: its body's shape is what sameBody compares (#119)
	tags     string // the constraints of its file when a build may be given a tag of theirs (buildTags)
}

// freshOf is the copies of a guard a function holds in head that it did not hold
// in was: per way of sitting in the function (place.in), the copies beyond those
// was had, the later ones; where the nesting changed too, the last of what is left.
// There are exactly as many as head holds beyond was, or none.
func freshOf(head, was []place) []place {
	gained := len(head) - len(was)
	if gained <= 0 {
		return nil
	}
	left := map[string]int{}
	for _, p := range was {
		left[p.in]++
	}
	old := make([]bool, len(head))
	for i, p := range head { // the first copies of each nesting are the old ones
		if left[p.in] > 0 {
			left[p.in]--
			old[i] = true
		}
	}
	var out []place
	for i, p := range head {
		if !old[i] {
			out = append(out, p)
		}
	}
	return out[max(0, len(out)-gained):]
}

// state is the guards the files of a push hold in one tree: the function (its
// file, NUL, its receiver and name) -> content (ref.id) -> where. The length under
// an id is the number of copies that function holds (invariant 3 and 4). A
// function that holds no guard is there with nothing under it: that it EXISTS is
// what tells a function that lost its guards from one that moved (follow).
type state map[string]map[string][]place

func (s state) add(more state) {
	for fn, ids := range more {
		if s[fn] == nil {
			s[fn] = map[string][]place{}
		}
		for id, at := range ids {
			s[fn][id] = append(s[fn][id], at...)
		}
	}
}

// same says whether two functions hold the same copies of the same contents.
func same(a, b map[string][]place) bool {
	return len(a) == len(b) && !slices.ContainsFunc(slices.Collect(maps.Keys(a)), func(id string) bool {
		return len(a[id]) != len(b[id])
	})
}

// The platforms a build constraint is tried against: a file no pair of them
// compiles (`//go:build ignore`, `linux && windows`, a tag of its own) is in no
// build this gate can vouch for.
var (
	buildOS   = []string{"linux", "darwin", "windows", "freebsd", "openbsd", "netbsd", "dragonfly", "solaris", "illumos", "aix", "plan9", "android", "ios", "js", "wasip1"}
	buildArch = []string{"amd64", "arm64", "386", "arm", "riscv64", "ppc64", "ppc64le", "s390x", "mips", "mipsle", "mips64", "mips64le", "loong64", "wasm"}
	unixOS    = []string{"linux", "darwin", "freebsd", "openbsd", "netbsd", "dragonfly", "solaris", "illumos", "aix", "android", "ios"}
	impliedOS = map[string]string{"android": "linux", "ios": "darwin", "illumos": "solaris"}
	// What else the go command takes for a system or an architecture in a file's name
	// (internal/syslist), though it builds for none of them.
	otherOS   = []string{"hurd", "nacl", "zos"}
	otherArch = []string{"amd64p32", "armbe", "arm64be", "mips64p32", "mips64p32le", "ppc", "riscv", "s390", "sparc", "sparc64"}
)

// builtOn says which platforms (buildOS x buildArch x cgo or not, in that order)
// compile the file f with these bytes, or nil when none does: its name hides it
// from the go command (`_x.go`, `.x.go`), or its name's suffix (`_plan9`,
// `_linux_arm64`) and the constraints of its text (constraintsOf) hold nowhere.
// A custom tag is never set. A constraint that does not parse excludes nothing.
func builtOn(f string, src []byte) []bool {
	base := path.Base(f)
	if strings.HasPrefix(base, "_") || strings.HasPrefix(base, ".") {
		return nil
	}
	exprs, _ := constraintsOf(src)
	exprs = append(nameConstraints(f), exprs...)
	var on []bool
	some := false
	for _, goos := range buildOS {
		for _, arch := range buildArch {
			for _, cgo := range []bool{false, true} {
				tag := func(t string) bool {
					return t == goos || t == arch || t == impliedOS[goos] || t == "gc" || strings.HasPrefix(t, "go1.") ||
						(t == "cgo" && cgo) || (t == "unix" && slices.Contains(unixOS, goos))
				}
				ok := !slices.ContainsFunc(exprs, func(x constraint.Expr) bool { return !x.Eval(tag) })
				on = append(on, ok)
				some = some || ok
			}
		}
	}
	if !some {
		return nil
	}
	return on
}

// nameConstraints is the build constraints in the name of the file f, as the go command
// reads them (go/build): x_GOOS, x_GOARCH and x_GOOS_GOARCH, up to the first dot and
// without a last `_test`. What stands before the first underscore is never one.
func nameConstraints(f string) (exprs []constraint.Expr) {
	name, _, _ := strings.Cut(path.Base(f), ".")
	parts := strings.Split(name, "_")[1:]
	if n := len(parts); n > 0 && parts[n-1] == "test" {
		parts = parts[:n-1]
	}
	for _, known := range [][]string{slices.Concat(buildArch, otherArch), slices.Concat(buildOS, otherOS)} {
		if n := len(parts); n > 0 && slices.Contains(known, parts[n-1]) {
			exprs = append(exprs, &constraint.TagExpr{Tag: parts[n-1]})
			parts = parts[:n-1]
		}
	}
	return exprs
}

// covers says whether a file built on the platforms a is built wherever one built
// on need is. A nil a is built nowhere.
func covers(a, need []bool) bool {
	for i, n := range need {
		if n && (a == nil || !a[i]) {
			return false
		}
	}
	return true
}

// guardsOf is the state of one file's bytes. A generated file, one no platform
// builds and one that does not parse hold nothing: no sweep reads them, and a copy
// of a guard in them refuses nothing.
func guardsOf(f string, src []byte) state {
	out := state{}
	on := builtOn(f, src)
	if isGenerated(src) || on == nil {
		return out
	}
	fns, _ := funcsOf(path.Dir(f), path.Base(f), src)         // no function when the bytes do not parse
	all, _ := guardsInUntyped(path.Dir(f), path.Base(f), src) // the bytes funcsOf just parsed
	key, tags := contentKey(src), buildTags(f, src)
	for _, fn := range slices.Sorted(maps.Keys(fns)) {
		ids := map[string][]place{}
		for _, r := range fns[fn].refs {
			ids[r.id()] = append(ids[r.id()], place{f, fn, r.line, key, len(all), on, r.in, r.clause, fns[fn].shape, fns[fn].sig, r, tags})
		}
		out[f+"\x00"+fn] = ids
	}
	return out
}

// maxWork bounds the git processes one read of the ledger starts (one `ls-tree`
// per commit and lsChunk files, one `cat-file` per distinct blob): about ten
// milliseconds each, under a hook that is killed, and so ALLOWS, at thirty
// seconds. A read that would take more is UNREAD, never done in part.
var maxWork = 1000

// maxLook bounds the files looked up in the dropped commits of one read, all by
// one process: a few microseconds each.
var maxLook = 200000

// trees reads the states of the files of one push, parsing each blob once.
type trees struct {
	root    string
	files   []string
	parsed  map[string]state      // blob id, NUL, path
	work    int                   // the git processes started
	tip     string                // the commit of the remote's default branch
	parents map[string][]string   // of each commit the head, the base and tip do not reach
	kept    map[string][]string   // of each commit of base..HEAD
	loose   []string              // the dropped commits (droppedCommits)
	from    map[string]string     // commit, or the edges of a kept one -> its start
	ups     map[string][]state    // start, NUL, file -> what upstream held there since
	ahead   map[string]bool       // start -> upstream's base is ahead of it (cached)
	tips    []*remoteTip          // this branch's own remote-tracking tips (see remoteTips)
	tipsOK  bool                  // tips was read
	owns    map[string]state      // dropped commit -> its tree (pushedGone reads each once)
	decls   map[string]builtDecls // blob id, NUL, path (blobDecls)
}

// remoteTip is a commit a remote-tracking ref of the branch under push pointed at
// (now or earlier, per its reflog): which dropped commits it holds (asked one at a
// time, never listed), and, once read, its tree over the push's files.
type remoteTip struct {
	sha      string
	holds    map[string]bool // dropped commit -> the tip holds it (the answers so far)
	loaded   bool            // st, unlike and noExcuse were read
	st       state
	unlike   map[string]bool // the files that differ between the tip and the default branch
	noExcuse bool            // the tip changed a file the push does not name
}

// maxTips bounds the commits one remote-tracking ref is read at: its newest
// maxTips distinct entries the reflog says git wrote. An older one is not read, and
// excuses nothing (fail-closed).
var maxTips = 16

// gitFed is gitOut for a git that reads what it is asked on its standard input:
// one process for any number of questions. A variable, as gitOut is.
var gitFed = func(dir, in string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := gitCmd(ctx, dir, args...)
	cmd.Stdin = strings.NewReader(in)
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	out := &capped{left: maxGitOut, cancel: cancel}
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git %s: %v (over %d bytes of output: %t): %s", strings.Join(args, " "), err, maxGitOut, out.over, strings.TrimSpace(errBuf.String()))
	}
	return out.buf.Bytes(), nil
}

// drops is the states of the trees of the dropped commits revs, all looked up by
// ONE git process: its cost in processes does not grow with the rebases a branch
// went through. Each commit is asked for its tree first, so that a commit git
// cannot read is an error and never a commit that holds nothing.
func (t *trees) drops(revs []string) ([]state, error) {
	if len(revs) == 0 {
		return nil, nil
	}
	if len(revs)*len(t.files) > maxLook {
		return nil, fmt.Errorf("its %d dropped commits and their %d files take over %d lookups", len(revs), len(t.files), maxLook)
	}
	var ask strings.Builder
	for _, rev := range revs {
		ask.WriteString(rev + "^{tree}\n")
		for _, f := range t.files {
			if strings.Contains(f, "\n") {
				return nil, fmt.Errorf("%q has a line break in its name and cannot be looked up in a dropped commit", f)
			}
			ask.WriteString(rev + ":" + f + "\n")
		}
	}
	if t.work++; t.work > maxWork {
		return nil, fmt.Errorf("its commits and files take over %d git reads", maxWork)
	}
	out, err := gitFed(t.root, ask.String(), "cat-file", "--batch-check=%(objecttype) %(objectname)")
	if err != nil {
		return nil, err
	}
	per := len(t.files) + 1
	got := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(got) != len(revs)*per {
		return nil, fmt.Errorf("git answered %d of the %d lookups in the dropped commits", len(got), len(revs)*per)
	}
	sts := make([]state, 0, len(revs))
	for i, rev := range revs {
		row := got[i*per : (i+1)*per]
		if !strings.HasPrefix(row[0], "tree ") {
			return nil, fmt.Errorf("the dropped commit %s has no tree git can read: %s", rev, row[0])
		}
		st := state{}
		for j, f := range t.files {
			kind, id, _ := strings.Cut(row[j+1], " ")
			if kind != "blob" {
				// Not in that commit, or a directory or a submodule of that name.
				if row[j+1] != rev+":"+f+" missing" && kind != "tree" && kind != "commit" {
					return nil, fmt.Errorf("git answered %q for %s in the dropped commit %s", row[j+1], f, rev)
				}
				continue
			}
			k := id + "\x00" + f
			if _, done := t.parsed[k]; !done {
				src, err := t.git("cat-file", "blob", id)
				if err != nil {
					return nil, err
				}
				t.parsed[k] = guardsOf(f, src)
			}
			st.add(t.parsed[k])
		}
		sts = append(sts, st)
	}
	return sts, nil
}

// start is the commit of the base's history that the commit rev, dropped or of
// base..HEAD, started from: its merge base with upstream's tip, or "" when they
// share no commit (or git cannot say: everything the commit holds then counts).
// It is asked once per set of commits a line leaves what is walked at (the
// dropped commits, or base..HEAD): every commit a rebase picked leaves upstream
// at the same commit, which is all it has in common with the base. A commit of
// base..HEAD that reaches the base itself started from it, and costs no git
// process.
func (t *trees) start(rev, base string) (string, error) {
	parents := t.parents
	_, kept := t.kept[rev]
	if kept {
		parents = t.kept
	}
	edge, seen := map[string]bool{}, map[string]bool{rev: true}
	for todo := []string{rev}; len(todo) > 0; {
		c := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for _, p := range parents[c] {
			if _, inside := parents[p]; !inside {
				edge[p] = true
			} else if !seen[p] {
				seen[p] = true
				todo = append(todo, p)
			}
		}
	}
	if kept && edge[base] {
		return base, nil
	}
	// The edges say all there is to say of the start: they are the key.
	of, key := rev, strings.Join(slices.Sorted(maps.Keys(edge)), " ")
	switch len(edge) {
	case 0:
		key = rev
	case 1:
		of = key
	}
	if from, known := t.from[key]; known {
		return from, nil
	}
	out, err := t.git("merge-base", of, t.tip)
	if t.work > maxWork {
		return "", err
	}
	// No common commit is no start: all the commit holds counts.
	t.from[key] = ""
	if err == nil {
		t.from[key] = strings.TrimSpace(string(out))
	}
	return t.from[key], nil
}

// upstream is the most copies of the content id that the function fn held in the
// base's OWN history since the commit rev started from it: at that start, and at
// each upstream commit that touched the file since. Such a copy is not the
// branch's: the commit took it from upstream, or upstream took it in (a
// squash-merge) and deleted it by a change of its own. The base's history is not
// the pusher's to write, and a commit that started from the base of today has
// none: an amend, a reset to the base, or a later commit of the branch is
// answered by nothing here.
func (t *trees) upstream(rev string, base, fn, id string) (int, error) {
	from, err := t.start(rev, base)
	if err != nil {
		return 0, err
	}
	if from == "" || from == base {
		return 0, nil
	}
	file, _, _ := strings.Cut(fn, "\x00")
	k := from + "\x00" + file
	if _, done := t.ups[k]; !done {
		since, err := t.git("rev-list", "--end-of-options", from+".."+base, "--", literal(file))
		if err != nil {
			return 0, err
		}
		sts := []state{}
		for _, c := range append([]string{from}, strings.Fields(string(since))...) {
			st, err := t.at(c)
			if err != nil {
				return 0, err
			}
			sts = append(sts, st)
		}
		t.ups[k] = sts
	}
	most := 0
	for _, st := range t.ups[k] {
		most = max(most, len(st[fn][id]))
	}
	return most, nil
}

// pushed is how many copies of the content id in fn the dropped commit rev held
// that a pushed commit already removed, and that this push therefore did not.
//
// The REMOVAL of the guard was pushed and judged then, when upstream has moved on
// since the commit started (a squash-merge folds a branch's drafts, added and
// deleted alike, into one commit that never held them): `from` is an ancestor of
// the base of today, and a remote-tracking tip that holds the dropped commit
// already holds FEWER copies of the guard than it did. A tip that still holds the
// guard says nothing about its removal: the push that rewrites the branch is that
// removal. Everything else is answered by nothing here: a branch cut from the base
// of today, an amend, a draft never pushed.
func (t *trees) pushed(rev string, moves [][2]string, base, fn, id string) (int, error) {
	from, err := t.start(rev, base)
	if err != nil {
		return 0, err
	}
	if from == "" || from == base {
		return 0, nil
	}
	moved, known := t.ahead[from]
	if !known {
		ahead, err := t.git("rev-list", "--count", "--end-of-options", base+".."+from)
		if err != nil {
			return 0, err
		}
		moved = strings.TrimSpace(string(ahead)) == "0"
		t.ahead[from] = moved
	}
	if !moved {
		return 0, nil
	}
	return t.pushedGone(rev, moves, fn, id)
}

// remoteTips are the remote-tracking tips of THIS branch (the ref under a remote
// that has the branch's own name), each read once. A tip counts only when
//   - its reflog says git put it there by a fetch or a push, not by a hand's
//     update-ref (that said nothing, and a forged ref lifted the refusal);
//   - every .go file that the commits it holds beyond the remote's default branch
//     changed is one this push names: a tip that moved the guard into a file the
//     push does not read has removed nothing this push can see;
//   - the file of the function judged holds at the tip what the remote's default
//     branch holds (unlike), which is what a squash-merge of the tip leaves there: a
//     removal that the default branch never took in was not merged, and a rebase
//     that folds it away together with its trailer removes it. A file the default
//     branch changed since is refused too: nothing here tells that from a removal
//     not merged, and the author's trailer lifts it.
//
// The tips are the entries of the REFLOG of each own remote-tracking ref (newest
// maxTips distinct commits), not only the ref's current value: a force-push after a
// squash-reset moves the ref off the draft, whose entry stays. A ref belongs to this
// branch only when it is exactly <configured remote>/<branch>: a remote named `o/p`
// is never the tip of `p/feature`. Known limit, fail-closed: `git fetch --prune` or
// a deleted remote branch deletes the ref and its reflog, so a pruned branch excuses
// nothing (the author's Refusal-Removed trailer lifts it), and an entry older than
// maxTips is not read.
//
// A tip that fails any of them gives no excuse. Another branch's tip never counts.
func (t *trees) remoteTips() ([]*remoteTip, error) {
	if t.tipsOK {
		return t.tips, nil
	}
	// ⛔ The FULL name: `--abbrev-ref` prints `heads/<b>` when a tag has the name of
	// the branch, and no tip was found. Only a branch has tips (HEAD is detached).
	out, err := t.git("rev-parse", "--symbolic-full-name", "HEAD")
	if err != nil {
		return nil, err
	}
	branch, onBranch := strings.CutPrefix(strings.TrimSpace(string(out)), "refs/heads/")
	var tips []*remoteTip
	if onBranch {
		rs, err := t.git("remote")
		if err != nil {
			return nil, err
		}
		remotes := strings.Split(strings.TrimSpace(string(rs)), "\n")
		refs, err := t.git("for-each-ref", "--format=%(refname)", "refs/remotes")
		if err != nil {
			return nil, err
		}
		for ref := range strings.SplitSeq(string(refs), "\n") {
			if !ownTip(ref, branch, remotes) {
				continue
			}
			got, err := t.tipsOf(ref)
			if err != nil {
				return nil, err
			}
			tips = append(tips, got...)
		}
	}
	t.tips, t.tipsOK = tips, true
	return tips, nil
}

// ownTip says whether ref is the remote-tracking ref of branch under exactly one of
// the configured remotes. A remote name may hold a "/" (`a/b` has `refs/remotes/a/b/x`
// for its branch `x`), so the ref is never split at its first one: it is the ref of
// the remote whose name is its prefix, and when two remotes' names are (`a` and
// `a/b`), git itself cannot tell which this is, and it is nobody's.
func ownTip(ref, branch string, remotes []string) bool {
	rest, under := strings.CutPrefix(ref, "refs/remotes/")
	if !under {
		return false
	}
	var of []string
	for _, r := range remotes {
		if r != "" && strings.HasPrefix(rest, r+"/") {
			of = append(of, r)
		}
	}
	return len(of) == 1 && rest == of[0]+"/"+branch
}

// gitWroteRef says whether the subject of a reflog entry is one git itself writes
// when it moves a remote-tracking ref: a fetch (`fetch origin: ...`, or `pull: ...`
// when pull ran it) or a push. A plain `update-ref` leaves no such subject. (A clone
// writes no reflog entry for a branch's remote-tracking ref, measured with git 2.54.)
func gitWroteRef(subject string) bool {
	for _, p := range []string{"fetch", "pull", "update by push"} {
		if strings.HasPrefix(subject, p) {
			return true
		}
	}
	return false
}

// tipsOf are the commits the remote-tracking ref pointed at, newest first, that git
// wrote there (see gitWroteRef): its reflog, git-reflog(1). A squash-merged branch
// is rewritten and pushed again, which leaves the ref at a commit that no longer
// holds the drafts it once held; the entry before still does. A ref git deleted (a
// fetch --prune) takes its reflog with it, and nothing is read.
func (t *trees) tipsOf(ref string) ([]*remoteTip, error) {
	log, err := t.git("log", "-g", "-n", fmt.Sprint(maxReflog), "--format=%H%x09%gs", ref, "--")
	if err != nil {
		return nil, err
	}
	var tips []*remoteTip
	seen := map[string]bool{}
	for line := range strings.SplitSeq(string(log), "\n") {
		sha, why, _ := strings.Cut(line, "\t")
		if sha == "" || seen[sha] || !gitWroteRef(why) {
			continue
		}
		seen[sha] = true
		if len(tips) == maxTips {
			break
		}
		tips = append(tips, &remoteTip{sha: sha, holds: map[string]bool{}})
	}
	return tips, nil
}

// has says whether the tip holds the commit rev, a full object id. Every dropped
// commit is asked about by ONE git process per tip, whose answer is kept (one per
// commit and tip was 1008 of the 1419 reads of a 21-commit push, and UNREAD): git
// lists what the commits asked reach and the tip does not, so a commit it does
// not list is held. It never lists every commit the tip holds, and a commit or a
// tip git cannot read is an error.
func (tip *remoteTip) has(t *trees, rev string) (bool, error) {
	if held, known := tip.holds[rev]; known {
		return held, nil
	}
	ask := append([]string{rev}, t.loose...)
	if t.work++; t.work > maxWork {
		return false, fmt.Errorf("its commits and files take over %d git reads", maxWork)
	}
	out, err := gitFed(t.root, strings.Join(ask, "\n")+"\n^"+tip.sha+"\n", "rev-list", "--stdin")
	if err != nil {
		return false, err
	}
	without := map[string]bool{}
	for _, c := range strings.Fields(string(out)) {
		without[c] = true
	}
	for _, c := range ask {
		tip.holds[c] = !without[c]
	}
	return tip.holds[rev], nil
}

// load reads the tree of the tip over the push's files, once: what it holds that the
// default branch does not (unlike), or that it gives no excuse (noExcuse).
func (tip *remoteTip) load(t *trees) error {
	if tip.loaded {
		return nil
	}
	sha := tip.sha
	names, err := t.git("log", "-z", "--format=", "--name-only", "--no-renames", "--no-ext-diff", "--full-history", "-m", sha, "--not", t.tip, "--", "*.go")
	if err != nil {
		return err
	}
	differ, err := t.git("diff", "--name-only", "--no-renames", "-z", sha, t.tip, "--", "*.go")
	if err != nil {
		return err
	}
	unlike := map[string]bool{}
	for _, f := range judgedFilesZ(string(differ)) {
		unlike[f] = true
	}
	changed := judgedFilesZ(string(names))
	for _, f := range changed {
		if _, named := slices.BinarySearch(t.files, f); !named {
			tip.loaded, tip.noExcuse = true, true
			return nil
		}
	}
	// ⛔ `diff --name-only` never lists a file that neither tree holds, so a file
	// the branch created and a later commit of it deleted looks "taken in" by the
	// default branch, which never held it. A file the branch changed counts as
	// alike only if the tip holds it (and the diff did not list it, so the default
	// branch holds the same blob), or the fork point held it (the branch deleted a
	// file the default branch deleted too).
	absent, err := t.absent(sha, changed, unlike)
	if err != nil {
		return err
	}
	if len(absent) > 0 {
		mb, err := t.git("merge-base", "--", sha, t.tip)
		if err != nil {
			return err
		}
		kept, err := t.listed(strings.TrimSpace(string(mb)), absent)
		if err != nil {
			return err
		}
		for _, f := range absent {
			if !kept[f] {
				unlike[f] = true
			}
		}
	}
	st, err := t.at(sha)
	if err != nil {
		return err
	}
	tip.st, tip.unlike, tip.loaded = st, unlike, true
	return nil
}

// listed is the files of the list that the tree of rev holds.
func (t *trees) listed(rev string, files []string) (map[string]bool, error) {
	held := map[string]bool{}
	for chunk := range slices.Chunk(files, lsChunk) {
		args := []string{"ls-tree", "-z", "--name-only", rev, "--"}
		for _, f := range chunk {
			args = append(args, literal(f))
		}
		out, err := t.git(args...)
		if err != nil {
			return nil, err
		}
		for name := range strings.SplitSeq(string(out), "\x00") {
			held[name] = true
		}
	}
	return held, nil
}

// absent is the files of the list, not already unlike, that the tree of rev does
// not hold.
func (t *trees) absent(rev string, files []string, unlike map[string]bool) ([]string, error) {
	var maybe []string
	for _, f := range files {
		if !unlike[f] {
			maybe = append(maybe, f)
		}
	}
	held, err := t.listed(rev, maybe)
	if err != nil {
		return nil, err
	}
	var gone []string
	for _, f := range maybe {
		if !held[f] {
			gone = append(gone, f)
		}
	}
	return gone, nil
}

// pushedGone is how many copies of the content id in fn a remote-tracking tip of
// this branch that holds the dropped commit rev holds FEWER of than rev does (the
// least over those tips): a commit pushed after it already deleted those copies, so
// their removal was judged by that push. The copies are counted in fn, and across
// every function of the tree (a guard a tip only moved is still held). A tip that
// holds as many says nothing about the removal, and exactly that many copies are
// excused, no others.
//
// Trust: this is evidence of an honest clone, not proof against one that forges
// it. A ref counts only when its reflog says git wrote it (fetch, push): a plain
// `git update-ref` leaves no such subject and is refused, but `update-ref -m
// fetch`, a hand-written reflog or a forged commit that deletes the guard still
// lift the refusal. A tip that came from a web edit, or from a push by a clone
// without the hook, counts as a JUDGED removal too: nothing here can tell it from
// one the hook judged.
func (t *trees) pushedGone(rev string, moves [][2]string, fn, id string) (int, error) {
	// Both sides are read from the trees and given the names the caller's fn has: the
	// push's own renames (the caller's states are rekeyed by them), then, for a tip,
	// the renames the tip made since the dropped commit, found as the push finds its
	// own. A count under another name is no count, and a guard a tip only moved is
	// not one it removed.
	tips, err := t.remoteTips()
	if err != nil {
		return 0, err
	}
	least, found := 0, false
	for _, tip := range tips {
		// The file of fn holds at the tip what the default branch holds: the tip's
		// removal reached it (a squash-merge), and was not folded away unmerged.
		file, _, _ := strings.Cut(fn, "\x00")
		held, err := tip.has(t, rev)
		if err != nil {
			return 0, err
		}
		if !held {
			continue
		}
		if err := tip.load(t); err != nil {
			return 0, err
		}
		if tip.noExcuse || tip.unlike[file] {
			continue
		}
		own, read := t.owns[rev]
		if !read {
			if own, err = t.at(rev); err != nil {
				return 0, err
			}
			t.owns[rev] = own
		}
		mine, st := own.clone(), tip.st.clone()
		every := mine.total(id) - st.total(id)
		for _, m := range moves {
			mine.rekey(m[0], m[1])
			st.rekey(m[0], m[1])
		}
		follow([]state{{}, mine, st}, nil)
		gone := max(0, min(len(mine[fn][id])-len(st[fn][id]), every))
		if !found || gone < least {
			least, found = gone, true
		}
	}
	return least, nil
}

// total is how many copies of the content id the whole tree holds.
func (s state) total(id string) int {
	n := 0
	for _, ids := range s {
		n += len(ids[id])
	}
	return n
}

// clone is a copy that rekey and follow may change.
func (s state) clone() state {
	out := make(state, len(s))
	for fn, ids := range s {
		out[fn] = make(map[string][]place, len(ids))
		for id, at := range ids {
			out[fn][id] = slices.Clone(at)
		}
	}
	return out
}

// git is gitOut, counted against maxWork.
func (t *trees) git(args ...string) ([]byte, error) {
	if t.work++; t.work > maxWork {
		return nil, fmt.Errorf("its commits and files take over %d git reads", maxWork)
	}
	return gitOut(t.root, args...)
}

// count counts one more read against maxWork.
func (t *trees) count() error {
	t.work++
	if t.work > maxWork {
		return fmt.Errorf("its commits and files take over %d git reads", maxWork)
	}
	return nil
}

// blobs is gitBlobs, counted against maxWork.
func (t *trees) blobs(ids []string) ([][]byte, error) {
	if err := t.count(); err != nil {
		return nil, err
	}
	return gitBlobs(t.root, ids)
}

// at is the state of the tree of rev.
func (t *trees) at(rev string) (state, error) {
	out := state{}
	for chunk := range slices.Chunk(t.files, lsChunk) {
		// ⛔ Literal: a file named `:n.go` or `:(top)n.go` is pathspec magic otherwise,
		// and is never listed.
		args := []string{"ls-tree", "-z", rev, "--"}
		for _, f := range chunk {
			args = append(args, literal(f))
		}
		list, err := t.git(args...)
		if err != nil {
			return nil, err
		}
		for _, line := range strings.Split(string(list), "\x00") {
			// "<mode> <type> <id>\t<path>"
			meta, name, _ := strings.Cut(line, "\t")
			f := strings.Fields(meta)
			if len(f) != 3 || f[1] != "blob" {
				continue
			}
			k := f[2] + "\x00" + name
			if _, done := t.parsed[k]; !done {
				src, err := t.git("cat-file", "blob", f[2])
				if err != nil {
					return nil, err
				}
				t.parsed[k] = guardsOf(name, src)
			}
			out.add(t.parsed[k])
		}
	}
	return out, nil
}

// missingAt says whether the file f is not there: not in the tree of ref ("" is the
// working tree). Any other failure is NOT an absence.
func (t *trees) missingAt(ref, f string) bool {
	if ref == "" {
		// Windows answers "does not exist" for a path under a regular file, where
		// POSIX answers ENOTDIR: so the nearest ancestor that exists must be a
		// directory, or the path cannot be read and is not an absence.
		p := filepath.Join(t.root, filepath.FromSlash(f))
		self := p
		for range strings.Count(f, "/") + 2 { // the file, each directory above it, the root
			info, err := os.Lstat(p)
			if err == nil {
				return p != self && info.IsDir()
			}
			if !errors.Is(err, fs.ErrNotExist) {
				return false
			}
			p = filepath.Dir(p)
		}
		return false
	}
	list, err := gitOut(t.root, "ls-tree", "-z", "--name-only", ref, "--", literal(f))
	return err == nil && len(list) == 0
}

// worktree is the state of the working tree: the head of a push whose last commit
// does not exist yet.
func (t *trees) worktree() (state, error) {
	out := state{}
	for _, f := range t.files {
		src, err := source{root: t.root}.read(f)
		if errors.Is(err, fs.ErrNotExist) {
			continue // a file the push deletes
		}
		if err != nil {
			return nil, err
		}
		out.add(guardsOf(f, src))
	}
	return out, nil
}

// plainlyCaught is the stricter reading a REPLACEMENT of a caught draft guard
// needs: a sweep of the bytes p is in asked about p's line, its statuses are not
// suspect, and nothing about that line is left to read (a PANIC included).
func plainlyCaught() func(place) bool {
	type found struct {
		rec record
		ok  bool
	}
	cache := map[string]found{}
	return func(p place) bool {
		f, seen := cache[p.key]
		if !seen {
			rec, ok, err := lookupRecord(p.key)
			f = found{rec, ok && err == nil && rec.Version <= recordVersion && len(rec.suspectCaught()) == 0}
			cache[p.key] = f
		}
		return f.ok && f.rec.covers(p.line, p.total) &&
			!slices.ContainsFunc(f.rec.Needed, func(e entry) bool { return e.Line == p.line && needsReading(e.Verdict) })
	}
}

// sweepHolds says whether a sweep of the very bytes p is in asked about p's line
// and nothing survived there (invariant 4). A record that cannot be read holds
// nothing.
func sweepHolds(p place) bool { return holder()(p) }

// holder is sweepHolds that reads the record of each file once: a judgment asks it
// of every copy a head holds for every guard that is gone, and a read per question
// is a read per pair (the hook is killed, and so allows, at thirty seconds).
func holder() func(place) bool {
	type found struct {
		rec record
		ok  bool
		err error
	}
	cache := map[string]found{}
	return func(p place) bool {
		f, seen := cache[p.key]
		if !seen {
			f.rec, f.ok, f.err = lookupRecord(p.key)
			cache[p.key] = f
		}
		return f.err == nil && f.ok && f.rec.covers(p.line, p.total) && !slices.ContainsFunc(f.rec.Needed, func(e entry) bool {
			return e.Line == p.line && (e.Verdict == survived || e.Verdict == hung || e.Verdict == noVerdict)
		})
	}
}

// maxCallSteps bounds the calls one judgment follows, over every function it asks
// about: past it no function reaches another, and a moved guard counts as removed.
var maxCallSteps = 4_000_000

// callGraph is what the functions of the head call: the function (its file, NUL,
// its receiver and name), and the functions the type checker resolved its calls to
// (each spelled once, however many calls name it: see callEdges).
type callGraph struct {
	fns   map[string]*fnRefusals
	edges map[string][]string
	on    map[string][]bool // file -> the platforms that build it
	reach map[string]map[string]bool
	steps int
}

// callsOf reads the calls of the functions the head state holds, from the working
// tree or from HEAD. A guard moved into a helper answers for the function that
// lost it only where that function calls the helper (transitively, within the
// package): the ledger counts copies, and a copy nothing calls refuses nothing.
func (t *trees) callsOf(head state, worktree bool) (*callGraph, error) {
	ref := "HEAD"
	if worktree {
		ref = ""
	}
	out := &callGraph{fns: map[string]*fnRefusals{}, edges: map[string][]string{}, on: map[string][]bool{}, reach: map[string]map[string]bool{}}
	srcs := map[string]map[string][]byte{} // per directory, the files read
	files := map[string]bool{}
	for fn := range head {
		f, _, _ := strings.Cut(fn, "\x00")
		files[f] = true
	}
	for _, f := range slices.Sorted(maps.Keys(files)) {
		if t.work++; t.work > maxWork {
			return nil, fmt.Errorf("its commits and files take over %d git reads", maxWork)
		}
		src, err := source{root: t.root, ref: ref}.read(f)
		if err != nil {
			// A key may name a file the head no longer has: follow rekeys the head under
			// a function's first name, in the file the push deletes. It has no function
			// to call anything; its guards are what the removal judgment answers for.
			// Absence is told by asking git (or the file system) once the read has
			// failed, never by the text of the error; that question counts as a read.
			// Anything else that went wrong is not an absence: it stays the error.
			if t.work++; t.work > maxWork {
				return nil, fmt.Errorf("its commits and files take over %d git reads", maxWork)
			}
			if t.missingAt(ref, f) {
				continue
			}
			return nil, err
		}
		fns, _ := funcsOf(path.Dir(f), path.Base(f), src)
		for name, fr := range fns {
			out.fns[f+"\x00"+name] = fr
		}
		out.on[f] = builtOn(f, src)
		if srcs[path.Dir(f)] == nil {
			srcs[path.Dir(f)] = map[string][]byte{}
		}
		srcs[path.Dir(f)][f] = src
	}
	for _, dir := range slices.Sorted(maps.Keys(srcs)) {
		edges, err := callEdges(srcs[dir])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", dir, err)
		}
		maps.Copy(out.edges, edges)
	}
	return out, nil
}

// packageGraph is callsOf for every built file of one directory, whether it holds a
// refusal or not: a function that lost its last one may sit in a file callsOf never
// reads. A file that cannot be read or parsed is an error, never a file that
// defines nothing.
func (t *trees) packageGraph(dir string, worktree bool) (*callGraph, error) {
	src := source{root: t.root, ref: "HEAD"}
	if worktree {
		src.ref = ""
	}
	if t.work += 2; t.work > maxWork { // the listing and the one read of every blob
		return nil, fmt.Errorf("its commits and files take over %d git reads", maxWork)
	}
	names, ids, err := src.goTree(dir)
	if err != nil {
		return nil, err
	}
	files, err := src.goBlobs(names, ids)
	if err != nil {
		return nil, err
	}
	out := &callGraph{fns: map[string]*fnRefusals{}, on: map[string][]bool{}, reach: map[string]map[string]bool{}}
	for _, f := range names {
		fns, err := funcsOf(path.Dir(f), path.Base(f), files[f])
		if err != nil {
			return nil, err
		}
		for name, fr := range fns {
			out.fns[f+"\x00"+name] = fr
		}
		out.on[f] = builtOn(f, files[f])
	}
	if out.edges, err = callEdges(files); err != nil {
		return nil, fmt.Errorf("%s: %w", dir, err)
	}
	return out, nil
}

// holdsUnder says whether the guards of one function hold a copy under cond, whatever
// its body.
func holdsUnder(guards map[string][]place, cond string) bool {
	for id, copies := range guards {
		if c, _, _ := strings.Cut(id, "\x00"); c == cond && len(copies) > 0 {
			return true
		}
	}
	return false
}

// silent are those of refs that are none of the functions to and call none of them.
// A function calls another only within a directory (callEdges), so the packages read
// are those of to; read holds them, each once.
func (t *trees) silent(read map[string]*callGraph, refs []funcRef, to []string, worktree bool) (out []funcRef, err error) {
	for _, r := range refs {
		answers := false
		for _, b := range to {
			dir := path.Dir(fileOf(b))
			if path.Dir(r.file) != dir {
				continue
			}
			if read[dir] == nil {
				if read[dir], err = t.packageGraph(dir, worktree); err != nil {
					return nil, err
				}
			}
			answers = answers || r.key() == b || read[dir].calls(r.key(), b)
		}
		if !answers {
			out = append(out, r)
		}
	}
	return out, nil
}

// sameFunc says whether two function keys are one function of one package, whose file
// alone may differ: Go lets a package declare it once.
func sameFunc(a, b string) bool {
	_, inA, _ := strings.Cut(a, "\x00")
	_, inB, _ := strings.Cut(b, "\x00")
	return inA == inB && path.Dir(fileOf(a)) == path.Dir(fileOf(b))
}

// leftBehind says whether the head still declares the function known by names, where
// it was or new since a tree that held a guard in it, and that declaration neither is
// the function now nor calls it. The trees are those of the push (held, at commits)
// and the dropped ones (at loose).
func (t *trees) leftBehind(reads *headRead, packages map[string]*callGraph, held []state, commits []string, dropped []state, loose, names []string, now string, worktree bool) (bool, error) {
	ask := func(trees []state, at []string) (bool, error) {
		for i, st := range trees {
			if !slices.ContainsFunc(names, func(n string) bool { return len(st[n]) > 0 }) {
				continue
			}
			s := t.declared(reads, at[i], names)
			if s.unread != "" {
				return false, errors.New(s.unread)
			}
			silent, err := t.silent(packages, s.sameName, []string{now}, worktree)
			if err != nil || len(silent) > 0 {
				return len(silent) > 0, err
			}
		}
		return false, nil
	}
	if left, err := ask(held, commits); left || err != nil {
		return left, err
	}
	return ask(dropped, loose)
}

// calls says whether the function from calls the function to, transitively among
// the functions of one package (a directory) -- and on every platform that builds
// from: a function that only another platform builds is no call of from's there
// (on the others the name is a function that checks nothing, or none).
func (g *callGraph) calls(from, to string) bool {
	if g.fns[from] == nil || g.fns[to] == nil {
		return false
	}
	seen, done := g.reach[from]
	if !done {
		seen = map[string]bool{}
		need := g.on[fileOf(from)]
		for queue := []string{from}; len(queue) > 0 && need != nil && g.steps <= maxCallSteps; queue = queue[1:] {
			for _, next := range g.edges[queue[0]] {
				g.steps++
				if on := g.on[fileOf(next)]; !seen[next] && on != nil && covers(on, need) {
					seen[next] = true
					queue = append(queue, next)
				}
			}
		}
		if g.steps > maxCallSteps {
			seen = map[string]bool{} // work past the bound is no proof of a call
		}
		g.reach[from] = seen
	}
	return seen[to]
}

// calledSet is the functions something of the package calls.
func (g *callGraph) calledSet() map[string]bool {
	called := map[string]bool{}
	for _, to := range g.edges {
		for _, t := range to {
			called[t] = true
		}
	}
	return called
}

// suspectTie says follow must NOT tie name to old: name holds the guards old held,
// but nothing calls it and old's file holds an heir (see heirs) that is the likelier
// place old went. The guards are then left to the answer loop, which asks whether
// the function that lost them calls the one that holds them.
//
// sameSig says name has the parameters and results old had (see follow): a function
// renamed and moved with its file, even edited, is judged by the file it left alone,
// as on main, so an API function of its new file (Version, mutate#97) is no heir. A
// name that holds the guards under another signature is a helper that took them:
// the heirs of the file they are in now count too (heirsOf).
func (g *callGraph) suspectTie(name, old string, sameSig bool) bool {
	if g.fns[name] == nil || g.calledSet()[name] {
		return false
	}
	if sameSig {
		return len(g.heirs(fileOf(old))) > 0
	}
	return len(g.heirsOf(old, name)) > 0
}

// heirsOf are the heirs of the file old was in, for a function the head no longer has
// that follow could not tie. A file the push deleted holds none, and the function
// may have moved several times: the heirs are then those of the file where the
// guards are now. The call check asks for it, and follow's tie (suspectTie) for a
// function whose signature changed; one that kept its signature reads the old file
// alone, as on main (mutate#97).
func (g *callGraph) heirsOf(old, now string) []string {
	if h := g.heirs(fileOf(old)); len(h) > 0 || g.on[fileOf(old)] != nil {
		return h
	}
	return g.heirs(fileOf(now))
}

// heirs are the functions of a file that nothing calls and that hold no refusal: where a function renamed and edited went, when follow could
// not tie it. It assumes the helper that took the guard sits in the same file as that
// heir; one in another file leaves the call check unasked (mutate#97).
func (g *callGraph) heirs(file string) (out []string) {
	called := g.calledSet()
	for _, key := range slices.Sorted(maps.Keys(g.fns)) {
		if fr := g.fns[key]; fileOf(key) == file && fr.bare != packageLevel && len(fr.refs) == 0 && !called[key] {
			out = append(out, key)
		}
	}
	return out
}

// headNames is the names the head holds a function under, for the name the ledger
// keys it by (its first name): the name itself and each name follow gave it up for,
// kept where the head's files hold that function. None when the head lost it.
//
// follow records the LATEST move first, so a function moved twice is the moves
// (third, second) then (second, first): the names are chained transitively, to a
// fixed point, until no move names a new one. A name met twice is not followed
// twice, so a cycle ends, and the work is at most len(moves) rounds.
func headNames(g *callGraph, moves [][2]string, first string) (out []string) {
	for _, n := range aliases(moves, first) {
		if g.fns[n] != nil {
			out = append(out, n)
		}
	}
	return out
}

// aliases is every name the function first went by along moves, itself first.
func aliases(moves [][2]string, first string) []string {
	names := []string{first}
	seen := map[string]bool{first: true}
	for grew := true; grew; {
		grew = false
		for _, m := range moves {
			if seen[m[1]] && !seen[m[0]] {
				seen[m[0]] = true
				names = append(names, m[0])
				grew = true
			}
		}
	}
	return names
}

// builds is the platforms the file of a function that holds guards is built on.
func builds(fn map[string][]place) (on []bool) {
	for _, at := range fn {
		on = at[0].on // one file: every place says the same
	}
	return on
}

// follow names a function that moved by its first name, in every state of chrono
// (the base, then the commits oldest first, then the head). A function that holds
// guards in a commit, and that neither the next tree nor the head has, MOVED when
// that next tree has a function the commit did not have, holding the same copies
// of the same contents and built wherever the old one was: another name, another
// file, or both. Anything else is a function that lost its guards.
//
// It returns the moves it made, in the order it made them, each as the name a
// function took and its first name: a tree read OUTSIDE chrono (a dropped commit)
// holds the function under either, and is given the same names by rekey. The
// fourth review of #57: a function renamed in a push was "removed" by the next
// amend or rebase, whose dropped commits still held it under its new name.
//
// suspect is told whether the function that took the guards is the one that held
// them, only its file changed: the same name, the same directory (the package: a
// call reaches only its own) and, from its parameters to its last brace, the same
// text. Callers still reach it, so it is where its guards went, whatever its
// neighbours. A rename is never intact: a renamed function beside a
// new uncalled one cannot be told from a guard left in a dead copy.
//
// suspect is also told whether the parameters and results are the same (sameSig),
// the body apart: a function renamed and edited is that function, not a helper that
// took its guards.
func follow(chrono []state, suspect func(name, old string, sameSig, intact bool) bool) (moves [][2]string) {
	head := chrono[len(chrono)-1]
	for moved := true; moved; {
		moved = false
		for i := len(chrono) - 2; i >= 1 && !moved; i-- {
			was, next := chrono[i], chrono[i+1]
			for _, old := range slices.Sorted(maps.Keys(was)) {
				_, stays := next[old]
				_, back := head[old]
				if len(was[old]) == 0 || stays || back {
					continue
				}
				for _, name := range slices.Sorted(maps.Keys(next)) {
					if _, had := was[name]; had || !same(next[name], was[old]) || !covers(builds(next[name]), builds(was[old])) {
						continue
					}
					if suspect != nil {
						sameText := shapeOf(next[name]) != "" && shapeOf(next[name]) == shapeOf(was[old])
						sameSig := sigOf(next[name]) != "" && sigOf(next[name]) == sigOf(was[old])
						intact := sameText && nameOf(name) == nameOf(old) && path.Dir(fileOf(name)) == path.Dir(fileOf(old))
						if suspect(name, old, sameSig, intact) {
							continue
						}
					}
					for _, st := range chrono {
						st.rekey(name, old)
					}
					moves = append(moves, [2]string{name, old})
					moved = true
					break
				}
				if moved {
					break
				}
			}
		}
	}
	return moves
}

// shapeOf is the text of the function that holds the places, name apart ("" when
// it is not known).
func shapeOf(fn map[string][]place) string {
	for _, at := range fn {
		return at[0].shape
	}
	return ""
}

// sigOf is the parameters and results of the function that holds the places ("" when
// it is not known).
func sigOf(fn map[string][]place) string {
	for _, at := range fn {
		return at[0].sig
	}
	return ""
}

// rekey files what the function name holds under the name old.
func (s state) rekey(name, old string) {
	if fn, ok := s[name]; ok {
		delete(s, name)
		s.add(state{old: fn})
	}
}

// maxReflog bounds the reflog entries read to learn what this branch held.
var maxReflog = 2000

// droppedCommits lists the commits THIS BRANCH was at and that its push no longer
// has: an amend, a reset or a rebase took them out. Their trees are trees the push
// held (invariant 3).
//
// What the branch was at is what git recorded of it (git-reflog(1)), never what
// can be reached: a backup branch, a tag or a stash on a commit does not make it
// another branch's, and a commit another branch made is not this one's because
// nothing reaches it any more. It is read from two reflogs:
//
//   - HEAD's, from now back to the checkout that brought it here from ANOTHER
//     commit. A checkout that stays on its commit (`checkout -b`, `--detach`) is
//     the same line of work under another name, and is read through.
//   - the checked-out branch's own, whole: it was at those commits whatever HEAD
//     did in between.
//   - that of each local branch standing on a commit of the push, whole: a branch
//     made there from elsewhere carries the same work under another name.
//
// A commit the remote's default branch reaches is upstream's, never a dropped one:
// a rebase onto it that was undone leaves only the commits the rebase made, read
// over the files THEY changed.
//
// A HEAD without a reflog, or with more than maxReflog entries before such a
// checkout, is UNREAD: what the branch held is not known.
func (t *trees) droppedCommits(base string) ([]string, error) {
	n := fmt.Sprint(maxReflog + 1)
	logs, err := t.git("log", "-g", "--format=%H%x09%gs", "-n", n, "HEAD")
	lines := strings.Split(strings.TrimSpace(string(logs)), "\n")
	if err != nil {
		return nil, err
	}
	if lines[0] == "" {
		return nil, errors.New("HEAD has no reflog to say what this branch held")
	}
	var tips []string
	for i, line := range lines {
		if i == maxReflog {
			return nil, fmt.Errorf("the reflog of HEAD holds over %d entries since its last checkout", maxReflog)
		}
		c, did, _ := strings.Cut(line, "\t")
		tips = append(tips, c)
		if strings.HasPrefix(did, "checkout: moving from ") && i+1 < len(lines) && !strings.HasPrefix(lines[i+1], c+"\t") {
			break
		}
	}
	// ⛔ The FULL name of the checked-out branch, which a tag of the same name does
	// not change, and an error is an error: only "HEAD" is a detached HEAD.
	at, err := gitOut(t.root, "rev-parse", "--symbolic-full-name", "HEAD")
	if err != nil {
		return nil, err
	}
	on, err := gitOut(t.root, "for-each-ref", "--format=%(refname)", "--merged", "HEAD", "--no-merged", base, "refs/heads")
	if err != nil {
		return nil, err
	}
	branches := strings.Fields(string(on))
	if ref := strings.TrimSpace(string(at)); strings.HasPrefix(ref, "refs/heads/") {
		branches = append(branches, ref)
	}
	slices.Sort(branches)
	for _, ref := range slices.Compact(branches) {
		own, err := t.git("log", "-g", "--format=%H", "-n", n, ref)
		was := strings.Fields(string(own))
		if err != nil {
			return nil, err
		}
		if len(was) > maxReflog {
			return nil, fmt.Errorf("the reflog of %s holds over %d entries", strings.TrimPrefix(ref, "refs/heads/"), maxReflog)
		}
		tips = append(tips, was...)
	}
	if t.tip, err = defaultTip(t.root); err != nil {
		return nil, err
	}
	slices.Sort(tips)
	tips = slices.Compact(tips)
	var out []string
	t.parents = map[string][]string{}
	for chunk := range slices.Chunk(tips, lsChunk) {
		// What neither the head, the base nor upstream reaches, each with its parents
		// (start walks them). A commit git no longer has is not listed.
		loose, err := t.git(append(append([]string{"rev-list", "--parents", "--ignore-missing"}, chunk...), "--not", "HEAD", base, t.tip)...)
		if err != nil {
			return nil, err
		}
		for _, line := range strings.Split(string(loose), "\n") {
			c := strings.Fields(line)
			if len(c) == 0 {
				continue
			}
			t.parents[c[0]] = c[1:]
			if slices.Contains(chunk, c[0]) { // not an ancestor of one, where the branch never stood
				out = append(out, c[0])
			}
		}
	}
	t.loose = out
	return out, nil
}

// defaultTip is the commit the remote's default branch is at, by the refs baseOf
// reads: what it reaches is upstream's, whatever this branch did on top of it.
//
// ⚠ It is the LOCAL memory, not a fresh read, on purpose: the commits it excludes
// from the dropped commits are "upstream's, not this branch's", and a memory older
// than the remote's tip excludes FEWER of them, so more dropped commits are traced
// and more removals charged: the refusing direction. The base in the same
// `--not` list is the fresh one hookBaseOf read. A local ref AHEAD of the remote
// (the remote rewound) would exclude more; that is the one direction left open.
func defaultTip(root string) (string, error) {
	for _, ref := range []string{"origin/HEAD", "origin/main", "origin/master"} {
		if out, err := gitOut(root, "rev-parse", "-q", "--verify", "--end-of-options", ref+"^{commit}"); err == nil {
			return strings.TrimSpace(string(out)), nil
		}
	}
	return "", errors.New("no origin/HEAD, origin/main or origin/master to say what upstream holds")
}

// literal is the pathspec that names the file f and nothing else: no magic, no
// wildcard, whatever its name begins with.
func literal(f string) string { return ":(literal)" + f }

// alone pairs each left with one right along its edges, as many as can be paired
// at once (augmenting paths: a greedy pairing would leave one alone that a
// different choice answers), and lists the lefts no right is left for.
func alone(edges [][]int, rights int) []int {
	owner := make([]int, rights) // right -> its left, plus one
	var pair func(l int, seen []bool) bool
	pair = func(l int, seen []bool) bool {
		for _, r := range edges[l] {
			if seen[r] {
				continue
			}
			seen[r] = true
			if owner[r] == 0 || pair(owner[r]-1, seen) {
				owner[r] = l + 1
				return true
			}
		}
		return false
	}
	var out []int
	for l := range edges {
		if !pair(l, make([]bool, rights)) {
			out = append(out, l)
		}
	}
	return out
}

// sweptRemovals is the invariant at the top of this file, applied to the push
// from root: the swept contents its commits held and its head no longer answers.
// An error is what could not be read; the caller refuses on it.
func sweptRemovals(root, base string, worktree bool) ([]removal, error) {
	l, err := readLedger(root)
	if err != nil {
		return nil, err
	}
	asked := map[string]bool{}
	for _, entries := range l.Branches {
		for _, e := range entries {
			asked[e.Cond+"\x00"+e.Body] = true
		}
	}
	if len(asked) == 0 {
		return nil, nil
	}
	files, err := touchedFiles(root, base, worktree)
	if err != nil {
		return nil, fmt.Errorf("branch ledger not read against the push: %w", err)
	}
	revs, err := gitOut(root, "rev-list", "--parents", "--end-of-options", base+"..HEAD")
	if err != nil {
		return nil, fmt.Errorf("branch ledger not read against the push: %w", err)
	}
	var commits []string // newest first
	kept := map[string][]string{}
	for _, line := range strings.Split(string(revs), "\n") {
		if c := strings.Fields(line); len(c) > 0 {
			commits = append(commits, c[0])
			kept[c[0]] = c[1:]
		}
	}
	if len(commits) > maxRange {
		return nil, fmt.Errorf("branch ledger not read against the push: it holds %d commits, over the %d read", len(commits), maxRange)
	}
	t := &trees{root: root, files: files, kept: kept, parsed: map[string]state{}, from: map[string]string{}, ups: map[string][]state{}, ahead: map[string]bool{}, owns: map[string]state{}}
	unread := func(err error) ([]removal, error) {
		return nil, fmt.Errorf("branch ledger not read against the push: %w", err)
	}
	// ⛔ Asked even of a push with no commit yet: a branch reset to its base still
	// held what its reflog says.
	loose, err := t.droppedCommits(base)
	if err != nil {
		return unread(err)
	}
	for chunk := range slices.Chunk(loose, lsChunk) {
		// The dropped commits name files the push may no longer name: those they
		// changed, and their ancestors the push does not reach, against EACH parent
		// (-m) and against nothing for a commit without one (--root). A file none of
		// them changed is, in a dropped commit, as a commit the head or the base
		// reaches left it: no doing of the commits dropped.
		names, err := t.git(append(append([]string{"log", "-z", "--format=", "--name-only", "--no-renames", "--no-ext-diff", "--full-history", "-m", "--root"}, chunk...), "--not", "HEAD", base, t.tip, "--", "*.go")...)
		if err != nil {
			return unread(err)
		}
		t.files = append(t.files, judgedFilesZ(string(names))...)
	}
	slices.Sort(t.files)
	t.files = slices.Compact(t.files)
	slices.Reverse(commits)
	var chrono []state // the base, then the commits oldest first, then the head
	for _, rev := range append([]string{base}, commits...) {
		st, err := t.at(rev)
		if err != nil {
			return unread(err)
		}
		chrono = append(chrono, st)
	}
	if worktree {
		st, err := t.worktree()
		if err != nil {
			return unread(err)
		}
		chrono = append(chrono, st)
	}
	// A tie is judged against the head's calls, read once and only when follow finds a
	// candidate: a guard moved into a helper nothing calls, while the function that
	// held it is renamed and edited, is no rename of that function.
	var tieGraph *callGraph
	var tieErr error
	suspect := func(name, old string, sameSig, intact bool) bool {
		if intact {
			return false // only its file changed: callers still reach it, no heir is likelier
		}
		if tieErr == nil && tieGraph == nil {
			tieGraph, tieErr = t.callsOf(chrono[len(chrono)-1], worktree)
		}
		return tieErr == nil && tieGraph.suspectTie(name, old, sameSig)
	}
	dropped, err := t.drops(loose)
	if err != nil {
		return unread(err)
	}
	headRef := "HEAD"
	if worktree {
		headRef = ""
	}
	reads := newHeadRead(headRef, base)
	packages := map[string]*callGraph{} // directory -> its packageGraph, read once
	// Nor is it a rename when the head still declares the function that held the guard,
	// in a file the graph above does not read or under another receiver, and that
	// declaration does not call the one that holds the guard now: the guard left it.
	// The answer loop then judges the loss.
	var tied [][2]string // the ties follow made so far, as it returns them
	moves := follow(chrono, func(name, old string, sameSig, intact bool) bool {
		if suspect(name, old, sameSig, intact) {
			return true
		}
		if tieErr == nil && !intact && !sameFunc(name, old) {
			var left bool
			if left, tieErr = t.leftBehind(reads, packages, chrono[1:1+len(commits)], commits, dropped, loose, aliases(tied, old), name, worktree); left {
				return true
			}
		}
		tied = append(tied, [2]string{name, old})
		return false
	})
	if tieErr != nil {
		return unread(tieErr)
	}
	was, head := chrono[0], chrono[len(chrono)-1]
	held := chrono[1 : 1+len(commits)]
	// A dropped commit names a function the push moved as the push does.
	for _, st := range dropped {
		for _, m := range moves {
			st.rekey(m[0], m[1])
		}
	}
	held = append(held[:len(held):len(held)], dropped...)

	// What is gone: one entry per copy a function lost, with the tree that held the
	// most. A copy the head holds in a file built on fewer platforms is not held.
	type lost struct {
		fn, cond, body string
		most           state
		at             place
		when           int    // the index of most in held
		versions       []int  // for a guard some sweep caught, every tree that lost it
		why            string // what kept a swept draft from being excused
	}
	var gone []lost
	// stays is how many copies of id the head still holds in fn on the platforms that
	// built top.
	stays := func(fn, id string, top []place) int {
		here := 0
		for _, p := range head[fn][id] {
			if len(top) > 0 && covers(p.on, top[0].on) {
				here++
			}
		}
		return here
	}
	shas := append(commits[:len(commits):len(commits)], loose...) // of each tree of held
	caughtDrafts := draftsCaught(l)
	ever := map[draftCopy]bool{}
	judgedAt := map[draftCopy]bool{} // whatever the verdict: it only words a refusal
	for c, ok := range caughtDrafts {
		at := draftCopy{file: c.file, fn: c.fn, cond: c.cond, body: c.body}
		judgedAt[at] = true
		if ok {
			ever[at] = true
		}
	}
	every := state{}
	for _, st := range held {
		every.add(st)
	}
	for _, fn := range slices.Sorted(maps.Keys(every)) {
		for _, id := range slices.Sorted(maps.Keys(every[fn])) {
			if !asked[id] {
				continue
			}
			cond, body, _ := strings.Cut(id, "\x00")
			swept := slices.ContainsFunc(every[fn][id], func(p place) bool {
				return ever[draftCopy{file: p.file, fn: p.fn, cond: cond, body: body}]
			})
			// The tree that held the most copies over what it started from and what
			// the head still holds on its platforms.
			var most state
			var versions []int
			lacks, when := 0, 0
			for i, st := range held {
				top := st[fn][id]
				n := len(top) - max(stays(fn, id, top), len(was[fn][id]))
				if n > lacks || swept && n > 0 {
					// A commit made before a rebase, or before the branch merged the
					// default branch, started from the base of ITS day: what upstream held
					// there, or took in and deleted since, is no removal of this push.
					// Asked only of a commit that lacks something.
					up, err := t.upstream(shas[i], base, fn, id)
					if err != nil {
						return unread(err)
					}
					n = min(n, len(top)-up)
					if i >= len(commits) {
						// What a pushed commit removed was judged by that push.
						gone, err := t.pushed(shas[i], moves, base, fn, id)
						if err != nil {
							return unread(err)
						}
						n -= gone
					}
				}
				if swept && n > 0 {
					versions = append(versions, i)
				}
				if n > lacks {
					most, lacks, when = st, n, i
				}
			}
			// Said here and not where the excuse is asked: that is skipped when no sweep of
			// the push ever caught anything.
			why := ""
			if !swept && lacks > 0 {
				why = notCaught(judgedAt, every[fn][id], cond, body)
			}
			// None when this push never committed it, or when it is still there.
			for k := range lacks {
				gone = append(gone, lost{fn: fn, cond: cond, body: body, most: most, at: most[fn][id][k], when: when, versions: versions, why: why})
			}
		}
	}

	// What answers: the guards a function of the head gained, one slot per copy the
	// sweep of the head's bytes holds. A copy no sweep holds answers nothing, but
	// for the copies the BASE holds in that very function, which answer for an edit
	// of them this push took back: the function refuses there as it did before the
	// push, and the base's own guards are no business of this ledger.
	type slots struct{ first, n, back int }
	answer, rights := map[string]slots{}, 0
	holds := holder()
	var graph *callGraph
	if len(gone) > 0 {
		if graph, err = t.callsOf(head, worktree); err != nil {
			return unread(err)
		}
	}
	// ⛔ A DRAFT guard (the base holds none of it) is not a removal when a sweep found
	// EVERY version of it caught, each in the very bytes of the tree that held it, and
	// its function is gone from the head (headGone), or is held there swept whole with a
	// plainly caught guard that replaces it wherever a version was built. Never a
	// published guard: those are the base's, and removed.go judges them.
	// Every tree that lost it is asked, not the one named above: that is the first of
	// those with the most copies, and a later version may be built on more platforms, or
	// have survived. And before the commits' own chains below, which drop a version a
	// later commit took over without asking what became of it.
	// Read once: the ledger, and for each guard and function what it asks, so a wide push
	// pays for them once and not per copy. A guard no sweep ever caught asks nothing.
	sums := map[string]string{}
	type answered struct {
		ok  bool
		why string
	}
	excused := map[string]answered{}
	if len(ever) > 0 {
		plain := plainlyCaught()
		sumAt := func(rev, file string) string {
			at := rev + "\x00" + file
			sum, read := sums[at]
			if !read {
				// The record of these very bytes may have turned suspect since
				// the ledger was written.
				if blob, err := t.git("show", "--end-of-options", rev+":"+file); err == nil && !distrusted(blob) {
					sum = sourceSum(file, blob)
				}
				sums[at] = sum
			}
			return sum
		}
		excuses := func(g *lost) bool {
			// The function literals of a file's package-level declarations are all filed
			// under this one name: a guard one of them gained says nothing of the one that
			// lost its own, and a name that is not theirs cannot be looked for in the head.
			if slices.ContainsFunc(aliases(moves, g.fn), func(name string) bool { return nameOf(name) == packageLevel }) {
				g.why = "it was in a function literal at package level, which has no name to tell what replaced it, or that it is gone"
				return false
			}
			if slices.ContainsFunc(aliases(moves, g.fn), manyShare) {
				g.why = "a file may hold several functions of that name, and nothing tells which of them lost it"
				return false
			}
			id := g.cond + "\x00" + g.body
			var unswept []string
			var was []place // the copies of every version of it
			caughtIn := func(g lost, rev string) bool {
				sumOf := func(file string) string { return sumAt(rev, file) }
				if !everyCopyCaught(caughtDrafts, g.most[g.fn][g.cond+"\x00"+g.body], g.cond, g.body, sumOf) {
					return false
				}
				was = append(was, g.most[g.fn][id]...)
				return true
			}
			for _, i := range g.versions {
				version := *g
				version.most = held[i]
				if !caughtIn(version, shas[i]) {
					unswept = append(unswept, shas[i][:min(len(shas[i]), 7)])
				}
			}
			if len(unswept) > 0 {
				g.why = "no sweep plainly caught it as committed in " + someOf(unswept)
				return false
			}
			at := g.fn + "\x00" + id
			a, read := excused[at]
			if !read {
				a.ok = true
				for _, i := range g.versions {
					if a.ok, a.why = t.headGone(reads, shas[i], moves, g.fn); !a.ok {
						break
					}
				}
				if !a.ok && headSwept(head, g.fn, holds) {
					var missing string
					missing, a.ok = headReplaces(head, held, g.fn, id, was, plain)
					if a.why == "" {
						a.why = missing
					}
					if a.ok {
						var revs []string
						for _, i := range g.versions {
							revs = append(revs, shas[i])
						}
						if left := t.leftNames(reads, revs, moves, g.fn, head[g.fn]); left != "" {
							a.ok, a.why = false, left
						} else if other := t.anotherTook(reads, revs, moves, g.fn); other != "" {
							a.ok, a.why = false, other
						}
					}
				} else if !a.ok {
					// What a sweep of the head alone would not answer is said first.
					if missing, _ := headReplaces(head, held, g.fn, id, was, plain); a.why == "" && missing != newGuardNotCaught {
						a.why = missing
					}
					a.why = headUnswept(a.why, head, g.fn, holds)
				}
				excused[at] = a
			}
			g.why = a.why
			return a.ok
		}
		kept := gone[:0]
		for _, g := range gone {
			// No version is listed for a guard no sweep ever caught.
			if len(g.versions) == 0 || !excuses(&g) {
				kept = append(kept, g)
			}
		}
		gone = kept
	}

	// One refusal the commits of the push spelled several ways is ONE refusal to
	// answer: a copy a LATER commit of the push took over -- that commit lost it and
	// gained, under the same condition or the same body, a copy that is gone too --
	// is answered by whatever answers that later one. Each takes over one copy, and
	// only along the commits of the push, whose order is known: a dropped commit
	// answers for itself.
	over := make([][]int, len(gone))
	for i, g := range gone {
		for j, h := range gone {
			if g.when >= h.when || h.when >= len(commits) ||
				g.fn != h.fn || g.cond != h.cond || (g.body != h.body && !sameReturns(g.at.ref, h.at.ref)) {
				// #119: a chain links the copies of ONE function under ONE condition, and
				// each link does what the one before did (sameBody, as the answers below):
				// a body, a condition or a function that changed on the way is a removal
				// of its own, never taken over by what the chain ends in.
				continue
			}
			// The later commit holds more of its own than any before it, or it would
			// not be the one named: what is left to ask is that it lost this one.
			if gid := g.cond + "\x00" + g.body; len(h.most[g.fn][gid]) < len(g.most[g.fn][gid]) {
				over[i] = append(over[i], j)
			}
		}
	}
	last := make([]lost, 0, len(gone))
	for _, i := range alone(over, len(gone)) {
		last = append(last, gone[i])
	}
	gone = last

	// The head's declarations of the name of the function that lost g, where it was or
	// new since ANY tree that held a guard under that condition in it, whatever its
	// body: the chains above keep the last version of a guard alone, and a commit that
	// edited it may have brought the namesake too. Read once per function and condition.
	type declarations struct {
		refs   []funcRef
		unread string
	}
	declared := map[string]declarations{}
	namesakes := func(g lost) ([]funcRef, string) {
		at := g.fn + "\x00" + g.cond
		d, read := declared[at]
		if read {
			return d.refs, d.unread
		}
		names := aliases(moves, g.fn)
		for i, st := range held {
			if d.unread != "" || !holdsUnder(st[g.fn], g.cond) {
				continue
			}
			s := t.declared(reads, shas[i], names)
			d.unread = s.unread
			for _, r := range s.sameName {
				if !slices.Contains(d.refs, r) {
					d.refs = append(d.refs, r)
				}
			}
		}
		declared[at] = d
		return d.refs, d.unread
	}
	// What the head holds, in order, read once: a guard that is gone asks it all, and
	// sorting and splitting it per guard squares the work of a wide push.
	type headID struct{ id, cond, body string }
	headFns := slices.Sorted(maps.Keys(head))
	headIDs := map[string][]headID{}
	for _, fn := range headFns {
		for _, id := range slices.Sorted(maps.Keys(head[fn])) {
			cond, body, _ := strings.Cut(id, "\x00")
			headIDs[fn] = append(headIDs[fn], headID{id, cond, body})
		}
	}
	// answersOf is what the head has for one copy that is gone: the slots that answer
	// it, whether its condition is still asked, where it went, and why a helper that
	// holds it does not answer. A package that could not be read for it is notRead: the
	// answers then mean nothing, and the push is unread below.
	var notRead error
	answersOf := func(g lost) (edges []int, edited bool, went spot, silentWhy string) {
		same := false
		for _, fn := range headFns {
			for _, h := range headIDs[fn] {
				id, cond, body := h.id, h.cond, h.body
				gained := len(head[fn][id]) - len(g.most[fn][id])
				// #119: a gained guard answers only for the condition that is gone,
				// in this function or another, whatever its body and however the
				// losses sort: the same body under another condition is another
				// question, and the removal is printed.
				if gained <= 0 || cond != g.cond {
					continue
				}
				// A guard in a function the one that lost its own never calls refuses
				// nothing for it: it neither answers nor is said to be where it went.
				// The ledger keys a function by its FIRST name; the graph reads the head's own.
				// A function the head no longer has (split, or renamed and edited in one
				// commit, which follow cannot tie) has no calls to judge: it is a split, and
				// a split waits for the sweep of its parts (TestASplitOfAFunctionOfTheBranch...).
				if fn != g.fn {
					from, to := headNames(graph, moves, g.fn), headNames(graph, moves, fn)
					if len(from) == 0 {
						// Fail closed: the head has no function by its name or by a name
						// follow tied to it, so it may be renamed AND edited, its guard moved
						// into a helper. Where its file holds a function nothing calls and
						// that holds no refusal (the likely heir), the helper answers only if
						// that function calls it; a file with none is a split, which waits
						// for the sweep of its parts.
						from = graph.heirsOf(g.fn, fn)
						// The graph holds only the files that hold a refusal: the head may
						// still have the function in another file or under another receiver.
						// Every declaration of its name, where it was or new since a tree
						// that held the guard, must then be the helper or call it. The heir
						// is asked as well: the namesake may be another function.
						alive, why := namesakes(g)
						if why != "" {
							silentWhy = why
							continue
						}
						silent, err := t.silent(packages, alive, to, worktree)
						if err != nil {
							notRead = err
							continue
						}
						if len(silent) > 0 {
							silentWhy = mayLiveOn(silent)
							continue
						}
					}
					if len(from) > 0 && !slices.ContainsFunc(from, func(a string) bool {
						return slices.ContainsFunc(to, func(b string) bool { return graph.calls(a, b) })
					}) {
						continue
					}
				}
				edited = edited || cond == g.cond
				// The copies this function GAINED: an older copy of the same guard is
				// not where the one that lost its own went.
				fresh := freshOf(head[fn][id], g.most[fn][id])
				// Where it went, for the refusal to say: a copy ANOTHER function
				// gained that no sweep holds, the one that answers the same thing
				// before any other. Naming it gives it no slot below.
				if cond == g.cond && fn != g.fn && (went == spot{} || body == g.body && !same) {
					if at := slices.IndexFunc(fresh, func(p place) bool { return !holds(p) }); at >= 0 {
						p := fresh[at]
						went, same = spot{p.file, p.fn, p.line}, body == g.body
					}
				}
				// #119: the same condition is not the same refusal: the copy must do what
				// the lost one did, by the rule of the base path (sameBody, one
				// implementation). A body that swallows the error, drops its return or
				// returns another value answers nothing, and the removal is said as a change.
				// A copy the BASE holds of this very body is the base's own refusal: an edit
				// of it taken back answers by the rule of s.back below, as before: but only
				// while the head holds no MORE copies than the base did. A copy beyond
				// them is the branch's own, judged here whatever the base holds (a weak
				// base copy of the condition must not exempt a swept guard rewritten to it).
				if body != g.body && len(head[fn][id]) > len(was[fn][id]) && !slices.ContainsFunc(fresh, func(p place) bool {
					// In another function (a move or a helper, #70) the results are the
					// helper's own: it must still hand one back that is not a zero value.
					if fn != g.fn {
						return refuses(p.ref) || !refuses(g.at.ref)
					}
					return sameReturns(g.at.ref, p.ref)
				}) {
					continue
				}
				s, counted := answer[fn+"\x00"+id]
				if !counted {
					s.first = rights
					swept := 0
					for _, p := range head[fn][id] {
						if holds(p) {
							swept++
						}
					}
					for _, p := range fresh {
						if holds(p) {
							s.n++
						}
					}
					s.back = min(len(head[fn][id])-swept, len(was[fn][id]))
					rights += s.n + s.back
					answer[fn+"\x00"+id] = s
				}
				n := s.n
				if fn == g.fn && cond == g.cond {
					n += s.back
				}
				for k := range min(gained, n) {
					edges = append(edges, s.first+k)
				}
			}
		}
		return edges, edited, went, silentWhy
	}
	edges := make([][]int, len(gone))
	edited, went := make([]bool, len(gone)), make([]spot, len(gone))
	for i, g := range gone {
		var why string
		edges[i], edited[i], went[i], why = answersOf(g)
		gone[i].why = cmp.Or(why, g.why)
	}
	left := alone(edges, rights)

	// The pairing above asks one slot per copy over ALL the trees at once. Two copies
	// that no tree held together are two places of one refusal (a draft had it in one
	// function, the draft after it in another), and the one copy the head holds
	// answers for both. So a condition is answered as well when EACH tree, taken
	// alone, finds a slot of its own for every copy it lost: two copies one tree held
	// together still take two. A slot answers one condition only, so each is judged
	// by itself. The copies are counted without what upstream held or an earlier push
	// removed: that only asks for more, and reads nothing.
	eachTree := func(asks string) bool {
		for i, st := range held {
			answer, rights = map[string]slots{}, 0
			var needs [][]int
			for fn, ids := range st {
				for id, top := range ids {
					cond, body, _ := strings.Cut(id, "\x00")
					if cond != asks || !asked[id] {
						continue
					}
					for k := range len(top) - max(stays(fn, id, top), len(was[fn][id])) {
						slotsOf, _, _, _ := answersOf(lost{fn: fn, cond: cond, body: body, most: st, at: top[k], when: i})
						needs = append(needs, slotsOf)
					}
				}
			}
			if len(alone(needs, rights)) > 0 {
				return false
			}
		}
		return true
	}
	apart := map[string]bool{}
	var out []removal
	for _, i := range left {
		answered, judged := apart[gone[i].cond]
		if !judged {
			answered = eachTree(gone[i].cond)
			apart[gone[i].cond] = answered
		}
		if answered {
			continue
		}
		// Its condition is still asked, by a body no sweep holds: said as a change,
		// or, where another function asks it now, as the guard that lacks its sweep.
		out = append(out, removal{gone[i].at.file, gone[i].at.fn, gone[i].cond, gone[i].at.clause, edited[i], went[i], editSite{}, gone[i].why})
	}
	// Asked once every answer has been, since a tree taken alone may ask one more.
	if err := notRead; err != nil {
		return unread(err)
	}
	return out, nil
}
