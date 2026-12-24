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
// # WHAT A REFUSAL IS HERE
//
// A refusal is a condition AND what it returns: the pair (function, condition)
// names it, and its body, as tokens with the string and character literals
// blanked, says what it does. `return 0, errors.New("x")` made `return 0, nil` is
// the refusal turned into a success, which is a removal; a changed MESSAGE is not.
// An `if` whose condition can never be true (`false && C`, `!true`) is no refusal
// at all, so neutralising a guard that way is a removal too.
//
// # WHAT IS "GONE", AND WHAT IS NOT
//
// For every non-test Go file the push modifies or deletes, the refusals of the
// BASE (the merge base with the remote's default branch) are read with the very
// walk the sweep uses (guardsOfFile), grouped by the function around them, and
// compared with the pushed tree. A base refusal is NOT gone when:
//
//   - the same function still has it, same condition and same body;
//   - a function it calls (transitively, within the package) has a refusal with
//     that condition that the BASE's functions of that name did not have: moving a
//     check into a helper is the restructure the refusal text itself recommends,
//     but a helper that already had the check does not answer a deletion;
//   - the function is gone or renamed, or moved to another file, and a function
//     that did not exist in the base has the same refusal (condition and body);
//   - its condition was edited in place, and the function still has a refusal
//     with that body the base did not have: the sweep judges the edited line;
//   - it was merged with others into one `a || b`, every operand being one of the
//     removed conditions with the same body.
//
// Only the files the NATIVE build includes are read, on either side (go/build,
// exactly as the sweep and the go tool agree). A file the build leaves out is not
// part of the package. But a file it includes that does not PARSE at HEAD makes
// the package unreadable, and that is a refusal: it is the way to turn the check
// off (a broken sibling, a constraint typo). A base that does not parse is only
// said, because refusing it would deadlock the very push that repairs it.
//
// ⚠ LIMITS, stated because a gate that overstates itself is the next lie:
//
//   - the condition is compared as TEXT (whitespace normalised). A check moved
//     into a helper under another name for its variables (`n < 0` becomes `v < 0`)
//     is read as deleted, and the remedy is a trailer with that reason. The
//     direction is deliberate: a false refusal costs a sentence in public, a false
//     allowance costs the guard.
//   - the count lets one thing through: deleting a guard while ADDING one with the
//     same body to the same function reads as an edit. The new one is a changed
//     refusal, so it is swept and must be held, but the deletion is not seen.
//   - a call is followed to the ONE declaration the type checker resolves it to
//     among the built files of the package: a bare call to a plain function, a
//     selector call (`e.helper()`) to a method, by receiver and name. What the
//     checker cannot show is followed to NOTHING, so the guard moved there is a
//     removal and the trailer is the remedy: a method of an imported type or
//     variable, an interface method, a func field, a method promoted through an
//     embedded field, a local closure or an element of a local, and every selector
//     call of a package whose checker fails or is over budget (an error elsewhere
//     in the package does not matter). The imports are not read, so a receiver of
//     an imported type is never a method of the package's.
//     A function with one copy per platform is answered for only by what EVERY
//     copy holds: each copy, built or not, must keep the guard. A name another
//     platform declares as a non-function is not followed, and a copy of another
//     package name is another declaration. The counters are per declaration, and what a
//     function that vanished held is netted against what a new one holds before it
//     is called new (a rename, a function made a method). A call from a file the
//     build leaves out follows only the plain function of that name in its file.
//   - one new function can answer the same refusal of two changed files.
//   - only the package's own directory is looked at, so a check moved to another
//     package is not found, and is a removal here.
//   - the trailer is matched by file and function exactly as the refusal prints
//     them; it covers every refusal deleted from that function in this push.
//   - `false` is read as the predeclared constant: a shadowed one is not seen.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/build/constraint"
	"go/parser"
	"go/printer"
	"go/scanner"
	"go/token"
	"go/types"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// trailerKey is the commit trailer that answers a removal, in public.
const trailerKey = "Refusal-Removed"

// packageLevel names the refusals that sit in no function: a func literal in a
// package-level var.
const packageLevel = "(package level)"

// readDir is os.ReadDir behind a name: a directory that was listed and cannot be
// read is a race no test can arrange.
var readDir = os.ReadDir

// ref is one refusal: its condition, what its body does, and the operands of a
// top-level `||` in the condition.
type ref struct {
	cond string
	body string
	ors  []string
	line int // where the `if` starts; not part of what the refusal is (id)
	// in is the statements the `if` sits in, outermost first: what tells two copies
	// of one guard of a function apart when no line number can (not part of id).
	in string
	// skel and rets are the body without the results of its returns, and those
	// results (bodyShape): what sameBody compares when a function gained results.
	skel string
	rets []retRes
	// clause is "" for an `if`, "case" or "default" for a clause of a switch (#90):
	// what a removal calls the refusal it names (not part of id).
	clause string
	// outCall and outArgs say the block is nothing but a call of a plain function of
	// the package on identifiers, `return f(a, b)` or `f(a, b)`; plain says the block
	// could be carried into a function of its own unchanged (outlinable). Both are
	// what the outlined body of a refusal is judged on (see outlined).
	outCall string
	outArgs []string
	plain   bool
	// bind is what every identifier of the block is bound to (bindOf), when the
	// checker answered for the package and the block is plain; argKeys is what each
	// argument of outCall is, when the block is a call of one.
	bind    []string
	argKeys []string
	// callee says the checker resolved the call of outCall to a function of the
	// package declared at its top level, not to a local, a parameter, a field or an
	// import: the name alone says nothing of what a call runs.
	callee bool
}

// typeKey spells a type with its packages' full paths: two types are the same when
// their spellings are.
func typeKey(t types.Type) string {
	return types.TypeString(t, func(p *types.Package) string { return p.Path() })
}

// localKey is what a variable that a function takes or declares outside a block is:
// its name and its type.
func localKey(obj types.Object) string {
	return "l:" + obj.Name() + ":" + typeKey(obj.Type())
}

// argsMatch says each argument key (argKeysOf) is the parameter key (paramKeys) in
// the same place: the same variable name and the same type. A type the checker could
// not give (a variable of an import's type: the checker reads no imports) is the
// parameter's only when that is a predeclared basic type: the call compiles, and a
// typed value is assignable to a basic type only when it is that type.
func argsMatch(args, params []string) bool {
	if len(args) != len(params) {
		return false
	}
	for i, a := range args {
		an, at, _ := strings.Cut(strings.TrimPrefix(a, "l:"), ":")
		pn, pt, _ := strings.Cut(strings.TrimPrefix(params[i], "l:"), ":")
		if !strings.HasPrefix(a, "l:") || !strings.HasPrefix(params[i], "l:") || an != pn {
			return false
		}
		if at == pt && !strings.Contains(at, "invalid type") {
			continue
		}
		tn, ok := types.Universe.Lookup(pt).(*types.TypeName)
		if !ok || !strings.Contains(at, "invalid type") || strings.Contains(pt, "invalid type") {
			return false
		}
		if _, isBasic := tn.Type().(*types.Basic); !isBasic {
			return false
		}
	}
	return true
}

// bindOf is, for each identifier of n (a block of fd) in source order, what the parser
// resolved it to: a name declared inside [lo, hi) ("in:"); a variable of fd declared
// outside it ("l:"), when it is one of params (the parameters of the function the block
// is carried into; nil: any), else "!", which no argument carries in; anything else
// ("f:": package level, universe, import, field, method). Two blocks with the same
// tokens and the same bindings read and write the same things, whichever side of a
// move they are on: it needs no checker, so the base side, which is not checked, has
// it too. A name that the base binds to a local of its function and the callee to a
// package variable of that name (a shadowing) differs: "l:" against "f:".
func bindOf(n ast.Node, fd *ast.FuncDecl, lo, hi token.Pos, params map[*ast.Object]bool) []string {
	fdLo, fdHi := fd.Pos(), fd.End()
	var out []string
	ast.Inspect(n, func(m ast.Node) bool {
		id, ok := m.(*ast.Ident)
		if !ok {
			return true
		}
		switch obj := id.Obj; {
		case obj == nil || obj.Pos() < fdLo || obj.Pos() >= fdHi:
			out = append(out, "f:"+id.Name)
		case obj.Pos() >= lo && obj.Pos() < hi:
			out = append(out, "in:"+id.Name)
		case params == nil || params[obj]:
			out = append(out, "l:"+id.Name)
		default:
			out = append(out, "!"+id.Name)
		}
		return true
	})
	return out
}

// paramSet is the parameters of fd, as the parser resolved them.
func paramSet(fd *ast.FuncDecl) map[*ast.Object]bool {
	set := map[*ast.Object]bool{}
	for _, f := range fd.Type.Params.List {
		for _, n := range f.Names {
			if n.Obj != nil {
				set[n.Obj] = true
			}
		}
	}
	return set
}

// paramKeys is what each parameter of fd is, in order, by name and type: nil when
// there is no checker.
func (r *resolver) paramKeys(fd *ast.FuncDecl) []string {
	if r == nil || r.info == nil {
		return nil
	}
	var keys []string
	for _, f := range fd.Type.Params.List {
		for _, n := range f.Names {
			if obj := r.info.Defs[n]; obj != nil {
				keys = append(keys, localKey(obj))
			}
		}
	}
	return keys
}

// argKeysOf is what each identifier that the block `return f(a, b)` passes is: the
// local variable it names, by name and type, or "!" when it is anything else.
func (r *resolver) argKeysOf(b *ast.BlockStmt, args []string) []string {
	if r == nil || r.info == nil || len(args) == 0 {
		return nil
	}
	c := b.List[0].(*ast.ReturnStmt).Results[0].(*ast.CallExpr)
	var out []string
	for _, a := range c.Args {
		id := a.(*ast.Ident)
		obj := r.info.Uses[id]
		if v, ok := obj.(*types.Var); ok && !v.IsField() && v.Parent() != v.Pkg().Scope() {
			out = append(out, localKey(v))
		} else {
			out = append(out, "!"+id.Name)
		}
	}
	return out
}

// calleeOf says the call that the block `return f(a, b)` makes is a call of a function
// declared at the top level of the package, as the checker resolved the name: a local
// closure, a parameter or a field of that name is another thing, and the package
// function of that name may then be a decoy nothing calls. False without a checker.
func (r *resolver) calleeOf(b *ast.BlockStmt) bool {
	if r == nil || r.info == nil {
		return false
	}
	c := b.List[0].(*ast.ReturnStmt).Results[0].(*ast.CallExpr)
	fn, ok := r.info.Uses[c.Fun.(*ast.Ident)].(*types.Func)
	return ok && fn.Pkg() != nil && fn.Pkg().Scope().Lookup(fn.Name()) == types.Object(fn)
}

