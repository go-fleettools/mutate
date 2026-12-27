package main

import (
	"go/parser"
	"go/token"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const (
	tkSub  = "package sub\n\ntype Oner interface{ One(*int) error }\n\ntype U struct{}\n\nfunc (U) One(with *int) error { return nil }\n"
	tkImp  = "package g\n\nimport \"g/sub\"\n\n"
	tkUses = "\nvar _ sub.Oner = W{}\n"
	tkX    = "type X struct{ sub.U }\n\n"
	tkT    = "type T struct{}\n\n"
)

// A method is lost with its receiver's own declaration, and what was called through it
// may be another type's once a type of the head takes methods from elsewhere: it had them
// from the receiver in the draft, or it is written otherwise than it was there.
func TestHeadGoneATypeMayTakeTheMethodFromWhereItDidNot(t *testing.T) {
	const (
		beside = "beside another type that may give One"
		wTakes = "W of w.go may now take One from "
		mod    = "module g\n\ngo 1.24\n"
		lib    = "package lib\n\ntype U struct{}\n"
		tkErr  = "package g\n\ntype error struct{ p *int }\n"
		errM   = "package g\n\nfunc (e error) Error() string {\n\tif e.p == nil {\n\t\treturn \"no value\"\n\t}\n\treturn \"\"\n}\n"
		errW   = "package g\n\ntype W struct{ error }\n"
		dotX   = "package p\n\nimport \"g/sub\"\n\ntype X struct{ sub.U }\n\ntype Z struct{}\n"
		dotW   = "package g\n\nimport . \"g/p\"\n\nvar _ Z\n\ntype W struct{ X }\n"

		tkFoo     = "//go:build foo\n\n"
		tkNoFoo   = "//go:build !foo\n\n"
		tkFooBar  = "//go:build foo || bar\n\n"
		tkNeither = "//go:build !foo && !bar\n\n"
		tkTwo     = "package g\n\nfunc Two(with *int) error { return nil }\n"
		tkWX      = "package g\n\ntype W struct{ X }\n"
	)
	method := strings.Replace(dvA, "func One(", "func (T) One(", 1)
	small := strings.Replace(dvA, "func One(", "func (T) one(", 1)
	type files = map[string]string
	// W embeds p.U, of a package p whose path does not say so: that of g/a in the draft,
	// where U.One is the guarded one, and that of g/b in the head.
	tkOther := files{"b/b.go": "package p\n\ntype U struct{}\n\nfunc (U) One(with *int) error { return nil }\n", "pp/z.go": "package pp\n\ntype Z struct{}\n"}
	tkFrom := func(path, beside string) files {
		w := "package g\n\nimport \"" + path + "\"\nimport \"g/sub\"\n"
		if beside != "" {
			w += "import \"" + beside + "\"\n\nvar _ pp.Z\n"
		}
		all := files{"w.go": w + "\ntype W struct{ p.U }\n" + tkUses, "a/t.go": "", "a/n.go": ""}
		if path == "g/a" {
			all["a/t.go"], all["a/n.go"] = "package p\n\ntype U struct{}\n", strings.Replace(strings.Replace(dvA, "package g", "package p", 1), "func One(", "func (U) One(", 1)
		}
		return all
	}
	for name, tc := range map[string]struct {
		base, draft, head files
		lost, said        string
	}{
		"its receiver deleted": {nil, files{"w.go": tkImp + tkT + tkX + "type W struct{ T; X }\n" + tkUses},
			files{"w.go": tkImp + tkX + "type W struct{ X }\n" + tkUses}, "", wTakes + "X"},
		"its receiver deleted, the embedder unchanged": {nil, files{"t.go": "package g\n\n" + tkT, "v.go": "package g\n\ntype V struct{ T }\n", "w.go": tkImp + tkX + "type Y struct{ X }\n\ntype W struct{ V; Y }\n" + tkUses},
			files{"t.go": "", "v.go": "package g\n\ntype V struct{}\n"}, "", "w.go embeds V " + beside},
		"its receiver no longer embedded": {nil, files{"w.go": tkImp + tkT + tkX + "type W struct{ T; X }\n" + tkUses},
			files{"w.go": tkImp + tkT + tkX + "type W struct{ X }\n" + tkUses}, "", wTakes + "X"},
		"another in the place of its receiver": {nil, files{"w.go": tkImp + tkT + tkX + "type W struct{ T }\n" + tkUses},
			files{"w.go": tkImp + tkX + "type W struct{ X }\n" + tkUses}, "", wTakes + "X"},
		"its receiver renamed": {nil, files{"w.go": tkImp + tkT + tkX + "type W struct{ T; X }\n" + tkUses},
			files{"w.go": tkImp + "type T2 struct{}\n\n" + tkX + "type W struct{ T2; X }\n" + tkUses}, "", wTakes},
		"its receiver renamed, which embeds": {nil, files{"w.go": tkImp + "type T struct{ sub.U }\n\nvar _ sub.Oner = T{}\n"},
			files{"w.go": tkImp + "type T2 struct{ sub.U }\n\nvar _ sub.Oner = T2{}\n"}, "", "T2 of w.go may now take One from sub.U"},
		"its receiver an alias": {nil, files{"w.go": tkImp + "type S struct{}\n\ntype T = S\n\n" + tkX + "type W struct{ S; X }\n" + tkUses},
			files{"w.go": tkImp + "type S struct{}\n\n" + tkX + "type W struct{ S; X }\n" + tkUses}, "", "w.go embeds S " + beside},
		"what its receiver was an alias of embeds": {nil, files{"w.go": tkImp + "type S struct{ sub.U }\n\ntype T = S\n\nvar _ sub.Oner = S{}\n"},
			files{"w.go": tkImp + "type S struct{ sub.U }\n\nvar _ sub.Oner = S{}\n"}, "", "S of w.go may take One from another type"},
		"beside a type named as a function is": {nil, files{"w.go": tkImp + tkT + "type real struct{ sub.U }\n\ntype W struct{ T; real }\n" + tkUses}, nil, "", "w.go embeds T " + beside},
		"beside a type named as a basic one":   {nil, files{"w.go": tkImp + tkT + "type byte struct{ sub.U }\n\ntype W struct{ T; byte }\n" + tkUses}, nil, "", "w.go embeds T " + beside},
		"a type named as a basic one in it":    {nil, files{"w.go": tkImp + "type byte struct{ sub.U }\n\ntype T struct{ byte }\n\nvar _ sub.Oner = T{}\n"}, nil, "", "T of w.go may take One from another type"},
		"another package under the same name": {files{"lib/l.go": lib}, files{"w.go": "package g\n\nimport sub \"g/lib\"\n\n" + tkT + "type W struct{ sub.U }\n"},
			files{"w.go": tkImp + tkT + "type W struct{ sub.U }\n" + tkUses}, "", wTakes + "sub.U"},
		"defined from another": {nil, files{"w.go": tkImp + tkT + tkX + "type W struct{ T }\n" + tkUses},
			files{"w.go": tkImp + tkT + tkX + "type W = X\n" + tkUses}, "", wTakes + "X"},
		"a struct with no name": {nil, files{"w.go": tkImp + tkT + tkX + "var W = struct{ T }{}\n\nvar _ sub.Oner = W\n"},
			files{"w.go": tkImp + tkT + tkX + "var W = struct{ X }{}\n\nvar _ sub.Oner = W\n"}, "", "a struct of w.go may now take One from X"},
		"as the base has it, where the draft had the method": {files{"w.go": tkImp + tkX + "type W struct{ X }\n"}, files{"w.go": tkImp + tkT + tkX + "type W struct{ T; X }\n" + tkUses},
			files{"w.go": tkImp + tkX + "type W struct{ X }\n"}, "", wTakes + "X"},
		"another package's type of the receiver's name": {files{"p/t.go": "package p\n\nimport \"g/sub\"\n\ntype T struct{ sub.U }\n"}, files{"t.go": "package g\n\n" + tkT, "w.go": "package g\n\ntype W struct{ T }\n"},
			files{"t.go": "", "w.go": "package g\n\nimport . \"g/p\"\n\ntype W struct{ T }\n"}, "", wTakes + "T"},
		"the receiver's name in another package": {nil, files{"t.go": "package g\n\n" + tkT},
			files{"p/w.go": "package p\n\nimport \"g/sub\"\n\ntype T struct{ sub.U }\n\ntype W struct{ T }\n"}, "", "p/w.go may now take One from"},
		"on a platform more": {nil, files{"t.go": "package g\n\n" + tkT, "n.go": method, "w_linux.go": "package g\n\n//\n", "x.go": tkImp + tkX, "w.go": evOther + "package g\n\ntype W struct{ X }\n"},
			files{"w.go": "package g\n\ntype W struct{ X }\n"}, "", wTakes + "X"},
		"a package not called as its path":    {tkOther, tkFrom("g/a", ""), tkFrom("g/b", ""), "a/n.go:U.One", wTakes + "p.U"},
		"beside an import that looks like it": {tkOther, tkFrom("g/a", "g/pp"), tkFrom("g/b", "g/pp"), "a/n.go:U.One", wTakes + "p.U"},
		"a struct with no name, as the base has it": {files{"w.go": tkImp + tkX + "var W = struct{ X }{}\n"}, files{"w.go": tkImp + tkT + tkX + "var W = struct{ T }{}\n\nvar _ sub.Oner = W\n"},
			files{"w.go": tkImp + tkX + "var W = struct{ X }{}\n"}, "", "a struct of w.go may now take One from X"},
		"a pointer to a struct, as the base has it": {files{"w.go": tkImp + tkX + "type W = *struct{ X }\n"}, files{"w.go": tkImp + tkT + tkX + "type W = *struct{ T }\n\nvar _ sub.Oner = W(nil)\n"},
			files{"w.go": tkImp + tkX + "type W = *struct{ X }\n"}, "", "a struct of w.go may now take One from X"},
		"a struct with no name, another like it deleted": {nil, files{"w.go": tkImp + tkT + tkX + "var A = struct{ X }{}\n\nvar W = struct{ T }{}\n\nvar _ sub.Oner = W\n"},
			files{"w.go": tkImp + tkX + "var W = struct{ X }{}\n\nvar _ sub.Oner = W\n"}, "", "a struct of w.go may now take One from X"},
		"structs with no name that trade places": {nil, files{"w.go": tkImp + tkT + tkX + "var A = struct{ X }{}\n\nvar W = struct{ T }{}\n\nvar _ sub.Oner = W\n"},
			files{"w.go": tkImp + tkT + tkX + "var W = struct{ X }{}\n\nvar A = struct{ T }{}\n\nvar _ sub.Oner = W\n"}, "", "a struct of w.go may now take One from X"},
		"a type of a function, one of that name deleted in another": {nil, files{"w.go": tkImp + tkT + tkX + "func f() {\n\ttype W struct{ X }\n\t_ = W{}\n}\n\nfunc h() {\n\ttype W struct{ T }\n\tvar _ sub.Oner = W{}\n}\n"},
			files{"w.go": tkImp + tkT + tkX + "func f() {}\n\nfunc h() {\n\ttype W struct{ X }\n\tvar _ sub.Oner = W{}\n}\n"}, "", wTakes + "X"},
		"a type of a function that hid the package's deleted": {nil, files{"x.go": tkImp + tkX, "w.go": tkImp + tkT + "func h() {\n\ttype X struct{ T }\n\ttype W struct{ X }\n\tvar _ sub.Oner = W{}\n}\n"},
			files{"w.go": tkImp + "func h() {\n\ttype W struct{ X }\n\tvar _ sub.Oner = W{}\n}\n"}, "", wTakes + "X"},
		"a type of a function that hid the package's, in another": {nil, files{"x.go": tkImp + tkX, "w.go": tkImp + tkT + "func f() {\n\ttype X struct{ T }\n\ttype W struct{ X }\n\tvar _ sub.Oner = W{}\n}\n\nfunc h() {}\n"},
			files{"w.go": tkImp + tkT + "func f() {\n\ttype X struct{ T }\n\t_ = X{}\n}\n\nfunc h() {\n\ttype W struct{ X }\n\tvar _ sub.Oner = W{}\n}\n"}, "", wTakes + "X"},
		"embedding what it was defined from": {files{"a/t.go": "package a\n\n" + tkT, "b/x.go": "package b\n\nimport \"g/a\"\n\ntype X struct{ a.T }\n\nfunc (X) One(with *int) error { return nil }\n"},
			files{"a/n.go": strings.Replace(method, "package g", "package a", 1), "w.go": tkImp + "import \"g/b\"\n\ntype W b.X\n" + tkUses},
			files{"a/n.go": "", "w.go": tkImp + "import \"g/b\"\n\ntype W struct{ b.X }\n" + tkUses}, "a/n.go:T.One", wTakes + "b.X"},
		"a type named error, deleted with its method": {nil, files{"t.go": tkErr, "n.go": errM, "w.go": errW},
			files{"t.go": ""}, "n.go:error.Error", "W of w.go may now take Error from error"},
		"a type named error, now built on one platform": {nil, files{"t.go": tkErr, "n.go": errM, "w.go": errW},
			files{"t.go": evLinux + tkErr}, "n.go:error.Error", "W of w.go may now take Error from error"},
		"a type named error that embedded the receiver": {nil, files{"t.go": "package g\n\n" + tkT, "e.go": "package g\n\ntype error struct{ T }\n", "n.go": strings.Replace(errM, "(e error)", "(e T)", 1), "w.go": errW},
			files{"t.go": "", "e.go": ""}, "n.go:T.Error", "W of w.go may now take Error from error"},
		"types that hid those of an import with a dot": {files{"p/x.go": dotX}, files{"p/x.go": "package p\n", "x.go": "package g\n\ntype A struct{}\n\n" + tkT + "type X struct{ T }\n", "w.go": dotW},
			files{"p/x.go": dotX, "x.go": ""}, "", wTakes + "X"},
		"a function under a tag more": {nil, files{"n.go": tkNoFoo + dvA, "two.go": tkFoo + tkTwo, "u.go": tkNoFoo + "package g\n\nvar V = One\n", "u2.go": tkFoo + "package g\n\nvar V = Two\n"},
			files{"two.go": tkFooBar + tkTwo, "u.go": tkNeither + "package g\n\nvar V = 0\n", "u2.go": tkFooBar + "package g\n\nvar V = Two\n"}, "n.go:One", "the function may live on as two.go:Two"},
		"a type under a tag more": {nil, files{"t.go": "package g\n\n" + tkT, "x.go": tkImp + tkX, "w.go": tkFoo + tkWX, "w2.go": tkNoFoo + "package g\n\ntype W struct{ T }\n", "u.go": tkFooBar + tkImp + tkUses},
			files{"w.go": tkFooBar + tkWX, "w2.go": tkNeither + "package g\n\ntype W struct{}\n"}, "", wTakes + "X"},
		"a type under a tag on every platform": {nil, files{"t.go": "package g\n\n" + tkT, "x.go": tkImp + tkX, "w.go": "//go:build foo && linux\n\n" + tkWX, "w2.go": "//go:build !(foo && linux)\n\npackage g\n\ntype W struct{ T }\n", "u.go": tkFoo + tkImp + tkUses},
			files{"w.go": tkFoo + tkWX, "w2.go": tkNoFoo + "package g\n\ntype W struct{}\n"}, "", wTakes + "X"},
		"a type under a tag more, as the base has it": {files{"w.go": tkFooBar + tkWX, "x.go": tkImp + tkX}, files{"t.go": "package g\n\n" + tkT, "w.go": tkFoo + tkWX, "w2.go": tkNoFoo + "package g\n\ntype W struct{}\n"},
			files{"w.go": tkFooBar + tkWX, "w2.go": tkNeither + "package g\n\ntype W struct{}\n"}, "", ""},
		"a type under a tag more than the base has": {files{"w.go": tkFoo + tkWX, "x.go": tkImp + tkX}, files{"t.go": "package g\n\n" + tkT},
			files{"w.go": tkFooBar + tkWX}, "", wTakes + "X"},
		"a type named error under a tag, deleted": {nil, files{"t.go": "package g\n\n" + tkT, "e.go": tkFoo + "package g\n\ntype error struct{ T }\n", "n.go": strings.Replace(errM, "(e error)", "(e T)", 1), "w.go": errW},
			files{"t.go": "", "e.go": ""}, "n.go:T.Error", "W of w.go may now take Error from error"},
		"a type named error under another tag": {nil, files{"t.go": tkNoFoo + tkErr, "n.go": tkNoFoo + errM, "w.go": errW},
			files{"t.go": "//go:build !bar\n\n" + tkErr}, "n.go:error.Error", "W of w.go may now take Error from error"},

		"types under a tag that is the same": {nil, files{"t.go": "package g\n\n" + tkT, "x.go": tkImp + tkX, "w.go": tkFoo + tkWX, "w2.go": tkNoFoo + "package g\n\ntype W struct{ T }\n", "u.go": tkFoo + tkImp + tkUses},
			files{"w.go": tkFoo + tkWX + "\nconst n = 1\n", "w2.go": tkNoFoo + "package g\n\ntype W struct{}\n"}, "", ""},
		"a type named error under a tag that is the same": {nil, files{"t.go": tkNoFoo + tkErr, "n.go": tkNoFoo + errM, "w.go": errW},
			files{"t.go": tkNoFoo + tkErr + "\nconst n = 1\n"}, "n.go:error.Error", ""},
		"a type that hid another, now in another file": {files{"p/x.go": "package p\n\ntype Z struct{}\n"}, files{"x.go": "package g\n\n" + tkT + "type X struct{}\n", "w.go": dotW},
			files{"x.go": "", "y.go": "package g\n\ntype X struct{}\n"}, "", ""},
		"a type nothing takes from, deleted": {files{"p/x.go": "package p\n\ntype Z struct{}\n"}, files{"x.go": "package g\n\n" + tkT + "type X struct{}\n", "w.go": "package g\n\nimport . \"g/p\"\n\ntype W struct{ Z } // no X\n"},
			files{"x.go": ""}, "", ""},
		"a type deleted, another package's of its name": {nil, files{"x.go": "package g\n\n" + tkT + "type X struct{}\n\ntype error struct{}\n", "h/w.go": "package h\n\ntype X struct{}\n\ntype W struct {\n\tX\n\terror\n}\n"},
			files{"x.go": ""}, "", ""},
		"a type named error deleted, another method lost": {nil, files{"t.go": "package g\n\n" + tkT, "e.go": tkErr, "w.go": errW},
			files{"e.go": ""}, "", ""},

		"a struct with no name, unchanged in a file that is not": {nil, files{"t.go": "package g\n\n" + tkT, "w.go": tkImp + "var W = struct{ sub.U }{}\n\nfunc f() {\n\ttype V struct{ sub.U }\n\t_ = V{}\n}\n"},
			files{"w.go": tkImp + "const n = 1\n\nfunc f() {\n\n\ttype V struct {\n\t\tsub.U // as it was\n\t}\n\t_ = V{}\n}\n\nvar W = struct {\n\tsub.U\n}{}\n"}, "", ""},
		"embedded alone in a new type": {nil, files{"t.go": "package g\n\n" + tkT}, files{"v.go": "package g\n\ntype V struct{ T }\n"}, "", ""},
		"defined from a basic type":    {nil, files{"t.go": "package g\n\n" + tkT}, files{"t.go": "package g\n\ntype T int\n"}, "", ""},
		"an unchanged type":            {nil, files{"t.go": "package g\n\n" + tkT, "w.go": "package g\n\nimport (\n\t\"fmt\"\n\t\"sync\"\n)\n\ntype W struct{ sync.Mutex }\n\nvar _ = fmt.Sprint\n"}, files{"w.go": "package g\n\nimport (\n\t_ \"embed\"\n\t\"sync\"\n\t\"fmt\"\n)\n\ntype W struct {\n\tn int\n\tsync.Mutex\n}\n\nvar _ = fmt.Sprint\n"}, "", ""},
		"a type the base has":          {files{"b.go": tkImp + "type B struct{ sub.U }\n"}, files{"t.go": "package g\n\n" + tkT, "b.go": "package g\n"}, files{"b.go": tkImp + "type B struct{ sub.U }\n"}, "", ""},
		"a new type of a test":         {nil, files{"t.go": "package g\n\n" + tkT}, files{"w_test.go": "package g\n\nimport \"testing\"\n\ntype fake struct{ testing.TB }\n"}, "", ""},
		"not exported, of another package": {nil, files{"t.go": "package g\n\n" + tkT, "n.go": small},
			files{"w.go": tkImp + "type W struct{ sub.U }\n"}, "n.go:T.one", ""},
		"where it was not built": {nil, files{"t.go": "package g\n\n" + tkT, "n.go": evLinux + method}, files{"w.go": evOther + tkImp + "type W struct{ sub.U }\n"}, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			base := files{"go.mod": mod, "sub/s.go": tkSub}
			for file, src := range tc.base {
				base[file] = src
			}
			lost := tc.lost
			if lost == "" {
				lost = "n.go:T.One"
			}
			held, _, _ := strings.Cut(lost, ":")
			draft := files{held: method}
			for file, src := range tc.draft {
				draft[file] = src
			}
			work := removalRepo(t, base, draft)
			dvSweep(t, work, held, draft[held], caught)
			head := files{held: hrEmpty}
			for file, src := range tc.head {
				head[file] = src
			}
			evCommit(t, work, head)
			evWantOf(t, work, lost, tc.said)
		})
	}
}

