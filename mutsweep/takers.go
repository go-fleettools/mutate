package main

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"go/types"
	"path"
	"slices"
	"strings"
	"sync"
)

// taker is a type of a file that may have methods it does not declare: a struct that
// embeds types, an alias, or a type defined from another. name is "" for a struct
// written in place. An interface is none: it holds no code of its own.
type taker struct {
	name string
	from []string // "Name" or "pkg.Name", sorted
	dot  bool     // the file has a dot import: a bare name may be of another package
	key  string   // all that says, in this file, whose methods those are (takersOf)
}

// takersOf lists the takers of f. Two of one key have the same methods while the types
// that other declarations of the package and other packages give them are the same. One of
// those that changes is a taker or a function declared anew itself; one that goes away
// uncovers what else has its name (uncovered). Of the two sorts of takers:
//   - one the package declares is alone of its name, and what it takes from is looked up
//     in the package and the imports: its key is its name, its form (type W X has not the
//     methods X declares, type W struct{ X } has), and the types with the import paths
//     that say which they are;
//   - one in a function, or written in place, has no name that tells it from others, and
//     may take from a type of the function: its key has the text of the whole declaration
//     of the package that holds it, without comments or layout.
func takersOf(f *ast.File) (out []taker) {
	dots := importedAs(f, ".")
	add := func(name, form, in string, from []ast.Expr) {
		tk := taker{name: name, dot: dots != ""}
		var of []string
		for _, e := range from {
			switch e := bareType(e).(type) {
			case *ast.Ident:
				tk.from = append(tk.from, e.Name)
				of = append(of, e.Name+" "+dots)
			case *ast.SelectorExpr:
				pkg := types.ExprString(e.X)
				tk.from = append(tk.from, pkg+"."+e.Sel.Name)
				of = append(of, pkg+"."+e.Sel.Name+" "+importedAs(f, pkg))
			}
		}
		if len(tk.from) > 0 {
			slices.Sort(tk.from)
			slices.Sort(of)
			tk.key = name + "\x00" + form + "\x00" + strings.Join(of, "\x00") + in
			out = append(out, tk)
		}
	}
	embedded := func(s *ast.StructType) (from []ast.Expr) {
		for _, f := range s.Fields.List {
			if len(f.Names) == 0 {
				from = append(from, f.Type)
			}
		}
		return from
	}
	named := map[*ast.StructType]bool{}
	for _, d := range declarations(f) {
		text := sync.OnceValue(func() string { return "\x00" + textOf(d) })
		ast.Inspect(d, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.TypeSpec:
				in := ""
				if ast.Node(n) != d {
					in = text()
				}
				if s, _ := ast.Unparen(n.Type).(*ast.StructType); s != nil {
					named[s] = true
					add(n.Name.Name, "struct", in, embedded(s))
				} else if n.Assign.IsValid() {
					add(n.Name.Name, "=", in, []ast.Expr{n.Type})
				} else {
					add(n.Name.Name, "", in, []ast.Expr{n.Type})
				}
			case *ast.StructType:
				if from := embedded(n); !named[n] && len(from) > 0 {
					add("", "struct", text(), from)
				}
			}
			return true
		})
	}
	return out
}

// declarations is what f declares, one by one: its functions, and each type, constant
// and variable of its groups.
func declarations(f *ast.File) (out []ast.Node) {
	for _, d := range f.Decls {
		g, _ := d.(*ast.GenDecl)
		if g == nil {
			out = append(out, d)
			continue
		}
		for _, s := range g.Specs {
			out = append(out, s)
		}
	}
	return out
}

// textOf is n printed without its positions, so that a comment or a line break more
// changes nothing.
func textOf(n ast.Node) string {
	var b strings.Builder
	printer.Fprint(&b, token.NewFileSet(), n)
	return b.String()
}

// importedAs is the paths f may know as pkg, sorted: the import given that name, else
// every one without a name, for a package may be called otherwise than its path, and
// one whose path does hold the name proves nothing about the others.
func importedAs(f *ast.File, pkg string) string {
	var named, unnamed []string
	for _, i := range f.Imports {
		switch {
		case i.Name != nil && i.Name.Name == pkg:
			named = append(named, i.Path.Value)
		case i.Name == nil && pkg != ".":
			unnamed = append(unnamed, i.Path.Value)
		}
	}
	for _, paths := range [][]string{named, unnamed} {
		if len(paths) > 0 {
			slices.Sort(paths)
			return strings.Join(paths, " ")
		}
	}
	return ""
}