// footOf is the variable an expression reads or writes through: the identifier at the
// foot of a chain of selectors, indexes, dereferences and parentheses, or nil.
func footOf(e ast.Expr) *ast.Ident {
	for {
		switch x := e.(type) {
		case *ast.Ident:
			return x
		case *ast.SelectorExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		case *ast.ParenExpr:
			e = x.X
		default:
			return nil
		}
	}
}

// takesParamAddr says the block of fd takes the address of one of its parameters by
// calling, or binding, a method that needs a pointer receiver on it: the write the
// method makes lands on the parameter, a copy of what the caller passed.
func (r *resolver) takesParamAddr(fd *ast.FuncDecl) bool {
	if r == nil || r.info == nil {
		return false
	}
	params := paramSet(fd)
	found := false
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		// Another node gives a nil selector, which selects nothing: sel is nil.
		se, _ := n.(*ast.SelectorExpr)
		sel := r.info.Selections[se]
		if sel == nil || sel.Kind() != types.MethodVal || sel.Indirect() {
			return !found
		}
		// A method value always selects a *types.Func.
		fn := sel.Obj().(*types.Func)
		if rv := fn.Type().(*types.Signature).Recv(); rv != nil {
			if _, ptr := rv.Type().(*types.Pointer); ptr {
				if id := footOf(se.X); id != nil && id.Obj != nil && params[id.Obj] {
					found = true
				}
			}
		}
		return !found
	})
	return found
}

// aliasedIn is the variables of fd that something other than the names of one block can
// reach: one whose address is taken (`&x`, a slice of it, a pointer-receiver method
// called or bound on it), or that a function literal captures. A block carried into a
// function of its own reads and writes a copy of such a variable, so it means another
// thing there. A method call that the checker has no selection for (a type of another
// package, which is not read) is taken for one that needs a pointer receiver: an
// unknown is never read as safe.
func (r *resolver) aliasedIn(fd *ast.FuncDecl) map[*ast.Object]bool {
	al := map[*ast.Object]bool{}
	add := func(e ast.Expr) {
		if id := footOf(e); id != nil && id.Obj != nil && id.Obj.Kind == ast.Var {
			al[id.Obj] = true
		}
	}
	called := map[*ast.SelectorExpr]bool{}
	typed := r != nil && r.info != nil
	var lits []*ast.FuncLit
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.UnaryExpr:
			if x.Op == token.AND {
				add(x.X)
			}
		case *ast.SliceExpr:
			add(x.X)
		case *ast.CallExpr:
			if se, ok := x.Fun.(*ast.SelectorExpr); ok {
				called[se] = true
			}
		case *ast.FuncLit:
			lits = append(lits, x)
		case *ast.SelectorExpr:
			var sel *types.Selection
			if r != nil && r.info != nil {
				sel = r.info.Selections[x]
			}
			switch {
			case sel == nil:
				if called[x] && typed {
					add(x.X)
				}
			case sel.Kind() == types.MethodVal:
				// A pointer variable already shares what its method writes; a value
				// variable has its address taken by a pointer-receiver method.
				_, ownPtr := sel.Recv().Underlying().(*types.Pointer)
				// A method value always selects a *types.Func, whose signature has a
				// receiver.
				_, recvPtr := sel.Obj().(*types.Func).Type().(*types.Signature).Recv().Type().(*types.Pointer)
				if recvPtr && !ownPtr {
					add(x.X)
				}
			}
		}
		return true
	})
	for _, lit := range lits {
		ast.Inspect(lit, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && id.Obj != nil && id.Obj.Kind == ast.Var && (id.Obj.Pos() < lit.Pos() || id.Obj.Pos() >= lit.End()) {
				al[id.Obj] = true
			}
			return true
		})
	}
	return al
}

// usesAliased says the block names a variable of al that is declared outside it: one
// it would carry, and that something else can reach.
func usesAliased(b *ast.BlockStmt, al map[*ast.Object]bool) bool {
	used := false
	ast.Inspect(b, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Obj != nil && al[id.Obj] && (id.Obj.Pos() < b.Pos() || id.Obj.Pos() >= b.End()) {
			used = true
		}
		return !used
	})
	return used
}

// outCallOf is the function a block calls and the identifiers it passes, when the
// block is exactly one such call, returned; "" otherwise. A call that is not returned
// makes the block no refusal at all, so no refusal of the head is of that shape.
func outCallOf(b *ast.BlockStmt) (string, []string) {
	if len(b.List) != 1 {
		return "", nil
	}
	s, ok := b.List[0].(*ast.ReturnStmt)
	if !ok || len(s.Results) != 1 {
		return "", nil
	}
	c, ok := s.Results[0].(*ast.CallExpr)
	if !ok || c.Ellipsis.IsValid() {
		return "", nil
	}
	fn, ok := c.Fun.(*ast.Ident)
	if !ok {
		return "", nil
	}
	var args []string
	for _, a := range c.Args {
		id, ok := a.(*ast.Ident)
		if !ok || id.Name == "_" {
			return "", nil
		}
		args = append(args, id.Name)
	}
	return fn.Name, args
}

// outlinable says whether the statements of b mean the same in a function of their
// own, given the names they use: no bare return (it returns the named results of the
// function it is in), no defer, no recover, no jump out of the block, and no function
// literal that could close over what is not passed on, and no write to a variable
// declared outside the block (an assignment, an increment, a range into it, or its
// address taken): carried into a function, the write lands on a copy.
func outlinable(b *ast.BlockStmt) bool {
	ok := true
	lo, hi := b.Pos(), b.End()
	outer := func(e ast.Expr) bool {
		id := footOf(e)
		return id != nil && id.Name != "_" && id.Obj != nil && (id.Obj.Pos() < lo || id.Obj.Pos() >= hi)
	}
	ast.Inspect(b, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.ReturnStmt:
			ok = ok && len(x.Results) > 0
		case *ast.DeferStmt, *ast.BranchStmt, *ast.LabeledStmt, *ast.FuncLit:
			ok = false
		case *ast.Ident:
			ok = ok && x.Name != "recover"
		case *ast.AssignStmt:
			if x.Tok != token.DEFINE {
				for _, l := range x.Lhs {
					ok = ok && !outer(l)
				}
			}
		case *ast.IncDecStmt:
			ok = ok && !outer(x.X)
		case *ast.RangeStmt:
			// `for k := range` declares k inside the block, so only `=` can name an
			// outer variable; footOf of an absent key or value is nil, which is no one.
			ok = ok && !outer(x.Key) && !outer(x.Value)
		case *ast.UnaryExpr:
			if x.Op == token.AND {
				ok = ok && !outer(x.X)
			}
		}
		return ok
	})
	return ok
}

// paramsOf is the names of the parameters of fd in order, or nil when fd has a
// receiver, type parameters, a variadic parameter, or a parameter with no name.
func paramsOf(fd *ast.FuncDecl) []string {
	if fd.Recv != nil || fd.Type.TypeParams != nil {
		return nil
	}
	var out []string
	for _, f := range fd.Type.Params.List {
		if _, v := f.Type.(*ast.Ellipsis); v || len(f.Names) == 0 {
			return nil
		}
		for _, n := range f.Names {
			if n.Name == "_" {
				return nil
			}
			out = append(out, n.Name)
		}
	}
	return out
}

// nestingsOf is, for every `if` of fd, the kinds of the statements of fd that
// enclose it, in one walk (a walk per `if` would square the work on a long function).
func nestingsOf(fd *ast.FuncDecl) map[ast.Node]string {
	out := map[ast.Node]string{}
	kinds := map[reflect.Type]string{}
	var path []string
	ast.Inspect(fd, func(n ast.Node) bool {
		if n == nil {
			path = path[:len(path)-1]
			return true
		}
		switch n.(type) {
		case *ast.IfStmt, *ast.CaseClause: // a refusing clause is nested like an `if` (#90)
			out[n] = strings.Join(path, ">")
		}
		kind := ""
		if _, ok := n.(ast.Stmt); ok {
			rt := reflect.TypeOf(n)
			if kind, ok = kinds[rt]; !ok {
				kind = fmt.Sprintf("%T", n)
				kinds[rt] = kind
			}
		}
		path = append(path, kind)
		return true
	})
	return out
}

func (r ref) id() string { return r.cond + "\x00" + r.body }

// fnRefusals is one function's refusals and what it calls.
type fnRefusals struct {
	bare  string // the name a call spells
	key   string // funcKey: what a trailer names, and what tells a method from a function of its name
	file  string // the file it is declared in, as the package's map names it
	refs  []ref
	calls []string // what it calls: a bare name, "\x00" and a funcKey, or ".name" (followed to nothing)
	shape string   // its text from the parameters to the closing brace: no name, no receiver
	sig   string   // the part of shape before the body: its parameters and results
	// body is the function's block as tokens, and params its parameter names in order
	// (nil when it has none that are all named): what an outlined refusal is judged on.
	body   string
	params []string
	// bind and paramKeys are what its block's identifiers and its parameters are bound
	// to (bindOf, paramKeys); nil without a checker.
	bind      []string
	paramKeys []string
	// typed says the checker read this function's file, so that paramKeys and addr are
	// answers; addr says its block takes the address of a parameter, which a method
	// call does when it needs a pointer receiver (takesParamAddr).
	typed, addr bool
	// shadowed says that a file the build leaves out declares something that this
	// name or its receiver type could mean on another platform, beyond a copy of the
	// same key (see shadows): a call from another file is not shown to run it.
	shadowed bool
}

// declaredIn is what the files of one package say about a name: the keys of the
// functions and methods that bear it, and the names of the fields, interface
// methods, variables, constants and types.
type declaredIn struct {
	funcs map[string]map[string]bool // name -> funcKeys
	names map[string]bool            // variables, constants and types: what a bare name can mean
	// members is the fields and interface methods of the package's types: what a
	// selector can mean, and never a bare name.
	members map[string]bool
}

func declsOf(files []*ast.File) declaredIn {
	d := declaredIn{funcs: map[string]map[string]bool{}, names: map[string]bool{}, members: map[string]bool{}}
	fields := func(l *ast.FieldList) {
		if l != nil {
			for _, f := range l.List {
				for _, n := range f.Names {
					d.members[n.Name] = true
				}
			}
		}
	}
	// The fields and methods a declaration spells, however deep in its types: more
	// than a declared type, when a value spells one, which only shadows more.
	typeFields := func(spec ast.Node) {
		ast.Inspect(spec, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.StructType:
				fields(n.Fields)
			case *ast.InterfaceType:
				fields(n.Methods)
			}
			return true
		})
	}
	// Only what is declared at package scope can mean a name where the file is
	// built: a local, or a field of a type no declaration of the package names, is
	// never what a call of that name in another file runs.
	for _, f := range files {
		for _, decl := range f.Decls {
			switch decl := decl.(type) {
			case *ast.FuncDecl:
				if d.funcs[decl.Name.Name] == nil {
					d.funcs[decl.Name.Name] = map[string]bool{}
				}
				d.funcs[decl.Name.Name][funcKey(decl)] = true
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					switch spec := spec.(type) {
					case *ast.ValueSpec:
						for _, id := range spec.Names {
							d.names[id.Name] = true
						}
						typeFields(spec)
					case *ast.TypeSpec:
						d.names[spec.Name.Name] = true
						typeFields(spec)
					}
				}
			}
		}
	}
	return d
}

