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
// ⚠ LIMITS:
//
//   - a branch swept from a detached HEAD, or in a repository without an origin to
//     take a base from, is not recorded.
//   - a branch both rebased AND renamed loses its entries: its commits are no
//     ancestor of HEAD any more and the name is new. Sweep again.
//   - another branch of the same repository, that never held the commit, does not
//     see the entries (that is the point of the commit test), so work moved by
//     cherry-pick is not followed.
//   - two sessions sweeping the same repository at the same instant can lose one's
//     entries (read, add, rename).
//   - a ledger that cannot be READ is not a pass: it is a refusal of its own. A
//     marker in the git common directory holds the hash of the ledger written, so a
//     ledger that was deleted or altered is UNREAD. Deleting the MARKER too (or the
//     git directory) switches that off: this is a guard against a mistake and
//     against a shortcut, not against someone who edits the repository's internals.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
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

// ancestorOfHead says whether commit is an ancestor of (or is) HEAD.
func ancestorOfHead(root, commit string) bool {
	_, err := gitOut(root, "merge-base", "--is-ancestor", commit, "HEAD")
	return err == nil
}

// branchLedger is the entries of the repository's ledger that apply to the push
// from root, by file: see the header for what applies.
func branchLedger(root string) (map[string][]ledgerEntry, error) {
	out := map[string][]ledgerEntry{}
	l, err := readLedger(root)
	here := branchOf(root)
	based := map[string]bool{}
	held := map[string]bool{}
	for _, branch := range slices.Sorted(maps.Keys(l.Branches)) {
		for _, e := range l.Branches[branch] {
			if _, seen := based[e.Base]; !seen {
				based[e.Base] = ancestorOfHead(root, e.Base)
			}
			if !based[e.Base] {
				continue
			}
			if _, seen := held[e.Commit]; !seen {
				_, known := gitOut(root, "cat-file", "-e", e.Commit+"^{commit}")
				held[e.Commit] = known != nil || ancestorOfHead(root, e.Commit)
			}
			if branch == here || held[e.Commit] {
				out[e.File] = append(out[e.File], e)
			}
		}
	}
	return out, err
}

// overlay adds the ledger's refusals of file f to the base's, where it does not
// have them: they are refusals the branch wrote and the base never saw.
func overlay(base pkgFuncs, f string, extra []ledgerEntry) {
	if base[f] == nil {
		base[f] = map[string]*fnRefusals{}
	}
	for _, e := range extra {
		fn := base[f][e.Fn]
		if fn == nil {
			fn = &fnRefusals{bare: e.Fn[strings.LastIndex(e.Fn, ".")+1:]}
			base[f][e.Fn] = fn
		}
		r := ref{cond: e.Cond, body: e.Body}
		if !slices.ContainsFunc(fn.refs, func(x ref) bool { return x.id() == r.id() }) {
			fn.refs = append(fn.refs, r)
		}
	}
}
