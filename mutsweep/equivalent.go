package main

// The Mutant-Equivalent commit trailer: the way a SURVIVING mutant that is
// provably equivalent to the original is answered at the push gate, in public,
// without removing the guard.
//
//	Mutant-Equivalent: <file>:<Func>: <mutation>: <proof citing path:line>
//
// The trailer follows git-interpret-trailers(1): it must sit in the LAST paragraph
// of the commit message. It is read exactly like Refusal-Removed (removed.go):
// `git log --format=%(trailers:...)` over base..HEAD.
//
//   - <file> is the repo-relative, slash-separated name of the file the sweep
//     printed; <Func> is the enclosing function ("Name", or "Type.Name" for a
//     method, "(package level)" outside any function).
//   - <mutation> is the guard condition exactly as the gate prints it after the
//     "survived file:line" of its refusal (the sweep deletes the `if` that asks
//     it). Runs of white space are one space. When the guard's text changes, the
//     mutation text changes and the declaration matches nothing: the survivor is
//     refused again, and the declaration is refused as stale.
//   - <proof> must hold at least one citation: a `path:line` or `path:line-line`
//     token (see citation). Only the SHAPE is read, not the file.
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
	"regexp"
	"strconv"
	"strings"
)

// equivalentKey is the trailer that declares a survivor equivalent.
const equivalentKey = "Mutant-Equivalent"

// equivalent is one parsed declaration. The mutation and the proof are not split
// here: a condition may itself hold ": " (a composite literal key), so the split is
// made against the survivor it is matched to, by prefix.
type equivalent struct {
	file, fn string
	rest     string // "<mutation>: <proof>", white space normalised
	used     bool
}

// equivalents is the declarations of the pushed commits. The zero value and nil
// declare nothing.
type equivalents struct{ decls []*equivalent }

// fields collapses runs of white space, as the gate's rendering of a condition does.
func fields(s string) string { return strings.Join(strings.Fields(s), " ") }

// parseEquivalents reads the output of `git log --format=%(trailers:key=...,
// valueonly,unfold)`: one value per line. A line that is not
// "<file>:<Func>:<something>" declares nothing.
func parseEquivalents(out string) *equivalents {
	q := &equivalents{}
	for _, line := range strings.Split(out, "\n") {
		parts := strings.SplitN(line, ":", 3)
		if len(parts) != 3 {
			continue
		}
		file, fn, rest := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), fields(parts[2])
		if file == "" || fn == "" || rest == "" {
			continue
		}
		q.decls = append(q.decls, &equivalent{file: file, fn: fn, rest: rest})
	}
	return q
}

// citationRE is one citation: a path, a colon and a line or a line range. The path
// is made of file-name characters and must hold a "." or a "/", so that "x:1" or a
// bare number is not one; it is preceded by the start or a separator, so that the
// tail of a URL or of "a:b:3" is not one.
var citationRE = regexp.MustCompile(`(?:^|[\s(\[,;])([A-Za-z0-9_@+./~-]+):([1-9][0-9]*)(?:-([1-9][0-9]*))?(?:$|[\s)\],;.:])`)

// hasCitation says whether proof holds at least one citation: `path:line` or
// `path:line-line`, the range not descending.
func hasCitation(proof string) bool {
	for _, m := range citationRE.FindAllStringSubmatch(proof, -1) {
		if !strings.ContainsAny(m[1], "./") {
			continue
		}
		if m[3] != "" {
			from, _ := strconv.Atoi(m[2])
			to, err := strconv.Atoi(m[3])
			if err != nil || to < from {
				continue
			}
		}
		return true
	}
	return false
}

// claim looks for an unused declaration of the survivor (file, fn, mutation). It
// returns the proof and found. A found declaration is used up, whether or not its
// proof is accepted.
func (q *equivalents) claim(file, fn, mutation string) (proof string, found bool) {
	if q == nil {
		return "", false
	}
	mutation = fields(mutation)
	for _, d := range q.decls {
		if d.used || d.file != file || d.fn != fn || !strings.HasPrefix(d.rest, mutation+":") {
			continue
		}
		d.used = true
		return strings.TrimSpace(strings.TrimPrefix(d.rest, mutation+":")), true
	}
	return "", false
}

// stale is the declarations that matched no survivor, as the lines a refusal shows.
func (q *equivalents) stale() []string {
	var out []string
	if q == nil {
		return out
	}
	for _, d := range q.decls {
		if !d.used {
			out = append(out, fmt.Sprintf("%s: %s:%s: %s", equivalentKey, d.file, d.fn, d.rest))
		}
	}
	return out
}

// loadEquivalents reads the Mutant-Equivalent trailers of the pushed commits.
func loadEquivalents(root, base string) (*equivalents, error) {
	out, err := gitOut(root, "log", "--format=%(trailers:key="+equivalentKey+",valueonly,unfold)", base+"..HEAD")
	if err != nil {
		return nil, err
	}
	return parseEquivalents(string(out)), nil
}

// enclosingFunc is the function key of the refusal that starts at line.
func enclosingFunc(dir, name string, src []byte, line int) (string, bool) {
	fns, err := funcsOf(dir, name, src)
	if err != nil {
		return "", false
	}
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
	if v.equiv == nil {
		// Read on the first survivor only: a push with none never asks for a trailer.
		eq, err := loadEquivalents(v.root, v.base)
		if err != nil {
			v.unjudged = append(v.unjudged, equivalentKey+" trailers: "+err.Error())
			eq = &equivalents{}
		}
		v.equiv = eq
	}
	proof, found := v.equiv.claim(f, fn, e.Cond)
	switch {
	case !found:
		v.equivNote = []string{fmt.Sprintf("  if the mutant is provably equivalent: %s: %s:%s: %s: <proof citing path:line>",
			equivalentKey, f, fn, fields(e.Cond))}
	case !hasCitation(proof):
		v.equivNote = []string{fmt.Sprintf("  %s for %s:%s is refused: its proof cites no path:line or path:line-line", equivalentKey, f, fn)}
	default:
		v.allowed = append(v.allowed, fmt.Sprintf("mutant EQUIVALENT, allowed by %s (the guard stays in the code): %s:%s  if %s  -- %s",
			equivalentKey, f, fn, fields(e.Cond), proof))
		return true
	}
	return false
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
