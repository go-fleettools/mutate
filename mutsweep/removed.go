package main

// # A REFUSAL THE PUSH DELETES
//
// The gate (hook.go) judges the refusals a push has. It could not see one the
// push no longer has: delete the guard, and there is nothing left to sweep, so
// the survivor that would have refused the push is gone with it. The standing
// rule ("we do not go around a problem, we solve it") recorded this as its 5th,
// 7th and 10th occurrence -- a guard removed, or a tool deleted, to quiet this
// very tool. The waiver variable has a gate of its own (guard-bash, a REASON and
// not a boolean); this is the other half: the DELETION has one too.
//
// # WHAT IS "GONE", AND WHAT IS NOT
//
// For every non-test Go file the push modifies or deletes, the refusals of the
// BASE (the merge base with the remote's default branch) are read with the very
// walk the sweep uses (guardsOfFile), grouped by the function around them, and
// compared with the pushed tree. A refusal is the pair (function, condition
// text), never a line number, so reformatting and moving code around does not
// move it. A base refusal is NOT gone when the same function at HEAD still has a
// refusal with that condition, or when a function it calls (transitively, within
// the package at HEAD) has one: moving a check into a helper is the restructure
// the refusal text itself recommends, and refusing it would punish the fix.
//
// A condition EDITED in place (`n < 0` made `n < 1`) matches nothing by text, and
// is not a removal either: the function still has as many refusals of its own as
// it had, and the edited line is exactly what the sweep judges as a changed
// refusal. So the text match is followed by a count: the unmatched base refusals
// are answered one by one by the function's own refusals the base did not have,
// and only the rest are gone. A function that ends with fewer refusals of its own
// than it began with, once what moved into its callees is counted, lost one.
//
// ⚠ LIMITS, stated because a gate that overstates itself is the next lie:
//
//   - the condition is compared as TEXT (whitespace normalised). A check moved
//     into a helper under another name for its variables (`n < 0` becomes `v < 0`)
//     is read as deleted, and the remedy is a trailer with that reason. The
//     direction is deliberate: a false refusal costs a sentence in public, a false
//     allowance costs the guard.
//   - the count lets one thing through: deleting a guard while ADDING an unrelated
//     one to the same function reads as an edit. The new one is a changed refusal,
//     so it is swept and must be held, but the deletion is not seen.
//   - a callee is found by its NAME among the package's functions, so two types
//     with a method of one name are one candidate: this errs toward allowing.
//   - one level of the AST: a refusal whose `if` stops being a refusal (its body
//     no longer ends in a return) is gone, which is right, and one that becomes a
//     chain of `else if` is whatever guardsOfFile says it is.
//   - a function that no longer exists in the file leaves its refusals with it:
//     that is a removed feature or a rename, and is SAID to the user, not refused,
//     unless the same condition survives anywhere in the package. A whole deleted
//     file is read the same way. Judging those as deletions would refuse ordinary
//     cleanups, and a gate that has to be answered every day teaches answering.
//   - only the package's own directory at HEAD is looked at, so a check moved to
//     another package is not found, and is a removal here.
//   - the trailer is matched by file and function exactly as the refusal prints
//     them; it covers every refusal deleted from that function in this push.

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path"
	"sort"
	"strings"
)

// trailerKey is the commit trailer that answers a removal, in public.
const trailerKey = "Refusal-Removed"

// packageLevel names the refusals that sit in no function: a func literal in a
// package-level var.
const packageLevel = "(package level)"

// fnRefusals is one function's refusals and what it calls.
type fnRefusals struct {
	bare  string   // the name a call spells
	conds []string // the conditions of its refusals, as guardsOfIf renders them
	calls []string // the names it calls
}

// removal is one refusal of the base that the pushed tree no longer has.
type removal struct {
	file string // repo-relative, slash-separated
	fn   string // Name, or Type.Name for a method, whatever its receiver's pointer-ness
	cond string
}

func (r removal) String() string { return r.file + ":" + r.fn + "  if " + r.cond }

