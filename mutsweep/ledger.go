package main

// # THE REFUSALS A BRANCH HAS SWEPT
//
// The deleted-refusal check (removed.go) compares a push with its BASE. A guard
// written on the branch is in no base: an agent wrote `with == nil` in a new file,
// the sweep said SURVIVED, and the guard was deleted before the push -- the
// 12th recurrence of the standing rule (2026-12-01). The base-to-head diff never
// held it.
//
// So a sweep that files its records also files, in a per-repository,
// per-branch ledger under the user config directory (never inside the repository),
// each refusal it asked about: file, function, condition, body, the HEAD it was
// seen at, and the merge base it was seen against. The gate reads the ledger of
// the branch it is pushing and treats every entry as one more refusal of the base:
// absent from the head, and not answered by a Refusal-Removed trailer, it is a
// removal, refused whatever the waiver.
//
// ⚠ LIMITS:
//
//   - an entry is valid for the merge base it was seen against. A branch rebased
//     onto a newer main has another base, and its old entries stop counting: sweep
//     again after a rebase. The same mechanism ends a reused branch name's old work.
//   - a branch swept from a detached HEAD, or in a repository without an origin to
//     take a base from, is not recorded.
//   - two sessions sweeping the same branch of the same repository at the same
//     instant can lose one's entries (read, add, rename).
//   - a ledger that cannot be READ is not a pass: it is a refusal of its own.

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

// ledgerEntry is one refusal a sweep of this branch asked about.
type ledgerEntry struct {
	File   string `json:"file"` // repo-relative, slash-separated
	Fn     string `json:"fn"`
	Cond   string `json:"cond"`
	Body   string `json:"body"`
	Commit string `json:"commit"` // HEAD when it was swept; informational
	Base   string `json:"base"`   // the merge base then: an entry of another base is other work
}

// ledger is what one branch of one repository has swept.
type ledger struct {
	Repo    string        `json:"repo"`
	Branch  string        `json:"branch"`
	Entries []ledgerEntry `json:"entries"`
}

// branchOf is the checked-out branch of root, or "" on a detached HEAD.
func branchOf(root string) string {
	out, err := gitOut(root, "symbolic-ref", "--short", "-q", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// ledgerFile is where the ledger of one branch of one repository lives.
func ledgerFile(root, branch string) (dir, name string, err error) {
	d, err := recordDir()
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256([]byte(root + "\x00" + branch))
	return filepath.Join(d, "branches"), hex.EncodeToString(sum[:]) + ".json", nil
}

// readLedger reads the ledger of a branch. None yet is no entries, not an error.
func readLedger(root, branch string) (ledger, error) {
	dir, name, err := ledgerFile(root, branch)
	if err != nil {
		return ledger{Repo: root, Branch: branch}, err
	}
	return readLedgerAt(dir, name, root, branch)
}

// readLedgerAt is readLedger for a ledger whose file is already named.
func readLedgerAt(dir, name, root, branch string) (ledger, error) {
	l := ledger{Repo: root, Branch: branch}
	b, err := os.ReadFile(filepath.Join(dir, name))
	if errors.Is(err, fs.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return l, err
	}
	var got ledger
	if err := json.Unmarshal(b, &got); err != nil {
		return l, fmt.Errorf("branch ledger %s: %w", name, err)
	}
	// ⛔ Like a record, a ledger names what it was written for.
	if got.Repo != root || got.Branch != branch {
		return l, fmt.Errorf("branch ledger %s holds %s on %s", name, got.Repo, got.Branch)
	}
	return got, nil
}

// addToLedger files the refusals a sweep asked about.
func addToLedger(root, branch string, add []ledgerEntry) error {
	dir, name, err := ledgerFile(root, branch)
	if err != nil {
		return err
	}
	l, err := readLedgerAt(dir, name, root, branch)
	if err != nil {
		return err
	}
	same := func(a, b ledgerEntry) bool {
		return a.File == b.File && a.Fn == b.Fn && a.Cond == b.Cond && a.Body == b.Body && a.Base == b.Base
	}
	for _, e := range add {
		if !slices.ContainsFunc(l.Entries, func(x ledgerEntry) bool { return same(x, e) }) {
			l.Entries = append(l.Entries, e)
		}
	}
	b, _ := json.MarshalIndent(l, "", "  ") // strings and slices of them always marshal
	return writeAtomic(dir, name, b)
}

// noteBranch files what a sweep of the file at p asked about, in the ledger of the
// branch p's repository has checked out. Where there is no branch to key it by or
// no origin to take a base from, there is nothing to file, and that is no error.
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
	lines := strings.Split(string(where), "\n") // prefix, commit
	file := path.Join(lines[0], filepath.Base(p))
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
				add = append(add, ledgerEntry{file, key, r.cond, r.body, lines[1], base})
			}
		}
	}
	return addToLedger(root, branch, add)
}

// editedInPlace says, for a refusal of now, whether it is a base refusal of the same
// function with its condition changed and its body kept: a base refusal now has no
// exact twin, and its body is this one's. Each base refusal is spent once.
func editedInPlace(was, now *fnRefusals) func(ref) bool {
	var lost []ref
	if was != nil {
		for _, b := range was.refs {
			if !slices.ContainsFunc(now.refs, func(r ref) bool { return r.id() == b.id() }) {
				lost = append(lost, b)
			}
		}
	}
	return func(r ref) bool {
		if slices.ContainsFunc(was.refsOrNil(), func(b ref) bool { return b.id() == r.id() }) {
			return false
		}
		return take(&lost, func(b ref) bool { return b.body == r.body })
	}
}

// refsOrNil is the refusals of fn, none for a function the base did not have.
func (fn *fnRefusals) refsOrNil() []ref {
	if fn == nil {
		return nil
	}
	return fn.refs
}

// branchLedger is the entries of this branch's ledger that were seen against the
// base the gate compares with, by file.
func branchLedger(root, base string) (map[string][]ledgerEntry, error) {
	out := map[string][]ledgerEntry{}
	branch := branchOf(root)
	if branch == "" {
		return out, nil
	}
	l, err := readLedger(root, branch)
	for _, e := range l.Entries {
		if e.Base == base {
			out[e.File] = append(out[e.File], e)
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