// shadows says whether fr may not be the declaration that runs where another
// platform's files are built: one of them declares its name as anything else than
// a function of the same key, or declares its receiver type.
func (d declaredIn) shadows(fr *fnRefusals) bool {
	if d.names[fr.bare] {
		return true
	}
	for k := range d.funcs[fr.bare] {
		if k != fr.key {
			return true
		}
	}
	recv, _, isMethod := strings.Cut(fr.key, ".")
	// A field can be what a selector means, not what a bare name does.
	return isMethod && (d.names[recv] || d.members[fr.bare])
}

// removal is one refusal of the base that the pushed tree no longer has.
type removal struct {
	file    string // repo-relative, slash-separated
	fn      string // Name, or Type.Name for a method, whatever its receiver's pointer-ness
	cond    string
	clause  string // "", "case" or "default": what the refusal is (ref.clause)
	changed bool   // the function still has the condition, but returns something else
	// unswept is a guard of the condition that ANOTHER function of the head
	// gained and that no sweep of its file as committed holds: where the refusal
	// went, and why it does not answer yet (ledger.go, invariant 4). It is said,
	// and it answers nothing.
	unswept spot
	// edit is where the guard stood in the base and stands in the head, for a
	// removal that is a body edited in place (bodyedit.go); zero for any other.
	edit editSite
}

// editSite is the line of a guard in the base and in the head.
type editSite struct {
	was, now int
	kept     bool // the head's guard of that condition is not a refusal: now is 0
}

// spot is where a guard is, as a refusal names it.
type spot struct {
	file, fn string
	line     int
}

func (r removal) String() string {
	s := r.file + ":" + r.fn + "  if " + r.cond
	switch r.clause {
	case "case":
		s = r.file + ":" + r.fn + "  case " + r.cond
	case "default":
		s = r.file + ":" + r.fn + "  default (taken when " + r.cond + ")"
	}
	switch {
	case r.unswept != spot{}:
		s += fmt.Sprintf("  (a guard of this condition is at %s:%s, line %d, which no sweep of %s as committed holds)",
			r.unswept.file, r.unswept.fn, r.unswept.line, r.unswept.file)
	case r.changed:
		s += "  (its guard body changed)"
	}
	return s
}

// trailerKeyOf is how a trailer names a removal.
func (r removal) trailerKeyOf() string { return r.file + ":" + r.fn }

// parseError is a file the build includes that does not parse.
type parseError struct {
	file string
	err  error
}

func (e *parseError) Error() string { return e.file + ": " + e.err.Error() }

// funcKey names a function the way a trailer does.
func funcKey(fd *ast.FuncDecl) string {
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return fd.Name.Name
	}
	recv := strings.TrimLeft(types.ExprString(fd.Recv.List[0].Type), "(*")
	recv, _, _ = strings.Cut(recv, "[")
	if recv = strings.TrimRight(recv, ")"); recv == "" {
		recv = "_" // a receiver text with no type name: its key must not read as ".name", a call of no function
	}
	return recv + "." + fd.Name.Name
}

// calleeName is the name a call spells, or "" for a call of anything else (a
// function literal). An explicit instantiation, f[T](x) or f[T, U](x), calls f.
func calleeName(fun ast.Expr) string {
	switch f := fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return "." + f.Sel.Name // a method, or a name of another package: never a function of this one
	case *ast.IndexExpr:
		return calleeName(f.X)
	case *ast.IndexListExpr:
		return calleeName(f.X)
	}
	return ""
}

// norm is an expression as guardsOfIf renders a condition.
func norm(fset *token.FileSet, e ast.Node) string {
	var b strings.Builder
	printer.Fprint(&b, fset, e)
	return strings.Join(strings.Fields(b.String()), " ")
}

// orsOf is the operands of the top-level `||` of a condition.
func orsOf(fset *token.FileSet, e ast.Expr) []string {
	if b, ok := e.(*ast.BinaryExpr); ok && b.Op == token.LOR {
		return append(orsOf(fset, b.X), orsOf(fset, b.Y)...)
	}
	return []string{norm(fset, e)}
}

// alwaysFalse reads the conditions that no input makes true: `false`, and the
// constant folds of && || ! over true and false.
func alwaysFalse(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return alwaysFalse(x.X)
	case *ast.Ident:
		return x.Name == "false"
	case *ast.UnaryExpr:
		return x.Op == token.NOT && alwaysTrue(x.X)
	case *ast.BinaryExpr:
		switch x.Op {
		case token.LAND:
			return alwaysFalse(x.X) || alwaysFalse(x.Y)
		case token.LOR:
			return alwaysFalse(x.X) && alwaysFalse(x.Y)
		}
	}
	return false
}

// alwaysTrue is alwaysFalse's mirror.
func alwaysTrue(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return alwaysTrue(x.X)
	case *ast.Ident:
		return x.Name == "true"
	case *ast.UnaryExpr:
		return x.Op == token.NOT && alwaysFalse(x.X)
	case *ast.BinaryExpr:
		switch x.Op {
		case token.LAND:
			return alwaysTrue(x.X) && alwaysTrue(x.Y)
		case token.LOR:
			return alwaysTrue(x.X) || alwaysTrue(x.Y)
		}
	}
	return false
}

// tokensOf is src as tokens: whitespace and comments are gone, and a string or
// character literal is blanked, so a reworded message is the same refusal and
// `errors.New("x")` made `nil` is not.
func tokensOf(text []byte) string {
	var s scanner.Scanner
	s.Init(token.NewFileSet().AddFile("", -1, len(text)), text, nil, 0)
	var out []string
	for {
		_, tok, lit := s.Scan()
		switch {
		case tok == token.EOF:
			return strings.Join(out, " ")
		case tok == token.STRING || tok == token.CHAR:
			out = append(out, `""`)
		case tok.IsLiteral():
			out = append(out, lit)
		default:
			out = append(out, tok.String())
		}
	}
}

// bodyTokens is what a refusal's block does, as tokens (see tokensOf).
func bodyTokens(fset *token.FileSet, src []byte, b *ast.BlockStmt) string {
	return tokensOf(src[fset.Position(b.Pos()).Offset:fset.Position(b.End()).Offset])
}

// retRes is the results of one return of a refusal's block: each one's tokens,
// and whether it is a zero value (nil, false, or the zero literal of a number or a
// string).
type retRes struct {
	toks  []string
	zeros []bool
}

// bodyShape is a refusal's block with the results of its returns taken out: the
// block as tokens with each return's results replaced by a mark (skel), and the
// results of each return, in walk order. A block whose returns hold a function
// literal has no shape (skel is empty): it is compared exactly.
func bodyShape(fset *token.FileSet, src []byte, b *ast.BlockStmt) (string, []retRes) {
	start, end := fset.Position(b.Pos()).Offset, fset.Position(b.End()).Offset
	var text []byte
	var rets []retRes
	from := start
	plain := true
	ast.Inspect(b, func(n ast.Node) bool {
		r, ok := n.(*ast.ReturnStmt)
		if !ok {
			return true
		}
		var rr retRes
		for _, e := range r.Results {
			ast.Inspect(e, func(m ast.Node) bool {
				if _, lit := m.(*ast.FuncLit); lit {
					plain = false
				}
				return plain
			})
			rr.toks = append(rr.toks, tokensOf(src[fset.Position(e.Pos()).Offset:fset.Position(e.End()).Offset]))
			rr.zeros = append(rr.zeros, zeroResult(e))
		}
		rets = append(rets, rr)
		if len(r.Results) > 0 {
			text = append(append(text, src[from:fset.Position(r.Results[0].Pos()).Offset]...), " R "...)
			from = fset.Position(r.Results[len(r.Results)-1].End()).Offset
		}
		return false
	})
	if !plain {
		return "", nil
	}
	return tokensOf(append(text, src[from:end]...)), rets
}

// zeroResult says whether e is a zero value a signature may add before the
// results a return already had: nil, false, or the zero literal of a number or a
// string.
func zeroResult(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name == "nil" || x.Name == "false"
	case *ast.BasicLit:
		return x.Value == "0" || x.Value == `""` || x.Value == "``" || x.Value == "0.0"
	}
	return false
}

// sameBody says whether a head refusal does what a base one did (#80). Exactly the
// same tokens do. Otherwise only a function that GAINED results does: every return
// of the head has at least as many results as the base's, the base's are the head's
// last ones token for token, and each one added at the left is a zero value, so
// `return nil, err` made `return nil, nil, err` still refuses with err. A result
// that is lost, or changed, or a value added that is not a zero, is another refusal.
func sameBody(base, head ref) bool {
	if base.body == head.body {
		return true
	}
	if base.skel == "" || base.skel != head.skel || len(base.rets) != len(head.rets) {
		return false
	}
	for i, b := range base.rets {
		h := head.rets[i]
		if len(b.toks) == 0 || len(h.toks) < len(b.toks) {
			return false
		}
		extra := len(h.toks) - len(b.toks)
		if !slices.Equal(b.toks, h.toks[extra:]) || slices.Contains(h.zeros[:extra], false) {
			return false
		}
	}
	return true
}

// resolver is what the type checker made of the built files of one package: which
// declared function a selector call runs. A package that does not check leaves none.
type resolver struct {
	fset  *token.FileSet
	files map[string]*ast.File // repo-relative name -> the file the checker read
	info  *types.Info
	keys  map[token.Pos]string // where a function is named -> "<file>\x00<funcKey>"
	// always is the files, as fset names them, that every platform builds: no
	// build constraint in their name or in their header.
	always map[string]bool
	// declared is the names that some file declares at package scope, built or not.
	declared map[string]bool
	// specs is where a type is named -> its declaration, and specBusy the types
	// specFixed is reading (a type may name itself, or another that names it).
	specs    map[token.Pos]*ast.TypeSpec
	specBusy map[types.Object]bool
}

