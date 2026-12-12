package main

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// -diff <base-ref> (#24 follow-up): sweep the refusals a change touches, not
// every refusal of the files it touches. Measured on go-tex/engine, one line
// added to a 97-guard file asked for a sweep of all 97.
//
// ⛔ A diff-scoped sweep is NOT a sweep of the file, and nothing it prints or
// files may read as one: every summary carries a `scope:` line, a record it
// files is PARTIAL (Lines names exactly the refusals swept, so the push gate,
// which answers by membership, still asks about every other one it judges), and
// a diff holding no refusal says "0 refusals in diff" and sweeps nothing.

// diffScope is what -diff resolved to.
type diffScope struct {
	base, head   string // full commit ids of <base-ref> and HEAD
	root, prefix string // the repository root, and -dir's path below it ("" or "a/b/")
	kept, total  int    // refusals in the diff, and in the swept files
}

// sha12 is the short form a scope line prints.
func sha12(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

// line is the scope, as every summary states it.
func (s *diffScope) line(noun string) string {
	if s == nil {
		return "scope: whole files"
	}
	return fmt.Sprintf("scope: diff %s..%s, %d of %d %s in the swept files",
		sha12(s.base), sha12(s.head), s.kept, s.total, noun)
}

// set says whether the flag was given on the command line, even as "".
func set(fs *flag.FlagSet, name string) bool {
	given := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			given = true
		}
	})
	return given
}

// resolveDiff turns -diff's argument into commits, or says why it cannot.
func resolveDiff(dir, ref string) (*diffScope, error) {
	// ⛔ A ref that starts with - is an option to git, whatever else it says.
	if ref == "" || strings.HasPrefix(ref, "-") {
		return nil, fmt.Errorf("-diff %q: a ref is a branch, tag or commit, and does not start with -", ref)
	}
	top, err := gitOut(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, fmt.Errorf("-diff needs a git repository: %v", err)
	}
	prefix, err := gitOut(dir, "rev-parse", "--show-prefix")
	if err != nil {
		return nil, fmt.Errorf("-diff: %v", err)
	}
	// ⛔ Only the newline git ends the line with: a directory named " pkg" is not "pkg".
	s := &diffScope{root: strings.TrimSuffix(string(top), "\n"), prefix: strings.TrimSuffix(string(prefix), "\n")}
	base, err := gitOut(s.root, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return nil, fmt.Errorf("-diff %q is not a commit this repository holds: %v", ref, err)
	}
	head, err := gitOut(s.root, "rev-parse", "--verify", "--end-of-options", "HEAD^{commit}")
	if err != nil {
		return nil, fmt.Errorf("-diff: no HEAD commit to compare %q with: %v", ref, err)
	}
	s.base, s.head = strings.TrimSpace(string(base)), strings.TrimSpace(string(head))
	// ⛔ `^rev` passes --verify and comes back as "^<id>", a negated revision.
	for _, id := range []string{s.base, s.head} {
		if !isCommitID(id) {
			return nil, fmt.Errorf("-diff %q does not resolve to a commit id: %q", ref, id)
		}
	}
	// ⛔ The change is what HEAD added since it left <ref>, not the difference
	// between the two tips: once <ref> has moved on, a diff against it lists the
	// lines of other people's commits as removed and hides the branch's own. Judge
	// against the merge base, and refuse when it cannot be read.
	mb, err := gitOut(s.root, "merge-base", s.base, s.head)
	if err != nil {
		return nil, fmt.Errorf("-diff %q: no merge base with HEAD: %v", ref, err)
	}
	if id := strings.TrimSpace(string(mb)); isCommitID(id) {
		s.base = id
	} else {
		return nil, fmt.Errorf("-diff %q: the merge base is not a commit id: %q", ref, id)
	}
	return s, nil
}

// isCommitID says whether s is a full hex object id (40 or 64 digits).
func isCommitID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// hunk is the HEAD side of one hunk of a zero-context diff. A pure deletion has
// count 0, and start is the line AFTER WHICH the lines were removed.
type hunk struct{ start, count int }

