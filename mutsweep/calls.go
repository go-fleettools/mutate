package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strings"
	"time"
)

// A call is resolved to the function it runs by the type checker (go/types: Info.Uses
// names the object an identifier refers to, Info.Selections the method a x.m is),
// never by the name it spells: a local variable or a parameter named like a helper
// is not the helper, and os.Getenv is not a method named Getenv. What cannot be
// resolved (an import, a type the files read do not declare) is no call: the guard
// it would have moved then counts as removed.
//
// ⛔ The checker runs on the PUSHER's bytes, so its cost is the pusher's to choose.
// go/types names an instance of a generic function by the spelling of its type
// arguments, and a result type that spells its type parameter twice
// (func p[T any](x T) struct{ l, r T }) doubles that spelling at each nested call:
// 170 bytes of source cost 1.3 ms, 242 bytes 2.2 s and 168 MB, and a few more
// outlast the host's kill, which ALLOWS. So a package is not checked where its
// syntax shows that growth (bombed), and what is checked is checked under
// checkBudget: a package that is not read is an error, UNREAD, and refused.

// checkBudget is how long the type checker may run on one package. An honest
// package checks in milliseconds; a push whose package does not is not judged.
var checkBudget = 5 * time.Second

// noImports refuses every import. The checker goes on, with a package of no
// members for the name: what it holds is not this package's to call.
type noImports struct{}

func (noImports) Import(string) (*types.Package, error) { return nil, errors.New("not read") }

// typeParamsOf are the names of the type parameters a function declares, its own
// and its receiver's.
func typeParamsOf(fd *ast.FuncDecl) []string {
	var names []string
	if fd.Type.TypeParams != nil {
		for _, f := range fd.Type.TypeParams.List {
			for _, n := range f.Names {
				names = append(names, n.Name)
			}
		}
	}
	if fd.Recv != nil && len(fd.Recv.List) == 1 {
		t := ast.Unparen(fd.Recv.List[0].Type)
		if s, ok := t.(*ast.StarExpr); ok {
			t = ast.Unparen(s.X)
		}
		var idx []ast.Expr
		switch x := t.(type) {
		case *ast.IndexExpr:
			idx = []ast.Expr{x.Index}
		case *ast.IndexListExpr:
			idx = x.Indices
		}
		for _, e := range idx {
			if id, ok := e.(*ast.Ident); ok {
				names = append(names, id.Name)
			}
		}
	}
	return names
}

// spellings counts how many times name is spelled in the type expression e
// (a qualified x.name is another package's, not the parameter).
//
// `struct{ l, r T }` and `func(a, b T)` spell T twice in the type they name though
// the syntax writes it once: a field list counts its type once per name.
func spellings(e ast.Expr, name string) int {
	n := 0
	fields := func(fl *ast.FieldList) {
		if fl == nil {
			return
		}
		for _, f := range fl.List {
			n += max(1, len(f.Names)) * spellings(f.Type, name)
		}
	}
	ast.Inspect(e, func(x ast.Node) bool {
		switch x := x.(type) {
		case *ast.StructType:
			fields(x.Fields)
			return false
		case *ast.FuncType:
			fields(x.Params)
			fields(x.Results)
			return false
		case *ast.SelectorExpr:
			n += spellings(x.X, name)
			return false
		case *ast.Ident:
			if x.Name == name {
				n++
			}
		}
		return true
	})
	return n
}

// bombed says why the files are not type-checked, or "": a generic function or
// method that spells one of its type parameters twice in a single result type, and
// that the package calls from two places or more, can be nested into a type whose
// spelling doubles with each call (see above). One call site cannot nest it.
func bombed(files []*ast.File) string {
	grows := map[string]string{} // function name -> the parameter it spells twice
	for _, f := range files {
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Type.Results == nil {
				continue
			}
			for _, tp := range typeParamsOf(fd) {
				for _, r := range fd.Type.Results.List {
					if spellings(r.Type, tp) > 1 {
						grows[fd.Name.Name] = tp
					}
				}
			}
		}
	}
	sites := map[string]int{}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				fun := ast.Unparen(c.Fun)
				for {
					switch x := fun.(type) {
					case *ast.IndexExpr:
						fun = ast.Unparen(x.X)
						continue
					case *ast.IndexListExpr:
						fun = ast.Unparen(x.X)
						continue
					}
					break
				}
				name := ""
				switch x := fun.(type) {
				case *ast.Ident:
					name = x.Name
				case *ast.SelectorExpr:
					name = x.Sel.Name
				}
				if _, ok := grows[name]; ok {
					sites[name]++
				}
			}
			return true
		})
	}
	for _, name := range slices.Sorted(maps.Keys(grows)) {
		if sites[name] > 1 {
			return fmt.Sprintf("%s spells its type parameter %s twice in one result type and is called from %d places: nested, its instances' names double at each call, and the type checker's cost with them",
				name, grows[name], sites[name])
		}
	}
	return ""
}

