package main

// The Mutant-Equivalent commit trailer: the way a SURVIVING mutant that is
// provably equivalent to the original is answered at the push gate, in public,
// without removing the guard.
//
//	Mutant-Equivalent: <file>:<Func>[@<line>]: <mutation>: <proof citing path:line>
//
// The trailer follows git-interpret-trailers(1): it must sit in the LAST paragraph
// of the commit message; a line outside it is said, never read. It is read like
// Refusal-Removed (removed.go), but only from the commits the push SENDS (the
// refspecs of the gitpush; HEAD when it names none AND the configuration says git
// sends HEAD: no remote.<name>.push, push.default simple/current/upstream; with
// --all, --mirror, --tags, --prune or --delete the refs sent are unknown and a
// survivor stays refused) that base does not hold, never from a local commit the
// refspec leaves behind. The declaration must be in EVERY pushed ref that shares
// a non-base commit with HEAD, below it or above it. Git replace refs, grafts
// (GIT_GRAFT_FILE is an empty file) and the repository's core.commentChar and
// trailer.separators are not followed (gitCmd). The git processes the citations
// start are bounded for the whole push (maxEquivGit); over it the proof is refused.
//
//   - <file> is the repo-relative, slash-separated name of the file the sweep
//     printed; <Func> is the enclosing function ("Name", or "Type.Name" for a
//     method, "(package level)" outside any function). "@<line>" binds the
//     declaration to the guard at that line of the pushed file: it answers that
//     guard only. Without it the declaration answers any guard of that function
//     with that condition (a bound declaration is preferred). The line of the
//     guard exempted is always printed.
//   - <mutation> is the guard condition exactly as the gate prints it after the
//     "survived file:line" of its refusal (the sweep deletes the `if` that asks
//     it). Runs of white space are one space. When the guard's text changes, the
//     mutation text changes and the declaration matches nothing: the survivor is
//     refused again, and the declaration is refused as stale.
//   - <proof> must hold at least one VALID citation: a `path:line` or
//     `path:line-line` token naming a file of the pushed tree, or of a module
//     go.mod requires (read in GOMODCACHE at the pinned version), with the lines
//     inside the file (citation.go).
//   - Control characters of the message are printed escaped.
//
// One declaration exempts exactly ONE survivor: two survivors with the same file,
// function and mutation need two declarations. Only a SURVIVED verdict is
// exempted, never HUNG or caught-by-PANIC. Every accepted declaration is PRINTED
// by the gate, and the guard stays in the code.
//
// A declaration that matches no survivor of the push is REFUSED, not warned: a
// stale declaration is noise that hides the next real one, and removing it from
// the push costs one amended message.

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// equivalentKey is the trailer that declares a survivor equivalent.
const equivalentKey = "Mutant-Equivalent"

// equivalent is one parsed declaration. The mutation and the proof are not split
// here: a condition may itself hold ": " (a composite literal key), so the split is
// made against the survivor it is matched to, by prefix.
type equivalent struct {
	file, fn string
	line     int    // the guard's line when the declaration is "<Func>@<line>", else 0
	rest     string // "<mutation>: <proof>", white space normalised
	used     bool
}

// equivalents is the declarations of the pushed commits. The zero value and nil
// declare nothing.
type equivalents struct {
	decls []*equivalent
	stray map[string]bool // "<file>:<Func>" spelled outside the trailer block: read by nobody
	// msgErr: the commit messages could not be read, so a misplaced trailer cannot
	// be reported. The declarations stay valid; the refusal says what is missing.
	msgErr error
}

// esc writes every control character of s (ESC, DEL, the C1 range, NUL…) as a
// visible \xNN or \uNNNN escape: what the gate prints is text from a commit message
// or a path, and an escape sequence in it would reach the user's terminal.
func esc(s string) string {
	var b strings.Builder
	for _, r := range s {
		if !unicode.IsControl(r) {
			b.WriteRune(r)
			continue
		}
		// Unicode's control class (Cc) is U+0000-U+001F and U+007F-U+009F: two hex
		// digits always hold it.
		fmt.Fprintf(&b, `\x%02x`, r)
	}
	return b.String()
}

// fields collapses runs of white space, as the gate's rendering of a condition does,
// and escapes the control characters that are left.
func fields(s string) string { return esc(strings.Join(strings.Fields(s), " ")) }