// constrained says whether a platform may leave the file out: a GOOS or GOARCH suffix
// in its name, a build line in its header, or an import of "C": cgo files are left
// out where cgo is off. A file that does not parse is one.
func constrained(name string, src []byte) bool {
	ctx := build.Default
	ctx.GOOS, ctx.GOARCH = "zzz", "zzz" // a platform that no suffix names
	ctx.OpenFile = func(string) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("package p\n")), nil
	}
	if ok, err := ctx.MatchFile(".", name); err != nil || !ok {
		return true
	}
	f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.ImportsOnly|parser.ParseComments)
	if err != nil {
		return true
	}
	for _, imp := range f.Imports {
		if imp.Path.Value == `"C"` {
			return true
		}
	}
	for _, g := range f.Comments {
		if g.End() >= f.Package {
			break
		}
		for _, c := range g.List {
			if constraint.IsGoBuild(c.Text) || constraint.IsPlusBuild(c.Text) {
				return true
			}
		}
	}
	return false
}

// always says whether every platform builds the file that declares obj.
func (r *resolver) alwaysDeclared(obj types.Object) bool {
	return obj != nil && obj.Pkg() != nil && r.always[r.fset.PositionFor(obj.Pos(), false).Filename]
}

// specFixed says whether a named type is declared from always built declarations
// only: every type its declaration names, at package scope of its own package, is
// declared in an always built file and is itself so. A type declared as another one
// takes what that one is on every platform.
func (r *resolver) specFixed(obj types.Object) bool {
	if r.specBusy[obj] {
		return true // a type that names itself: the rest of its declaration says
	}
	// Never nil: a type is asked about only once alwaysDeclared says it is declared in a
	// file of always, and pkgOf records every TypeSpec of every such file in specs.
	ts := r.specs[obj.Pos()]
	if r.specBusy == nil {
		r.specBusy = map[types.Object]bool{}
	}
	r.specBusy[obj] = true
	defer delete(r.specBusy, obj)
	ok := true
	ast.Inspect(ts.Type, func(n ast.Node) bool {
		if id, isID := n.(*ast.Ident); isID {
			tn, isType := r.info.Uses[id].(*types.TypeName)
			switch {
			case !isType:
			case tn.Pkg() == nil:
				ok = ok && !r.declared[tn.Name()] // a predeclared type that a platform may declare
			case tn.Pkg() == obj.Pkg() && tn.Parent() == tn.Pkg().Scope():
				ok = ok && r.alwaysDeclared(tn) && r.specFixed(tn)
			}
		}
		return ok
	})
	return ok
}

// typeFixed says whether every named type that t is made of is fixed, however it is
// reached: through a pointer, an element, a field, a parameter or a result.
func (r *resolver) typeFixed(t types.Type, depth int) bool {
	if depth > 16 {
		return false
	}
	switch t := t.(type) {
	case *types.Basic, *types.TypeParam:
		return true
	case *types.Named, *types.Alias:
		return r.fixedType(t, depth+1, false, false)
	case *types.Pointer:
		return r.typeFixed(t.Elem(), depth+1)
	case *types.Slice:
		return r.typeFixed(t.Elem(), depth+1)
	case *types.Array:
		return r.typeFixed(t.Elem(), depth+1)
	case *types.Chan:
		return r.typeFixed(t.Elem(), depth+1)
	case *types.Map:
		return r.typeFixed(t.Key(), depth+1) && r.typeFixed(t.Elem(), depth+1)
	case *types.Tuple:
		for i := range t.Len() {
			if !r.typeFixed(t.At(i).Type(), depth+1) {
				return false
			}
		}
		return true
	case *types.Signature:
		return r.typeFixed(t.Params(), depth+1) && r.typeFixed(t.Results(), depth+1)
	case *types.Struct:
		for i := range t.NumFields() {
			if !r.typeFixed(t.Field(i).Type(), depth+1) {
				return false
			}
		}
		return true
	}
	return false
}

// predeclaredFixed says whether a type of the universe (error, any, int...) is the
// same on every platform: it is, as a type that is only on the path to a method
// (never the one the method is looked up in), unless some file declares the name at
// package scope, which a platform that builds that file means by it instead.
func (r *resolver) predeclaredFixed(obj types.Object, top bool) bool {
	return !top && !r.declared[obj.Name()]
}

// fixedType says whether the methods a value of type t has cannot vary with the
// platform: every named type and alias on the path to it is declared in an always
// built file, from always built declarations only, and the type the method is looked
// up in embeds nothing, so no promoted method can stand in for one that a platform
// does not declare. A type parameter is the argument of a type, never its methods.
// embedOK lets the type the method is looked up in embed: for a method that type
// declares itself, found at depth 0 of the lookup, an embedded field is no candidate
// that could stand in for it, a shallower name wins.
func (r *resolver) fixedType(t types.Type, depth int, top, embedOK bool) bool {
	if depth > 16 {
		return false
	}
	switch t := t.(type) {
	case *types.TypeParam:
		return !top
	case *types.Pointer:
		return r.fixedType(t.Elem(), depth+1, top, embedOK)
	case *types.Alias:
		if t.Obj().Pkg() == nil {
			return r.predeclaredFixed(t.Obj(), top)
		}
		return r.alwaysDeclared(t.Obj()) && r.fixedType(t.Rhs(), depth+1, top, embedOK)
	case *types.Named:
		if t.Obj().Pkg() == nil {
			return r.predeclaredFixed(t.Obj(), top)
		}
		if !r.alwaysDeclared(t.Obj()) || !r.specFixed(t.Obj()) {
			return false
		}
		for i := range t.TypeArgs().Len() {
			if !r.fixedType(t.TypeArgs().At(i), depth+1, false, false) {
				return false
			}
		}
		if !top {
			return true
		}
		switch u := t.Underlying().(type) {
		case *types.Struct:
			for i := range u.NumFields() {
				if u.Field(i).Embedded() {
					if !embedOK {
						return false
					}
				}
			}
		case *types.Interface:
			return false
		}
		return true
	}
	return false
}

// declaredNames is the names the package scope of any of files declares: a function
// that is no method, a type, a variable, a constant, or an import.
func declaredNames(files []*ast.File) map[string]bool {
	out := map[string]bool{}
	for _, f := range files {
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					out[d.Name.Name] = true
				}
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch s := spec.(type) {
					case *ast.TypeSpec:
						out[s.Name.Name] = true
					case *ast.ValueSpec:
						for _, id := range s.Names {
							out[id.Name] = true
						}
					case *ast.ImportSpec:
						if s.Name != nil {
							out[s.Name.Name] = true
						}
					}
				}
			}
		}
	}
	return out
}

// ownMethod says whether the selector f, called in the function fd, names a method
// that runs the same on every platform: the operand is the receiver or a parameter of
// fd, never assigned to (a closure included) and never has its address taken; the name
// is a method of the operand's type that the package declares once, in a file every
// platform builds, and the types of its signature are fixed ones; and the operand's
// type is a named type that is no interface and embeds nothing, or a pointer to one.
// A promoted method, a field, a method value, a chain, a type parameter, an interface
// and anything but a parameter are not shown to be it.
func (r *resolver) ownMethod(f *ast.SelectorExpr, fd *ast.FuncDecl) bool {
	// A call is found while its function's body is walked, so fd has one. An operand
	// that is no identifier, or one the checker does not resolve, is the nil of Uses:
	// no parameter is it.
	id, _ := f.X.(*ast.Ident)
	v := r.info.Uses[id]
	// spelled is nil for anything that is no parameter of fd; namedPlain(nil) is false,
	// so such an operand is refused by the last conjunct, and the lookups before it
	// only read.
	spelled := r.paramSpelling(fd, v)
	// The name is looked up in the parameter's own type; a name nothing declares is nil.
	// A field of function type is found too, and callee then finds no function for it.
	// fixedType of that type refuses an interface and a type parameter, and a type that
	// embeds a field unless the method is declared on the type itself (index length 1):
	// the method found is then never promoted nor an interface's.
	typ, pkg := varType(v)
	m, index, _ := types.LookupFieldOrMethod(typ, true, pkg, f.Sel.Name)
	// A method found at index length 1 is declared on the type itself: no embedded
	// field's method, promoted from deeper, can stand in for it.
	return r.alwaysDeclared(m) && r.fixedType(typ, 0, true, len(index) == 1) &&
		r.typeFixed(objType(m), 0) && !r.changes(fd.Body, v) &&
		r.namedPlain(spelled) && r.namedPlain(r.recvSpelling(m))
}

// recvSpelling is the receiver type as the declaration of the method m writes it; nil
// for anything that is no method a file of the package declares.
func (r *resolver) recvSpelling(m types.Object) ast.Expr {
	var pos token.Pos // no declaration is named at it
	if fn, ok := m.(*types.Func); ok {
		pos = fn.Pos()
	}
	for _, f := range r.files {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Name.Pos() == pos {
				return fd.Recv.List[0].Type
			}
		}
	}
	return nil
}

// namedPlain says whether the type expression e, as written, is the name of a type
// itself, optionally behind a pointer or an instantiation, and no alias: a file the
// build leaves out may declare an alias another way, and the method a call finds
// through it is then another one on that platform. Of a type that is no alias the
// name is the type the method is looked up in (fixedType has shown it a named type
// that embeds nothing), so the receiver of the method found is that very type. A
// qualified name, a parenthesis and any other expression are not shown to be one.
func (r *resolver) namedPlain(e ast.Expr) bool {
	for {
		switch x := e.(type) {
		case *ast.StarExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.IndexListExpr:
			e = x.X
		case *ast.Ident:
			tn, _ := r.info.Uses[x].(*types.TypeName) // nil for anything else
			return tn != nil && !tn.IsAlias()
		default:
			return false
		}
	}
}

// objType is the type of a variable or a function; of anything else, nil included, the
// invalid type.
func objType(o types.Object) types.Type {
	switch o := o.(type) {
	case *types.Var:
		return o.Type()
	case *types.Func:
		return o.Type()
	}
	return types.Typ[types.Invalid]
}

// varType is the type and package of the variable v; of anything else, nil included,
// the invalid type, in which no name is found.
func varType(v types.Object) (types.Type, *types.Package) {
	switch v := v.(type) {
	case *types.Var:
		return v.Type(), v.Pkg()
	}
	return types.Typ[types.Invalid], nil
}

// paramSpelling is the type expression, as written, of the receiver or of the parameter
// fd declares that is v (a result is not one: it is assigned to); nil when v is none.
// In type-checked code a nil v matches no name, a blank one included, which the checker
// defines as a variable: were it to match, the invalid type of nil has no method, and
// the lookup in it finds nil, which alwaysDeclared refuses.
func (r *resolver) paramSpelling(fd *ast.FuncDecl, v types.Object) ast.Expr {
	for _, fl := range []*ast.FieldList{fd.Recv, fd.Type.Params} {
		if fl == nil {
			continue
		}
		for _, field := range fl.List {
			for _, n := range field.Names {
				if r.info.Defs[n] == v {
					return field.Type
				}
			}
		}
	}
	return nil
}