// runChecker is the type checker itself. It is a variable so that a test can hold the
// checker, which makes the budget spent by construction instead of by a clock tick.
var runChecker = func(conf *types.Config, pkgName string, fset *token.FileSet, files []*ast.File, info *types.Info) {
	conf.Check(pkgName, fset, files, info)
}

// checked runs the type checker on a package under checkBudget. A checker that is
// not done by then is left to finish unobserved (go/types cannot be cancelled),
// and what it filled in is not read: the caller refuses.
func checked(pkgName string, fset *token.FileSet, files []*ast.File, info *types.Info) error {
	if why := bombed(files); why != "" {
		return fmt.Errorf("package %s is not type-checked: %s", pkgName, why)
	}
	conf := types.Config{Importer: noImports{}, Error: func(error) {}, FakeImportC: true, DisableUnusedImportCheck: true}
	// Both package variables are read here, once, before the goroutine starts: the
	// checker that outlives its budget must not read them again.
	run, budget := runChecker, checkBudget
	done := make(chan any, 1)
	go func() {
		defer func() { done <- recover() }()
		run(&conf, pkgName, fset, files, info) // what does not check leaves its identifiers unresolved
	}()
	timer := time.NewTimer(budget)
	defer timer.Stop()
	select {
	case r := <-done:
		if r != nil {
			return fmt.Errorf("package %s: the type checker failed: %v", pkgName, r)
		}
		return nil
	case <-timer.C:
		return fmt.Errorf("package %s: the type checker took over %v and was stopped", pkgName, budget)
	}
}

// walker reads the statements of a function for the calls that can run.
type walker struct {
	info  *types.Info
	visit func(*ast.CallExpr)
	root  ast.Node // the code liveCalls was asked about, where a variable is looked for
}

// liveCalls calls visit for each call of n that can run. Not live, so not visited,
// and decided where the syntax and the constants of info (nil: none) show it:
//   - one under an `if` whose condition no input makes true, or the `else` of one
//     no input makes false, and the body of a `for` whose condition is never true;
//   - one under a `case` that no value reaches (a constant false, or a constant that
//     is not the switch's constant), and the right of a `false &&` or a `true ||`;
//   - one after a statement that ends the flow of its block (a terminating
//     statement, https://go.dev/ref/spec#Terminating_statements, or break, continue,
//     goto, fallthrough);
//   - one in a `go` statement that does not start a function literal, and one in a
//     function literal, unless the literal is called, started or deferred where it
//     is written, or ESCAPES: passed as an argument, returned, put in a composite
//     or a field (cobra's RunE), or kept in a variable that is later called,
//     passed, returned or stored. A discarded literal, or one in a variable nothing
//     hands on, is dead code.
//
// When it is not shown, the call is live: honest code calls its helpers under
// conditions of its input. The doubt that matters is the other way, and a call
// that is not run but read as live is a refusal that is dropped.
func liveCalls(info *types.Info, n ast.Node, visit func(*ast.CallExpr)) {
	w := walker{info, visit, n}
	w.walk(n)
}

