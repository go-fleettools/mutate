package main

// Round-2 review of go-fleettools/mutate#62 at
// af86c92d9d8281ba5051a6583329664e9eb6cca2 (Opus). Not committed: evidence.
// Copy of go-fleettools-mutate-r62r2-opus/mutsweep/review62r2opus_test.go;
// drop it into mutsweep/ and run with gotest. All four FAIL at af86c92.

import (
	"os"
	"path/filepath"
	"testing"
)

// O1. testify's NotPanics recovers the panic of the function it is given and
// reports it with t.Errorf (assert/assertions.go didPanic). sites() marks it
// only when the selector is CALLED (recover.go:871-874); bound to a value first,
// it is the same recovery under a name no selector shows. The fail-now method
// value has this exact rule (recover.go:856-862); the Panics family does not.
func TestReview62r2TestifyNotPanicsAsAValue(t *testing.T) {
	c := r3Scan(t, map[string]string{"x_test.go": "package x\n\nimport (\n\t\"testing\"\n\n" +
		"\t\"github.com/stretchr/testify/assert\"\n)\n\n" +
		"func TestAt(t *testing.T) {\n\tcheck := assert.NotPanics\n\tcheck(t, func() { At(nil, 3) })\n}\n"})
	if len(c) == 0 {
		t.Fatal("check := assert.NotPanics; check(t, f) recovers At's panic and is not a site")
	}
}

// O1b. The same, the table-driven way: the assertion is an element of a slice.
func TestReview62r2TestifyNotPanicsInATable(t *testing.T) {
	c := r3Scan(t, map[string]string{"x_test.go": "package x\n\nimport (\n\t\"testing\"\n\n" +
		"\t\"github.com/stretchr/testify/assert\"\n)\n\n" +
		"func TestAt(t *testing.T) {\n" +
		"\tfor _, check := range []func(assert.TestingT, assert.PanicTestFunc, ...interface{}) bool{assert.NotPanics} {\n" +
		"\t\tcheck(t, func() { At(nil, 3) })\n\t}\n}\n"})
	if len(c) == 0 {
		t.Fatal("assert.NotPanics in a table recovers At's panic and is not a site")
	}
}

// O2. A package of the module imported by BOTH the swept package's production
// code and its tests is not read (universe: helpers minus closure(prodStart),
// recover.go:751-754). The header (WHERE 2) states the exclusion: follow-up.
func TestReview62r2SharedPackageThatRecovers(t *testing.T) {
	root := t.TempDir()
	write(t, root, "go.mod", "module m\n\ngo 1.24\n")
	for _, d := range []string{"x", "safe"} {
		if err := os.Mkdir(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(root, "safe"), "safe.go", "package safe\n\n// Do runs f and returns its panic as an error value.\n"+
		"func Do(f func()) (err any) {\n\tdefer func() { err = recover() }()\n\tf()\n\treturn nil\n}\n")
	write(t, filepath.Join(root, "x"), "x.go", "package x\n\nimport \"m/safe\"\n\n"+
		"func At(s []int, i int) int { return s[i] }\n\nfunc Run(f func()) any { return safe.Do(f) }\n")
	write(t, filepath.Join(root, "x"), "x_test.go", "package x\n\nimport (\n\t\"testing\"\n\n\t\"m/safe\"\n)\n\n"+
		"func TestAt(t *testing.T) {\n\tif r := safe.Do(func() { At(nil, 3) }); r != nil {\n\t\tt.Errorf(\"panicked: %v\", r)\n\t}\n}\n")
	c, _, err := recoversIn(filepath.Join(root, "x"))
	if err != nil {
		return // a refusal is a fix
	}
	if len(c) == 0 {
		t.Fatal("safe.Do recovers At's panic for the test, and the scan of x says clean")
	}
}

// O3. t.Cleanup bound to a value: the Cleanup rule needs a call of the
// selector named Cleanup (recover.go:876).
func TestReview62r2CleanupAsAValue(t *testing.T) {
	c := r3Scan(t, map[string]string{"x_test.go": "package x\n\nimport \"testing\"\n\n" +
		"func TestAt(t *testing.T) {\n\tlater := t.Cleanup\n\tlater(func() { t.FailNow() })\n\tAt(nil, 3)\n}\n"})
	if len(c) == 0 {
		t.Fatal("later := t.Cleanup; later(func() { t.FailNow() }) swallows the panic and is not a site")
	}
}
