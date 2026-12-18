package main

import (
	"strings"
	"testing"
)

// #94: a function whose RESULT TYPE changed, with the same number of results and
// the guards untouched, still has its guards. The hook read the push of
// fleettools#584 (`gitSource.Added` returning another type) as a removal.

func retTypeSrc(recv, result, guard string) string {
	return "package g\n\ntype S struct{}\n\nfunc (s " + recv + ") Added(a int) " + result + " {\n\tif a < 0 {\n\t\t" + guard + "\n\t}\n\treturn nil, nil\n}\n"
}

func TestAFunctionWhoseResultTypeChangedKeepsItsGuardsInTheHook(t *testing.T) {
	for _, tc := range []struct {
		name       string
		base, head string
		removed    []string
	}{
		{"a method returns another type, the guard is byte for byte the same",
			retTypeSrc("S", "([]string, error)", "return nil, err"),
			retTypeSrc("S", "(map[string]bool, error)", "return nil, err"), nil},
		{"a pointer-receiver method, the same guard",
			retTypeSrc("*S", "([]string, error)", "return nil, err"),
			retTypeSrc("*S", "(*Added, error)", "return nil, err"), nil},
		{"a plain function, the same guard",
			strings.Replace(retTypeSrc("S", "([]string, error)", "return nil, err"), "(s S) ", "", 1),
			strings.Replace(retTypeSrc("S", "(Set, error)", "return nil, err"), "(s S) ", "", 1), nil},
		// The control: the result type changed AND the guard's body was deleted.
		{"the guard's body is gone with the type",
			retTypeSrc("S", "([]string, error)", "return nil, err"),
			retTypeSrc("S", "(map[string]bool, error)", "_ = a"),
			[]string{"g.go:S.Added  if a < 0"}},
		// The control: the result type changed AND the guard now returns another error.
		{"the guard returns another error with the type",
			retTypeSrc("S", "([]string, error)", "return nil, ErrA"),
			retTypeSrc("S", "(map[string]bool, error)", "return nil, ErrB"),
			[]string{"g.go:S.Added  if a < 0  (its returned value or error changed)"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := judged(t, removalRepo(t, map[string]string{"g.go": tc.base}, map[string]string{"g.go": tc.head}))
			if got := removedOf(v); strings.Join(got, "|") != strings.Join(tc.removed, "|") {
				t.Errorf("removed = %q, want %q", got, tc.removed)
			}
		})
	}
}
