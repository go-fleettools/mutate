package main

// # THE REFUSALS A REPOSITORY'S BRANCHES HAVE SWEPT
//
// The deleted-refusal check (removed.go) compares a push with its BASE. A guard
// written on the branch is in no base: an agent wrote `with == nil` in a new file,
// the sweep said SURVIVED, and the guard was deleted before the push -- the
// 12th recurrence of the standing rule (2026-12-01). The base-to-head diff never
// held it.
//
// So a sweep that files its records also files, in a ledger under the user config
// directory (never inside the repository), each refusal it asked about: file,
// function, condition, body, the HEAD it was seen at, the merge base it was seen
// against, and the branch. The ledger is keyed by the repository's git COMMON
// directory, so a second worktree, `checkout -b` and `branch -m` all find it. The
// gate treats each entry that applies as one more refusal of the base: absent from
// the head, and not answered by a Refusal-Removed trailer, it is a removal,
// refused whatever the waiver.
//
// An entry applies to a push when its merge base is an ancestor of HEAD AND one of:
// it was filed from the branch being pushed (so a rebase keeps it), its commit is
// an ancestor of HEAD (so a new or renamed branch keeps it), or its commit is not
// an object this repository knows.
//
// ⛔ AN ENTRY THE BASE ALREADY HOLDS IS SKIPPED (overlay). The ledger is the
// repository's, so it holds drafts of the working tree that another branch swept
// while it sat on an old commit, and whose body never reached any history. Such a
// draft names a commit that is an ancestor of HEAD, so it applied, and its body
// was in no base, so it read as a refusal the push removed -- on a push that left
// the function as the base has it (go-hamadryad/hamadryad, 2026-12-03). The test
// is on CONTENT, never on a branch name (a name is spoofable: a tag of the same
// name, a case-folding filesystem, `branch -m`): an entry whose file and function
// the base tree already holds with the SAME condition AND body adds nothing,
// because that guard is the base's own and the ordinary base-to-head diff judges it,
// refusing its deletion: each base guard answers ONE entry. An entry sharing only
// the CONDITION of a base guard is its own entry (a second `err != nil` the branch
// added, swept with -only, is judged). An entry swept twice (same function,
// condition and body) is one; entries are never merged for any other reason, and a
// re-sweep never removes or replaces an earlier entry. Every other entry is judged
// as before.
//
// An entry whose commit or base is not a 40- or 64-digit hex object name cannot be
// asked about: the ledger is refused, naming the entry. A base that is no object of
// this repository, on an entry filed from the branch being pushed, is refused too,
// never dropped in silence. Reachability is answered by ONE `git rev-list HEAD` and
// ONE `git cat-file --batch-check`, each bounded by gitBulkTimeout and by an output
// limit, so the ledger's size costs no further git call. Git failing to answer is a
// refusal that names the ledger, not a skipped entry.
//
// ⛔ A SWEEP READS THE WORKING TREE, so an entry may be a DRAFT: its body, or its whole
// guard, is in no commit (go-filesystems-apfs, go-vcs/gitproto, 2026-12-04). Two rules
// keep a draft from refusing a push that did not delete it (removed.go):
//   - a ledger refusal is held when HEAD's function has a refusal whose condition,
//     parsed, is the entry's or the entry's with more `&&` operands (a draft
//     strengthened before its commit). Never a text that merely contains it
//     (`cerr != nil` is not `err != nil`), never an `||`; each HEAD guard answers ONE
//     entry, chosen by a maximum bipartite matching (entries x HEAD guards); the body
//     is not compared, a draft's is not what was committed, except that a body
//     different from the entry's must be SEEN to refuse (a return whose last result
//     is a call, or a name the body does not declare, a panic of a non-nil value, a
//     Fatal, an os.Exit of non-zero): the rule is positive because a list of the
//     spellings of "success" cannot be completed. A condition made one no input
//     satisfies (`x && false`, `x && !x`, `len(p) < 0`) is read as dead on the HEAD
//     side only, as a courtesy and NOT a boundary: other never-true conditions (`n != n`,
//     an `X` true only under `go test`) are not seen, and a base guard is never excused
//     by it. A guard whose condition calls anything but len and cap is never read
//     as dead. A draft strengthened or
//     rewritten between two sweeps leaves TWO entries (their bodies differ, or their
//     conditions do), and the one guard HEAD holds answers one of them: the other is
//     refused, and a Refusal-Removed trailer says why. That false red is deliberate:
//     merging two entries because they share a condition lets a deleted guard hide
//     behind a re-sweep (go-fleettools/mutate#57, round 3);
//   - an entry swept on THIS branch for a file the base holds is judged whether or
//     not the push touches the file (a guard committed, swept and reset away on the
//     same branch leaves no commit naming it, yet the force-push removes a guard
//     that was seen); the cost is that a draft refused on a base file needs an
//     honest Refusal-Removed trailer. For a file the base does not hold, the entry is
//     judged when a commit of base..HEAD names it (a merge against its first
//     parent; the index and working tree too in working-tree mode), or when a file
//     the push names, in the same package directory, now defines the entry's
//     function (a draft moved to another file);
//   - an entry swept under ANOTHER branch (a sibling: its commit unknown here, or
//     the base itself) never answers for this branch's guards except by provenance:
//     a sibling's entry is absorbed by one same-condition guard of the base, whatever
//     its body, one entry per base guard, so a sibling's body edit is not this
//     branch's removal; one filed under the branch pushed is never absorbed so.
//
// A guard swept and then deleted (or committed without it) on the branch that wrote
// it is still refused. What is not: a ledger guard weakened with its condition kept or
// strengthened (a base guard still is refused).
//
// A draft guard added to a function of an EXISTING file, swept and reverted before
// any commit, is therefore refused too (it was withdrawn from the ledger's view of
// this branch, see above): say why in a Refusal-Removed trailer.
//
// ⚠ A DELIBERATE LIMIT (B2): a draft function MOVED to another package directory, or
// RENAMED, is not followed: the entry is judged in its own file's directory and under
// its own function name, so the guard missing from the new place is read as gone only
// where the old name still is judged, and not at all where no touched file of the
// entry's directory defines it. Likewise an entry the base holds with the same
// function, condition and body is the base's own, so a second IDENTICAL guard added
// to a base function, swept with -only and deleted, is not told from the base's.
//
// ⚠ LIMITS:
//
//   - known and not closed (as on v0.21.3): identical guards of one function are one
//     entry, so one of two can go; a helper's guard swept with its caller's also
//     answers the caller's deleted entry; a file tagged out of every build keeps its
//     guards on the removal side and is skipped on the sweep side.
//   - a branch swept from a detached HEAD, or in a repository without an origin to
//     take a base from, is not recorded.
//   - a branch both rebased AND renamed loses its entries: its commits are no
//     ancestor of HEAD any more and the name is new. Sweep again.
//   - another branch of the same repository, that never held the commit, does not
//     see the entries (that is the point of the commit test), so work moved by
//     cherry-pick is not followed.
//   - a sibling branch whose commits were pruned (deleted, or squash-merged and
//     garbage-collected) leaves entries naming no object here, and those apply to
//     every other branch: the content rule does not clear them unless the base holds
//     the guard. Sweep the file again, or remove the marker and the ledger.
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
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// ledgerEntry is one refusal a sweep asked about.
type ledgerEntry struct {
	File   string `json:"file"` // repo-relative, slash-separated
	Fn     string `json:"fn"`
	Cond   string `json:"cond"`
	Body   string `json:"body"`
	Commit string `json:"commit"` // HEAD when it was swept
	Base   string `json:"base"`   // the merge base then
}