// trailerKeyOf is how a trailer names a removal.
func (r removal) trailerKeyOf() string { return r.file + ":" + r.fn }

// funcKey names a function the way a trailer does.
func funcKey(fd *ast.FuncDecl) string {
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return fd.Name.Name
	}
	recv := strings.TrimLeft(types.ExprString(fd.Recv.List[0].Type), "(*")
	recv, _, _ = strings.Cut(recv, "[")
	return strings.TrimRight(recv, ")") + "." + fd.Name.Name
}

// calleeName is the name a call spells, or "" for a call of anything else (a
// function literal, an index expression).
func calleeName(fun ast.Expr) string {
	switch f := fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	}
	return ""
}

// funcsOf groups the refusals of one file by their function.
func funcsOf(dir, name string, src []byte) (map[string]*fnRefusals, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path.Join(dir, name), src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	out := map[string]*fnRefusals{}
	get := func(key, bare string) *fnRefusals {
		if out[key] == nil {
			out[key] = &fnRefusals{bare: bare}
		}
		return out[key]
	}
	// Every file has its package level, empty or not: a file whose last
	// package-level refusal is deleted must still HAVE one to compare with.
	get(packageLevel, packageLevel)
	var decls []*ast.FuncDecl
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok {
			decls = append(decls, fd)
			fr := get(funcKey(fd), fd.Name.Name)
			ast.Inspect(fd, func(n ast.Node) bool {
				if c, ok := n.(*ast.CallExpr); ok {
					fr.calls = append(fr.calls, calleeName(c.Fun))
				}
				return true
			})
		}
	}
	for _, g := range guardsOfFile(dir, name, fset, f, src, false, false) {
		fr := out[packageLevel]
		for _, fd := range decls {
			if g.line >= fset.Position(fd.Pos()).Line && g.line <= fset.Position(fd.End()).Line {
				fr = get(funcKey(fd), fd.Name.Name)
			}
		}
		fr.conds = append(fr.conds, g.cond)
	}
	return out, nil
}

// calleeConds is the conditions of the refusals of every function fn calls,
// transitively, among the package's.
func calleeConds(fn *fnRefusals, byName map[string][]*fnRefusals) []string {
	var conds []string
	seen := map[*fnRefusals]bool{fn: true}
	for queue := []*fnRefusals{fn}; len(queue) > 0; queue = queue[1:] {
		for _, name := range queue[0].calls {
			for _, c := range byName[name] {
				if !seen[c] {
					seen[c] = true
					conds = append(conds, c.conds...)
					queue = append(queue, c)
				}
			}
		}
	}
	return conds
}

// removedFrom compares one file's base functions with the pushed ones. head is
// the file as pushed (nil when the push deletes it) and pkg every file of its
// package as pushed, head among them.
//
// gone is the refusals the push removed; left the ones that went with a function
// that no longer exists and are found nowhere else in the package.
func removedFrom(file string, base, head map[string]*fnRefusals, pkg []map[string]*fnRefusals) (gone, left []removal) {
	byName := map[string][]*fnRefusals{}
	have := map[string]bool{}
	for _, fns := range pkg {
		for _, fn := range fns {
			byName[fn.bare] = append(byName[fn.bare], fn)
			for _, c := range fn.conds {
				have[c] = true
			}
		}
	}
	keys := make([]string, 0, len(base))
	for k := range base {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		now, kept := head[key]
		if !kept {
			for _, c := range base[key].conds {
				if !have[c] {
					left = append(left, removal{file, key, c})
				}
			}
			continue
		}
		own, helped := map[string]int{}, map[string]int{}
		for _, c := range now.conds {
			own[c]++
		}
		for _, c := range calleeConds(now, byName) {
			helped[c]++
		}
		var unmatched []string
		for _, c := range base[key].conds {
			switch {
			case own[c] > 0:
				own[c]--
			case helped[c] > 0:
				helped[c]--
			default:
				unmatched = append(unmatched, c)
			}
		}
		// What `own` still holds is a refusal of this function that the base did
		// not have: a condition edited in place (`n < 0` made `n < 1`), or a new
		// guard. Each answers ONE unmatched refusal, so an edit is not a removal --
		// the sweep judges the edited line, which is the changed refusal -- while a
		// function that ends with fewer refusals than it began with has lost one.
		spare := 0
		for _, n := range own {
			spare += n
		}
		for _, c := range unmatched[min(spare, len(unmatched)):] {
			gone = append(gone, removal{file, key, c})
		}
	}
	return gone, left
}