// parseDecl reads "<file>:<Func>[@<line>]:<mutation>: <proof>" (what follows the
// key). Nil for a value that is not of that form.
func parseDecl(value string) *equivalent {
	// A value with fewer than two colons leaves a part empty, which is refused below.
	file, afterFile, _ := strings.Cut(value, ":")
	fn, afterFn, _ := strings.Cut(afterFile, ":")
	file, fn, rest := esc(strings.TrimSpace(file)), esc(strings.TrimSpace(fn)), fields(afterFn)
	if file == "" || fn == "" || rest == "" {
		return nil
	}
	line := 0
	if i := strings.LastIndexByte(fn, '@'); i > 0 {
		if n, err := strconv.Atoi(fn[i+1:]); err == nil && n > 0 {
			fn, line = fn[:i], n
		}
	}
	return &equivalent{file: file, fn: fn, line: line, rest: rest}
}

// parseEquivalents reads the output of `git log --format=%(trailers:key=...,
// valueonly,unfold)`: one value per line. A line that is not
// "<file>:<Func>:<something>" declares nothing. The same declaration written in two
// commits is one.
func parseEquivalents(out string) *equivalents {
	q := &equivalents{}
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		d := parseDecl(line)
		if d == nil {
			continue
		}
		if key := d.file + ":" + d.fnAt() + ": " + d.rest; !seen[key] {
			seen[key] = true
			q.decls = append(q.decls, d)
		}
	}
	return q
}

// claim is claimAt for a survivor whose line is not known: only a declaration
// that names no line answers it.
func (q *equivalents) claim(file, fn, mutation string) (proof string, found bool) {
	return q.claimAt(file, fn, mutation, 0)
}

// claimAt looks for an unused declaration of the survivor (file, fn, mutation) at
// line. A declaration that names a line answers only that line, and is preferred;
// one that names none answers any line. It returns the proof and found. A found
// declaration is used up, whether or not its proof is accepted.
func (q *equivalents) claimAt(file, fn, mutation string, line int) (proof string, found bool) {
	mutation = fields(mutation)
	file, fn = esc(file), esc(fn)
	var pick *equivalent
	for _, d := range q.decls {
		if d.used || d.file != file || d.fn != fn || !strings.HasPrefix(d.rest, mutation+":") {
			continue
		}
		if d.line == line && line != 0 {
			pick = d
			break
		}
		if d.line == 0 && pick == nil {
			pick = d
		}
	}
	if pick == nil {
		return "", false
	}
	pick.used = true
	return strings.TrimSpace(strings.TrimPrefix(pick.rest, mutation+":")), true
}

// stale is the declarations that matched no survivor, as the lines a refusal shows.
func (q *equivalents) stale() []string {
	var out []string
	for _, d := range q.decls {
		if !d.used {
			out = append(out, fmt.Sprintf("%s: %s:%s: %s", equivalentKey, d.file, d.fnAt(), d.rest))
		}
	}
	return out
}

// key identifies a declaration: what it names and says, as written.
func (d *equivalent) key() string { return d.file + ":" + d.fnAt() + ": " + d.rest }

// fnAt is the function field as written: "Func", or "Func@line" for a declaration
// bound to a line.
func (d *equivalent) fnAt() string {
	if d.line == 0 {
		return d.fn
	}
	return d.fn + "@" + strconv.Itoa(d.line)
}

// loadEquivalents reads the Mutant-Equivalent trailers of the commits the push
// sends: the ones reachable from tips (HEAD when there are none) and not from base.
func loadEquivalents(root, base string, tips ...string) (*equivalents, error) {
	if len(tips) == 0 {
		tips = []string{"HEAD"}
	}
	// A declaration must be in the history of EVERY tip: each of them carries the
	// survivor, and a ref that does not hold the declaration publishes the code
	// without its proof. The sets are read one tip at a time and intersected.
	var q *equivalents
	for _, tip := range tips {
		out, err := gitOut(root, "log", "--format=%(trailers:key="+equivalentKey+",valueonly,unfold)", tip, "^"+base)
		if err != nil {
			return nil, err
		}
		p := parseEquivalents(string(out))
		if q == nil {
			q = p
			continue
		}
		have := map[string]bool{}
		for _, d := range p.decls {
			have[d.key()] = true
		}
		kept := q.decls[:0]
		for _, d := range q.decls {
			if have[d.key()] {
				kept = append(kept, d)
			}
		}
		q.decls = kept
	}
	// Lines of the messages that spell the key outside the trailer block: git does
	// not read them, the author must hear it.
	msgs, err := gitOut(root, append(append([]string{"log", "-z", "--format=%B"}, tips...), "^"+base)...)
	if err != nil {
		q.msgErr = err // only a warning is lost, and the refusal says so
		return q, nil
	}
	read := map[string]bool{}
	for _, d := range q.decls {
		read[d.file+":"+d.fnAt()+": "+d.rest] = true
	}
	for _, msg := range strings.Split(string(msgs), "\x00") {
		for _, line := range strings.Split(msg, "\n") {
			head, rest, ok := strings.Cut(strings.TrimSpace(line), ":")
			if !ok || !strings.EqualFold(strings.TrimSpace(head), equivalentKey) {
				continue
			}
			if d := parseDecl(rest); d != nil && !read[d.file+":"+d.fnAt()+": "+d.rest] {
				if q.stray == nil {
					q.stray = map[string]bool{}
				}
				q.stray[d.file+":"+d.fn] = true
			}
		}
	}
	return q, nil
}