func TestTakersOfListsWhatATypeTakesItsMethodsFrom(t *testing.T) {
	list := func(src string) []taker {
		f, err := parser.ParseFile(token.NewFileSet(), "t.go", src, 0)
		if err != nil {
			t.Fatal(err)
		}
		return takersOf(f)
	}
	got := list("package g\n\nimport (\n\t\"a/p\"\n\t. \"a/dot\"\n)\n\n" +
		"type W struct{ *V; p.U; x X; B; G[int] }\n\ntype A = W\n\ntype D (p.U)\n\ntype S []W\n\ntype E struct{}\n\n" +
		"type I interface{ J }\n\nvar (\n\tn int\n\tv struct{ x struct{ W } } // v\n)\n\nfunc f() { type L W }\n")
	want := []taker{
		{"W", []string{"B", "G", "V", "p.U"}, true, "W\x00struct\x00B \"a/dot\"\x00G \"a/dot\"\x00V \"a/dot\"\x00p.U \"a/p\""},
		{"A", []string{"W"}, true, "A\x00=\x00W \"a/dot\""},
		{"D", []string{"p.U"}, true, "D\x00\x00p.U \"a/p\""},
		{"", []string{"W"}, true, "\x00struct\x00W \"a/dot\"\x00v struct{ x struct{ W } }"},
		{"L", []string{"W"}, true, "L\x00\x00W \"a/dot\"\x00func f() {\n\ttype L W\n}"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%#v, want %#v", got, want)
	}
	// Two imports that trade names trade what the type takes.
	const w = ")\n\ntype W struct{ p.U; q.V }\n"
	one, two := list("package g\n\nimport (\n\tp \"a/x\"\n\tq \"a/y\"\n"+w), list("package g\n\nimport (\n\tp \"a/y\"\n\tq \"a/x\"\n"+w)
	if one[0].dot || one[0].key == two[0].key {
		t.Errorf("%#v and %#v", one, two)
	}
}

func TestImportedAsIsTheImportOfThatNameElseThoseThatMayHaveIt(t *testing.T) {
	const imports = "package g\n\nimport (\n\t\"z/yaml.v3\"\n\t\"a/go-yaml\"\n\tn \"b/other\"\n\t_ \"b/blank\"\n\t\"b/fmt\"\n"
	for _, c := range []struct{ more, pkg, want string }{
		{"", "n", `"b/other"`},
		{"", "yaml", `"a/go-yaml" "b/fmt" "z/yaml.v3"`},
		{"", "zip", `"a/go-yaml" "b/fmt" "z/yaml.v3"`},
		{"\tyaml \"c/d\"\n", "yaml", `"c/d"`},
		{"", ".", ""},
		{"\t. \"c/d\"\n\t. \"b/d\"\n", ".", `"b/d" "c/d"`},
	} {
		f, err := parser.ParseFile(token.NewFileSet(), "t.go", imports+c.more+")\n", parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		if got := importedAs(f, c.pkg); got != c.want {
			t.Errorf("%s: %s, want %s", c.pkg, got, c.want)
		}
	}
}

func TestNewTakersAreThoseTheDraftHadFewerOf(t *testing.T) {
	w, v := taker{name: "W", from: []string{"T", "X"}, key: "w"}, taker{name: "V", from: []string{"T"}, dot: true, key: "v"}
	of := func(tk taker, from string, inBase bool) arrival {
		return arrival{file: "w.go", name: tk.name, inBase: inBase, from: from, dot: tk.dot}
	}
	for name, tc := range map[string]struct {
		now, draft, from []taker
		wider, inBaseToo bool
		want             []arrival
	}{
		"as they were":        {[]taker{w, v}, []taker{v, w}, nil, false, true, nil},
		"one new":             {[]taker{w, v}, []taker{w}, nil, false, true, []arrival{of(v, "T", false)}},
		"built more widely":   {[]taker{v}, []taker{v}, nil, true, true, []arrival{of(v, "T", false)}},
		"one more alike":      {[]taker{v, v}, []taker{v}, []taker{v}, false, true, []arrival{of(v, "T", false)}},
		"as the base has it":  {[]taker{w}, nil, []taker{w}, false, true, []arrival{of(w, "T", true), of(w, "X", true)}},
		"the base, elsewhere": {[]taker{v}, nil, []taker{v}, false, false, []arrival{of(v, "T", false)}},
	} {
		if got := newTakers("w.go", tc.now, tc.draft, tc.from, tc.wider, tc.inBaseToo); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %+v, want %+v", name, got, tc.want)
		}
	}
}

// tkSteps is a repository whose base and head are the files given, and their commits.
func tkSteps(t *testing.T, base, head map[string]string) (*trees, string) {
	t.Helper()
	work := removalRepo(t, base, head)
	_, rev, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	return &trees{root: work}, rev
}

// tkBudget lets reads git reads through until the test ends.
func tkBudget(t *testing.T, reads int) {
	t.Helper()
	t.Cleanup(func(old int) func() { return func() { maxWork = old } }(maxWork))
	maxWork = reads
}

func tkUnparsed(t *testing.T, file string, err error) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), file+" could not be parsed") {
		t.Errorf("error %v, want %s could not be parsed", err, file)
	}
}

