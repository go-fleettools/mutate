package main

import (
	"cmp"
	"go/ast"
	"go/types"
	"path"
	"slices"
	"strings"
)

// taker is a type of a file that may have methods it does not declare: a struct that
// embeds types, an alias, or a type defined from another. name is "" for a struct
// written in place. An interface is none: it holds no code of its own.
type taker struct {
	name string
	from []string // "Name" or "pkg.Name", sorted
	dot  bool     // the file has a dot import: a bare name may be of another package
	key  string   // name and from, with the import paths that say which types those are
}

// takersOf lists the takers of f.
func takersOf(f *ast.File) (out []taker) {
	dots := importedAs(f, ".")
	add := func(name string, from []ast.Expr) {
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
			tk.key = name + "\x00" + strings.Join(of, "\x00")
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
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.TypeSpec:
			if s, _ := ast.Unparen(n.Type).(*ast.StructType); s != nil {
				named[s] = true
				add(n.Name.Name, embedded(s))
			} else {
				add(n.Name.Name, []ast.Expr{n.Type})
			}
		case *ast.StructType:
			if !named[n] {
				add("", embedded(n))
			}
		}
		return true
	})
	return out
}

// importedAs is the paths f may know as pkg, sorted: the import given that name, else
// those without a name whose path holds it, else every one without a name, for a
// package may be called otherwise than its path.
func importedAs(f *ast.File, pkg string) string {
	var named, like, others []string
	for _, i := range f.Imports {
		switch {
		case i.Name != nil && i.Name.Name == pkg:
			named = append(named, i.Path.Value)
		case i.Name == nil && strings.Contains(i.Path.Value, pkg):
			like = append(like, i.Path.Value)
		case i.Name == nil:
			others = append(others, i.Path.Value)
		}
	}
	if pkg == "." {
		like, others = nil, nil
	}
	for _, paths := range [][]string{named, like, others} {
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
// counts only when it had the method in the draft (held), and one of a test file never:
// no guard is swept there, so nothing lost was called from one. recvs are the receivers,
// which lost it: a type that takes from them alone has it no more. on is that of
// stillNamed.
func (t *trees) takenAnew(own *ownTypes, news []arrival, lost funcRef, recvs []string, held []typeAt, on []bool) (string, error) {
	for _, a := range news {
		dir := path.Dir(a.file)
		if a.from == "" || a.inBase && !slices.Contains(held, typeAt{dir, a.name}) || strings.HasSuffix(a.file, "_test.go") {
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