// newTakers are the takers of now that draft did not have as they are, all of them
// when wider; inBase when from had them so and inBaseToo. One arrival is one type that
// a taker takes methods from.
func newTakers(file string, now, draft, from []taker, wider, inBaseToo bool) (out []arrival) {
	count := func(list []taker, key string) (n int) {
		for _, tk := range list {
			if tk.key == key {
				n++
			}
		}
		return n
	}
	for _, tk := range now {
		n := count(now, tk.key)
		if n <= count(draft, tk.key) && !wider {
			continue
		}
		inBase := n <= count(from, tk.key) && inBaseToo
		for _, of := range tk.from {
			if a := (arrival{file: file, name: tk.name, inBase: inBase, from: of, dot: tk.dot}); !slices.Contains(out, a) {
				out = append(out, a)
			}
		}
	}
	return out
}

// typeAt is a type of the package in dir.
type typeAt struct{ dir, name string }

// declAt is a name of the package in dir, declared under the build constraints tags
// (buildTags).
type declAt struct{ dir, name, tags string }

// declaredOn is the platforms on which some files declare a name that holds no code.
// Under constraints with a tag of their own those are not known: the one value then says
// that it is declared there, and only a declaration under the same ones covers it.
type declaredOn map[declAt][]bool

func (o declaredOn) add(file string, d builtDecls) {
	on := d.on
	if d.tags != "" {
		on = []bool{true}
	}
	if on != nil && !strings.HasSuffix(file, "_test.go") {
		for name := range d.plain {
			k := declAt{path.Dir(file), name, d.tags}
			o[k] = builtByEither(o[k], on)
		}
	}
}

// uncovered lists the takers of ref that may take from another type than they did though
// they are written as they were: a name that the package declared in the draft's version of
// the changed files (was), and does not on some platform in the head's (is), is that of a
// predeclared type again, or of one of a package imported with a dot. Of the predeclared
// ones error alone has a method. An exported name is asked of every file with a dot import,
// for it may be the package so imported that declared it.
func (t *trees) uncovered(ref string, was, is declaredOn) (out []arrival, err error) {
	var names, files []string
	dirs := map[string]bool{} // the packages that declared error
	for k, on := range was {
		if covers(is[k], on) {
			continue
		}
		if k.name == "error" {
			dirs[k.dir] = true
		} else if ast.IsExported(k.name) && !slices.Contains(names, k.name) {
			names = append(names, k.name)
		}
	}
	slices.Sort(names)
	lists := slices.Collect(slices.Chunk(names, lsChunk))
	if len(dirs) > 0 {
		lists = append(lists, []string{"error"})
	}
	for _, words := range lists {
		// git reads a pattern of several lines as one pattern a line. No file is read here:
		// they are all read at once below.
		_, err := t.fileWhere(ref, strings.Join(words, "\n"), nil, func(file string) bool {
			if (words[0] != "error" || dirs[path.Dir(file)]) && !strings.HasSuffix(file, "_test.go") && !slices.Contains(files, file) {
				files = append(files, file)
			}
			return false
		}, nil)
		if err != nil {
			return nil, err
		}
	}
	srcs, err := t.sources(ref, files)
	if err != nil {
		return nil, fmt.Errorf("the files that name a type no longer declared could not be read: %w", err)
	}
	for i, file := range files {
		own := dirs[path.Dir(file)]
		if f, err := parser.ParseFile(token.NewFileSet(), file, srcs[i], parser.ImportsOnly); err == nil && importedAs(f, ".") == "" && !own {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), file, srcs[i], parser.SkipObjectResolution)
		if err != nil {
			return nil, fmt.Errorf("%s could not be parsed", file)
		}
		for _, tk := range takersOf(f) {
			for _, of := range tk.from {
				if own && of == "error" || tk.dot && slices.Contains(names, of) {
					out = append(out, arrival{file: file, name: tk.name, from: of, dot: true})
				}
			}
		}
	}
	return out, nil
}