func TestReceiversAreTheTypeAndWhatItIsAnotherNameOf(t *testing.T) {
	tr, _ := tkSteps(t, map[string]string{"n.go": hrEmpty}, map[string]string{
		"g/a.go":   "package g\n\ntype A = B\n\ntype D T\n",
		"g/b.go":   "package g\n\ntype B = (*C)\n\ntype C = A\n",
		"h/c.go":   "package h\n\ntype C = Z\n",
		"bad/x.go": "package bad\n\ntype A = B\n\ntype B struct {\n",
	})
	for recv, want := range map[string][]string{"A": {"A", "B", "C"}, "D": {"D"}, "None": {"None"}} {
		if got, err := tr.receivers("HEAD", "g", recv); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %q, %v, want %q", recv, got, err, want)
		}
	}
	got, err := tr.receivers("HEAD", "bad", "A")
	if got != nil {
		t.Errorf("a file that does not parse: %q", got)
	}
	tkUnparsed(t, "bad/x.go", err)
}

func TestCarriersHaveTheMethodsInTurn(t *testing.T) {
	tr, _ := tkSteps(t, map[string]string{"n.go": hrEmpty}, map[string]string{
		"g/a.go": "package g\n\ntype T struct{}\n\ntype W struct{ T }\n\ntype D T\n",
		"h/b.go": "package h\n\nimport \"m/g\"\n\ntype T struct{}\n\ntype V struct {\n\tg.W\n\tT\n}\n\ntype U = V\n",
		"i/x.go": "package i\n\ntype X struct {\n\tQ\n",
	})
	got, err := tr.carriers("HEAD", []typeAt{{"g", "T"}})
	want := []typeAt{{"g", "T"}, {"g", "W"}, {"g", "D"}, {"h", "V"}, {"h", "U"}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("%q, %v, want %q", got, err, want)
	}
	got, err = tr.carriers("HEAD", []typeAt{{"g", "Q"}})
	if got != nil {
		t.Errorf("a file that does not parse: %q", got)
	}
	tkUnparsed(t, "i/x.go", err)
}

