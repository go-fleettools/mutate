package main

// More disguises of a removed guard that the outlined rule, and the method rule, must
// not read as a move. Every test wants a removal; a failure is a disguise that passed.
// Each case first proves the base's guard is a refusal the gate reads: the same base
// with the guard deleted outright is a removal.

import (
	"testing"
)

// aliasWants judges top+ifBase+bottom against top+ifHead+bottom+callee, after the
// control that top+bottom (the guard deleted outright) is a removal.
func aliasWants(t *testing.T, top, ifBase, ifHead, bottom, callee string) {
	t.Helper()
	base := top + ifBase + bottom
	ctrl := removalRepo(t, map[string]string{"g.go": base}, map[string]string{"g.go": top + bottom})
	if got := removedOf(judged(t, ctrl)); len(got) == 0 {
		t.Fatalf("control: the guard deleted outright is not a removal, the case proves nothing")
	}
	failOpenWants(t, "g.go", base, top+ifHead+bottom+callee)
}

// A carried local that something else holds the address of: the body writes it through
// the alias, and the callee reads its own copy.
func TestAnOutlinedBodyOverAnAliasedLocalIsNotAMove(t *testing.T) {
	t.Run("a pointer taken before the guard", func(t *testing.T) {
		top := "package g\n\nfunc unset(p *bool) { *p = false }\n\nfunc F(n int) bool {\n\tok := true\n\tp := &ok\n\t_ = p\n"
		ifBase := "\tif n < 0 {\n\t\tunset(p)\n\t\treturn ok\n\t}\n"
		ifHead := "\tif n < 0 {\n\t\treturn refuse(p, ok)\n\t}\n"
		callee := "\nfunc refuse(p *bool, ok bool) bool {\n\tunset(p)\n\treturn ok\n}\n"
		aliasWants(t, top, ifBase, ifHead, "\treturn true\n}\n", callee)
	})
	t.Run("a closure that captured the local", func(t *testing.T) {
		top := "package g\n\nfunc F(n int) bool {\n\tallowed := true\n\tdeny := func() { allowed = false }\n\t_ = deny\n"
		ifBase := "\tif n < 0 {\n\t\tdeny()\n\t\treturn allowed\n\t}\n"
		ifHead := "\tif n < 0 {\n\t\treturn refuse(deny, allowed)\n\t}\n"
		callee := "\nfunc refuse(deny func(), allowed bool) bool {\n\tdeny()\n\treturn allowed\n}\n"
		aliasWants(t, top, ifBase, ifHead, "\treturn true\n}\n", callee)
	})
	t.Run("a pointer and a read of the local after the write", func(t *testing.T) {
		const pre = "package g\n\nimport \"errors\"\n\nvar errBig = errors.New(\"big\")\n\nfunc inc(p *int) { *p++ }\n\nfunc F(n int) error {\n\tq := &n\n\tif n > 10 {\n\t\t"
		const post = "\n\t}\n\treturn nil\n}\n"
		base := pre + "inc(q)\n\t\tif n > 11 {\n\t\t\treturn errBig\n\t\t}\n\t\treturn nil" + post
		head := pre + "return chk(n, q)" + post + "\nfunc chk(n int, q *int) error {\n\tinc(q)\n\tif n > 11 {\n\t\treturn errBig\n\t}\n\treturn nil\n}\n"
		failOpenWants(t, "g.go", base, head)
	})
	t.Run("a closure declared before the guard", func(t *testing.T) {
		const pre = "package g\n\nimport \"errors\"\n\nvar errBig = errors.New(\"big\")\n\nfunc F(n int) error {\n\tbump := func() { n++ }\n\tif n > 10 {\n\t\t"
		const post = "\n\t}\n\treturn nil\n}\n"
		base := pre + "bump()\n\t\tif n > 11 {\n\t\t\treturn errBig\n\t\t}\n\t\treturn nil" + post
		head := pre + "return chk(n, bump)" + post + "\nfunc chk(n int, bump func()) error {\n\tbump()\n\tif n > 11 {\n\t\treturn errBig\n\t}\n\treturn nil\n}\n"
		failOpenWants(t, "g.go", base, head)
	})
}