// packageAt reads every non-test Go file of dir as HEAD holds it.
func packageAt(root, dir string) (map[string]map[string]*fnRefusals, error) {
	args := []string{"ls-tree", "--name-only", "HEAD"}
	if dir != "." {
		args = append(args, dir+"/")
	}
	list, err := gitOut(root, args...)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]*fnRefusals{}
	for _, n := range strings.Fields(string(list)) {
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		src, err := gitOut(root, "show", "HEAD:"+n)
		if err != nil {
			return nil, err
		}
		if out[n], err = funcsOf(dir, path.Base(n), src); err != nil {
			return nil, fmt.Errorf("%s: %v", n, err)
		}
	}
	return out, nil
}

// removalsIn is what the push removes from one file it modifies or deletes.
func removalsIn(root, base, f string) (gone, left []removal, err error) {
	old, err := gitOut(root, "show", base+":"+f)
	if err != nil {
		return nil, nil, err
	}
	if isGenerated(old) {
		return nil, nil, nil // regenerated, not edited: the generator is what holds it
	}
	dir := path.Dir(f)
	was, err := funcsOf(dir, path.Base(f), old)
	if err != nil {
		return nil, nil, err
	}
	pkg, err := packageAt(root, dir)
	if err != nil {
		return nil, nil, err
	}
	var all []map[string]*fnRefusals
	for _, fns := range pkg {
		all = append(all, fns)
	}
	gone, left = removedFrom(f, was, pkg[f], all)
	return gone, left, nil
}

// removalTrailers reads the Refusal-Removed trailers of the pushed commits:
// "<file>:<func>: <reason>" becomes the key "<file>:<func>" and the reason. A
// trailer without a reason answers nothing.
func removalTrailers(root, base string) (map[string]string, error) {
	out, err := gitOut(root, "log", "--format=%(trailers:key="+trailerKey+",valueonly,unfold)", base+"..HEAD")
	if err != nil {
		return nil, err
	}
	why := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		parts := strings.SplitN(line, ":", 3)
		if len(parts) == 3 && strings.TrimSpace(parts[2]) != "" {
			why[strings.TrimSpace(parts[0])+":"+strings.TrimSpace(parts[1])] = strings.TrimSpace(parts[2])
		}
	}
	return why, nil
}

// judgeRemoved fills v.removed, v.allowed and v.notes from what the push deletes.
func judgeRemoved(v *verdictOf, base string) {
	list, err := gitOut(v.root, "diff", "--name-only", "--no-renames", "--diff-filter=MD", base, "HEAD", "--", "*.go")
	if err != nil {
		v.unjudged = append(v.unjudged, "refusals removed: "+err.Error())
		return
	}
	var gone []removal
	for _, f := range judgedFiles(list) {
		g, left, err := removalsIn(v.root, base, f)
		if err != nil {
			v.unjudged = append(v.unjudged, f+": "+err.Error())
			continue
		}
		gone = append(gone, g...)
		for _, r := range left {
			v.notes = append(v.notes, "refusal left with its removed function: "+r.String())
		}
	}
	if len(gone) == 0 {
		return
	}
	why, err := removalTrailers(v.root, base)
	if err != nil {
		v.unjudged = append(v.unjudged, "refusals removed: "+err.Error())
		return
	}
	for _, r := range gone {
		if reason, ok := why[r.trailerKeyOf()]; ok {
			v.allowed = append(v.allowed, fmt.Sprintf("refusal REMOVED, allowed by %s: %s — %s", trailerKey, r, reason))
			continue
		}
		v.removed = append(v.removed, r)
	}
}