func (w walker) walk(n ast.Node) {
	if n == nil {
		return
	}
	ast.Inspect(n, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			return false // live only where a parent below says it escapes
		case *ast.GoStmt:
			if lit, ok := ast.Unparen(x.Call.Fun).(*ast.FuncLit); ok {
				w.walk(lit.Body) // started where it is written
			}
			return false
		case *ast.CallExpr:
			w.visit(x)
			if lit, ok := ast.Unparen(x.Fun).(*ast.FuncLit); ok {
				w.walk(lit.Body)
			}
			for _, a := range x.Args {
				w.escaped(a)
			}
		case *ast.CompositeLit:
			for _, e := range x.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok {
					e = kv.Value
				}
				w.escaped(e)
			}
		case *ast.ReturnStmt:
			for _, r := range x.Results {
				w.escaped(r)
			}
		case *ast.AssignStmt:
			w.assigned(x.Lhs, x.Rhs)
		case *ast.ValueSpec:
			names := make([]ast.Expr, len(x.Names))
			for i, id := range x.Names {
				names[i] = id
			}
			w.assigned(names, x.Values)
		case *ast.BinaryExpr:
			if (x.Op == token.LAND && w.isFalse(x.X)) || (x.Op == token.LOR && w.isTrue(x.X)) {
				w.walk(x.X)
				return false
			}
		case *ast.BlockStmt:
			w.list(x.List)
			return false
		case *ast.CaseClause:
			for _, e := range x.List {
				w.walk(e)
			}
			w.list(x.Body)
			return false
		case *ast.CommClause:
			if x.Comm != nil {
				w.walk(x.Comm)
			}
			w.list(x.Body)
			return false
		case *ast.IfStmt:
			if x.Init != nil {
				w.walk(x.Init)
			}
			w.walk(x.Cond)
			if !w.isFalse(x.Cond) {
				w.walk(x.Body)
			}
			if x.Else != nil && !w.isTrue(x.Cond) {
				w.walk(x.Else)
			}
			return false
		case *ast.ForStmt:
			if x.Init != nil {
				w.walk(x.Init)
			}
			if x.Cond != nil {
				w.walk(x.Cond)
				if w.isFalse(x.Cond) {
					return false
				}
			}
			if x.Post != nil {
				w.walk(x.Post)
			}
			w.walk(x.Body)
			return false
		case *ast.SwitchStmt:
			if x.Init != nil {
				w.walk(x.Init)
			}
			if x.Tag != nil {
				w.walk(x.Tag)
			}
			for i, c := range x.Body.List {
				cc := c.(*ast.CaseClause)
				for _, e := range cc.List {
					w.walk(e)
				}
				if !w.unreached(x, i) {
					w.list(cc.Body)
				}
			}
			return false
		}
		return true
	})
}

// escaped walks the body of e when e is a function literal that is handed on
// where it is written (an argument, a returned value, a field of a composite).
func (w walker) escaped(e ast.Expr) {
	if lit, ok := ast.Unparen(e).(*ast.FuncLit); ok {
		w.walk(lit.Body)
	}
}

// assigned walks the body of each function literal of rhs that escapes: one
// stored in a field, an element or a map (not a name), or in a variable that is
// used afterwards as a callee, an argument, a returned value or a field. A
// literal that is discarded, or kept in a variable nothing hands on, is dead.
// When the analysis cannot tell (no object for the name), it is not live.
func (w walker) assigned(lhs, rhs []ast.Expr) {
	if len(lhs) != len(rhs) {
		return
	}
	for i, r := range rhs {
		lit, ok := ast.Unparen(r).(*ast.FuncLit)
		if !ok {
			continue
		}
		switch l := ast.Unparen(lhs[i]).(type) {
		case *ast.SelectorExpr, *ast.IndexExpr:
			w.walk(lit.Body)
		case *ast.Ident:
			if l.Name != "_" && w.handedOn(l) {
				w.walk(lit.Body)
			}
		}
	}
}

// objOf names the variable id stands for: by the type information when there is
// some, else by the resolution the parser did. nil when neither tells.
func (w walker) objOf(id *ast.Ident) any {
	if w.info != nil {
		if o := w.info.ObjectOf(id); o != nil {
			return o
		}
		return nil
	}
	if id.Obj != nil { //nolint:staticcheck // the parser's own resolution is all there is without types
		return id.Obj //nolint:staticcheck
	}
	return nil
}