// A package is asked once for a name, and after an error none is answered.
func TestOwnTypesAreThePackagesOwn(t *testing.T) {
	tr, _ := tkSteps(t, map[string]string{"n.go": hrEmpty}, map[string]string{
		"g/a.go": "package g\n\ntype string struct{}\n\nvar int = 1\n",
		"h/b.go": "package h\n\ntype X struct{ string }\n",
		"i/x.go": "package i\n\ntype string struct {\n",
	})
	own := &ownTypes{t: tr, ref: "HEAD", known: map[typeAt]bool{}}
	for range 2 {
		if !own.in("g")("string") || own.in("g")("int") || own.in("h")("string") || own.err != nil {
			t.Errorf("answers %v, error %v", own.known, own.err)
		}
	}
	if tr.work != 6 {
		t.Errorf("%d reads, want 6: three names, listed and read once each", tr.work)
	}
	if own.in("i")("string") {
		t.Error("a file that does not parse declares it")
	}
	tkUnparsed(t, "i/x.go", own.err)
	read := tr.work
	if own.in("g")("bool") || tr.work != read {
		t.Errorf("asked again after an error, in %d reads", tr.work-read)
	}
	tkUnparsed(t, "i/x.go", own.err)
}

// A name is uncovered where no changed file declares it any more, and what could not be
// read of the files that take from it is an error, never a shorter list.
func TestUncoveredAsksTheFilesThatTakeFromTheName(t *testing.T) {
	const w = "package g\n\nimport . \"g/p\"\n\ntype W struct{ X }\n"
	repo := func(t *testing.T) *trees {
		tr, _ := tkSteps(t, map[string]string{"n.go": hrEmpty}, map[string]string{
			"g/w.go":      w,
			"g/w_test.go": w,
			"h/x.go":      "package h\n\nimport . \"g/p\"\n\ntype V struct {\n\tY\n",
		})
		return tr
	}
	at := func(name string, on ...bool) declaredOn { return declaredOn{{"g", name, ""}: on} }
	want := []arrival{{file: "g/w.go", name: "W", from: "X", dot: true}}
	for name, tc := range map[string]struct {
		was, is declaredOn
		want    []arrival
	}{
		"gone":                {at("X", true, true), nil, want},
		"gone somewhere":      {at("X", true, true), at("X", true, false), want},
		"there":               {at("X", true, false), at("X", true, true), nil},
		"not exported":        {at("x", true), nil, nil},
		"of several packages": {declaredOn{{"g", "X", ""}: {true}, {"h", "X", ""}: {true}}, nil, want},
		"under another tag":   {declaredOn{{"g", "X", "foo"}: {true}}, declaredOn{{"g", "X", "bar"}: {true}, {"g", "X", ""}: {true}}, want},
	} {
		for _, ref := range []string{"HEAD", ""} {
			if got, err := repo(t).uncovered(ref, tc.was, tc.is); err != nil || !slices.Equal(got, tc.want) {
				t.Errorf("%s in %q: %+v, %v, want %+v", name, ref, got, err, tc.want)
			}
		}
	}
	_, err := repo(t).uncovered("HEAD", at("Y", true), nil)
	tkUnparsed(t, "h/x.go", err)
	// The reads are, in turn, the search, the listing of the files and their text.
	for reads, said := range []string{"the files that name X could not", "a type no longer declared", "a type no longer declared"} {
		tr := repo(t)
		tkBudget(t, reads)
		got, err := func() (out []arrival, err error) {
			defer func() {
				if p := recover(); p != nil {
					t.Errorf("%d reads: went on without the text of the files: %v", reads, p)
				}
			}()
			return tr.uncovered("HEAD", at("X", true), nil)
		}()
		if err == nil || got != nil || !strings.Contains(err.Error(), said) {
			t.Errorf("%d reads: %+v, %v", reads, got, err)
		}
	}
}