// changes says whether body assigns to the variable v, or takes its address.
func (r *resolver) changes(body *ast.BlockStmt, v types.Object) bool {
	is := func(e ast.Expr) bool {
		id, _ := ast.Unparen(e).(*ast.Ident) // nil for a nil or another expression: no object
		return r.info.Uses[id] == v
	}
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		hit := false
		switch n := n.(type) {
		case *ast.AssignStmt:
			hit = slices.ContainsFunc(n.Lhs, is)
		case *ast.IncDecStmt:
			hit = is(n.X)
		case *ast.RangeStmt:
			hit = is(n.Key) || is(n.Value)
		case *ast.UnaryExpr:
			hit = n.Op == token.AND && is(n.X)
		}
		if hit {
			found = true
		}
		return !found
	})
	return found
}

// calledExpr is what a call calls, without its parentheses and the instantiation or
// index applied to it: check[0](n) calls check, f[T](x) calls f.
func calledExpr(fun ast.Expr) ast.Expr {
	for {
		fun = ast.Unparen(fun)
		switch f := fun.(type) {
		case *ast.IndexExpr:
			fun = f.X
		case *ast.IndexListExpr:
			fun = f.X
		default:
			return fun
		}
	}
}

// callee is the declaration the call c runs, as "<file>\x00<funcKey>", or "" when it
// runs none the checker can show: a function of an import, a method of an imported
// type (its package is not read, so the type is invalid and nothing is recorded), an
// interface method, a field of function type, a method value called through a local.
// A method promoted through an embedded field is not followed either: the checker
// does not see an imported embedded type, so a promoted name could be the wrong one.
// It is the one declaration, in its own file: a copy in a file the build leaves out
// is another declaration.
//
// A selector call is followed only where it is shown to run that method on every
// platform (ownMethod): a method of the type the function in fd is a method of, called
// on its receiver. Every other selector call is followed to nothing, so the push is
// refused.
func (r *resolver) callee(c *ast.CallExpr, fd *ast.FuncDecl) string {
	switch f := calledExpr(c.Fun).(type) {
	case *ast.SelectorExpr:
		if !r.ownMethod(f, fd) {
			return ""
		}
	case *ast.Ident:
	default:
		return ""
	}
	var pos token.Pos // no function: no position, and no key is kept for it
	if fn := calleeOf(r.info, c); fn != nil {
		pos = fn.Pos()
	}
	return r.keys[pos]
}

// bodyCalls is the names fd's body calls that can run, a local closure or parameter
// excepted. With res (nil: none) a call is "\x00" and the file and funcKey of the
// declaration it runs, and ".name", which names nothing and is never followed, when
// the checker does not show one. Without res a call spells a bare name, followed to
// the plain function of that name in the same file, or ".name".
func bodyCalls(fd *ast.FuncDecl, res *resolver) []string {
	var out []string
	locals := localNames(fd)
	liveCalls(nil, fd.Body, func(c *ast.CallExpr) {
		if id, ok := calledExpr(c.Fun).(*ast.Ident); ok && locals[id.Name] {
			return // a local closure or parameter, not the package's function
		}
		name := calleeName(c.Fun)
		if res != nil {
			if k := res.callee(c, fd); k != "" {
				name = "\x00" + k
			} else if !strings.HasPrefix(name, ".") {
				name = "." + name
			}
		}
		out = append(out, name)
	})
	return out
}

// funcsOf groups the refusals of one file by their function, with no selector
// call resolved.
func funcsOf(dir, name string, src []byte) (map[string]*fnRefusals, error) {
	return funcsIn(dir, name, src, nil)
}

// funcsIn is funcsOf given the resolver of the package the file is in.
func funcsIn(dir, name string, src []byte, res *resolver) (map[string]*fnRefusals, error) {
	fset := token.NewFileSet()
	var f *ast.File
	if res != nil {
		fset, f = res.fset, res.files[path.Join(dir, name)]
	}
	// bres is the resolver when the checker read this very file, and nil when the
	// file was parsed here (a file the build leaves out): its names are bound to nothing.
	bres := res
	if f == nil {
		var err error
		fset, bres = token.NewFileSet(), nil
		if f, err = parser.ParseFile(fset, path.Join(dir, name), src, parser.ParseComments); err != nil {
			return nil, err
		}
	}
	out := map[string]*fnRefusals{}
	aliased := map[*ast.FuncDecl]map[*ast.Object]bool{}
	get := func(key, bare string) *fnRefusals {
		if out[key] == nil {
			out[key] = &fnRefusals{bare: bare, key: key}
		}
		return out[key]
	}
	// Every file has its package level, empty or not: a file whose last
	// package-level refusal is deleted must still HAVE one to compare with.
	get(packageLevel, packageLevel)
	var decls []*ast.FuncDecl
	ifAt := map[string]*ast.IfStmt{}
	caseAt := map[string]caseGuard{} // the refusing clauses of a switch (#90), keyed as ifAt is
	ast.Inspect(f, func(n ast.Node) bool {
		if i, ok := n.(*ast.IfStmt); ok {
			ifAt[fmt.Sprint(fset.PositionFor(i.Pos(), false).Line, "\x00", norm(fset, i.Cond))] = i
		}
		if sw, ok := n.(*ast.SwitchStmt); ok {
			for _, cg := range caseGuards(fset, sw) {
				caseAt[cg.key()] = cg
			}
		}
		return true
	})
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok {
			decls = append(decls, fd)
			fr := get(funcKey(fd), fd.Name.Name)
			if fd.Body == nil {
				continue
			}
			fr.shape = string(src[fset.PositionFor(fd.Type.Params.Pos(), false).Offset:fset.PositionFor(fd.End(), false).Offset])
			fr.sig = string(src[fset.PositionFor(fd.Type.Params.Pos(), false).Offset:fset.PositionFor(fd.Body.Lbrace, false).Offset])
			fr.body = bodyTokens(fset, src, fd.Body)
			fr.params = paramsOf(fd)
			fr.paramKeys, fr.bind = bres.paramKeys(fd), bindOf(fd.Body, fd, fd.Body.Pos(), fd.Body.End(), paramSet(fd))
			fr.typed, fr.addr = bres != nil && bres.info != nil, bres.takesParamAddr(fd)
			fr.calls = append(fr.calls, bodyCalls(fd, res)...)
		}
	}
	nest := map[*ast.FuncDecl]map[ast.Node]string{}
	for _, g := range guardsOfFile(dir, name, fset, f, src, false, false, false) {
		// guardsOfIf names an `if` by where it starts and what it asks, so the
		// statement is always found; a guard that is no `if` is a clause (#90).
		// A clause and an `if` on one line with the same text must not share an entry:
		// the guard says which it is.
		var ifs *ast.IfStmt
		if g.caseKey == "" {
			ifs = ifAt[fmt.Sprint(g.line, "\x00", g.cond)]
		}
		// node is what the guard is: its position says which function holds it, and
		// it is never a nil *ast.IfStmt, which has no Pos to ask.
		var node ast.Node
		clause := ""
		body, bsrc, ors := (*ast.BlockStmt)(nil), src, []string(nil)
		if ifs != nil {
			if alwaysFalse(ifs.Cond) {
				continue // a guard that cannot fire refuses nothing
			}
			node, body, ors = ifs, ifs.Body, orsOf(fset, ifs.Cond)
		} else {
			clause = "case"
			cg := caseAt[g.caseKey]
			if cg.neverFires() {
				continue
			}
			node, ors = cg.clause, cg.ors
			if cg.clause.List == nil {
				clause = "default"
			}
			body, bsrc = cg.block(fset, src)
		}
		fr, in := out[packageLevel], ""
		var encl *ast.FuncDecl
		for _, fd := range decls {
			if node.Pos() >= fd.Pos() && node.Pos() < fd.End() {
				encl = fd
				fr = get(funcKey(fd), fd.Name.Name)
				if nest[fd] == nil {
					nest[fd] = nestingsOf(fd)
				}
				in = nest[fd][node]
			}
		}
		skel, rets := bodyShape(fset, bsrc, body)
		oc, oa := outCallOf(body)
		carry := outlinable(body)
		if carry && encl != nil {
			if aliased[encl] == nil {
				aliased[encl] = bres.aliasedIn(encl)
			}
			carry = !usesAliased(body, aliased[encl])
		}
		rf := ref{
			cond: g.cond, body: bodyTokens(fset, bsrc, body), ors: ors, line: g.line, in: in,
			skel: skel, rets: rets, clause: clause, outCall: oc, outArgs: oa, plain: carry,
		}
		if rf.plain && encl != nil {
			rf.bind = bindOf(body, encl, body.Pos(), body.End(), nil)
		}
		if oc != "" {
			rf.argKeys = bres.argKeysOf(body, oa)
			rf.callee = bres.calleeOf(body)
		}
		fr.refs = append(fr.refs, rf)
	}
	return out, nil
}

// pkgFuncs is the refusals of a package: file (repo-relative) -> function key.
type pkgFuncs map[string]map[string]*fnRefusals

// take removes the first ref that ok accepts, and says whether there was one.
func take(refs *[]ref, ok func(ref) bool) bool {
	if i := slices.IndexFunc(*refs, ok); i >= 0 {
		*refs = slices.Delete(*refs, i, i+1)
		return true
	}
	return false
}

// freshConds counts, per declaration (its file and key: receiver and name) and
// condition, the refusals the head has beyond the base: what a callee ADDED, as
// opposed to what it always had. Two declarations share nothing, not a name and not a
// platform copy. A condition that a base function had and that no function of the
// head has under that key any more (the receiver renamed, a function made a method)
// is moved, not added: it is netted against the declarations new in the head.
func freshConds(base, head pkgFuncs) map[string]int {
	count := map[string]int{}
	gone := map[string]int{} // condition -> how many of a vanished base function
	for file, fns := range base {
		for key, fn := range fns {
			for _, r := range fn.refs {
				count[file+"\x00"+key+"\x00"+r.cond]--
				if head[file][key] == nil {
					gone[r.cond]++
				}
			}
		}
	}
	var added []string
	for file, fns := range head {
		for key, fn := range fns {
			for _, r := range fn.refs {
				count[file+"\x00"+key+"\x00"+r.cond]++
			}
			if base[file][key] == nil {
				added = append(added, file+"\x00"+key)
			}
		}
	}
	slices.Sort(added)
	for _, id := range added {
		file, key, _ := strings.Cut(id, "\x00")
		for _, r := range head[file][key].refs {
			if k := id + "\x00" + r.cond; gone[r.cond] > 0 && count[k] > 0 {
				gone[r.cond]--
				count[k]--
			}
		}
	}
	return count
}

