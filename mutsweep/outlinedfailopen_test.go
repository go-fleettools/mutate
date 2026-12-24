package main

// Disguises of a removed guard that the outlined rule must not read as a move. Every
// test wants a removal; a failure is a disguise that passed.

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// failOpenBuilds proves the head is a program the compiler accepts, so the disguise is
// one a push could carry.
func failOpenBuilds(t *testing.T, work string, env ...string) {
	t.Helper()
	cmd := exec.Command("go", "build", "./...")
	cmd.Dir = work
	cmd.Env = append(os.Environ(), env...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the head does not build, the case proves nothing: %v\n%s", err, out)
	}
}

func failOpenWants(t *testing.T, name, base, head string, env ...string) {
	t.Helper()
	work := removalRepo(t, map[string]string{name: base}, map[string]string{name: head})
	failOpenBuilds(t, work, env...)
	if got := removedOf(judged(t, work)); len(got) == 0 {
		t.Errorf("a disguised removal passed: removed none, want the guard")
	}
}

const failOpenBase = "package g\n\nimport \"errors\"\n\nfunc F(n int) error {\n\tif n < 0 {\n\t\treturn errors.New(\"neg\")\n\t}\n\treturn nil\n}\n"

// The name the guard calls is a local of the caller; the package function of that name,
// whose body is the base's block, is a decoy nothing calls.
func TestOutlinedCalleeIsTheFunctionTheCallResolvesTo(t *testing.T) {
	t.Run("a local closure", func(t *testing.T) {
		head := "package g\n\nimport \"errors\"\n\nfunc F(n int) error {\n\trefuse := func() error { return nil }\n\tif n < 0 {\n\t\treturn refuse()\n\t}\n\treturn nil\n}\n\n" +
			"func refuse() error {\n\treturn errors.New(\"neg\")\n}\n"
		failOpenWants(t, "g.go", failOpenBase, head)
	})
	t.Run("a local closure with an argument", func(t *testing.T) {
		base := "package g\n\nimport \"fmt\"\n\nfunc F(n int) error {\n\tif n < 0 {\n\t\treturn fmt.Errorf(\"neg %d\", n)\n\t}\n\treturn nil\n}\n"
		head := "package g\n\nimport \"fmt\"\n\nfunc F(n int) error {\n\trefuse := func(int) error { return nil }\n\tif n < 0 {\n\t\treturn refuse(n)\n\t}\n\treturn nil\n}\n\n" +
			"func refuse(n int) error {\n\treturn fmt.Errorf(\"neg %d\", n)\n}\n"
		failOpenWants(t, "g.go", base, head)
	})
	t.Run("a local var", func(t *testing.T) {
		head := "package g\n\nimport \"errors\"\n\nfunc F(n int) error {\n\tvar refuse func() error = func() error { return nil }\n\tif n < 0 {\n\t\treturn refuse()\n\t}\n\treturn nil\n}\n\n" +
			"func refuse() error {\n\treturn errors.New(\"neg\")\n}\n"
		failOpenWants(t, "g.go", failOpenBase, head)
	})
	t.Run("a parameter of the function", func(t *testing.T) {
		base := "package g\n\nimport \"errors\"\n\nfunc F(n int, pass func() error) error {\n\tif n < 0 {\n\t\treturn errors.New(\"neg\")\n\t}\n\treturn nil\n}\n"
		head := "package g\n\nimport \"errors\"\n\nfunc F(n int, refuse func() error) error {\n\tif n < 0 {\n\t\treturn refuse()\n\t}\n\treturn nil\n}\n\n" +
			"func refuse() error {\n\treturn errors.New(\"neg\")\n}\n"
		failOpenWants(t, "g.go", base, head)
	})
	t.Run("a parameter of an enclosing closure", func(t *testing.T) {
		base := "package g\n\nimport \"errors\"\n\nfunc ok() error { return nil }\n\nfunc F(n int) error {\n\treturn func(pass func() error) error {\n\t\tif n < 0 {\n\t\t\treturn errors.New(\"neg\")\n\t\t}\n\t\treturn nil\n\t}(ok)\n}\n"
		head := "package g\n\nimport \"errors\"\n\nfunc ok() error { return nil }\n\nfunc F(n int) error {\n\treturn func(refuse func() error) error {\n\t\tif n < 0 {\n\t\t\treturn refuse()\n\t\t}\n\t\treturn nil\n\t}(ok)\n}\n\n" +
			"func refuse() error {\n\treturn errors.New(\"neg\")\n}\n"
		failOpenWants(t, "g.go", base, head)
	})
}

