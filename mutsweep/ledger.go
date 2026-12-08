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
//     amend, a reset or a rebase took out of the push (droppedCommits), each read
//     over what it started from; a commit upstream reaches is never one of them. Which commit an entry was swept at, and which refs
//     reach a commit, are never asked. Anything else (a draft never committed,
//     another branch's guard) removes nothing.
//  4. A content that counts is GONE from its function when the head holds fewer
//     copies there, on the platforms that built it, than the push held at its most.
//     It is answered only by a guard the head gained since then, with the same
//     condition or the same body, that a sweep of the head's own bytes holds (asked,
//     nothing survived); or, for an edit of a base guard taken back, by that base
//     guard in that function. Otherwise it is "refusal removed".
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
// for all their files (drops). Only a dropped commit that holds a swept guard the
// head and the base both lack costs more: a `merge-base` per commit its line of
// dropped commits started from, and the upstream commits that touched that file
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
//     ⚠ The other way round is REFUSED too (the fifth review of #57): a rename
//     made by amending or rebasing the very commit that added a swept guard
//     leaves a push that never held the first name, so no move is followed and
//     the guard is a removal under that first name. It fails safe: sweep the
//     guard again under its new name, or make the rename a commit of its own.
//   - no move is followed from or onto a function the BASE holds (follow): a base
//     function the push gave a swept guard and then renamed or moved is a removal
//     under its first name, and so is a branch function moved onto a name the
//     base holds. It fails safe; the other reading let a removal through.
//   - a copy answers (4) only when the head gained it over the BASE too (the
//     sixth and seventh reviews, of #65). "The same guard" is here what it is for
//     answering: the same condition OR the same body. A guard of the base edited
//     where it stands is no gain of its function, and one the base lost in a
//     function, which stays or not, is read as moved to the first swept copy of
//     that kind the head gained elsewhere: one copy for each one lost, the others
//     answer. So a push that deletes or edits a base guard and writes a guard of
//     that kind new, swept, has ONE such new copy answer nothing: a
//     Refusal-Removed trailer answers the removal it was meant for. The count is
//     made for each removal on its own, over the copies that could answer it.
//   - a function that leaves is held by ANY new function that arrives in the same
//     commit with the same guards, built wherever it was (follow): a rename that
//     drops a swept guard, made in the commit that adds an unrelated function
//     holding a copy of it, reads as a move to that function, and is NOT refused.
//     A rename plus a new function cannot be told from a move plus a new function.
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
//   - a copy a dropped commit holds, and that UPSTREAM held in the same function at
//     the commit it started from or since, is upstream's: a branch squash-merged,
//     then reset to a main that deleted the guard, removed nothing. A branch that
//     re-adds such a guard in a commit of its push holds it again.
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
//   - the working tree is read THROUGH a symbolic link (worktree): a file that is
//     a link reads as the file it points to, while the commit records the link. A
//     push whose last commit does not exist yet is judged on the text behind the
//     link; the next push reads the blob git recorded.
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
	"os/exec"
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
		if !slices.Contains(l.Branches[branch], e) {
			l.Branches[branch] = append(l.Branches[branch], e)
		}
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
	asked := map[int]bool{}
	for _, r := range swept {
		asked[r.line] = true
	}
	var add []ledgerEntry
	for _, key := range slices.Sorted(maps.Keys(fns)) {
		for _, r := range fns[key].refs {
			if asked[r.line] {
				add = append(add, ledgerEntry{file, key, r.cond, r.body, commit, base})
			}
		}
	}
	return addToLedger(root, branchOf(root), add)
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
)