// declOf is the declaration a call names, or nil. "\x00", the file and the key name
// the one declaration the type checker resolved, in the file it is in; a bare name
// (a file the checker did not read) names the plain function of that name in the
// caller's own file; ".name" names nothing and is not followed.
func declOf(name string, caller *fnRefusals, head pkgFuncs) *fnRefusals {
	if rest, ok := strings.CutPrefix(name, "\x00"); ok {
		file, key, _ := strings.Cut(rest, "\x00")
		return head[file][key]
	}
	// ".name" is no function's key, so the lookup finds nothing.
	return head[caller.file][name]
}

// newCallee is the conditions of the refusals that every function fn calls,
// transitively, among the package's, has ADDED (see freshConds).
func newCallee(fn *fnRefusals, head pkgFuncs, fresh map[string]int) map[string]int {
	left := maps.Clone(fresh)
	got := map[string]int{}
	seen := map[*fnRefusals]bool{fn: true}
	for queue := []*fnRefusals{fn}; len(queue) > 0; queue = queue[1:] {
		for _, name := range queue[0].calls {
			c := declOf(name, queue[0], head)
			if c == nil || seen[c] {
				continue
			}
			// A declaration of the caller's own file runs wherever the caller is built:
			// any other declaration of its key there would not compile, so no other copy
			// runs with this caller. That holds for a function by its name, and for a
			// method because ownMethod follows one only when its receiver, and the type
			// the call is made on, are written as the type's own name: a key that spells
			// an alias, which a platform may mean otherwise, is never followed. One of
			// another file is not shown to be the one that runs when a file the build
			// leaves out may mean its name or type otherwise.
			copies := []*fnRefusals{c}
			if c.file != queue[0].file {
				if c.shadowed {
					continue
				}
				copies = copiesOf(c, head)
			}
			for _, o := range copies {
				seen[o] = true
			}
			for cond, n := range commonFresh(copies, left) {
				got[cond] += n
			}
			// What a copy calls runs only where that copy is built: it is not what
			// the other copies run, so it is followed for a lone declaration only.
			if len(copies) == 1 {
				queue = append(queue, c)
			}
		}
	}
	return got
}

// copiesOf is every declaration a call may run: the one the checker resolved and
// each other declaration of the same key in the package's files, built or not,
// since another platform builds the other one.
func copiesOf(c *fnRefusals, head pkgFuncs) []*fnRefusals {
	var out []*fnRefusals
	for _, file := range slices.Sorted(maps.Keys(head)) {
		if o := head[file][c.key]; o != nil {
			out = append(out, o)
		}
	}
	return out
}

// commonFresh is the fresh conditions (see freshConds) that every one of copies
// holds, with how many of each; it takes them out of left.
func commonFresh(copies []*fnRefusals, left map[string]int) map[string]int {
	var common map[string]int
	for _, c := range copies {
		have := map[string]int{}
		for _, r := range c.refs {
			if have[r.cond] < left[c.file+"\x00"+c.key+"\x00"+r.cond] {
				have[r.cond]++
			}
		}
		if common == nil {
			common = have
			continue
		}
		for cond, n := range common {
			common[cond] = min(n, have[cond])
		}
	}
	for cond, n := range common {
		for _, c := range copies {
			left[c.file+"\x00"+c.key+"\x00"+cond] -= n
		}
	}
	return common
}

// answered settles the base refusals of a function that still exists and that
// neither it nor its callees kept as they were. spare is what the function has
// that the base did not.
func answered(file, key string, unmatched, spare []ref) []removal {
	done := make([]bool, len(unmatched))
	// Merged: `if a {X}; if b {X}` made `if a || b {X}`.
	for si := 0; si < len(spare); si++ {
		if len(spare[si].ors) < 2 {
			continue
		}
		var used []int
		for _, op := range spare[si].ors {
			j := -1
			for i, u := range unmatched {
				if !done[i] && !slices.Contains(used, i) && u.cond == op && sameBody(u, spare[si]) {
					j = i
					break
				}
			}
			if j < 0 {
				break
			}
			used = append(used, j)
		}
		if len(used) == len(spare[si].ors) {
			for _, j := range used {
				done[j] = true
			}
			spare = slices.Delete(spare, si, si+1)
			si--
		}
	}
	var gone []removal
	for i, u := range unmatched {
		var site editSite // the head's guard the take above matched last: the one it took
		switch {
		case done[i]:
		case take(&spare, func(r ref) bool {
			if r.cond != u.cond {
				return false
			}
			site = editSite{was: u.line, now: r.line}
			return true
		}):
			gone = append(gone, removal{file: file, fn: key, cond: u.cond, clause: u.clause, changed: true, edit: site})
		case take(&spare, func(r ref) bool { return sameBody(u, r) }):
			// The condition was edited in place: the sweep judges the edited line.
			// Or the guard stayed and only its unconditional return went: kept
			// says so, and judgeRemoved drops it unless conditions were inserted
			// into the guard that no assertion holds (bodyedit.go).
			gone = append(gone, removal{file: file, fn: key, cond: u.cond, clause: u.clause, changed: true, edit: editSite{was: u.line, kept: true}})
		default:
			gone = append(gone, removal{file: file, fn: key, cond: u.cond, clause: u.clause})
		}
	}
	return gone
}

// outlined says whether the head refusal h is the base refusal b with its block carried
// into a function of its own: the same condition; h's block is only a call of a plain
// function of the same file that the base did not have and no other file of the head
// declares; that function's parameters are the names it is called with, in order; and
// its whole block is b's block token for token, which b can be carried into (no bare
// return, defer, jump or closure). The condition still refuses, and what it did still
// runs, in the same order and on the same values.
func outlined(file string, b, h ref, base, head pkgFuncs) bool {
	if b.cond != h.cond || h.outCall == "" || !b.plain {
		return false
	}
	c := head[file][h.outCall]
	if c == nil || base[file][h.outCall] != nil || c.body != b.body || !slices.Equal(c.params, h.outArgs) {
		return false
	}
	// Without the checker nothing says which function the call runs, what a parameter
	// is typed as, or whether the body writes through one: no move is accepted then.
	// The name alone is not the function either: it must resolve to the top-level one.
	if !h.callee || !c.typed || c.addr {
		return false
	}
	// The same tokens must mean the same things: every name of the body is bound to
	// what it was bound to in the guard, a parameter being the variable the call passes
	// for it, of the type of that variable.
	if len(b.bind) == 0 || !slices.Equal(b.bind, c.bind) || !argsMatch(h.argKeys, c.paramKeys) {
		return false
	}
	for f, fns := range head {
		if f != file && fns[h.outCall] != nil {
			return false
		}
	}
	return true
}

// removedFrom compares one file's base functions with the pushed package.
func removedFrom(file string, base, head pkgFuncs, fresh map[string]int) []removal {
	var pool []ref // the refusals of functions the base did not have
	for f, fns := range head {
		for key, fn := range fns {
			if base[f][key] == nil {
				pool = append(pool, fn.refs...)
			}
		}
	}
	var gone []removal
	for _, key := range slices.Sorted(maps.Keys(base[file])) {
		was := base[file][key]
		now := head[file][key]
		if now == nil {
			// The function is gone, renamed, or moved to another file: its
			// refusals are answered only by the same refusal in a NEW function,
			// token for token (not sameBody: a function that gained results keeps its
			// key, so an unrelated new one with an extra zero is not the same guard).
			for _, b := range was.refs {
				if !take(&pool, func(r ref) bool { return r.cond == b.cond && r.body == b.body }) {
					gone = append(gone, removal{file: file, fn: key, cond: b.cond, clause: b.clause})
				}
			}
			continue
		}
		spare := slices.Clone(now.refs)
		helped := newCallee(now, head, fresh)
		var unmatched []ref
		for _, b := range was.refs {
			switch {
			case take(&spare, func(r ref) bool { return r.cond == b.cond && sameBody(b, r) }):
			case take(&spare, func(r ref) bool { return outlined(file, b, r, base, head) }):
			case helped[b.cond] > 0:
				helped[b.cond]--
			default:
				unmatched = append(unmatched, b)
			}
		}
		gone = append(gone, answered(file, key, unmatched, spare)...)
	}
	return gone
}

// source is where a package is read from: a git ref's tree, or, with ref "", the
// working tree.
//
// plain says the calls of what is read are not: the refusals are, and no type check
// runs. The base side is read so, as only the pushed side's calls are followed.
type source struct {
	root, ref string
	plain     bool
}