func TestSourcesAreTheTextOfEachFile(t *testing.T) {
	tr, _ := tkSteps(t, map[string]string{"n.go": hrEmpty}, map[string]string{"a.go": "package a\n", "b.go": "package b\n"})
	ciPut(t, tr.root, "b.go", "package c\n")
	for ref, want := range map[string]string{"HEAD": "package b\n", "": "package c\n"} {
		got, err := tr.sources(ref, []string{"b.go", "a.go"})
		if err != nil || len(got) != 2 || string(got[0]) != want || string(got[1]) != "package a\n" {
			t.Errorf("%q: %q, %v", ref, got, err)
		}
	}
	if got, err := tr.sources("", []string{"none.go"}); err == nil || got != nil {
		t.Errorf("a file that is not there: %q, %v", got, err)
	}
	read := tr.work
	if got, err := tr.sources("HEAD", nil); err != nil || len(got) != 0 || tr.work != read {
		t.Errorf("no file: %q, %v, in %d reads", got, err, tr.work-read)
	}
	// Files that could not be listed are an error by themselves, whatever a read of no blob
	// would answer.
	was := gitBlobs
	t.Cleanup(func() { gitBlobs = was })
	gitBlobs = func(_ string, ids []string) ([][]byte, error) { return make([][]byte, len(ids)), nil }
	if got, err := tr.sources("no-such-tree", []string{"b.go"}); err == nil || got != nil {
		t.Errorf("a tree that is not there: %q, %v", got, err)
	}
}