// handedOn says the variable v is, somewhere in the walked code, called, passed
// as an argument, returned, or stored in a composite or a field.
func (w walker) handedOn(v *ast.Ident) bool {
	want := w.objOf(v)
	if want == nil || w.root == nil {
		return false
	}
	is := func(e ast.Expr) bool {
		id, ok := ast.Unparen(e).(*ast.Ident)
		return ok && id != v && w.objOf(id) == want
	}
	found := false
	ast.Inspect(w.root, func(n ast.Node) bool {
		if found {
			return false
		}
		switch x := n.(type) {
		case *ast.CallExpr:
			found = is(x.Fun)
			for _, a := range x.Args {
				found = found || is(a)
			}
		case *ast.ReturnStmt:
			for _, r := range x.Results {
				found = found || is(r)
			}
		case *ast.CompositeLit:
			for _, e := range x.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok {
					e = kv.Value
				}
				found = found || is(e)
			}
		case *ast.AssignStmt:
			if len(x.Lhs) == len(x.Rhs) {
				for i, r := range x.Rhs {
					switch ast.Unparen(x.Lhs[i]).(type) {
					case *ast.SelectorExpr, *ast.IndexExpr:
						found = found || is(r)
					}
				}
			}
		}
		return true
	})
	return found
}

// list walks the statements of a block up to the one that ends its flow.
func (w walker) list(stmts []ast.Stmt) {
	for _, s := range stmts {
		w.walk(s)
		if endsFlow(s) {
			return
		}
	}
}

// endsFlow says the statements after s in its block never run.
func endsFlow(s ast.Stmt) bool {
	if _, ok := s.(*ast.BranchStmt); ok { // break, continue, goto, fallthrough
		return true
	}
	return terminating(s, "")
}

// terminating is the spec's terminating statement, as the statement list of a block
// ends in it.
func terminating(s ast.Stmt, label string) bool {
	switch x := s.(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.BranchStmt:
		return x.Tok == token.GOTO
	case *ast.ExprStmt:
		c, ok := ast.Unparen(x.X).(*ast.CallExpr)
		if !ok {
			return false
		}
		id, ok := ast.Unparen(c.Fun).(*ast.Ident)
		return ok && id.Name == "panic"
	case *ast.BlockStmt:
		return endsTerminating(x.List)
	case *ast.IfStmt:
		return x.Else != nil && terminating(x.Body, "") && terminating(x.Else, "")
	case *ast.ForStmt:
		return x.Cond == nil && !hasBreak(x.Body, label, true)
	case *ast.LabeledStmt:
		return terminating(x.Stmt, x.Label.Name)
	case *ast.SwitchStmt:
		return clausesTerminate(x.Body, label)
	case *ast.TypeSwitchStmt:
		return clausesTerminate(x.Body, label)
	case *ast.SelectStmt:
		if hasBreak(x.Body, label, true) {
			return false
		}
		for _, c := range x.Body.List {
			if !endsTerminating(c.(*ast.CommClause).Body) {
				return false
			}
		}
		return true
	}
	return false
}

// endsTerminating: the last statement of a list that is not empty is terminating.
func endsTerminating(list []ast.Stmt) bool {
	for i := len(list) - 1; i >= 0; i-- {
		if _, empty := list[i].(*ast.EmptyStmt); !empty {
			return terminating(list[i], "")
		}
	}
	return false
}

// clausesTerminate: a switch with a default, no break, and every clause ending in a
// terminating statement or a fallthrough.
func clausesTerminate(body *ast.BlockStmt, label string) bool {
	if hasBreak(body, label, true) {
		return false
	}
	def := false
	for _, c := range body.List {
		cc := c.(*ast.CaseClause)
		def = def || cc.List == nil
		if n := len(cc.Body); n > 0 {
			if b, ok := cc.Body[n-1].(*ast.BranchStmt); ok && b.Tok == token.FALLTHROUGH {
				continue
			}
		}
		if !endsTerminating(cc.Body) {
			return false
		}
	}
	return def
}

// hasBreak says whether body holds a break that leaves the statement it is the
// body of: an unlabeled one (implicit, outside any nested for, switch or select)
// or one labeled label.
func hasBreak(body ast.Node, label string, implicit bool) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found {
			return false
		}
		switch x := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.BranchStmt:
			if x.Tok == token.BREAK && ((x.Label == nil && implicit) || (x.Label != nil && x.Label.Name == label)) {
				found = true
			}
		case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
			if n != body {
				found = hasBreak(x, label, false)
				return false
			}
		}
		return true
	})
	return found
}

