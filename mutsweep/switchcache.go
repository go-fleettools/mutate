package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// pkgEntry is one package of one directory, read and type-checked ONCE (#91 N3): a
// push to a package of N files asks about each of them, and a read and a check for
// each would be N of each.
type pkgEntry struct {
	files map[string]*ast.File // by file name
	srcs  map[string][]byte    // the bytes each was parsed from
	info  *types.Info          // nil when the package did not check
}

// pkgCache holds the entries for the life of the process. The signature (names,
// sizes and times of the directory's files) is what an entry was built for, so a
// directory that changes is read again; the count is bounded because a directory is
// untrusted input and a process may be asked about many.
var pkgCache = struct {
	sync.Mutex
	sig map[string]string
	ent map[string]*pkgEntry
}{sig: map[string]string{}, ent: map[string]*pkgEntry{}}

const pkgCacheMax = 64

// packageOf is the entry for the package called name in the directory of p, nil when
// p is not one of its files (a file the native build leaves out, a file that cannot
// be read): the caller then reads the package for that file alone.
//
// BOUND, stated and tested: the entry holds the first siblingFiles+1 names of the
// directory in name order, the same bound a read of one file alone puts on its
// siblings. A file beyond them has no entry and is read, with the bounded siblings it
// has there, once for each time it is asked about: the cost of a directory that is
// untrusted input is capped, a package of more files is slower, never unbounded.
func packageOf(dir, p, name string) *pkgEntry {
	where := filepath.Dir(filepath.Join(dir, p))
	ents, _ := os.ReadDir(where) // a directory that cannot be read has no siblings
	var sig strings.Builder
	var names []string
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		if len(names) > siblingFiles {
			break
		}
		names = append(names, n)
		if fi, err := e.Info(); err == nil {
			fmt.Fprintf(&sig, "%s|%d|%d\n", n, fi.Size(), fi.ModTime().UnixNano())
		}
	}
	key := where + "\x00" + name
	pkgCache.Lock()
	defer pkgCache.Unlock()
	ent, have := pkgCache.ent[key]
	if !have || pkgCache.sig[key] != sig.String() {
		if len(pkgCache.ent) >= pkgCacheMax {
			clear(pkgCache.ent)
			clear(pkgCache.sig)
		}
		ent = buildPackage(where, name, names)
		pkgCache.ent[key], pkgCache.sig[key] = ent, sig.String()
	}
	if ent.files[filepath.Base(p)] == nil {
		return nil
	}
	return ent
}

func buildPackage(where, name string, names []string) *pkgEntry {
	pkgInfoRuns.Add(1)
	fset := token.NewFileSet()
	ent := &pkgEntry{files: map[string]*ast.File{}, srcs: map[string][]byte{}}
	var files []*ast.File
	for _, n := range names {
		full := filepath.Join(where, n)
		text := readSibling(full)
		if text == nil {
			continue
		}
		f, err := parser.ParseFile(fset, full, text, parser.ParseComments)
		if err != nil || f.Name.Name != name || platformFile(n, f) {
			continue
		}
		ent.files[n], ent.srcs[n] = f, text
		files = append(files, f)
	}
	ent.info = checkedInfo(name, fset, files)
	return ent
}

// typedInfo is what the type checker says of f, read from the package's cached check
// when f is what the directory holds under that name, and for f alone otherwise: a
// source that is not the file on disk (another revision of it) is never typed against
// the cached siblings of this one.
func typedInfo(dir, p string, fset *token.FileSet, f *ast.File, src []byte) *types.Info {
	if ent := packageOf(dir, p, f.Name.Name); ent != nil && bytes.Equal(ent.srcs[filepath.Base(p)], src) {
		return translate(ent.info, ent.files[filepath.Base(p)], f)
	}
	return pkgInfo(dir, p, fset, f)
}

// translate carries what was recorded for the nodes of one parse of a file to the
// nodes of another parse of the same bytes, in the order the walk meets them. A walk
// that does not find the same number of expressions is no answer: nil.
func translate(info *types.Info, from, to *ast.File) *types.Info {
	if info == nil {
		return nil
	}
	nodes := func(f *ast.File) (out []ast.Node) {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n.(type) {
			case nil:
			case *ast.Comment, *ast.CommentGroup:
				return false // a parse may or may not keep comments: they carry no type
			default:
				out = append(out, n)
			}
			return true
		})
		return out
	}
	a, b := nodes(from), nodes(to)
	if len(a) != len(b) {
		return nil
	}
	out := newInfo()
	for i := range a {
		if e, ok := a[i].(ast.Expr); ok {
			if tv, ok := info.Types[e]; ok {
				out.Types[b[i].(ast.Expr)] = tv
			}
		}
		if id, ok := a[i].(*ast.Ident); ok {
			if obj, ok := info.Uses[id]; ok {
				out.Uses[b[i].(*ast.Ident)] = obj
			}
			if obj, ok := info.Defs[id]; ok {
				out.Defs[b[i].(*ast.Ident)] = obj
			}
		}
		if obj, ok := info.Implicits[a[i]]; ok {
			out.Implicits[b[i]] = obj
		}
	}
	return out
}