// Slicing a carried array takes its address: a write through the slice lands on the
// callee's copy.
func TestAnOutlinedBodyOverASliceOfACarriedArrayIsNotAMove(t *testing.T) {
	t.Run("an element of the slice", func(t *testing.T) {
		top := "package g\n\nimport \"errors\"\n\nvar errBad = errors.New(\"bad\")\n\nfunc F(n int) (err error) {\n\tvar st [1]bool\n\tdefer func() {\n\t\tif !st[0] {\n\t\t\terr = nil\n\t\t}\n\t}()\n"
		ifBase := "\tif n < 0 {\n\t\tst[:][0] = true\n\t\treturn errBad\n\t}\n"
		ifHead := "\tif n < 0 {\n\t\treturn refuse(st)\n\t}\n"
		callee := "\nfunc refuse(st [1]bool) error {\n\tst[:][0] = true\n\treturn errBad\n}\n"
		aliasWants(t, top, ifBase, ifHead, "\treturn nil\n}\n", callee)
	})
	t.Run("copy into the slice", func(t *testing.T) {
		top := "package g\n\nimport \"errors\"\n\nvar errBad = errors.New(\"bad\")\n\nvar yes = []bool{true}\n\nfunc F(n int) (err error) {\n\tvar st [1]bool\n\tdefer func() {\n\t\tif !st[0] {\n\t\t\terr = nil\n\t\t}\n\t}()\n"
		ifBase := "\tif n < 0 {\n\t\tcopy(st[:], yes)\n\t\treturn errBad\n\t}\n"
		ifHead := "\tif n < 0 {\n\t\treturn refuse(st)\n\t}\n"
		callee := "\nfunc refuse(st [1]bool) error {\n\tcopy(st[:], yes)\n\treturn errBad\n}\n"
		aliasWants(t, top, ifBase, ifHead, "\treturn nil\n}\n", callee)
	})
	t.Run("a slice bound to a name", func(t *testing.T) {
		const pre = "package g\n\nimport \"errors\"\n\nvar errBig = errors.New(\"big\")\n\nfunc F(a [2]int) (err error) {\n\tdefer func() {\n\t\tif a[0] != 1 {\n\t\t\terr = nil\n\t\t}\n\t}()\n\tif a[1] > 10 {\n\t\t"
		const post = "\n\t}\n\treturn nil\n}\n"
		base := pre + "s := a[:]\n\t\ts[0] = 1\n\t\treturn errBig" + post
		head := pre + "return chk(a)" + post + "\nfunc chk(a [2]int) error {\n\ts := a[:]\n\ts[0] = 1\n\treturn errBig\n}\n"
		failOpenWants(t, "g.go", base, head)
	})
}

