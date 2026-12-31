package main

import (
	"errors"
	"fmt"
	"go/ast"
	"path"
	"slices"
	"strings"
)

// What anotherTook adds to the functions a lost one may live on as, before what
// lostCaller says.
const callersChanged = " (every new function that holds code counts, none was matched with it), and its callers do not tell which the new guard stands for: "

// What lostCaller says when nothing but the lost function names it.
const noCaller = "no other declaration names it"

// manyShare says whether a file may hold several functions under the key of name
// ("file\x00key"): every init, and every function named _, has the key of the others.
func manyShare(name string) bool {
	return nameOf(name) == "init" || bareName(nameOf(name)) == "_"
}

// anotherTook says what of the head may be the lost function fn, though the head has one
// under its name ("" when nothing may). A name can be given again: the function renamed
// without its guard, and a new one that holds a guard put under the first name. The new
// guard stands for the lost one only to those who still reach it. This compares texts: it
// is a precaution that can only withdraw the excuse of the guard it is asked about, and ""
// does not prove which function is which. A function is known by its name, and who calls
// it is for the review to read.
//
//   - a declaration of the same bare name elsewhere, new since a version of the lost
//     guard, may be what the callers now reach, whatever their text;
//   - any other new function may be the lost one renamed, unless every declaration that
//     named the lost one is in the head as it was (sameCallers): nothing then shows that
//     the callers were sent to it.
//
// Each is asked of every tree of revs, the versions of the lost guard. The lost function
// is never of a test file, whose guards nothing reads (judgedFilesZ, goTree), and nothing
// else can reach what a test file declares.
func (t *trees) anotherTook(h *headRead, revs []string, moves [][2]string, fn string) string {
	names := aliases(moves, fn)
	for _, rev := range revs {
		s := t.funcGone(h, rev, moves, fn)
		if s.unread != "" {
			return s.unread
		}
		twins := slices.DeleteFunc(slices.Clone(s.sameName), func(r funcRef) bool {
			key := strings.TrimPrefix(r.recv+"."+r.name, ".")
			// No build holds two functions of one name in a package, and the new guard is
			// built wherever the lost one was (headReplaces): such a one is in other builds.
			return strings.HasSuffix(r.file, "_test.go") || slices.ContainsFunc(names, func(name string) bool {
				return samePackageFunc(name, r.file+"\x00"+key)
			})
		})
		if len(twins) > 0 {
			return mayLiveOn(twins)
		}
		if len(s.renamed) == 0 {
			continue
		}
		at := map[[2]string][]string{}
		same, err := t.sameCallers(h, rev, names, at)
		if err != nil {
			return err.Error()
		}
		if !same {
			return mayLiveOn(s.renamed) + callersChanged + lostCaller(at, rev, h.ref)
		}
	}
	return ""
}

// lostCaller says, once sameCallers has answered no, which caller of the tree rev is not
// in the head as it was, from where callers found each (at). It reads nothing more: what
// is read is bounded for the whole push (maxWork), and words must not use it up.
func lostCaller(at map[[2]string][]string, rev, head string) string {
	var lost []string
	for of, was := range at {
		is := at[[2]string{head, of[1]}]
		if of[0] != rev || len(is) >= len(was) {
			continue
		}
		// More than the head has, so some are left once its own are taken out.
		for _, same := range is {
			if i := slices.Index(was, same); i >= 0 {
				was = slices.Delete(was, i, i+1)
			}
		}
		lost = append(lost, was...)
	}
	if len(lost) == 0 {
		return noCaller
	}
	return slices.Min(lost) + " is not in the head as it was"
}

// sameCallers says whether something in the tree rev names the function known by names
// ("file\x00key"), and all that does is in the head as it was: the same text, but for
// comments, in the same package and in the same builds. Test files are not asked. Where
// the callers it compares are is added to at (callers).
func (t *trees) sameCallers(h *headRead, rev string, names []string, at map[[2]string][]string) (bool, error) {
	list, listErr := t.changedSince(rev, h.ref)
	changed := map[string]bool{}
	for _, c := range list {
		changed[c.file] = true
	}
	in := func(want bool) func(string) bool {
		return func(file string) bool {
			return changed[file] == want && !strings.HasSuffix(file, "_test.go")
		}
	}
	var words []string
	for _, name := range names {
		words = append(words, bareName(nameOf(name)))
	}
	slices.Sort(words)
	found := false
	for _, word := range slices.Compact(words) {
		was, wasErr := t.callers(rev, word, names, in(true), false, at)
		is, isErr := t.callers(h.ref, word, names, in(true), false, at)
		// One is enough of the files that did not change.
		still, stillErr := t.callers(rev, word, names, in(false), true, map[[2]string][]string{})
		if err := errors.Join(listErr, wasErr, isErr, stillErr); err != nil {
			return false, err
		}
		for key, n := range was {
			if is[key] < n {
				return false, nil
			}
		}
		found = found || len(was)+len(still) > 0
	}
	return found, nil
}

// callers counts the declarations of the files of ref that in accepts which name word,
// but for those that are the function known by names: by package, text and builds. With
// first it stops at the first file that has one. Where each is is added to at, under ref
// and what it is counted by, after word.
func (t *trees) callers(ref, word string, names []string, in func(string) bool, first bool, at map[[2]string][]string) (map[string]int, error) {
	out := map[string]int{}
	var file string
	var unread error
	_, err := t.fileWhere(ref, word, nil, func(f string) bool {
		file = f // the one the next call is about
		return in(f)
	}, func(f *ast.File) bool {
		var src []byte
		if unread = t.count(); unread == nil {
			src, unread = source{root: t.root, ref: ref}.read(file)
		}
		for _, d := range declarations(f) {
			fd, _ := d.(*ast.FuncDecl)
			if fd != nil && slices.Contains(names, file+"\x00"+funcKey(fd)) || !namesIt(d, word) {
				continue
			}
			where := file
			if fd != nil {
				where = refOf(file, funcKey(fd)).String()
			}
			key := strings.Join([]string{path.Dir(file), f.Name.Name, textOf(d), fmt.Sprint(platformsOf(file, src)), buildTags(file, src)}, "\x00")
			out[key]++
			of := [2]string{ref, word + "\x00" + key}
			at[of] = append(at[of], where)
		}
		return unread != nil || first && len(out) > 0
	})
	return out, errors.Join(err, unread)
}

// namesIt says whether the declaration d holds word as an identifier, other than as the
// name of the function it declares.
func namesIt(d ast.Node, word string) bool {
	fd, _ := d.(*ast.FuncDecl)
	found := false
	ast.Inspect(d, func(n ast.Node) bool {
		id, _ := n.(*ast.Ident)
		found = found || id != nil && id.Name == word && (fd == nil || id != fd.Name)
		return !found
	})
	return found
}