// touches says whether the hunk changes any line of from..to. A deletion
// touches a span only from the inside: lines removed between two of its lines.
// One removed just before or just after it leaves the span's own lines alone.
func (h hunk) touches(from, to int) bool {
	if h.count == 0 {
		return h.start >= from && h.start < to
	}
	return h.start <= to && h.start+h.count-1 >= from
}

// maxDiffLine bounds one line of a diff: a longer one is an error, never skipped.
var maxDiffLine = 1 << 20

// hunksOf is the zero-context diff of f (repo-relative) between base and HEAD.
func hunksOf(root, base, f string) ([]hunk, error) {
	hs, err := hunksBetween(root, base, "HEAD", f)
	if err != nil {
		return nil, err
	}
	return hs, nil
}

// hunksBetween is hunksOf against a named commit.
func hunksBetween(root, base, head, f string) ([]hunk, error) {
	return hunksRenamed(root, base, head, f, "")
}

// hunksRenamed is hunksBetween for a file the push renamed from old: both names
// are in the pathspec and renames are asked for on the command line (never left
// to the user's diff.renames), so the diff is the edit and not the whole file.
// old == "" is the plain case, with renames off.
func hunksRenamed(root, base, head, f, old string) ([]hunk, error) {
	// ⛔ Literal: a file named `:n.go` is pathspec magic otherwise, and has no diff.
	// ⛔ --text --no-textconv: a `-diff`, `binary` or textconv attribute turns the
	// diff into "Binary files … differ", which holds no hunk and so no change.
	args := []string{"diff", "-U0", "--no-color", "--no-ext-diff", "--text", "--no-textconv", "--no-renames", base, head, "--", literal(f)}
	if old != "" {
		args = []string{"diff", "-U0", "--no-color", "--no-ext-diff", "--text", "--no-textconv", "-M", base, head, "--", literal(old), literal(f)}
	}
	out, err := gitOut(root, args...)
	if err != nil {
		return nil, err
	}
	var hs []hunk
	// Line by line, under a bound: a diff of the largest size gitOut allows is not
	// copied into a string and split into several times its size.
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(nil, maxDiffLine)
	for sc.Scan() {
		l := sc.Text()
		if !strings.HasPrefix(l, "@@ ") {
			continue
		}
		start, count, err := newSide(l)
		if err != nil {
			return nil, err
		}
		hs = append(hs, hunk{start, count})
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("-diff: the diff of %s has a line over %d bytes: %v", f, maxDiffLine, err)
	}
	return hs, nil
}

// last is the final line of a guard's span.
func (g guard) last() int {
	if g.end < g.line {
		return g.line
	}
	return g.end
}

// headHolds says whether the file swept is the blob the scope's HEAD holds.
// ⛔ `git status` cannot tell: an ignored file, a skip-worktree edit and a
// symlink all read as unchanged, and the diff would then be of other bytes.
func headHolds(s *diffScope, repoRel string) error {
	fi, err := os.Lstat(filepath.Join(s.root, filepath.FromSlash(repoRel)))
	if err != nil || !fi.Mode().IsRegular() {
		return fmt.Errorf("-diff: %s is not a regular file of the working tree, so its lines are not those of HEAD's diff", repoRel)
	}
	want, err := gitOut(s.root, "rev-parse", "--verify", "--end-of-options", s.head+":"+repoRel)
	if err != nil {
		return fmt.Errorf("-diff: %s is not held by HEAD (ignored or untracked?): %v", repoRel, err)
	}
	got, _ := gitOut(s.root, "hash-object", "--no-filters", "--", repoRel)
	if strings.TrimSpace(string(want)) != strings.TrimSpace(string(got)) {
		return fmt.Errorf("-diff: %s is not the file HEAD holds, so its lines are not those of HEAD's diff — commit it, or check git update-index flags", repoRel)
	}
	return nil
}