func TestDeclaredOnIsWhereSomeFileDeclaresIt(t *testing.T) {
	o := declaredOn{}
	x := map[string]int{"X": 1}
	o.add("g/a.go", builtDecls{plain: x, on: []bool{true, false, false}})
	o.add("g/b.go", builtDecls{plain: x, on: []bool{false, true, false}})
	o.add("h/b.go", builtDecls{plain: x, on: []bool{false, true, false}})
	o.add("g/none.go", builtDecls{plain: map[string]int{"N": 1}})
	o.add("g/a_test.go", builtDecls{plain: x, on: []bool{true, true, true}})
	o.add("g/t.go", builtDecls{plain: x, tags: "foo"})
	o.add("g/t2.go", builtDecls{plain: x, tags: "foo"})
	o.add("g/t_test.go", builtDecls{plain: x, tags: "bar"})
	want := declaredOn{{"g", "X", ""}: {true, true, false}, {"h", "X", ""}: {false, true, false}, {"g", "X", "foo"}: {true}}
	if !reflect.DeepEqual(o, want) {
		t.Errorf("%v, want %v", o, want)
	}
}

func TestBuildTagsAreTheConstraintsWithATagOfTheirOwn(t *testing.T) {
	const foo = "//go:build foo\n\npackage g\n"
	for _, tc := range []struct{ file, src, want string }{
		{"g/n.go", "package g\n", ""},
		{"g/n_linux.go", "package g\n", ""},
		{"g/n.go", "//go:build linux && !cgo\n\npackage g\n", ""},
		{"g/n.go", foo, "foo"},
		{"g/n.go", "//go:build linux  &&  !foo\n\npackage g\n", "linux && !foo"},
		{"g/n.go", "//go:build go1.24\n\npackage g\n", "go1.24"},
		{"g/n.go", "// +build linux\n// +build foo\n\npackage g\n", "linux\nfoo"},
		{"g/n_linux.go", foo, "linux\nfoo"},
		{"g/n_linux_arm64.go", foo, "arm64\nlinux\nfoo"},
		{"g/_n.go", foo, ""},
		{"g/.n.go", foo, ""},
	} {
		if got := buildTags(tc.file, []byte(tc.src)); got != tc.want {
			t.Errorf("%s, %q: %q, want %q", tc.file, tc.src, got, tc.want)
		}
	}
}