// pushedTips resolves the refspec words of a push to the commits it sends. No
// words: nil, which is HEAD. Words that resolve to nothing leave an empty, non-nil
// answer: nothing is known to be pushed, so no declaration is read.
//
// Only the tips that CARRY the judged code are kept: those that hold HEAD, whose
// files the sweep read. A ref that does not hold HEAD (`decl:refs/heads/tmp` beside
// the branch with the survivor) cannot answer for it, and a declaration must be in
// the history of every ref that carries the survivor (loadEquivalents). More than
// maxPushedTips words are refused whole.
func pushedTips(root, refs string) []string {
	if refs == unparsableRefs {
		return []string{}
	}
	words := strings.Fields(refs)
	if len(words) == 0 {
		// No refspec word: git sends what its CONFIGURATION says, and HEAD is only the
		// default of the default. Anything else is unknown, so nothing is read.
		if !sendsHEAD(root) {
			return []string{}
		}
		return nil
	}
	if len(words) > maxPushedTips {
		return []string{}
	}
	_, base, err := baseOf(root)
	if err != nil {
		return []string{}
	}
	tips := []string{}
	for _, w := range words {
		src, _, _ := strings.Cut(strings.TrimPrefix(w, "+"), ":")
		if src == "" || strings.HasPrefix(src, "-") || strings.ContainsAny(src, "*?[") {
			continue
		}
		out, err := gitOut(root, "rev-parse", "--verify", "--quiet", src+"^{commit}")
		sha := strings.TrimSpace(string(out))
		if err != nil || sha == "" {
			continue
		}
		if sharesPushedCommits(root, base, sha) {
			tips = append(tips, sha)
		}
	}
	return tips
}

// sharesPushedCommits says whether the tip carries code of the judged push: it holds
// a commit the base does not, that HEAD holds too. That is true of a tip above HEAD,
// of one below it (the survivor's own branch, with HEAD on the declaration), and of a
// diverged one that shares such a commit. An error is "yes": a tip that cannot be
// compared is not dropped from the intersection.
func sharesPushedCommits(root, base, tip string) bool {
	out, err := gitOut(root, "merge-base", "--all", "HEAD", tip)
	if err != nil {
		// Exit 1 with no output is "no common ancestor": unrelated histories share nothing.
		return !exitedOne(err)
	}
	for _, m := range strings.Fields(string(out)) {
		held, err := gitOut(root, "rev-list", "-n", "1", m, "^"+base)
		if err != nil || strings.TrimSpace(string(held)) != "" {
			return true
		}
	}
	return false
}

// exitedOne says whether a gitOut error is git's exit status 1 exactly (not 128, which
// also starts with it): gitOut words it "git <args>: exit status N: <stderr>".
func exitedOne(err error) bool {
	return strings.Contains(err.Error(), ": exit status 1: ")
}

// sendsHEAD says whether a push with no refspec word sends HEAD, as far as the
// configuration says: no remote.<name>.push (which names the refspecs, whatever the
// branch) and a push.default that sends the current branch. A configuration that
// cannot be read is "no".
func sendsHEAD(root string) bool {
	out, err := gitOut(root, "config", "--get-regexp", `^remote\..*\.push$`)
	if err == nil && strings.TrimSpace(string(out)) != "" {
		return false
	}
	if err != nil && !exitedOne(err) {
		return false
	}
	// git-config(1): push.followTags makes every push behave as --follow-tags, which
	// also sends annotated tags (git-push(1)); remote.<name>.mirror makes a push to
	// that remote behave as --mirror, which sends every ref. Neither sends HEAD alone.
	// A value git cannot read as a boolean is exit 128, which is "no".
	out, err = gitOut(root, "config", "--type=bool", "--get", "push.followTags")
	if err == nil && strings.TrimSpace(string(out)) != "false" {
		return false
	}
	if err != nil && !exitedOne(err) {
		return false
	}
	out, err = gitOut(root, "config", "--type=bool", "--get-regexp", `^remote\..*\.mirror$`)
	if err == nil {
		for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			if f := strings.Fields(l); len(f) != 2 || f[1] != "false" {
				return false
			}
		}
	}
	if err != nil && !exitedOne(err) {
		return false
	}
	out, err = gitOut(root, "config", "--get", "push.default")
	if err != nil {
		return exitedOne(err) // unset: simple
	}
	switch strings.TrimSpace(string(out)) {
	case "simple", "current", "upstream", "tracking":
		return true
	}
	return false // matching, nothing, or a value this reading does not know
}