// applyDiff keeps the guards a diff touches, and records the counts in the scope.
func applyDiff(cfg config, all []guard) ([]guard, error) {
	s := cfg.scope
	files := map[string][]hunk{}
	var kept []guard
	for _, g := range all {
		hs, ok := files[g.file]
		if !ok {
			repoRel := path.Join(s.prefix, filepath.ToSlash(g.file))
			// ⛔ The diff is of commits and the lines are the file's: an edit not yet
			// committed moves them apart, and a refusal would be judged by the
			// wrong lines.
			dirty, err := gitOut(s.root, "status", "--porcelain", "--", literal(repoRel))
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(string(dirty)) != "" {
				return nil, fmt.Errorf("-diff: %s has changes that are not committed, so its lines are not those of HEAD's diff — commit first", g.file)
			}
			if err = headHolds(s, repoRel); err != nil {
				return nil, err
			}
			if hs, err = hunksBetween(s.root, s.base, s.head, repoRel); err != nil {
				return nil, err
			}
			files[g.file] = hs
		}
		for _, h := range hs {
			if h.touches(g.line, g.last()) {
				kept = append(kept, g)
				break
			}
		}
	}
	s.total, s.kept = len(all), len(kept)
	return kept, nil
}

// noneInDiff is what a diff holding no refusal prints: never a clean report.
func noneInDiff(cfg config, stdout io.Writer) {
	fmt.Fprintln(stdout, cfg.scope.line(cfg.noun()))
	fmt.Fprintf(stdout, "mutsweep: 0 %s in diff: nothing was swept and no record was filed — "+
		"this is NOT a sweep of the files\n", cfg.noun())
}

// tallyDiff is -tally under -diff: per file, the refusals in the diff against
// the refusals the file holds.
func tallyDiff(all, kept []guard, cfg config, stdout io.Writer) {
	whole, in := map[string]int{}, map[string]int{}
	for _, g := range all {
		whole[g.file]++
	}
	for _, g := range kept {
		in[g.file]++
	}
	names := make([]string, 0, len(whole))
	for f := range whole {
		names = append(names, f)
	}
	sort.Slice(names, func(i, j int) bool {
		if in[names[i]] != in[names[j]] {
			return in[names[i]] > in[names[j]]
		}
		return names[i] < names[j]
	})
	fmt.Fprintf(stdout, "%d %s in the diff, of %d in %d file(s) of %s\n", len(kept), cfg.noun(), len(all), len(names), cfg.dir)
	fmt.Fprintln(stdout, cfg.scope.line(cfg.noun()))
	for _, f := range names {
		fmt.Fprintf(stdout, "  %5d of %5d  %s\n", in[f], whole[f], f)
	}
}

func usageLines(w io.Writer) {
	fmt.Fprintln(w, "usage: mutsweep [-dir D] [-files a.go,b.go] [-only a.go:12,...] [-diff base-ref] [-timeout 5m] -- command...")
	fmt.Fprintln(w, "       mutsweep [-dir D] [-files a.go,b.go] [-diff base-ref] -tally")
	fmt.Fprintln(w, "       mutsweep -hook   (the push gate, reading a hook payload on stdin)")
}

// usage is --help: the usage lines, the flags, the exit codes, and a tip.
func usage(fs *flag.FlagSet) {
	w := fs.Output()
	usageLines(w)
	fmt.Fprintln(w)
	fs.PrintDefaults()
	fmt.Fprint(w, `
exit codes:
  0  every refusal swept was caught, or -tally, or -diff found 0 refusals in the diff
  1  a refusal survived, hung or was caught only by a panic; or mutate could not
     be started; or the sweep ran but its record could not be filed
  2  refused before sweeping: bad flags, a -diff ref that is not a commit, -diff
     with -only, no refusal found, a red baseline, a file the build excludes
  3  the machine stopped the run (disk full, mutation could not be written)
  4  a source file may still hold a deliberate defect: it could not be restored
  5  UNREAD: the command's status was not a test failure; incomplete, no record

when the command is go test, add -failfast: a caught mutant then costs the time
to the first failing test, not the whole suite (about 7 minutes down to seconds
on a large package).
`)
}