// names lists the entries of dir, repo-relative.
func (s source) names(dir string) ([]string, error) {
	if s.ref != "" {
		// -z: a name is what git printed up to its NUL, so a path holding white space
		// or a newline is read whole (strings.Fields lost it, and the push was only
		// `failed`, which a waiver passes, where a removal is refused whatever the waiver).
		args := []string{"ls-tree", "-z", "--name-only", s.ref}
		if dir != "." {
			args = append(args, "--", literal(dir+"/")) // literal: `:` and `:(top)x` are magic otherwise
		}
		list, err := gitOut(s.root, args...)
		var out []string
		for _, n := range strings.Split(string(list), "\x00") {
			if n != "" {
				out = append(out, n)
			}
		}
		return out, err
	}
	entries, err := readDir(filepath.Join(s.root, filepath.FromSlash(dir)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil // a directory the push deletes
	}
	var out []string
	for _, e := range entries {
		out = append(out, path.Join(dir, e.Name()))
	}
	return out, err
}

// read is one file, by the repo-relative name names gave.
func (s source) read(name string) ([]byte, error) {
	if s.ref != "" {
		return gitOut(s.root, "show", s.ref+":"+name)
	}
	return readSource(filepath.Join(s.root, filepath.FromSlash(name)))
}

// goTree and goBlobs read every non-test Go file of dir, by repo-relative name. From a git
// ref it is TWO git processes however many files there are: `git ls-tree` names the
// blobs and ONE `git cat-file --batch` reads them (git-cat-file(1) "BATCH OUTPUT";
// #96: a `git show` per file was 288 processes per side, 97 % of the hook's 26 s on
// a 288-file package, and the whole of its 25 s budget under load).
//
// It is two steps so each keeps its own refusal in pkgOf: goTree names the files (and,
// from a ref, their blob ids), goBlobs reads them.
func (s source) goTree(dir string) (names, ids []string, err error) {
	if s.ref == "" {
		all, err := s.names(dir)
		if err != nil {
			return nil, nil, err
		}
		for _, n := range all {
			if strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go") {
				fi, err := os.Stat(filepath.Join(s.root, filepath.FromSlash(n)))
				if err != nil {
					return nil, nil, err
				}
				if fi != nil && fi.IsDir() {
					continue // a directory named x.go holds no source file
				}
				names = append(names, n)
			}
		}
		return names, nil, nil
	}
	// -z: a name is what git printed up to its NUL, so a path holding white space or
	// a newline is read whole. "<mode> SP <type> SP <id> TAB <path>" (git-ls-tree(1)).
	// ⛔ The directory is a LITERAL pathspec after `--`: a directory named `:` or
	// `:(top)x` is magic otherwise, lists another tree, and a guard removed under it is
	// never seen.
	args := []string{"ls-tree", "-z", s.ref}
	if dir != "." {
		args = append(args, "--", literal(dir+"/"))
	}
	list, err := gitOut(s.root, args...)
	if err != nil {
		return nil, nil, err
	}
	ents := strings.Split(string(list), "\x00")
	for i, ent := range ents {
		if ent == "" && i == len(ents)-1 {
			continue // the empty element after the last NUL, and only that
		}
		meta, name, ok := strings.Cut(ent, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 3 {
			return nil, nil, fmt.Errorf("git ls-tree: entry %q is not \"<mode> <type> <id>\\t<path>\"", ent)
		}
		if name == dir && f[1] != "tree" {
			// The directory asked for is a file, a symlink or a submodule on this side:
			// it holds no Go file, which is an answer (the guards in it are gone).
			return nil, nil, nil
		}
		if path.Dir(name) != dir {
			return nil, nil, fmt.Errorf("git ls-tree: entry %q is not in %q", name, dir)
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		if f[1] != "blob" || f[0] == "120000" {
			// A directory or a submodule named x.go holds no source file, and a symlink's
			// blob is its TARGET PATH, not Go: parsed, it would be a parse error that hides
			// what happened. Left out, the guards of the file it replaced are lost.
			continue
		}
		names, ids = append(names, name), append(ids, f[2])
	}
	return names, ids, nil
}

// goBlobs reads the files goTree named: one cat-file for all of a ref's blobs, the
// working tree's files one by one.
func (s source) goBlobs(names, ids []string) (map[string][]byte, error) {
	all := make(map[string][]byte, len(names))
	if s.ref == "" {
		for _, n := range names {
			b, err := s.read(n)
			if err != nil {
				return nil, err
			}
			all[n] = b
		}
		return all, nil
	}
	blobs, err := gitBlobs(s.root, ids)
	if err != nil {
		return nil, err
	}
	if len(blobs) != len(names) {
		return nil, fmt.Errorf("git cat-file --batch: %d blobs for %d names", len(blobs), len(names))
	}
	for i, n := range names {
		if i < len(blobs) { // the count was checked above; this keeps a missing blob from indexing past the slice
			all[n] = blobs[i]
		}
	}
	return all, nil
}

// shortRef cuts a 40-digit object id to 12 for a message; a name stays whole.
func shortRef(ref string) string {
	if len(ref) == 40 && strings.Trim(ref, "0123456789abcdef") == "" {
		return ref[:12]
	}
	return ref
}

// gitBlobs reads the blobs the ids name, in order, with ONE git process. ⛔ A blob
// git does not hold, a header that names another object, or output past maxGitOut
// in all is an error: the caller refuses, never reads a missing file as an empty one.
// It is a variable so a test can count the processes or fail the read.
var gitBlobs = func(dir string, ids []string) ([][]byte, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := gitCmd(ctx, dir, "cat-file", "--batch")
	cmd.Stdin = strings.NewReader(strings.Join(ids, "\n") + "\n")
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	w := &capped{left: maxGitOut, cancel: cancel}
	cmd.Stdout = w
	if err := cmd.Run(); err != nil {
		if w.over {
			return nil, fmt.Errorf("git cat-file --batch: output over %d bytes", maxGitOut)
		}
		return nil, fmt.Errorf("git cat-file --batch: %v: %s", err, strings.TrimSpace(errBuf.String()))
	}
	// "<id> SP blob SP <size> LF <size bytes> LF" for each id (git-cat-file(1) BATCH OUTPUT).
	data := w.buf.Bytes()
	out := make([][]byte, 0, len(ids))
	for _, id := range ids {
		nl := bytes.IndexByte(data, '\n')
		if nl < 0 {
			return nil, fmt.Errorf("git cat-file --batch: output ends before %s", id)
		}
		header := string(data[:nl])
		data = data[nl+1:]
		f := strings.Fields(header)
		if len(f) != 3 || f[0] != id || f[1] != "blob" {
			return nil, fmt.Errorf("git cat-file --batch: object %s: %q", id, header)
		}
		size, err := strconv.Atoi(f[2])
		if err != nil || size < 0 || size >= len(data) {
			return nil, fmt.Errorf("git cat-file --batch: object %s: size %q does not fit its output", id, f[2])
		}
		if data[size] != '\n' {
			return nil, fmt.Errorf("git cat-file --batch: object %s: %d bytes are not followed by a newline", id, size)
		}
		// data[:size:size]: a blob must not keep the capacity that runs into the next one.
		out = append(out, data[:size:size])
		data = data[size+1:] // the blob, then git's newline
	}
	if len(data) != 0 {
		return nil, fmt.Errorf("git cat-file --batch: %d bytes after the last object", len(data))
	}
	return out, nil
}

// pkgMemo keeps the packages one judgment has read, by side and directory: a push
// that modifies five files of a package reads that package twice, not ten times. It
// lives for one judgeRemoved, so a ref that moves is never read stale. An error is
// kept too: a package that could not be read is not read again to find it fine.
type pkgMemo map[string]memoed

type memoed struct {
	pkg pkgRead
	err error
}

func (m pkgMemo) pkgOf(s source, dir string) (pkgRead, error) {
	if s.ref == "" { // the working tree is not a fixed thing
		return pkgOf(s, dir)
	}
	k := s.root + "\x00" + s.ref + "\x00" + strconv.FormatBool(s.plain) + "\x00" + dir
	if e, ok := m[k]; ok {
		return e.pkg, e.err
	}
	p, err := pkgOf(s, dir)
	m[k] = memoed{p, err}
	return p, err
}

// pkgRead is a package as one source holds it: the refusals and the bytes of every
// file the native build includes.
type pkgRead struct {
	funcs pkgFuncs
	src   map[string][]byte
}

// pkgOf reads every non-test Go file of dir, whatever its build constraint. A file
// the native build includes that does not parse is a *parseError; one it leaves
// out and that does not parse holds no refusal anyone can read, and is skipped.
func pkgOf(s source, dir string) (pkgRead, error) {
	names, ids, err := s.goTree(dir)
	if err != nil {
		return pkgRead{}, err
	}
	all, err := s.goBlobs(names, ids)
	if err != nil {
		return pkgRead{}, err
	}
	ctx := build.Default
	ctx.OpenFile = func(p string) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(all[filepath.ToSlash(p)])), nil
	}
	out := pkgRead{funcs: pkgFuncs{}, src: map[string][]byte{}}
	// The files the build selects are type-checked together, one package name at a
	// time, so that a selector call can be followed to the method it runs and to no
	// other. A file the build leaves out is read alone and follows no selector call,
	// which errs toward refusing.
	built := map[string]bool{}
	var unbuilt []*ast.File // the files the build leaves out, read alone
	fset := token.NewFileSet()
	byPkg := map[string][]*ast.File{}
	parsed := map[string]*ast.File{}
	for _, n := range slices.Sorted(maps.Keys(all)) {
		ok, err := ctx.MatchFile(dir, path.Base(n))
		if err != nil {
			return pkgRead{}, &parseError{n, err}
		}
		built[n] = ok
		if !ok {
			if f, err := parser.ParseFile(token.NewFileSet(), n, all[n], 0); err == nil {
				unbuilt = append(unbuilt, f)
			}
			continue
		}
		name := path.Join(dir, path.Base(n))
		if f, err := parser.ParseFile(fset, name, all[n], parser.ParseComments); err == nil {
			parsed[n] = f
			if !s.plain { // the calls of this side are not read: nothing to check
				byPkg[f.Name.Name] = append(byPkg[f.Name.Name], f)
			}
		}
	}
	// The names any file declares, built or not, whatever its package: a platform
	// that builds one may mean by `error` what it declares.
	declared := declaredNames(append(slices.Collect(maps.Values(parsed)), unbuilt...))
	resolvers := map[string]*resolver{} // file -> the resolver of its package
	for _, pkgName := range slices.Sorted(maps.Keys(byPkg)) {
		// funcsIn merges the declarations that share a key, in one file or in
		// several built ones, so a key stands for the declaration the checker
		// resolved only when it is the package's one: a call to any of two is
		// followed to nothing.
		per := map[string]int{}
		for _, f := range byPkg[pkgName] {
			for _, d := range f.Decls {
				if fd, ok := d.(*ast.FuncDecl); ok {
					per[funcKey(fd)]++
				}
			}
		}
		res := &resolver{fset: fset, files: map[string]*ast.File{}, keys: map[token.Pos]string{},
			always: map[string]bool{}, declared: declared,
			specs: map[token.Pos]*ast.TypeSpec{}}
		res.info = &types.Info{
			Defs:       map[*ast.Ident]types.Object{},
			Uses:       map[*ast.Ident]types.Object{},
			Selections: map[*ast.SelectorExpr]*types.Selection{},
		}
		// A package the checker does not answer for resolves nothing: its selector
		// calls are followed to nothing, so the push is refused, never released.
		if err := checked(pkgName, fset, byPkg[pkgName], res.info); err != nil {
			res = nil
		}
		for n, f := range parsed {
			if f.Name.Name != pkgName {
				continue
			}
			if res != nil {
				res.files[path.Join(dir, path.Base(n))] = f
				res.always[path.Join(dir, path.Base(n))] = !constrained(path.Base(n), all[n])
				ast.Inspect(f, func(m ast.Node) bool {
					if ts, ok := m.(*ast.TypeSpec); ok {
						res.specs[ts.Name.Pos()] = ts
					}
					return true
				})
				for _, d := range f.Decls {
					if fd, ok := d.(*ast.FuncDecl); ok {
						if k := funcKey(fd); per[k] == 1 {
							res.keys[fd.Name.Pos()] = n + "\x00" + k
						}
					}
				}
			}
			resolvers[n] = res
		}
	}
	for _, n := range slices.Sorted(maps.Keys(all)) {
		ok := built[n]
		// ⛔ A file the build leaves out is judged all the same: a guard in
		// g_windows.go or behind a tag is a guard, and deleting it from a host that
		// does not build it must not pass. Only its PARSE failure is not a refusal.
		funcs, err := funcsIn(dir, path.Base(n), all[n], resolvers[n])
		if err != nil {
			if ok {
				return pkgRead{}, &parseError{n, err}
			}
			continue
		}
		for _, fr := range funcs {
			fr.file = n
		}
		out.funcs[n], out.src[n] = funcs, all[n]
	}
	other := declsOf(unbuilt)
	for _, fns := range out.funcs {
		for _, fr := range fns {
			fr.shadowed = other.shadows(fr)
		}
	}
	return out, nil
}