// A type declared under a tag of its own is another one where the name of its file says
// another system: what takes its methods from the name may take the lost one from
// elsewhere there.
func TestTheNameOfAFileUnderATagSaysWhereItIsBuilt(t *testing.T) {
	const (
		lost = "package g\n\nfunc (e T) Error() string {\n\tif e.p == nil {\n\t\treturn \"no value\"\n\t}\n\treturn \"\"\n}\n"
		decl = "//go:build foo\n\npackage g\n\ntype error struct{ T }\n"
	)
	for _, tc := range []struct{ was, is, said string }{
		{"e_darwin.go", "e_linux.go", "W of w.go may now take Error from error"},
		{"e_linux.go", "e_darwin.go", "W of w.go may now take Error from error"},
		{"e_linux.go", "x_linux.go", ""},
	} {
		t.Run(tc.was+" to "+tc.is, func(t *testing.T) {
			work := ciRepo(t)
			ciPut(t, work, "t.go", "package g\n\ntype T struct{ p *int }\n")
			ciPut(t, work, "w.go", "package g\n\ntype W struct{ error }\n")
			ciPut(t, work, tc.was, decl)
			ciCommit(t, work, "n.go", lost)
			dvSweep(t, work, "n.go", lost, caught)
			ciClean(t, "n.go", lost)
			gitIn(t, work, "mv", tc.was, tc.is)
			ciCommit(t, work, "n.go", hrEmpty)
			got := removedOf(judged(t, work))
			if tc.said == "" {
				if len(got) != 0 {
					t.Errorf("removed %q, want none", got)
				}
				return
			}
			if !slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, tc.said) }) {
				t.Errorf("removed %q, want one saying %q", got, tc.said)
			}
		})
	}
}

