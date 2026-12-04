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
// the base tree already holds with the SAME condition adds nothing, because that
// guard is the base's own and the ordinary base-to-head diff judges it, refusing
// its deletion. Every other entry is judged as before.
//
// An entry whose commit or base is not a 40- or 64-digit hex object name cannot be
// asked about: the ledger is refused, naming the entry. A base that is no object of
// this repository, on an entry filed from the branch being pushed, is refused too,
// never dropped in silence. Reachability is answered by ONE `git rev-list HEAD` and
// ONE `git cat-file --batch-check`, and the entries kept are checked against their
// own commit by ONE `git cat-file --batch` (see committed): an entry whose commit's
// tree lacks the guard is a draft no history held, and is dropped. Each call is
// bounded by gitBulkTimeout and by an output limit, so the ledger's size costs no
// further git call. Git failing to answer is a refusal that names the ledger, not a
// skipped entry.
//
// ⛔ A GUARD OF THE LEDGER IS JUDGED BY ITS CONDITION against HEAD, not by its body:
// a draft's body is not what was committed. A guard weakened with its condition kept
// is therefore not refused when it came from the ledger (a base guard still is).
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
	"strconv"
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

// gitBulkTimeout bounds each of the three git calls that answer for a ledger.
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
	out := map[string][]ledgerEntry{}
	l, err := readLedger(root)
	if err != nil {
		return out, err
	}
	dir, name, _ := ledgerAt(l.Repo)
	file := filepath.Join(dir, name)
	ids, err := idsOf(l)
	if err != nil {
		return out, fmt.Errorf("branch ledger %s: %w", file, err)
	}
	if len(ids) == 0 {
		return out, nil
	}
	r, err := reachOf(root, ids)
	if err != nil {
		return out, fmt.Errorf("branch ledger %s cannot be judged: %w", file, err)
	}
	here := branchOf(root)
	for _, branch := range slices.Sorted(maps.Keys(l.Branches)) {
		for _, e := range l.Branches[branch] {
			if branch == here && !r.known[e.Base] {
				// ⛔ The pushed branch's own entry, against a base this repository does
				// not hold: it is not "another history's", it is unjudgeable.
				return out, fmt.Errorf("branch ledger %s: the base %s of %s:%s is no commit of this repository", file, e.Base, e.File, e.Fn)
			}
			if r.inHead[e.Base] && (branch == here || !r.known[e.Commit] || r.inHead[e.Commit]) {
				out[e.File] = append(out[e.File], e)
			}
		}
	}
	if out, err = committed(root, out, r.known); err != nil {
		return map[string][]ledgerEntry{}, fmt.Errorf("branch ledger %s cannot be judged: %w", file, err)
	}
	return out, nil
}

// committed drops the entries whose guard no commit ever held: a sweep reads the
// WORKING TREE, so an entry may name a commit whose tree lacks the guard (a draft,
// later committed in another shape or never). The overlay would count such a draft
// as a refusal of the branch and the push, which only has what was committed, as its
// removal. An entry stays when its commit is not an object here, when the file at the
// commit does not parse, or when the file name holds a newline (it cannot be asked
// about line by line): it is judged, never dropped for want of an answer. ONE
// `git cat-file --batch` answers for every (commit, file).
func committed(root string, in map[string][]ledgerEntry, known map[string]bool) (map[string][]ledgerEntry, error) {
	type key struct{ commit, file string }
	var asks strings.Builder
	var keys []key
	seen := map[key]bool{}
	for _, f := range slices.Sorted(maps.Keys(in)) {
		for _, e := range in[f] {
			k := key{e.Commit, e.File}
			if seen[k] || !known[e.Commit] || strings.ContainsAny(e.File, "\n") {
				continue
			}
			seen[k] = true
			keys = append(keys, k)
			asks.WriteString(k.commit + ":" + k.file + "\n")
		}
	}
	if len(keys) == 0 {
		return in, nil
	}
	raw, err := gitBulk(root, asks.String(), "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	// held[k] is nil when the file is missing at the commit, and unset when unreadable.
	held := map[key]map[string]*fnRefusals{}
	for _, k := range keys {
		nl := bytes.IndexByte(raw, '\n')
		if nl < 0 {
			return nil, errors.New("git cat-file --batch answered fewer lines than questions")
		}
		head := strings.Fields(string(raw[:nl]))
		raw = raw[nl+1:]
		if len(head) == 2 && head[1] == "missing" {
			held[k] = nil
			continue
		}
		size := -1
		if len(head) == 3 && head[1] == "blob" {
			size, _ = strconv.Atoi(head[2])
		}
		if size < 0 || size+1 > len(raw) {
			return nil, fmt.Errorf("git cat-file --batch gave an unreadable answer for %s:%s", k.commit, k.file)
		}
		if fns, err := funcsOf(path.Dir(k.file), path.Base(k.file), raw[:size]); err == nil {
			held[k] = fns
		}
		raw = raw[size+1:]
	}
	res := map[string][]ledgerEntry{}
	for f, es := range in {
		for _, e := range es {
			fns, asked := held[key{e.Commit, e.File}]
			switch {
			case !asked:
			case fns[e.Fn] == nil || !slices.ContainsFunc(fns[e.Fn].refs, func(x ref) bool { return x.cond == e.Cond }):
				continue
			}
			res[f] = append(res[f], e)
		}
	}
	return res, nil
}

// overlay adds the ledger's refusals of file f to the base's, where it does not
// have them: they are refusals the branch wrote and the base never saw. An entry
// whose function the base holds with the same CONDITION adds nothing, whatever its
// body: that guard is the base's own, and the base-to-head diff judges it (see the
// header).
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
		if !slices.ContainsFunc(fn.refs, func(x ref) bool { return x.cond == e.Cond }) {
			fn.refs = append(fn.refs, ref{cond: e.Cond, body: e.Body, swept: true})
		}
	}
}