// removalsIn is what the push removes from one file it modifies or deletes.
// broken says err is a file of the HEAD side that the build includes and that does
// not parse: a refusal, where any other err is only said.
//
// It reads the base's tree against the pushed one and nothing else: what a sweep
// of the branch asked about is judged on its own, by content (ledger.go).
func removalsIn(was, now source, f string, memo pkgMemo) (gone []removal, broken bool, err error) {
	dir := path.Dir(f)
	was.plain = true
	old, err := memo.pkgOf(was, dir)
	if err != nil {
		return nil, false, err
	}
	// A file the base does not hold (new, or unparsable and left out of its build)
	// has nothing to lose, but its HEAD side is still read: it may be built, and
	// broken, now.
	oldSrc := old.src[f]
	cur, err := memo.pkgOf(now, dir)
	if err != nil {
		var pe *parseError
		return nil, errors.As(err, &pe), err
	}
	fresh := freshConds(old.funcs, cur.funcs)
	if isGenerated(oldSrc) && isGenerated(cur.src[f]) {
		return nil, false, nil // regenerated, not edited: the generator is what holds it
	}
	return removedFrom(f, old.funcs, cur.funcs, fresh), false, nil
}

// trailerLine is one Refusal-Removed trailer: "<file>:<func>" and the rest, which
// answers a removal only when it starts with that removal's condition and ": ".
type trailerLine struct{ key, rest string }

// removalTrailers reads the Refusal-Removed trailers of the pushed commits,
// newest commit first: "<file>:<func>: <condition>: <reason>" is the key
// "<file>:<func>" and the rest. The rest is NOT split further (a condition holds
// colons); answerRemovals matches it by prefix against a removal's condition. A
// line with no rest answers nothing.
func removalTrailers(root, base string) ([]trailerLine, error) {
	out, err := gitOut(root, "log", "--format=%(trailers:key="+trailerKey+",valueonly,unfold)", base+"..HEAD")
	if err != nil {
		return nil, err
	}
	var lines []trailerLine
	for _, line := range strings.Split(string(out), "\n") {
		parts := strings.SplitN(line, ":", 3)
		if len(parts) != 3 || strings.TrimSpace(parts[2]) == "" {
			continue
		}
		lines = append(lines, trailerLine{strings.TrimSpace(parts[0]) + ":" + strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2])})
	}
	return lines, nil
}

// answerRemovals pairs removals with trailer lines, one line to one removal: a
// line answers the first removal, in order, of its key whose condition it starts
// with ("<condition>: <reason>"), and is then spent. reasons[i] is the reason of
// gone[i], or "" when nothing answers it. unmatched is the lines that answered
// no removal at all.
func answerRemovals(gone []removal, lines []trailerLine) (reasons []string, unmatched []string) {
	reasons = make([]string, len(gone))
	spent := make([]bool, len(lines))
	for i, r := range gone {
		for j, l := range lines {
			if spent[j] || l.key != r.trailerKeyOf() {
				continue
			}
			reason, ok := strings.CutPrefix(l.rest, r.cond+": ")
			if reason = strings.TrimSpace(reason); !ok || reason == reasonPlaceholder {
				continue
			}
			spent[j] = true
			reasons[i] = reason
			break
		}
	}
	for j, l := range lines {
		if spent[j] {
			continue
		}
		said := "⚠ a " + trailerKey + " line names no removed condition, so it answers nothing: " + l.key + ": " + l.rest
		for _, r := range gone {
			if reason, ok := strings.CutPrefix(l.rest, r.cond+": "); l.key == r.trailerKeyOf() && ok {
				said = "⚠ a " + trailerKey + " line names a condition already answered by a newer line, so it answers nothing: " + l.key + ": " + l.rest
				if strings.TrimSpace(reason) == reasonPlaceholder {
					said = "⚠ a " + trailerKey + " line keeps the placeholder " + reasonPlaceholder + " in place of a reason, so it answers nothing: " + l.key + ": " + l.rest
				}
				break
			}
		}
		unmatched = append(unmatched, said)
	}
	return reasons, unmatched
}

// reasonPlaceholder is what the remedy prints where the reason goes: a line that
// keeps it has said nothing.
const reasonPlaceholder = "<reason>"

// strayTrailers is the keys ("<file>:<func>") of the lines of the pushed commits'
// messages that spell a Refusal-Removed trailer and that git does not read as one:
// a trailer block is the LAST paragraph of a message (git-interpret-trailers(1)), so
// a line in a paragraph above it, say above a separate Co-Authored-By paragraph,
// answers nothing. It is only used to say so: it never answers a removal.
func strayTrailers(root, base string) (map[string]bool, error) {
	out, err := gitOut(root, "log", "-z", "--format=%B", base+"..HEAD")
	if err != nil {
		return nil, err
	}
	stray := map[string]bool{}
	for _, msg := range strings.Split(string(out), "\x00") {
		for _, line := range strings.Split(msg, "\n") {
			head, rest, ok := strings.Cut(strings.TrimSpace(line), ":")
			if !ok || !strings.EqualFold(strings.TrimSpace(head), trailerKey) {
				continue
			}
			parts := strings.SplitN(rest, ":", 3)
			if len(parts) == 3 && strings.TrimSpace(parts[2]) != "" {
				stray[strings.TrimSpace(parts[0])+":"+strings.TrimSpace(parts[1])] = true
			}
		}
	}
	return stray, nil
}

// touchedFiles is the Go files the push names. It asks for the commits' own names,
// not the net diff, so a guard added and deleted inside the push is still named;
// -z, so a non-ASCII name is the raw one; and a merge commit is shown against its
// FIRST parent (what the merge brought onto this branch). With worktree the commit
// being made is not in the range: the index and working tree against base are
// named too, added files included.
func touchedFiles(root, base string, worktree bool) ([]string, error) {
	out, err := gitOut(root, "log", "-z", "--format=", "--name-only", "--no-renames", "--full-history", "--diff-merges=first-parent", base+"..HEAD", "--", "*.go")
	if err != nil {
		return nil, err
	}
	all := string(out)
	if worktree {
		more, err := gitOut(root, "diff", "-z", "--name-only", "--no-renames", base, "--", "*.go")
		if err != nil {
			return nil, err
		}
		all += "\x00" + string(more)
	}
	files := judgedFilesZ(all)
	slices.Sort(files)
	return slices.Compact(files), nil
}

// judgedFilesZ is judgedFiles for the NUL-separated names of a `-z` listing, used as
// git printed them: judgedFiles trims and splits on newlines, which would lose a
// directory whose name starts with white space or holds a newline.
func judgedFilesZ(list string) []string {
	var out []string
	for _, n := range strings.Split(list, "\x00") {
		if strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go") && !underSkippedDir(n) {
			out = append(out, n)
		}
	}
	return out
}

// mergeSwept adds the removals a sweep vouched for to those the base side says.
// The base side may already say one. Where it is the same refusal, said with or
// without where the guard went, it is said once: with where, which the base
// side cannot know.
func mergeSwept(gone, swept []removal) []removal {
	for _, r := range swept {
		at := slices.IndexFunc(gone, func(g removal) bool {
			g.unswept, g.edit = spot{}, editSite{}
			plain := r
			plain.unswept, plain.edit = spot{}, editSite{}
			return g == plain
		})
		switch {
		case at < 0:
			gone = append(gone, r)
		case r.unswept != spot{} && gone[at].unswept == spot{}:
			gone[at].unswept = r.unswept
		}
	}
	return gone
}

// answerThenMerge drops what the head answers, THEN merges the ledger's removals
// in: a removal the ledger says, equal on file, function and condition to one
// dropped here, is a refusal of its own that this answer does not excuse.
func answerThenMerge(v *verdictOf, base string, worktree bool, gone, swept []removal) []removal {
	gone = slices.DeleteFunc(gone, func(r removal) bool {
		return bodyEditCaught(v, base, worktree, r) || keptGuardHeld(v, base, worktree, r)
	})
	return mergeSwept(gone, swept)
}

// judgeRemoved fills v.removed, v.allowed and v.broken from what the push
// deletes. With worktree the HEAD side is the working tree, for a push the hook
// meets before the commit it sends exists.
func judgeRemoved(v *verdictOf, base string, worktree bool) {
	// T (a type change: a file that becomes a symlink or a submodule) is listed with M
	// and D: its guards are gone from the HEAD side, which goTree reads as blobs only.
	head, args := "HEAD", []string{"diff", "-z", "--name-only", "--no-renames", "--diff-filter=MDT", base, "HEAD", "--", "*.go"}
	if worktree {
		head, args = "", []string{"diff", "-z", "--name-only", "--no-renames", "--diff-filter=MDT", base, "--", "*.go"}
	}
	list, err := gitOut(v.root, args...)
	if err != nil {
		v.failed = append(v.failed, "refusals removed: "+err.Error())
		return
	}
	// What a sweep vouched for and the push committed, then dropped: by content alone.
	swept, err := sweptRemovals(v.root, base, worktree)
	if err != nil {
		// ⛔ Not judged is refused: a ledger that cannot be read against the push
		// vouches for nothing, and excuses nothing.
		v.unread = append(v.unread, err.Error())
		return
	}
	var gone []removal
	memo := pkgMemo{}
	for _, f := range judgedFilesZ(string(list)) {
		g, broken, err := removalsIn(source{root: v.root, ref: base}, source{root: v.root, ref: head}, f, memo)
		switch {
		case broken:
			v.broken = append(v.broken, err.Error()) // a *parseError names its file
		case errors.As(err, new(*parseError)):
			// A BASE that does not parse is said: refusing it would deadlock the
			// push that repairs it. Git failing to answer is not that.
			v.unjudged = append(v.unjudged, f+": "+err.Error())
		case err != nil:
			v.failed = append(v.failed, f+": "+err.Error())
		}
		gone = append(gone, g...)
	}
	gone = answerThenMerge(v, base, worktree, gone, swept)
	if len(gone) == 0 {
		return
	}
	why, err := removalTrailers(v.root, base)
	if err != nil {
		v.failed = append(v.failed, "refusals removed: "+err.Error())
		return
	}
	strays, err := strayTrailers(v.root, base)
	if err != nil {
		v.failed = append(v.failed, "refusals removed: "+err.Error())
		return
	}
	reasons, unmatched := answerRemovals(gone, why)
	for i, r := range gone {
		if reasons[i] == "" && strays[r.trailerKeyOf()] && !slices.Contains(v.stray, r.trailerKeyOf()) {
			v.stray = append(v.stray, r.trailerKeyOf())
		}
		if reason := reasons[i]; reason != "" {
			v.allowed = append(v.allowed, fmt.Sprintf("refusal REMOVED, allowed by %s: %s — %s", trailerKey, r, reason))
			continue
		}
		v.removed = append(v.removed, r)
	}
	v.unmatched = append(v.unmatched, unmatched...)
}