// ledger is what the branches of one repository have swept, by branch.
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

// readLedgerAt is readLedger for a ledger whose file is already named.
func readLedgerAt(dir, name, common string) (ledger, error) {
	l := ledger{Repo: common}
	b, err := os.ReadFile(filepath.Join(dir, name))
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

// addToLedger files the refusals a sweep of branch asked about.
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

// noteBranch files what a sweep of the file at p asked about, in the ledger of the
// repository, under the branch p's repository has checked out. Where there is no
// branch to file it under or no origin to take a base from, there is nothing to
// file, and that is no error.
func noteBranch(p string, src []byte, swept []result) error {
	dir := filepath.Dir(p)
	root, base, err := baseOf(dir)
	if err != nil {
		return nil
	}
	branch := branchOf(root)
	if branch == "" {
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
	// A condition edited in place is the base's refusal, which the base already
	// holds: filing the edit too would let it stand in for the original.
	was, _ := pkgOf(source{root, base}, path.Dir(file))
	var add []ledgerEntry
	for _, key := range slices.Sorted(maps.Keys(fns)) {
		edited := editedInPlace(was.funcs[file][key], fns[key])
		for _, r := range fns[key].refs {
			if asked[r.line] && !edited(r) {
				add = append(add, ledgerEntry{file, key, r.cond, r.body, commit, base})
			}
		}
	}
	return addToLedger(root, branch, add)
}

// editedInPlace says, for a refusal of now, whether it is a base refusal of the same
// function with its condition changed and its body kept: a base refusal now has no
// exact twin, and its body is this one's. Each base refusal is spent once.
func editedInPlace(was, now *fnRefusals) func(ref) bool {
	var had, lost []ref // none for a function the base did not have
	if was != nil {
		had = was.refs
	}
	for _, b := range had {
		if !slices.ContainsFunc(now.refs, func(r ref) bool { return r.id() == b.id() }) {
			lost = append(lost, b)
		}
	}
	return func(r ref) bool {
		if slices.ContainsFunc(had, func(b ref) bool { return b.id() == r.id() }) {
			return false
		}
		return take(&lost, func(b ref) bool { return b.body == r.body })
	}
}

// gitBulkTimeout bounds each of the two git calls that answer for a ledger.
var gitBulkTimeout = 30 * time.Second

// maxBulkOutput bounds what either may print: a history larger than this is
// refused, not truncated.
var maxBulkOutput = 64 << 20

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

// gitBulk runs git in dir with stdin, within gitBulkTimeout and maxBulkOutput. A
// variable so a test can make git fail.
var gitBulk = func(dir, stdin string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitBulkTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	out := &capped{left: maxBulkOutput, cancel: cancel}
	cmd.Stdin, cmd.Stdout = strings.NewReader(stdin), out
	err := cmd.Run()
	switch {
	case out.over:
		return nil, fmt.Errorf("git %s printed more than %d bytes", strings.Join(args, " "), maxBulkOutput)
	case ctx.Err() != nil:
		return nil, fmt.Errorf("git %s: %w", strings.Join(args, " "), ctx.Err())
	case err != nil:
		return nil, fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return out.buf.Bytes(), nil
}

// reach is what a ledger's commits are to the repository.
type reach struct {
	known  map[string]bool // an object (a commit) of this repository
	inHead map[string]bool // an ancestor of, or, HEAD
}

// validID says whether s is a full object name: 40 (sha-1) or 64 (sha-256) lower-case
// hex digits. Nothing else is ever handed to git.
func validID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	return strings.Trim(s, "0123456789abcdef") == ""
}

// reachOf answers, for every id, with two git calls whatever their number: which
// are commits of this repository, and which are in the history of HEAD.
func reachOf(root string, ids []string) (reach, error) {
	r := reach{known: map[string]bool{}, inHead: map[string]bool{}}
	var in strings.Builder
	for _, id := range ids {
		in.WriteString(id + "^{commit}\n")
	}
	out, err := gitBulk(root, in.String(), "cat-file", "--batch-check")
	if err != nil {
		return r, err
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != len(ids) {
		return r, fmt.Errorf("git cat-file --batch-check answered %d lines to %d questions", len(lines), len(ids))
	}
	for i, line := range lines {
		// "<id> commit <size>", or "<name> missing".
		r.known[ids[i]] = strings.Fields(line + " - -")[1] == "commit"
	}
	out, err = gitBulk(root, "", "rev-list", "--end-of-options", "HEAD")
	if err != nil {
		return r, err
	}
	for _, id := range strings.Fields(string(out)) {
		r.inHead[id] = true
	}
	return r, nil
}

// idsOf lists the distinct commits and bases of a ledger, or the first entry that
// names one that is no full object name.
func idsOf(l ledger) ([]string, error) {
	seen := map[string]bool{}
	var ids []string
	for _, branch := range slices.Sorted(maps.Keys(l.Branches)) {
		for _, e := range l.Branches[branch] {
			for _, id := range []string{e.Commit, e.Base} {
				if !validID(id) {
					return nil, fmt.Errorf("cannot read the ledger entry %s:%s (branch %s): %q is not a full object name", e.File, e.Fn, branch, id)
				}
				if !seen[id] {
					seen[id] = true
					ids = append(ids, id)
				}
			}
		}
	}
	return ids, nil
}

// branchLedger is the entries of the repository's ledger that apply to the push
// from root, by file: see the header for what applies.
//
// An entry that cannot be read, or git failing to answer, is an error that names
// the ledger: the caller refuses the push, it never judges "nothing".
func branchLedger(root string) (map[string][]ledgerEntry, error) {
	out, _, err := branchLedgerFor(root)
	return out, err
}

// branchLedgerFor is branchLedger and, besides, the entries that are a SIBLING's: filed
// under another branch, and by a commit this push does not hold. Such an entry is a
// draft of work that is not this push's (see overlay).
func branchLedgerFor(root string) (map[string][]ledgerEntry, map[ledgerEntry]bool, error) {
	out := map[string][]ledgerEntry{}
	l, err := readLedger(root)
	if err != nil {
		return out, nil, err
	}
	dir, name, _ := ledgerAt(l.Repo)
	file := filepath.Join(dir, name)
	ids, err := idsOf(l)
	if err != nil {
		return out, nil, fmt.Errorf("branch ledger %s: %w", file, err)
	}
	if len(ids) == 0 {
		return out, nil, nil
	}
	r, err := reachOf(root, ids)
	if err != nil {
		return out, nil, fmt.Errorf("branch ledger %s cannot be judged: %w", file, err)
	}
	here := branchOf(root)
	sibling, own := map[ledgerEntry]bool{}, map[ledgerEntry]bool{}
	for _, branch := range slices.Sorted(maps.Keys(l.Branches)) {
		for _, e := range l.Branches[branch] {
			if branch == here && !r.known[e.Base] {
				// ⛔ The pushed branch's own entry, against a base this repository does
				// not hold: it is not "another history's", it is unjudgeable.
				return out, nil, fmt.Errorf("branch ledger %s: the base %s of %s:%s is no commit of this repository", file, e.Base, e.File, e.Fn)
			}
			if r.inHead[e.Base] && (branch == here || !r.known[e.Commit] || r.inHead[e.Commit]) {
				out[e.File] = append(out[e.File], e)
				// A sibling's draft: filed under another branch, at a commit this
				// repository does not hold or at the merge base itself (the working
				// tree of the base, no commit of its own). The graph cannot tell it
				// from the push's own work, so it is the base guard's to answer. An
				// entry of the pushed branch, or of a commit of this history past the
				// base, is this push's own whoever else filed the same text.
				if branch != here && (!r.known[e.Commit] || e.Commit == e.Base) {
					sibling[e] = true
				} else {
					own[e] = true
				}
			}
		}
	}
	for e := range own {
		delete(sibling, e)
	}
	return out, sibling, nil
}

// overlay adds the ledger's refusals of file f to the base's, where it does not
// have them: they are refusals the branch wrote and the base never saw. An entry is
// the base's own, and adds nothing, only when the base holds the same guard in the
// same function: condition AND body identical, one entry per base guard. Two
// entries are never merged because they share a condition: a re-sweep removes and
// replaces nothing (see the header).
//
// ⛔ A SIBLING's entry (branchLedgerFor) is also answered by a base guard of the same
// CONDITION whatever its body, one entry per base guard: another branch's draft of
// that guard's body (a swept edit it reverted) is no obligation of this push, which
// keeps the guard as the base has it, and a deletion of the guard is the diff's
// removal (the round-4 false red). Only a sibling's: the push's own entries are
// answered by an identical guard alone, so a second same-condition guard that this
// branch wrote, swept and deleted is still refused.
func overlay(base pkgFuncs, f string, extra []ledgerEntry, siblings ...map[ledgerEntry]bool) {
	if base[f] == nil {
		base[f] = map[string]*fnRefusals{}
	}
	sibling := map[ledgerEntry]bool{}
	for _, s := range siblings {
		maps.Copy(sibling, s)
	}
	// absorbs is how many entries of an identical guard each function's own base
	// guards answer; byCond is how many base guards of a condition no entry has
	// answered yet.
	absorbs, byCond, filed := map[string]int{}, map[string]int{}, map[string]bool{}
	for _, e := range extra {
		fn := base[f][e.Fn]
		if fn == nil {
			fn = &fnRefusals{bare: e.Fn[strings.LastIndex(e.Fn, ".")+1:]}
			base[f][e.Fn] = fn
		}
		// One sweep filed twice is one guard.
		id := e.Fn + "\x00" + e.Cond + "\x00" + e.Body
		if filed[id] {
			continue
		}
		filed[id] = true
		if _, seen := absorbs[id]; !seen {
			absorbs[id] = 0
			for _, x := range fn.refs {
				if !x.swept && x.id() == e.Cond+"\x00"+e.Body {
					absorbs[id]++
				}
			}
		}
		k := e.Fn + "\x00" + e.Cond
		if _, seen := byCond[k]; !seen {
			byCond[k] = 0
			for _, x := range fn.refs {
				if !x.swept && x.cond == e.Cond {
					byCond[k]++
				}
			}
		}
		if absorbs[id] > 0 {
			absorbs[id]--
			byCond[k] = max(byCond[k]-1, 0)
			continue
		}
		if sibling[e] && byCond[k] > 0 {
			byCond[k]--
			continue
		}
		fn.refs = append(fn.refs, ref{cond: e.Cond, body: e.Body, swept: true})
	}
}
