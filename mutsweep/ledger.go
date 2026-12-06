package main

// # THE REFUSALS A REPOSITORY'S SWEEPS HAVE ASKED ABOUT
//
// THE INVARIANT. It is the whole of what a ledger entry means; nothing below adds
// a case to it.
//
//  1. A guard IS its content: its normalised condition and the tokens of its body
//     (ref.id). File, function, line, branch name and the commit an entry was filed
//     at are never part of it: they only say where a removal is printed.
//  2. base is the merge base with the remote's default branch; the push is the
//     commits of base..HEAD and, before its last commit exists, the working tree.
//  3. An entry COUNTS only while a commit of base..HEAD holds more copies of its
//     content than base does. Anything else (a draft never committed, another
//     branch's guard, a commit reset away) vouches for nothing and removes nothing.
//  4. A content that counts is GONE when the head holds fewer copies than the push
//     held at its most. It is answered only by a guard the head gained since then,
//     with the same condition or the same body, that a sweep of the head's own
//     bytes holds (asked, nothing survived). Otherwise it is "refusal removed".
//  5. What cannot be read (ledger, range, tree) is UNREAD, and UNREAD is refused.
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
// The copies are counted over the Go files the push names (touchedFiles), as a
// multiset: moving a guard between two of them, or renaming its function, changes
// no count. A generated file and a file that does not parse hold no copy.
//
// ⚠ LIMITS, stated because a gate that overstates itself is the next lie:
//
//   - a guard swept and deleted WITHOUT ever being committed is not seen (3): the
//     push's commits are what the push is. Commits reset away are not in it either.
//   - content has no owner: a guard added and deleted inside one push is a removal
//     as soon as ANY sweep of this repository asked about that content.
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
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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
}

// state is the guards the files of a push hold in one tree: content (ref.id) ->
// where. Its length under an id is the number of copies (invariant 3 and 4).
type state map[string][]place

func (s state) add(more state) {
	for id, at := range more {
		s[id] = append(s[id], at...)
	}
}

// guardsOf is the state of one file's bytes. A generated file and one that does
// not parse hold nothing: no sweep reads them.
func guardsOf(f string, src []byte) state {
	out := state{}
	if isGenerated(src) {
		return out
	}
	fns, _ := funcsOf(path.Dir(f), path.Base(f), src)         // no function when the bytes do not parse
	all, _ := guardsIn(path.Dir(f), path.Base(f), src, false) // the bytes funcsOf just parsed
	key := contentKey(src)
	for _, fn := range slices.Sorted(maps.Keys(fns)) {
		for _, r := range fns[fn].refs {
			out[r.id()] = append(out[r.id()], place{f, fn, r.line, key, len(all)})
		}
	}
	return out
}

// trees reads the states of the files of one push, parsing each blob once.
type trees struct {
	root   string
	files  []string
	parsed map[string]state // blob id, NUL, path
}

// at is the state of the tree of rev.
func (t *trees) at(rev string) (state, error) {
	out := state{}
	for chunk := range slices.Chunk(t.files, lsChunk) {
		list, err := gitOut(t.root, append([]string{"ls-tree", "-z", rev, "--"}, chunk...)...)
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
				src, err := gitOut(t.root, "cat-file", "blob", f[2])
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

// dropped orders the places of was: first those now has no place for in the same
// file and function, then the others.
func dropped(was, now []place) []place {
	left := map[string]int{}
	for _, p := range now {
		left[p.file+"\x00"+p.fn]++
	}
	var gone, kept []place
	for _, p := range was {
		if k := p.file + "\x00" + p.fn; left[k] > 0 {
			left[k]--
			kept = append(kept, p)
			continue
		}
		gone = append(gone, p)
	}
	return append(gone, kept...)
}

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
	var ids []string
	for _, entries := range l.Branches {
		for _, e := range entries {
			ids = append(ids, e.Cond+"\x00"+e.Body)
		}
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) == 0 {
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
	if len(commits) == 0 {
		return nil, nil // no commit holds anything yet (invariant 3)
	}
	if len(commits) > maxRange {
		return nil, fmt.Errorf("branch ledger not read against the push: it holds %d commits, over the %d read", len(commits), maxRange)
	}
	t := &trees{root, files, map[string]state{}}
	held := make([]state, 0, len(commits)+2) // base, then the commits newest first, then the head
	for _, rev := range append([]string{base}, commits...) {
		st, err := t.at(rev)
		if err != nil {
			return nil, fmt.Errorf("branch ledger not read against the push: %w", err)
		}
		held = append(held, st)
	}
	was, head := held[0], held[1]
	if worktree {
		if head, err = t.worktree(); err != nil {
			return nil, fmt.Errorf("branch ledger not read against the push: %w", err)
		}
	}

	// What is gone: one entry per copy, with the tree that held the most.
	type lost struct {
		cond, body string
		most       state
		at         place
	}
	var gone []lost
	for _, id := range ids {
		var most state
		for _, st := range held[1:] {
			if len(st[id]) > len(most[id]) {
				most = st
			}
		}
		n := len(most[id]) - max(len(head[id]), len(was[id]))
		if n <= 0 {
			continue // never committed by this push, or still there
		}
		cond, body, _ := strings.Cut(id, "\x00")
		for _, p := range dropped(most[id], head[id])[:n] {
			gone = append(gone, lost{cond, body, most, p})
		}
	}

	// What answers: the guards the head gained, one slot per copy the sweep holds.
	type slots struct{ first, n int }
	answer, rights := map[string]slots{}, 0
	edges := make([][]int, len(gone))
	edited := make([]bool, len(gone))
	now := slices.Sorted(maps.Keys(head))
	for i, g := range gone {
		for _, id := range now {
			cond, body, _ := strings.Cut(id, "\x00")
			gained := len(head[id]) - len(g.most[id])
			if gained <= 0 || (cond != g.cond && body != g.body) {
				continue
			}
			edited[i] = edited[i] || cond == g.cond
			s, counted := answer[id]
			if !counted {
				s.first = rights
				for _, p := range head[id] {
					if sweepHolds(p) {
						s.n++
					}
				}
				rights += s.n
				answer[id] = s
			}
			for k := range min(gained, s.n) {
				edges[i] = append(edges[i], s.first+k)
			}
		}
	}
	var out []removal
	for _, i := range alone(edges, rights) {
		// Its condition is still asked, by a body no sweep holds: said as a change.
		out = append(out, removal{gone[i].at.file, gone[i].at.fn, gone[i].cond, edited[i]})
	}
	return out, nil
}