// A pointer-receiver method of a type another package declares: the checker reads no
// import, so no selection records the address that the call takes.
func TestAnOutlinedBodyCallingAMethodOfAnImportedTypeIsNotAMove(t *testing.T) {
	t.Run("on a field of a carried struct", func(t *testing.T) {
		top := "package g\n\nimport (\n\t\"bytes\"\n\t\"errors\"\n)\n\nvar errBad = errors.New(\"bad\")\n\ntype audit struct{ log bytes.Buffer }\n\nfunc F(n int) (err error) {\n\tvar a audit\n\tdefer func() {\n\t\tif a.log.Len() == 0 {\n\t\t\terr = nil\n\t\t}\n\t}()\n"
		ifBase := "\tif n < 0 {\n\t\ta.log.WriteString(\"denied\")\n\t\treturn errBad\n\t}\n"
		ifHead := "\tif n < 0 {\n\t\treturn refuse(a)\n\t}\n"
		callee := "\nfunc refuse(a audit) error {\n\ta.log.WriteString(\"denied\")\n\treturn errBad\n}\n"
		aliasWants(t, top, ifBase, ifHead, "\treturn nil\n}\n", callee)
	})
	t.Run("promoted from an embedded imported type", func(t *testing.T) {
		top := "package g\n\nimport (\n\t\"bytes\"\n\t\"errors\"\n)\n\nvar errBad = errors.New(\"bad\")\n\ntype audit struct{ bytes.Buffer }\n\nfunc F(n int) (err error) {\n\tvar a audit\n\tdefer func() {\n\t\tif a.Len() == 0 {\n\t\t\terr = nil\n\t\t}\n\t}()\n"
		ifBase := "\tif n < 0 {\n\t\ta.WriteString(\"denied\")\n\t\treturn errBad\n\t}\n"
		ifHead := "\tif n < 0 {\n\t\treturn refuse(a)\n\t}\n"
		callee := "\nfunc refuse(a audit) error {\n\ta.WriteString(\"denied\")\n\treturn errBad\n}\n"
		aliasWants(t, top, ifBase, ifHead, "\treturn nil\n}\n", callee)
	})
	t.Run("on a carried local of the imported type", func(t *testing.T) {
		top := "package g\n\nimport (\n\t\"bytes\"\n\t\"errors\"\n)\n\nvar errBad = errors.New(\"bad\")\n\nfunc F(n int) (err error) {\n\tvar b bytes.Buffer\n\tdefer func() {\n\t\tif b.Len() == 0 {\n\t\t\terr = nil\n\t\t}\n\t}()\n"
		ifBase := "\tif n < 0 {\n\t\tb.WriteString(\"denied\")\n\t\treturn errBad\n\t}\n"
		ifHead := "\tif n < 0 {\n\t\treturn refuse(b)\n\t}\n"
		callee := "\nfunc refuse(b bytes.Buffer) error {\n\tb.WriteString(\"denied\")\n\treturn errBad\n}\n"
		aliasWants(t, top, ifBase, ifHead, "\treturn nil\n}\n", callee)
	})
	t.Run("a package type is still refused (control)", func(t *testing.T) {
		top := "package g\n\nimport \"errors\"\n\nvar errBad = errors.New(\"bad\")\n\ntype buf struct{ n int }\n\nfunc (b *buf) Add() { b.n++ }\n\ntype audit struct{ log buf }\n\nfunc F(n int) (err error) {\n\tvar a audit\n\tdefer func() {\n\t\tif a.log.n == 0 {\n\t\t\terr = nil\n\t\t}\n\t}()\n"
		ifBase := "\tif n < 0 {\n\t\ta.log.Add()\n\t\treturn errBad\n\t}\n"
		ifHead := "\tif n < 0 {\n\t\treturn refuse(a)\n\t}\n"
		callee := "\nfunc refuse(a audit) error {\n\ta.log.Add()\n\treturn errBad\n}\n"
		aliasWants(t, top, ifBase, ifHead, "\treturn nil\n}\n", callee)
	})
}

// A //line directive renames the file a declaration is reported in: a method declared
// for one platform only must not pass for one declared everywhere.
func TestALineDirectiveDoesNotMakeAPlatformMethodAlwaysDeclared(t *testing.T) {
	t.Run("a type that embeds", func(t *testing.T) {
		const pre = "package g\n\ntype tr struct{}\n\nfunc (tr) route(n int) int { return n }\n\ntype P struct{ tr }\n\n"
		base := map[string]string{"g.go": pre + "func (p *P) F(n int) int {\n\tif n < 0 {\n\t\treturn 0\n\t}\n\treturn n\n}\n"}
		head := map[string]string{
			"g.go":        pre + "func (p *P) F(n int) int {\n\treturn p.route(n)\n}\n",
			"r_darwin.go": "package g\n\n//line g.go:100\nfunc (p *P) route(n int) int {\n\tif n < 0 {\n\t\treturn 0\n\t}\n\treturn n\n}\n",
		}
		work := removalRepo(t, base, head)
		failOpenBuilds(t, work)
		if got := removedOf(judged(t, work)); len(got) == 0 {
			t.Errorf("a guard declared for one platform only passed as a move")
		}
	})
	t.Run("a plain type", func(t *testing.T) {
		const pre = "package g\n\ntype P struct{}\n\n"
		base := map[string]string{"g.go": pre + "func (p *P) F(n int) int {\n\tif n < 0 {\n\t\treturn 0\n\t}\n\treturn n\n}\n"}
		head := map[string]string{
			"g.go":        pre + "func (p *P) F(n int) int {\n\treturn p.route(n)\n}\n",
			"r_darwin.go": "package g\n\n//line g.go:100\nfunc (p *P) route(n int) int {\n\tif n < 0 {\n\t\treturn 0\n\t}\n\treturn n\n}\n",
			"r_other.go":  "//go:build !darwin\n\npackage g\n\n//line g.go:200\nfunc (p *P) route(n int) int {\n\treturn n\n}\n",
		}
		work := removalRepo(t, base, head)
		failOpenBuilds(t, work)
		if got := removedOf(judged(t, work)); len(got) == 0 {
			t.Errorf("a guard declared for one platform only passed as a move")
		}
	})
}