// builtOn says which platforms (buildOS x buildArch x cgo or not, in that order)
// compile the file f with these bytes, or nil when none does: its name hides it
// from the go command (`_x.go`, `.x.go`), or its name's suffix (`_plan9`,
// `_linux_arm64`) and the constraints before its package clause hold nowhere.
// A custom tag is never set. A constraint that does not parse excludes nothing.
func builtOn(f string, src []byte) []bool {
	base := path.Base(f)
	if strings.HasPrefix(base, "_") || strings.HasPrefix(base, ".") {
		return nil
	}
	// The go command reads x_GOOS, x_GOARCH and x_GOOS_GOARCH; the name before the
	// first underscore is never a constraint.
	nameOS, nameArch := "", ""
	parts := strings.Split(strings.TrimSuffix(base, ".go"), "_")[1:]
	if n := len(parts); n > 0 && slices.Contains(buildArch, parts[n-1]) {
		nameArch, parts = parts[n-1], parts[:n-1]
	}
	if n := len(parts); n > 0 && slices.Contains(buildOS, parts[n-1]) {
		nameOS = parts[n-1]
	}
	var exprs []constraint.Expr
	for line := range strings.Lines(string(src)) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "package ") {
			break
		}
		if constraint.IsGoBuild(line) || constraint.IsPlusBuild(line) {
			if x, err := constraint.Parse(line); err == nil {
				exprs = append(exprs, x)
			}
		}
	}
	var on []bool
	some := false
	for _, goos := range buildOS {
		for _, arch := range buildArch {
			for _, cgo := range []bool{false, true} {
				tag := func(t string) bool {
					return t == goos || t == arch || t == impliedOS[goos] || t == "gc" || strings.HasPrefix(t, "go1.") ||
						(t == "cgo" && cgo) || (t == "unix" && slices.Contains(unixOS, goos))
				}
				ok := (nameOS == "" || tag(nameOS)) && (nameArch == "" || nameArch == arch) &&
					!slices.ContainsFunc(exprs, func(x constraint.Expr) bool { return !x.Eval(tag) })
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

// covers says whether a file built on the platforms a is built wherever one built
// on need is.
func covers(a, need []bool) bool {
	for i, n := range need {
		if n && !a[i] {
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
	all, _ := guardsIn(path.Dir(f), path.Base(f), src, false) // the bytes funcsOf just parsed
	key := contentKey(src)
	for _, fn := range slices.Sorted(maps.Keys(fns)) {
		ids := map[string][]place{}
		for _, r := range fns[fn].refs {
			ids[r.id()] = append(ids[r.id()], place{f, fn, r.line, key, len(all), on})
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
	parsed  map[string]state    // blob id, NUL, path
	work    int                 // the git processes started
	tip     string              // the commit of the remote's default branch
	parents map[string][]string // of each commit the head, the base and tip do not reach
	from    map[string]string   // commit -> its merge base with the base
	ups     map[string][]state  // start, NUL, file -> what upstream held there since
}

// gitFed is gitOut for a git that reads what it is asked on its standard input:
// one process for any number of questions. A variable, as gitOut is.
var gitFed = func(dir, in string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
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

// start is the commit of the base's history that the dropped commit rev started
// from: its merge base with upstream's tip, or "" when they share no commit (or
// git cannot say: everything the commit holds then counts). It is asked
// once per line of dropped commits: every commit a rebase picked leaves upstream
// at the same commit, which is all it has in common with the base.
func (t *trees) start(rev, base string) (string, error) {
	edge, seen := map[string]bool{}, map[string]bool{rev: true}
	for todo := []string{rev}; len(todo) > 0; {
		c := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for _, p := range t.parents[c] {
			if _, loose := t.parents[p]; !loose {
				edge[p] = true
			} else if !seen[p] {
				seen[p] = true
				todo = append(todo, p)
			}
		}
	}
	of := rev
	if len(edge) == 1 {
		of = slices.Collect(maps.Keys(edge))[0]
	}
	if from, known := t.from[of]; known {
		return from, nil
	}
	out, err := t.git("merge-base", of, t.tip)
	if t.work > maxWork {
		return "", err
	}
	// No common commit is no start: all the commit holds counts.
	t.from[of] = ""
	if err == nil {
		t.from[of] = strings.TrimSpace(string(out))
	}
	return t.from[of], nil
}

// upstream is the most copies of the content id that the function fn held in the
// base's OWN history since the dropped commit rev started from it: at that start,
// and at each upstream commit that touched the file since. Such a copy is not the
// branch's: the dropped commit took it from upstream, or upstream took it in (a
// squash-merge) and deleted it by a change of its own. The base's history is not
// the pusher's to write, and a dropped commit that started from the base of today
// has none: an amend, or a reset to the base, is answered by nothing here.
func (t *trees) upstream(rev, base, fn, id string) (int, error) {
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

// git is gitOut, counted against maxWork.
func (t *trees) git(args ...string) ([]byte, error) {
	if t.work++; t.work > maxWork {
		return nil, fmt.Errorf("its commits and files take over %d git reads", maxWork)
	}
	return gitOut(t.root, args...)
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

// worktree is the state of the working tree: the head of a push whose last commit
// does not exist yet.
func (t *trees) worktree() (state, error) {
	out := state{}
	for _, f := range t.files {
		src, err := source{t.root, ""}.read(f)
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

// sweepHolds says whether a sweep of the very bytes p is in asked about p's line
// and nothing survived there (invariant 4). A record that cannot be read holds
// nothing.
func sweepHolds(p place) bool {
	rec, ok, err := lookupRecord(p.key)
	return err == nil && ok && rec.covers(p.line, p.total) && !slices.ContainsFunc(rec.Needed, func(e entry) bool {
		return e.Line == p.line && (e.Verdict == survived || e.Verdict == hung)
	})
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
// ⛔ Never from, and never onto, a name the BASE holds (the fifth review of #57).
// Every state is filed under the first name, the base's too: a new function read
// as a base function moved was filed with the base's copies, and the guard the
// branch wrote, swept and deleted there read as the base's own, while the base
// check was answered by another function. A base function that leaves is the base
// check's business (removed.go); what the branch held under a name is counted
// under that name, apart from the base.
func follow(chrono []state) (moves [][2]string) {
	base, head := chrono[0], chrono[len(chrono)-1]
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
				if _, bases := base[old]; bases {
					continue
				}
				for _, name := range slices.Sorted(maps.Keys(next)) {
					if _, had := was[name]; had || !same(next[name], was[old]) || !covers(builds(next[name]), builds(was[old])) {
						continue
					}
					if _, bases := base[name]; bases {
						continue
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
	return out, nil
}

// defaultTip is the commit the remote's default branch is at, by the refs baseOf
// reads: what it reaches is upstream's, whatever this branch did on top of it.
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

// gains counts, for the removal of the guard (cond, body) of the function in,
// the copies that could answer it (its condition or its body) function by
// function: how many each gained over the base, less those of the base it lost,
// and how many the base lost that no gain of their own function makes up for. In
// the function of the removal, a copy of the base that most, the tree that held
// the guard, had already lost is not counted lost again when the head holds, in
// that very function, a copy most did not hold: the guard was written there in
// its place, and what the head holds for it answers as an edit of it.
//
// ⛔ One copy of the head spares one copy of the base, and a function the head
// does not have spares none (the eighth review, of #65): the base's guard
// rewritten, then put back under another name or in another file, is the base's
// guard lost AND the rewritten one lost, and it was read as neither.
//
// ⛔ A copy no sweep holds (swept says how many of a function's copies one does)
// answers nothing, so it makes up for no loss of the base and spares none (the
// ninth review, of #65): one unswept guard written where the base's stood paid
// for the base's guard, which then answered, moved, for the swept one removed.
//
// ⛔ The copies the base lost are also returned one by one (lost, by function and
// guard), because a count spent removal by removal let one gain pay the base's
// loss for one removal and answer another (the tenth review, of #65): each is a
// demand of its own in the pairing of sweptRemovals.
//
// ⛔ And a copy of the head spares one copy of the base for the whole PUSH, not
// one per removal (the eleventh review, of #65): spent says how many copies of
// each guard of in earlier removals spared by, and by how many this one does.
// One guard left in a function, sharing its condition with one removed guard and
// its body with another, spared a guard of the base in the count of each.
func gains(was, head, most state, swept func(fn, id string) int, spent map[[2]string]int, in, cond, body string) (fresh map[string]int, lost, by map[[2]string]int, owed int) {
	fresh, lost, by = map[string]int{}, map[[2]string]int{}, map[[2]string]int{}
	could := func(id string) bool {
		c, b, _ := strings.Cut(id, "\x00")
		return c == cond || b == body
	}
	for fn, ids := range head {
		for id, at := range ids {
			if could(id) {
				fresh[fn] += max(0, min(len(at)-len(was[fn][id]), swept(fn, id)))
			}
		}
	}
	spare := map[string]int{}
	for id, at := range head[in] {
		if could(id) {
			spare[id] = max(0, min(len(at)-len(most[in][id]), swept(in, id))-spent[[2]string{in, id}])
		}
	}
	sparing := slices.Sorted(maps.Keys(spare))
	for fn, ids := range was {
		// In order: which guard is spared must not change from one run to the next.
		for _, id := range slices.Sorted(maps.Keys(ids)) {
			// A guard the head holds as many copies of is no loss, and is not listed.
			if at := ids[id]; could(id) && len(at) > len(head[fn][id]) {
				n := len(at) - len(head[fn][id])
				if fn == in {
					ask := n - max(0, min(len(at), len(most[fn][id]))-len(head[fn][id]))
					for _, copy := range sparing {
						spared := min(ask, spare[copy])
						spare[copy] -= spared
						by[[2]string{in, copy}] += spared
						ask -= spared
						n -= spared
					}
				}
				fresh[fn] -= n
				lost[[2]string{fn, id}] = n // none when every copy is spared, which is said too
			}
		}
	}
	for _, n := range fresh {
		owed += max(0, -n)
	}
	return fresh, lost, by, owed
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
	revs, err := gitOut(root, "rev-list", "--end-of-options", base+"..HEAD")
	if err != nil {
		return nil, fmt.Errorf("branch ledger not read against the push: %w", err)
	}
	commits := strings.Fields(string(revs)) // newest first
	if len(commits) > maxRange {
		return nil, fmt.Errorf("branch ledger not read against the push: it holds %d commits, over the %d read", len(commits), maxRange)
	}
	t := &trees{root: root, files: files, parsed: map[string]state{}, from: map[string]string{}, ups: map[string][]state{}}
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
	moves := follow(chrono)
	was, head := chrono[0], chrono[len(chrono)-1]
	held := chrono[1 : 1+len(commits)]
	dropped, err := t.drops(loose)
	if err != nil {
		return unread(err)
	}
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
		when           int // the index of most in held
	}
	var gone []lost
	every := state{}
	for _, st := range held {
		every.add(st)
	}
	for _, fn := range slices.Sorted(maps.Keys(every)) {
		for _, id := range slices.Sorted(maps.Keys(every[fn])) {
			if !asked[id] {
				continue
			}
			// The tree that held the most copies over what it started from and what
			// the head still holds on its platforms.
			var most state
			lacks, when := 0, 0
			for i, st := range held {
				top, here := st[fn][id], 0
				for _, p := range head[fn][id] {
					if len(top) > 0 && covers(p.on, top[0].on) {
						here++
					}
				}
				n := len(top) - max(here, len(was[fn][id]))
				if n > lacks && i >= len(commits) {
					// A dropped commit made before a rebase started from the base of ITS
					// day: what upstream held there, or took in and deleted since, is no
					// removal of this push. Asked only of a commit that lacks something.
					up, err := t.upstream(loose[i-len(commits)], base, fn, id)
					if err != nil {
						return unread(err)
					}
					n = min(n, len(top)-up)
				}
				if n > lacks {
					most, lacks, when = st, n, i
				}
			}
			cond, body, _ := strings.Cut(id, "\x00")
			// None when this push never committed it, or when it is still there.
			for k := range lacks {
				gone = append(gone, lost{fn, cond, body, most, most[fn][id][k], when})
			}
		}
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
			if g.when >= h.when || h.when >= len(commits) || (g.cond != h.cond && g.body != h.body) {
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

	// What answers: the guards a function of the head gained, one slot per copy the
	// sweep of the head's bytes holds. A copy no sweep holds answers nothing, but
	// for the copies the BASE holds in that very function, which answer for an edit
	// of them this push took back: the function refuses there as it did before the
	// push, and the base's own guards are no business of this ledger.
	//
	// ⛔ Gained over the BASE as well as over the tree that held the most (the sixth
	// and seventh reviews, of #65), anywhere but under the removal's own function
	// and condition: a copy the base holds there answers nothing, taken out and put
	// back or not, and a function answers by no more copies than it gained over the
	// base among those that could answer (fresh): the base's guard edited where it
	// stands is no gain. Nor is the base's guard renamed or moved: a base function
	// the push renames is not followed, so its guards arrive under a name nothing
	// held: they are the base's, already swept, and were read as gained. A removal
	// whose gains do not outnumber the copies the base lost (owed) has no answer.
	//
	// ⛔ And each copy the base lost is a demand of its own in the pairing, served
	// BEFORE the removals, along every swept copy gained over the base that could
	// answer a removal it counts for (the tenth review, of #65). It was a count,
	// taken out of the first slots of each removal alone: a removal that owed
	// nothing kept the slot that had paid for another's, so one gain paid the
	// base's loss AND answered a removal, and which one did hung on the order of
	// the file names. A count per removal says who has an answer at all; only the
	// pairing says that no copy of the head is spent twice.
	type slots struct{ first, n, back int }
	answer, rights := map[string]slots{}, 0
	var pays [][]int              // per copy the base lost, the slots that could be it
	claim := map[[2]string]int{}  // the first of the copies a guard of the base lost, in pays
	spared := map[[2]string]int{} // the copies of a guard of the base some removal spares
	spent := map[[2]string]int{}  // the copies of a guard of the head removals spared by
	sparer := map[int]int{}       // a slot spent that way, and the one removal it stays open to
	losses := make([]map[[2]string]int, len(gone))
	pools := make([][]int, len(gone))
	edges := make([][]int, len(gone))
	edited := make([]bool, len(gone))
	holds := map[string]int{} // the copies of the head a sweep holds, read once
	swept := func(fn, id string) int {
		n, counted := holds[fn+"\x00"+id]
		if !counted {
			for _, p := range head[fn][id] {
				if sweepHolds(p) {
					n++
				}
			}
			holds[fn+"\x00"+id] = n
		}
		return n
	}
	slot := func(fn, id string) slots {
		s, counted := answer[fn+"\x00"+id]
		if !counted {
			s.first = rights
			s.n = swept(fn, id)
			s.back = min(len(head[fn][id])-s.n, len(was[fn][id]))
			rights += s.n + s.back
			answer[fn+"\x00"+id] = s
		}
		return s
	}
	for i, g := range gone {
		fresh, lost, by, owed := gains(was, head, g.most, swept, spent, g.fn, g.cond, g.body)
		// Whether the condition is still ASKED is a question of every copy, swept
		// or not: the same count with each copy of the head taken as held.
		stands, _, _, short := gains(was, head, g.most, func(fn, id string) int { return len(head[fn][id]) }, spent, g.fn, g.cond, g.body)
		// The copies it spares the base's by are its own for the rest of the push:
		// to any other removal, and to the base's losses, they are spent.
		for key, n := range by {
			s := slot(key[0], key[1])
			for k := range n {
				sparer[s.first+spent[key]+k] = i
			}
			spent[key] += n
		}
		asked := -short
		var mine, pool []int // the slots that answer it; those a copy the base lost could be
		count := 0           // the copies that answer it, no more per function than it gained
		for _, fn := range slices.Sorted(maps.Keys(head)) {
			room, asks := max(0, fresh[fn]), 0
			left := room
			for _, id := range slices.Sorted(maps.Keys(head[fn])) {
				cond, body, _ := strings.Cut(id, "\x00")
				if cond != g.cond && body != g.body {
					continue
				}
				own := fn == g.fn && cond == g.cond
				over := len(head[fn][id]) - len(was[fn][id])
				gained := len(head[fn][id]) - len(g.most[fn][id])
				if !own {
					gained = min(gained, over)
				}
				kept := 0 // the slots of its own it answers by: no copy of the base's
				switch {
				case gained <= 0:
				case own:
					s := slot(fn, id)
					edited[i] = true
					kept = min(gained, s.n+s.back)
					for k := range kept {
						edges[i] = append(edges[i], s.first+k)
					}
				default:
					s := slot(fn, id)
					if cond == g.cond {
						asks += gained
					}
					n := min(gained, s.n, left)
					left -= n
					count += n
					if room > 0 {
						for k := range min(gained, s.n) {
							mine = append(mine, s.first+k)
						}
					}
				}
				if over > 0 {
					s := slot(fn, id)
					for k := kept; k < min(over, s.n); k++ {
						pool = append(pool, s.first+k)
					}
				}
			}
			asked += min(asks, max(0, stands[fn]))
		}
		// Its condition is asked by more copies than the base lost: one is new.
		edited[i] = edited[i] || asked > 0
		if count > owed {
			edges[i] = append(edges[i], mine...)
		}
		losses[i], pools[i] = lost, pool
		for key, n := range lost {
			// A function's name holds its file's, hence a pair and no cutting.
			spared[key] = max(spared[key], len(was[key[0]][key[1]])-len(head[key[0]][key[1]])-n)
		}
	}
	// A copy of the base one removal spares is no demand on the others: what the
	// head holds in its place is that removal's answer AND the base's guard, as it
	// was edited twice, and asking for it apart took the answer away.
	for i := range gone {
		for key, n := range losses[i] {
			first, counted := claim[key]
			if !counted {
				first = len(pays)
				claim[key] = first
				pays = append(pays, make([][]int, len(was[key[0]][key[1]])-len(head[key[0]][key[1]]))...)
			}
			for k := range min(n, len(was[key[0]][key[1]])-len(head[key[0]][key[1]])-spared[key]) {
				pays[first+k] = append(pays[first+k], pools[i]...)
			}
		}
	}
	// A copy that spared a guard of the base for one removal answers that removal
	// and stands for that guard, and nothing else: one copy, one guard of the base.
	open := func(slots []int, to int) []int {
		return slices.DeleteFunc(slots, func(r int) bool {
			if i, taken := sparer[r]; taken && i != to {
				return true
			}
			return false
		})
	}
	// One slot is named once to a demand, however many removals it counts for.
	for d := range pays {
		slices.Sort(pays[d])
		pays[d] = open(slices.Compact(pays[d]), -1)
	}
	for i := range edges {
		edges[i] = open(edges[i], i)
	}
	var out []removal
	// The demands first: alone never takes back a left it has paired, so a removal
	// is answered only by what the base's losses leave.
	for _, i := range alone(append(pays, edges...), rights) {
		if i -= len(pays); i < 0 {
			continue // the base's own loss, unpaid: no business of this ledger
		}
		// Its condition is still asked, by a body no sweep holds: said as a change.
		out = append(out, removal{gone[i].at.file, gone[i].at.fn, gone[i].cond, edited[i]})
	}
	return out, nil
}