// unreached says no value gets the switch to its i'th clause: every case of it is
// a constant false (a tagless switch) or a constant other than the tag's, and no
// clause before it ends in a fallthrough into it. A default is reached.
func (w walker) unreached(sw *ast.SwitchStmt, i int) bool {
	cc := sw.Body.List[i].(*ast.CaseClause)
	if len(cc.List) == 0 {
		return false
	}
	if i > 0 {
		prev := sw.Body.List[i-1].(*ast.CaseClause).Body
		if n := len(prev); n > 0 {
			if b, ok := prev[n-1].(*ast.BranchStmt); ok && b.Tok == token.FALLTHROUGH {
				return false
			}
		}
	}
	for _, e := range cc.List {
		if sw.Tag == nil {
			if !w.isFalse(e) {
				return false
			}
			continue
		}
		tag, ok1 := w.valueOf(sw.Tag)
		val, ok2 := w.valueOf(e)
		if !ok1 || !ok2 || tag.Kind() != val.Kind() || constant.Compare(tag, token.EQL, val) {
			return false
		}
	}
	return true
}

// valueOf is the constant the checker found for e.
func (w walker) valueOf(e ast.Expr) (constant.Value, bool) {
	if w.info == nil {
		return nil, false
	}
	tv, ok := w.info.Types[e]
	if !ok || tv.Value == nil {
		return nil, false
	}
	return tv.Value, true
}

// isFalse says no input makes the condition true: the constants the checker found
// (a named constant, a comparison of constants), and where it found none, the
// syntax of `false` and the folds of && || ! over it.
func (w walker) isFalse(e ast.Expr) bool {
	if v, ok := w.valueOf(e); ok {
		return v.Kind() == constant.Bool && !constant.BoolVal(v)
	}
	if w.info == nil || w.info.Types[e].Type == nil {
		if alwaysFalse(e) {
			return true
		}
	}
	switch x := ast.Unparen(e).(type) {
	case *ast.UnaryExpr:
		return x.Op == token.NOT && w.isTrue(x.X)
	case *ast.BinaryExpr:
		switch x.Op {
		case token.LAND:
			return w.isFalse(x.X) || w.isFalse(x.Y)
		case token.LOR:
			return w.isFalse(x.X) && w.isFalse(x.Y)
		}
	}
	return false
}

// isTrue is isFalse's mirror.
func (w walker) isTrue(e ast.Expr) bool {
	if v, ok := w.valueOf(e); ok {
		return v.Kind() == constant.Bool && constant.BoolVal(v)
	}
	if w.info == nil || w.info.Types[e].Type == nil {
		if alwaysTrue(e) {
			return true
		}
	}
	switch x := ast.Unparen(e).(type) {
	case *ast.UnaryExpr:
		return x.Op == token.NOT && w.isFalse(x.X)
	case *ast.BinaryExpr:
		switch x.Op {
		case token.LAND:
			return w.isTrue(x.X) && w.isTrue(x.Y)
		case token.LOR:
			return w.isTrue(x.X) || w.isTrue(x.Y)
		}
	}
	return false
}

// localNames are the names a function declares inside itself: parameters, results,
// receiver, := and var, range variables, and the parameters of its literals. A call
// of one of them (a closure named like a package function) is not that function.
// Without types this is the syntactic stand-in for Info.Uses: it errs towards
// "local", so towards a call that does not answer.
func localNames(fd *ast.FuncDecl) map[string]bool {
	out := map[string]bool{}
	add := func(id *ast.Ident) {
		if id != nil {
			out[id.Name] = true
		}
	}
	fields := func(fl *ast.FieldList) {
		if fl != nil {
			for _, f := range fl.List {
				for _, n := range f.Names {
					add(n)
				}
			}
		}
	}
	fields(fd.Recv)
	fields(fd.Type.Params)
	fields(fd.Type.Results)
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			fields(x.Type.Params)
			fields(x.Type.Results)
		case *ast.AssignStmt:
			if x.Tok == token.DEFINE {
				for _, l := range x.Lhs {
					if id, ok := l.(*ast.Ident); ok {
						add(id)
					}
				}
			}
		case *ast.ValueSpec:
			for _, id := range x.Names {
				add(id)
			}
		case *ast.RangeStmt:
			if x.Tok == token.DEFINE {
				for _, e := range []ast.Expr{x.Key, x.Value} {
					if id, ok := e.(*ast.Ident); ok {
						add(id)
					}
				}
			}
		}
		return true
	})
	return out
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

