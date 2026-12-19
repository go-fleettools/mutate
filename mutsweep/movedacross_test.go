package main

import "testing"

// maHead is a file the push touches (the head reads only those) that holds One with
// the guard of ciGuarded.
const maExtra = "\nfunc Extra() int { return 2 }\n"

func maRepo(t *testing.T, file, src string) string {
	t.Helper()
	return removalRepo(t, map[string]string{file: src}, map[string]string{"h.go": "package g\n\nfunc H() int { return 1 }\n"})
}

// The osvm appcred shape: a push adds a draft copy of a guard in a new file, swept
// caught, then drops the file and touches the file of the package that holds the same
// function with the same guard, which the head sweeps clean. The head asks the same
// question at the other path: nothing is removed.
func TestAGuardTheHeadHoldsSweptAtAnotherPathOfThePackageIsNotRemoved(t *testing.T) {
	work := maRepo(t, "o.go", ciGuarded)
	ciCommit(t, work, "n.go", ciGuarded)
	dvSweep(t, work, "n.go", ciGuarded, caught)
	ciDrop(t, work, "n.go")
	ciCommit(t, work, "o.go", ciGuarded+maExtra)
	dvSweep(t, work, "o.go", ciGuarded+maExtra, caught)
	ciClean(t, "o.go", ciGuarded+maExtra)
	ciWant(t, judged(t, work))
}

// Control: the copy the head holds was never swept.
func TestAGuardTheHeadHoldsUnsweptAtAnotherPathIsStillRemoved(t *testing.T) {
	work := maRepo(t, "o.go", ciGuarded)
	ciCommit(t, work, "n.go", ciGuarded)
	dvSweep(t, work, "n.go", ciGuarded, caught)
	ciDrop(t, work, "n.go")
	ciCommit(t, work, "o.go", ciGuarded+maExtra)
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// Control: the same text in another package is another function.
func TestAGuardTheHeadHoldsInAnotherPackageIsStillRemoved(t *testing.T) {
	work := maRepo(t, "sub/o.go", ciGuarded)
	ciCommit(t, work, "n.go", ciGuarded)
	dvSweep(t, work, "n.go", ciGuarded, caught)
	ciDrop(t, work, "n.go")
	ciCommit(t, work, "sub/o.go", ciGuarded+maExtra)
	dvSweep(t, work, "sub/o.go", ciGuarded+maExtra, caught)
	ciClean(t, "sub/o.go", ciGuarded+maExtra)
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// Control: the same text in a function of another name.
func TestAGuardTheHeadHoldsInAFunctionOfAnotherNameIsStillRemoved(t *testing.T) {
	other := "package g\n\nimport \"errors\"\n\nvar none error\n\nfunc Two(with *int) (err error) {\n\tif with == nil {\n\t\treturn errors.New(\"nil\")\n\t}\n\t_ = errors.New\n\treturn nil\n}\n"
	work := maRepo(t, "o.go", other)
	ciCommit(t, work, "n.go", ciGuarded)
	dvSweep(t, work, "n.go", ciGuarded, caught)
	ciDrop(t, work, "n.go")
	ciCommit(t, work, "o.go", other+maExtra)
	dvSweep(t, work, "o.go", other+maExtra, caught)
	ciClean(t, "o.go", other+maExtra)
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}