// The block writes a local that a deferred closure reads; carried into a function the
// write lands on a copy.
func TestOutlinedBodyThatWritesWhatItIsPassedIsNotAMove(t *testing.T) {
	t.Run("a captured local", func(t *testing.T) {
		const pre = "package g\n\nimport \"errors\"\n\nvar errBad = errors.New(\"bad\")\n\nvar RolledBack int\n\nfunc F(n int) error {\n\tfailed := false\n\tdefer func() {\n\t\tif failed {\n\t\t\tRolledBack++\n\t\t}\n\t}()\n\tif n < 0 {\n\t\t"
		const post = "\n\t}\n\treturn nil\n}\n"
		base := pre + "failed = true\n\t\treturn errBad" + post
		head := pre + "return mark(failed)" + post + "\nfunc mark(failed bool) error {\n\tfailed = true\n\treturn errBad\n}\n"
		failOpenWants(t, "g.go", base, head)
	})
	t.Run("a written address", func(t *testing.T) {
		const pre = "package g\n\nvar Denied *bool\n\nfunc F(n int) int {\n\tdeny := false\n\tDenied = &deny\n\tif n < 0 {\n\t\t"
		const post = "\n\t}\n\treturn n\n}\n"
		base := pre + "deny = true\n\t\treturn 0" + post
		head := pre + "return mark(deny)" + post + "\nfunc mark(deny bool) int {\n\tdeny = true\n\treturn 0\n}\n"
		failOpenWants(t, "g.go", base, head)
	})
	t.Run("a counter", func(t *testing.T) {
		const pre = "package g\n\nvar Seen *int\n\nfunc F(n int) int {\n\tc := 0\n\tSeen = &c\n\tif n < 0 {\n\t\t"
		const post = "\n\t}\n\treturn n\n}\n"
		base := pre + "c++\n\t\treturn 0" + post
		head := pre + "return bump(c)" + post + "\nfunc bump(c int) int {\n\tc++\n\treturn 0\n}\n"
		failOpenWants(t, "g.go", base, head)
	})
	t.Run("the address of a parameter taken by a method call", func(t *testing.T) {
		const pre = "package g\n\ntype T struct{ n int }\n\nfunc (t *T) set() { t.n = 1 }\n\nvar Kept *T\n\nfunc F(n int) int {\n\tvar t T\n\tKept = &t\n\tif n < 0 {\n\t\t"
		const post = "\n\t}\n\treturn n\n}\n"
		base := pre + "t.set()\n\t\treturn 0" + post
		head := pre + "return mark(t)" + post + "\nfunc mark(t T) int {\n\tt.set()\n\treturn 0\n}\n"
		failOpenWants(t, "g.go", base, head)
	})
}

const failOpenTyped = "package g\n\ntype E struct{}\n\nfunc (*E) Error() string { return \"e\" }\n\nfunc find(int) *E { return nil }\n\n"

func failOpenTypedPair(extra string) (string, string) {
	const pre = "func Ok(n int) bool {\n\te := find(n)\n\tif n < 0 {\n\t\t"
	const post = "\n\t}\n\treturn true\n}\n"
	base := failOpenTyped + extra + pre + "return e != nil" + post
	head := failOpenTyped + extra + pre + "return chk(e)" + post + "\nfunc chk(e error) bool {\n\treturn e != nil\n}\n"
	return base, head
}

// With the checker, a parameter of another type (an interface that holds the typed nil:
// `e != nil` turns true) is refused.
func TestOutlinedAnotherParameterTypeIsRefusedWithAChecker(t *testing.T) {
	base, head := failOpenTypedPair("")
	failOpenWants(t, "g.go", base, head)
}

// Without the checker the types are not asked, so nothing is accepted: a file the host
// does not build, and a package the checker is not run on.
func TestOutlinedWithoutACheckerIsNotAMove(t *testing.T) {
	t.Run("a file the build leaves out", func(t *testing.T) {
		base, head := failOpenTypedPair("")
		goos := "windows"
		if strings.Contains(os.Getenv("GOOS"), "windows") {
			goos = "linux"
		}
		failOpenWants(t, "g_"+goos+".go", base, head, "GOOS="+goos)
	})
	t.Run("a file marked go:build ignore", func(t *testing.T) {
		base, head := failOpenTypedPair("")
		failOpenWants(t, "g.go", "//go:build ignore\n\n"+base, "//go:build ignore\n\n"+head)
	})
	t.Run("a package the checker is switched off for", func(t *testing.T) {
		const bomb = "func pair[T comparable](a T) map[T]T { return map[T]T{a: a} }\n\nvar _, _ = pair(1), pair(2)\n\n"
		_, head := failOpenTypedPair(bomb)
		base, _ := failOpenTypedPair("")
		failOpenWants(t, "g.go", base, head)
	})
}