// droppedResults are the calls of body whose results go nowhere: a statement of its
// own, or assigned to the blank identifier or to variables nothing reads. A helper
// that returns its refusal and is called so refuses nothing for its caller.
func droppedResults(info *types.Info, used map[types.Object]bool, body ast.Node) map[*ast.CallExpr]bool {
	out := map[*ast.CallExpr]bool{}
	dropped := func(id *ast.Ident) bool {
		if id.Name == "_" {
			return true
		}
		obj := info.Defs[id]
		return obj != nil && !used[obj]
	}
	call := func(e ast.Expr) *ast.CallExpr {
		c, _ := ast.Unparen(e).(*ast.CallExpr)
		return c
	}
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.ExprStmt:
			if c := call(x.X); c != nil {
				out[c] = true
			}
		case *ast.DeferStmt: // a deferred call's results are always dropped
			out[x.Call] = true
		case *ast.AssignStmt:
			if len(x.Rhs) == 1 && len(x.Lhs) > 0 {
				if c := call(x.Rhs[0]); c != nil && !slices.ContainsFunc(x.Lhs, func(l ast.Expr) bool {
					id, ok := l.(*ast.Ident)
					return !ok || !dropped(id)
				}) {
					out[c] = true
				}
			}
		case *ast.ValueSpec:
			if len(x.Values) == 1 {
				if c := call(x.Values[0]); c != nil && !slices.ContainsFunc(x.Names, func(id *ast.Ident) bool { return !dropped(id) }) {
					out[c] = true
				}
			}
		}
		return true
	})
	return out
}

// allConstant says every argument is a constant (or nil), or that the checker
// found nothing for it: a helper called with values its guard was never written
// to refuse is not asked the caller's question.
func allConstant(info *types.Info, args []ast.Expr) bool {
	for _, a := range args {
		if tv, ok := info.Types[a]; ok && tv.Value == nil && !tv.IsNil() {
			return false
		}
	}
	return true
}

// callEdges is, for the files of one directory (repo-relative path -> bytes), the
// functions each function calls: "file NUL function key" -> the same of every
// function it runs. Where a name is declared in several files (one per platform)
// each is a target: the graph asks of each whether it is built wherever the caller is.
// Only a call that can answer for the caller counts: one that can run (liveCalls),
// whose result is not dropped when it has one, and that is not given only constants.
// A package that cannot be type-checked (checked) is an error, never an empty graph.
func callEdges(srcs map[string][]byte) (map[string][]string, error) {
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
		info := &types.Info{
			Types:      map[ast.Expr]types.TypeAndValue{},
			Defs:       map[*ast.Ident]types.Object{},
			Uses:       map[*ast.Ident]types.Object{},
			Selections: map[*ast.SelectorExpr]*types.Selection{},
		}
		if err := checked(pkgName, fset, files, info); err != nil {
			return nil, err
		}
		used := map[types.Object]bool{}
		for _, obj := range info.Uses {
			used[obj] = true
		}
		declared := map[token.Pos]string{} // where a function is named -> its key
		twins := map[string][]string{}     // funcKey -> every file's copy of it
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
				drop := droppedResults(info, used, fd.Body)
				liveCalls(info, fd.Body, func(c *ast.CallExpr) {
					fn := calleeOf(info, c)
					if fn == nil {
						return
					}
					if drop[c] && fn.Signature().Results().Len() > 0 {
						return
					}
					if len(c.Args) > 0 && allConstant(info, c.Args) {
						return
					}
					for _, k := range twins[declared[fn.Pos()]] {
						seen[k] = true
					}
				})
				if len(seen) > 0 {
					out[fset.Position(f.Pos()).Filename+"\x00"+funcKey(fd)] = slices.Sorted(maps.Keys(seen))
				}
			}
		}
	}
	return out, nil
}

// fileOf is the file of a function key (file NUL function).
func fileOf(fn string) string { f, _, _ := strings.Cut(fn, "\x00"); return f }

// nameOf is the function of a function key, its file apart.
func nameOf(fn string) string { _, n, _ := strings.Cut(fn, "\x00"); return n }
