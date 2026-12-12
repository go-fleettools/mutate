package main

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strings"
)

// A call is resolved to the function it runs by the type checker (go/types: Info.Uses
// names the object an identifier refers to, Info.Selections the method a x.m is),
// never by the name it spells: a local variable or a parameter named like a helper
// is not the helper, and os.Getenv is not a method named Getenv. What cannot be
// resolved (an import, a type the files read do not declare) is no call: the guard
// it would have moved then counts as removed.

// noImports refuses every import. The checker goes on, with a package of no
// members for the name: what it holds is not this package's to call.
type noImports struct{}

func (noImports) Import(string) (*types.Package, error) { return nil, errors.New("not read") }

// liveCalls calls visit for each call of n that can run: not one under an `if` whose
// condition no input makes true (or the `else` of one no input makes false), and not
// one in a function literal, unless the literal is called where it is written.
func liveCalls(n ast.Node, visit func(*ast.CallExpr)) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.CallExpr:
			visit(x)
			if lit, ok := ast.Unparen(x.Fun).(*ast.FuncLit); ok {
				liveCalls(lit.Body, visit)
			}
		case *ast.IfStmt:
			if !alwaysFalse(x.Cond) && !alwaysTrue(x.Cond) {
				return true
			}
			rest := []ast.Node{x.Cond}
			if x.Init != nil {
				rest = append(rest, x.Init)
			}
			if alwaysTrue(x.Cond) {
				rest = append(rest, x.Body)
			} else if x.Else != nil {
				rest = append(rest, x.Else)
			}
			for _, r := range rest {
				liveCalls(r, visit)
			}
			return false
		}
		return true
	})
}

// calleeOf is the function or method a call runs, as the checker resolved it, or nil.
func calleeOf(info *types.Info, call *ast.CallExpr) *types.Func {
	fun := ast.Unparen(call.Fun)
	for { // an explicit instantiation, f[T](x) or f[T, U](x), calls f
		switch f := fun.(type) {
		case *ast.IndexExpr:
			fun = ast.Unparen(f.X)
			continue
		case *ast.IndexListExpr:
			fun = ast.Unparen(f.X)
			continue
		}
		break
	}
	var obj types.Object
	switch f := fun.(type) {
	case *ast.Ident:
		obj = info.Uses[f]
	case *ast.SelectorExpr:
		// A qualified identifier (os.Getenv) has no selection: it is another package's.
		if sel := info.Selections[f]; sel != nil && sel.Kind() != types.FieldVal {
			obj = sel.Obj()
		}
	}
	fn, _ := obj.(*types.Func)
	if fn == nil {
		return nil
	}
	return fn.Origin()
}

// callEdges is, for the files of one directory (repo-relative path -> bytes), the
// functions each function calls: "file NUL function key" -> the same of every
// function it runs. Where a name is declared in several files (one per platform)
// each is a target: the graph asks of each whether it is built wherever the caller is.
func callEdges(srcs map[string][]byte) map[string][]string {
	fset := token.NewFileSet()
	byPkg := map[string][]*ast.File{}
	for _, name := range slices.Sorted(maps.Keys(srcs)) {
		if f, err := parser.ParseFile(fset, name, srcs[name], parser.SkipObjectResolution); err == nil {
			byPkg[f.Name.Name] = append(byPkg[f.Name.Name], f)
		}
	}
	out := map[string][]string{}
	for _, pkgName := range slices.Sorted(maps.Keys(byPkg)) {
		files := byPkg[pkgName]
		info := &types.Info{Uses: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
		conf := types.Config{Importer: noImports{}, Error: func(error) {}, FakeImportC: true, DisableUnusedImportCheck: true}
		conf.Check(pkgName, fset, files, info) // what does not check leaves its identifiers unresolved
		declared := map[token.Pos]string{}     // where a function is named -> its key
		twins := map[string][]string{}         // funcKey -> every file's copy of it
		for _, f := range files {
			for _, d := range f.Decls {
				if fd, ok := d.(*ast.FuncDecl); ok {
					key := fset.Position(f.Pos()).Filename + "\x00" + funcKey(fd)
					declared[fd.Name.Pos()] = funcKey(fd)
					twins[funcKey(fd)] = append(twins[funcKey(fd)], key)
				}
			}
		}
		for _, f := range files {
			for _, d := range f.Decls {
				fd, ok := d.(*ast.FuncDecl)
				if !ok || fd.Body == nil {
					continue
				}
				seen := map[string]bool{}
				liveCalls(fd.Body, func(c *ast.CallExpr) {
					if fn := calleeOf(info, c); fn != nil {
						for _, k := range twins[declared[fn.Pos()]] {
							seen[k] = true
						}
					}
				})
				if len(seen) > 0 {
					out[fset.Position(f.Pos()).Filename+"\x00"+funcKey(fd)] = slices.Sorted(maps.Keys(seen))
				}
			}
		}
	}
	return out
}

// fileOf is the file of a function key (file NUL function).
func fileOf(fn string) string { f, _, _ := strings.Cut(fn, "\x00"); return f }