// maxPushedTips bounds the refspec words of one push that are resolved.
const maxPushedTips = 32

// enclosingFunc is the function key of the refusal that starts at line.
func enclosingFunc(dir, name string, src []byte, line int) (string, bool) {
	fns, _ := funcsOf(dir, name, src) // a file that does not parse gives no map: no function
	for key, fr := range fns {
		for _, r := range fr.refs {
			if r.line == line {
				return key, true
			}
		}
	}
	return "", false
}

// equivalent answers one survivor of file f (dir/name, source src). It says true
// when a declaration with a cited proof exempts it, and then prints it into
// v.allowed. Otherwise it leaves in v.equivNote what the refusal adds: the trailer
// to write, or why the declaration found was not accepted.
func (v *verdictOf) equivalent(f, dir, name string, src []byte, e entry) bool {
	v.equivNote = nil
	if e.Verdict != survived {
		return false
	}
	fn, ok := enclosingFunc(dir, name, src, e.Line)
	if !ok {
		return false
	}
	if !v.equivRead {
		// Read on the first survivor only: a push with none never asks for a trailer.
		v.equivRead = true
		eq := &equivalents{}
		if v.tips == nil || len(v.tips) > 0 { // a push that sends nothing we can name reads nothing
			var err error
			if eq, err = loadEquivalents(v.root, v.base, v.tips...); err != nil {
				v.unjudged = append(v.unjudged, equivalentKey+" trailers: "+err.Error())
				eq = &equivalents{}
			}
		}
		v.equiv = eq
	}
	proof, found := v.equiv.claimAt(f, fn, e.Cond, e.Line)
	switch {
	case !found:
		v.equivNote = []string{fmt.Sprintf("  if the mutant is provably equivalent: %s: %s:%s@%d: %s: <proof citing path:line>",
			equivalentKey, esc(f), esc(fn), e.Line, fields(e.Cond))}
		if v.equiv.stray[esc(f)+":"+esc(fn)] {
			v.equivNote = append(v.equivNote, fmt.Sprintf("  ⚠ a %s line for %s:%s is outside the last paragraph of its commit message: git does not read it as a trailer, move it into the trailer block",
				equivalentKey, esc(f), esc(fn)))
		}
		if v.equiv.msgErr != nil {
			v.equivNote = append(v.equivNote, "  ⚠ the commit messages could not be read, so a misplaced "+equivalentKey+" line cannot be reported: "+esc(v.equiv.msgErr.Error()))
		}
	case !hasCitation(proof):
		v.equivNote = []string{fmt.Sprintf("  %s for %s:%s is refused: its proof cites no path:line or path:line-line", equivalentKey, esc(f), esc(fn))}
	case v.root != "" && !v.citationsOK(f, proof):
		v.equivNote = []string{fmt.Sprintf("  %s for %s:%s is refused: none of its citations is a file of the pushed tree, or of a module go.mod requires (at its pinned version in GOMODCACHE), with the cited lines inside it (a proof of more than %d citations is refused whole)",
			equivalentKey, esc(f), esc(fn), maxCitations)}
		if v.budget.out {
			v.equivNote = append(v.equivNote, fmt.Sprintf("  the citations of this push cost more than %d git processes: the proof was not read to the end, so it is refused (fewer survivors, citations or pushed refs per push)", maxEquivGit))
		}
	default:
		v.allowed = append(v.allowed, fmt.Sprintf("mutant EQUIVALENT, allowed by %s (the guard stays in the code): %s:%d in %s  if %s  -- %s",
			equivalentKey, esc(f), e.Line, esc(fn), fields(e.Cond), proof))
		return true
	}
	return false
}

// citationsOK checks a proof against the budget the whole push shares: survivors x
// citations x tips is bounded, not each factor alone.
func (v *verdictOf) citationsOK(declFile, proof string) bool {
	if v.budget == nil {
		v.budget = &gitBudget{left: maxEquivGit}
	}
	return citationsBudgeted(v.root, v.tips, declFile, proof, v.budget)
}

// equivalentStale is the refusal lines for declarations that matched no survivor.
func (v *verdictOf) equivalentStale() []string {
	stale := v.equiv.stale()
	if len(stale) == 0 {
		return nil
	}
	out := []string{"a " + equivalentKey + " declaration matches no surviving mutant of this push (stale, or the guard text changed): remove it, or fix its file, function or mutation text:"}
	for _, s := range stale {
		out = append(out, "  "+s)
	}
	return out
}