func TestTakenAnewSaysWhatStoppedIt(t *testing.T) {
	tr, _ := tkSteps(t, map[string]string{"n.go": hrEmpty}, map[string]string{
		"w.go":   "package g\n\ntype W struct{ X }\n",
		"i/x.go": "package i\n\ntype W struct {\n\tstring\n",
	})
	lost := refOf("n.go", "T.One")
	ask := func(a arrival) (string, error) {
		own := &ownTypes{t: tr, ref: "HEAD", known: map[typeAt]bool{}}
		return tr.takenAnew(own, []arrival{a}, lost, []string{"T"}, nil, nil)
	}
	why, err := ask(arrival{file: "w.go", name: "W", from: "X"})
	if err != nil || why != "the function may live on: W of w.go may now take One from X" {
		t.Errorf("whole: %q, %v", why, err)
	}
	why, err = ask(arrival{file: "i/x.go", name: "W", from: "string"})
	if why != "" {
		t.Errorf("a package that does not parse: %q", why)
	}
	tkUnparsed(t, "i/x.go", err)
	tkBudget(t, tr.work)
	if why, err = ask(arrival{file: "w.go", name: "W", from: "X"}); err == nil || why != "" {
		t.Errorf("no budget for its platforms: %q, %v", why, err)
	}
}

// What stops a step on the draft's tree, or on the head's alone, is said by that step:
// the steps after it read other files, and would find nothing or something else.
func TestHeadGoneEachStepReadsItsOwnTree(t *testing.T) {
	const clean = "package g\n\ntype T struct{}\n"
	for name, tc := range map[string]struct {
		base, head map[string]string
		draft      bool // the lost function's tree is the one with the files of head
		err        string
	}{
		"the draft's receiver": {
			map[string]string{"t.go": clean}, map[string]string{"bad.go": "package g\n\ntype T struct {\n"}, true, "bad.go"},
		"the draft's carriers": {
			map[string]string{"t.go": clean}, map[string]string{"h/bad.go": "package h\n\ntype W struct {\n\tg.T\n"}, true, "h/bad.go"},
		"the head's receiver": {
			map[string]string{"t.go": clean, "a/w.go": "package a\n\ntype W struct {\n\tg.T\n\tU\n}\n"},
			map[string]string{"bad.go": "package g\n\ntype T struct {\n"}, false, "bad.go"},
		"the head's embedders": {
			map[string]string{"t.go": clean}, map[string]string{"h/bad.go": "package h\n\ntype W struct {\n\tg.T\n"}, false, "h/bad.go"},
	} {
		t.Run(name, func(t *testing.T) {
			tr, base := tkSteps(t, tc.base, tc.head)
			head, old := "HEAD", base
			if tc.draft {
				head, old = base, "HEAD"
			}
			why, err := tr.stillNamed(newHeadRead(head, base), old, []string{"n.go\x00T.One"}, nil)
			if why != "" {
				t.Errorf("says %q", why)
			}
			tkUnparsed(t, tc.err, err)
		})
	}
}