// sources is the text of each of the files in ref ("" is the working tree).
func (t *trees) sources(ref string, files []string) ([][]byte, error) {
	if ref == "" || len(files) == 0 {
		out := make([][]byte, len(files))
		for i, file := range files {
			var err error
			if out[i], err = (source{root: t.root}).read(file); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	list := make([]changedGo, len(files))
	for i, file := range files {
		list[i].file = file
	}
	at, err := t.baseBlobs(ref, list)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(files))
	for i, file := range files {
		ids[i] = at[file]
	}
	return t.blobs(ids)
}

// receivers is recv, and what the tree rev declares it an alias of in the package in
// dir, in turn: a method declared on an alias is a method of the type it names.
func (t *trees) receivers(rev, dir, recv string) ([]string, error) {
	all := []string{recv}
	for i := 0; i < len(all); i++ {
		_, err := t.fileWhere(rev, all[i], nil, func(file string) bool { return path.Dir(file) == dir }, func(f *ast.File) bool {
			ast.Inspect(f, func(n ast.Node) bool {
				s, _ := n.(*ast.TypeSpec)
				if s != nil && s.Name.Name == all[i] && s.Assign.IsValid() {
					if of, _ := bareType(s.Type).(*ast.Ident); of != nil && !slices.Contains(all, of.Name) {
						all = append(all, of.Name)
					}
				}
				return true
			})
			return false
		})
		if err != nil {
			return nil, err
		}
	}
	return all, nil
}

// carriers is from, and the types the tree rev gives the methods of one of them by
// embedding it, or by being it, in turn.
func (t *trees) carriers(rev string, from []typeAt) ([]typeAt, error) {
	for i := 0; i < len(from); i++ {
		of, in := from[i], ""
		_, err := t.fileWhere(rev, of.name, nil, func(file string) bool {
			in = path.Dir(file)
			return true
		}, func(f *ast.File) bool {
			names, _ := embedsOf(f, of.name, in == of.dir, "", func(string) bool { return false })
			for _, name := range names {
				if n := (typeAt{in, name}); !slices.Contains(from, n) {
					from = append(from, n)
				}
			}
			return false
		})
		if err != nil {
			return nil, err
		}
	}
	return from, nil
}

// ownTypes tells which packages of ref declare a type under a predeclared name. known
// holds the answers; err is the first that could not be had, and then none is given.
type ownTypes struct {
	t     *trees
	ref   string
	known map[typeAt]bool
	err   error
}

func (o *ownTypes) in(dir string) func(name string) bool {
	return func(name string) bool {
		k := typeAt{dir, name}
		if _, read := o.known[k]; !read && o.err == nil {
			at, err := o.t.fileWhere(o.ref, name, nil, func(file string) bool { return path.Dir(file) == dir }, func(f *ast.File) bool {
				found := false
				ast.Inspect(f, func(n ast.Node) bool {
					s, _ := n.(*ast.TypeSpec)
					found = found || s != nil && s.Name.Name == name
					return true
				})
				return found
			})
			if o.err = err; err == nil {
				o.known[k] = at != ""
			}
		}
		return o.known[k]
	}
}

// takenAnew says which type of the head may have the lost method from another one since
// the draft: it did not take methods from there then (newTakers). One the base has too
// counts only when it had the method in the draft (held) or has no name to tell that by,
// and one of a test file never: no guard is swept there, so nothing lost was called from
// one. recvs are the receivers, which lost it: a type that takes from them alone has it
// no more. on is that of stillNamed.
func (t *trees) takenAnew(own *ownTypes, news []arrival, lost funcRef, recvs []string, held []typeAt, on []bool) (string, error) {
	for _, a := range news {
		dir := path.Dir(a.file)
		if a.from == "" || a.inBase && a.name != "" && !slices.Contains(held, typeAt{dir, a.name}) || strings.HasSuffix(a.file, "_test.go") {
			continue
		}
		if !a.dot && dir == path.Dir(lost.file) && slices.Contains(recvs, a.from) {
			continue
		}
		var of ast.Expr = ast.NewIdent(a.from)
		if pkg, name, foreign := strings.Cut(a.from, "."); foreign {
			of = &ast.SelectorExpr{X: ast.NewIdent(pkg), Sel: ast.NewIdent(name)}
		}
		may := mayGive(of, lost.name, ast.IsExported(lost.name), own.in(dir))
		if own.err == nil && !may {
			continue
		}
		at, err := t.platformsAt(own.ref, a.file)
		if err = cmp.Or(own.err, err); err != nil {
			return "", err
		}
		if !apart(on, at) {
			return "the function may live on: " + cmp.Or(a.name, "a struct") + " of " + a.file + " may now take " + lost.name + " from " + a.from, nil
		}
	}
	return "", nil
}
