package main

import (
	"strings"
	"testing"
)

// A guard moved UNCHANGED into a new function the old one calls is not a removal;
// these pin what "calls" means when the callee is a method (#88): a selector call
// names a method, a bare call a function, a call on an import nothing local, and two
// methods of one name are an ambiguity that is refused.
func TestAGuardMovedIntoAMethodIsFollowedOnlyWhereTheCallNamesIt(t *testing.T) {
	const (
		head = "package g\n\nimport (\n\t\"errors\"\n\t\"os\"\n)\n\nvar _ = os.Args\n\ntype S struct{}\n\ntype T struct{}\n\n"
		base = "package g\n\nimport \"errors\"\n\ntype S struct{}\n\nfunc Total(e S, xs []int) (int, error) {\n\tif len(xs) == 0 {\n\t\treturn 0, errors.New(\"empty\")\n\t}\n\treturn len(xs), nil\n}\n"
		// total calls the helper through call and keeps its result.
		total = "func Total(e S, xs []int) (int, error) {\n\tif err := CALL; err != nil {\n\t\treturn 0, err\n\t}\n\treturn len(xs), nil\n}\n\n"
		// the same, the result of the call discarded.
		discarded = "func Total(e S, xs []int) (int, error) {\n\tCALL\n\treturn len(xs), nil\n}\n\n"
		guard     = "{\n\tif len(xs) == 0 {\n\t\treturn errors.New(\"empty\")\n\t}\n\treturn nil\n}\n"
		noGuard   = "{\n\treturn nil\n}\n"
		altered   = "{\n\tif len(xs) > 0 {\n\t\treturn errors.New(\"empty\")\n\t}\n\treturn nil\n}\n"
	)
	const gone = "g.go:Total  if len(xs) == 0"
	call := func(tmpl, c string) string { return strings.ReplaceAll(tmpl, "CALL", c) }
	for _, tc := range []struct {
		name    string
		head    string
		removed []string
	}{
		{
			name: "a guard moved unchanged into a new method, called e.helper()",
			head: head + call(total, "e.helper(xs)") + "func (S) helper(xs []int) error " + guard,
		},
		{
			name: "the same, the method on a pointer receiver",
			head: head + call(total, "e.helper(xs)") + "func (*S) helper(xs []int) error " + guard,
		},
		{
			name:    "a method of the same name on another type, and the guard in neither's call",
			head:    head + call(total, "e.helper(xs)") + "func (S) helper(xs []int) error " + guard + "\nfunc (T) helper(xs []int) error " + noGuard,
			removed: []string{gone},
		},
		{
			name:    "two new methods of one name on different receivers both hold it: ambiguous",
			head:    head + call(total, "e.helper(xs)") + "func (S) helper(xs []int) error " + guard + "\nfunc (T) helper(xs []int) error " + guard,
			removed: []string{gone},
		},
		{
			name:    "a call on an imported package of the name of the new method",
			head:    head + call(total, "os.helper(xs)") + "func (S) helper(xs []int) error " + guard,
			removed: []string{gone},
		},
		{
			name:    "a call on an import renamed error, whose method is named Error",
			head:    strings.Replace(head, "\"os\"", "error \"os\"", 1) + call(total, "error.Error(xs)") + "func (S) Error(xs []int) error " + guard,
			removed: []string{gone},
		},
		{
			name: "a call on error.Error is the method's when nothing renames error",
			head: strings.Replace(strings.Replace(head, "\t\"os\"\n", "", 1), "var _ = os.Args\n\n", "", 1) + call(total, "error.Error(xs)") + "func (S) Error(xs []int) error " + guard,
		},
		{
			name:    "a selector call does not name a plain function",
			head:    head + call(total, "e.helper(xs)") + "func helper(xs []int) error " + guard,
			removed: []string{gone},
		},
		{
			name:    "a bare call does not name a method",
			head:    head + call(total, "helper(xs)") + "func (S) helper(xs []int) error " + guard,
			removed: []string{gone},
		},
		{
			name:    "the method drops the condition",
			head:    head + call(total, "e.helper(xs)") + "func (S) helper(xs []int) error " + noGuard,
			removed: []string{gone},
		},
		{
			name:    "the method alters the condition",
			head:    head + call(total, "e.helper(xs)") + "func (S) helper(xs []int) error " + altered,
			removed: []string{gone},
		},
		{
			name:    "a method nothing calls",
			head:    head + "func Total(e S, xs []int) (int, error) {\n\treturn len(xs), nil\n}\n\nfunc (S) helper(xs []int) error " + guard,
			removed: []string{gone},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := judged(t, removalRepo(t, map[string]string{"g.go": base}, map[string]string{"g.go": tc.head}))
			if got := removedOf(v); strings.Join(got, "|") != strings.Join(tc.removed, "|") {
				t.Errorf("removed = %q, want %q", got, tc.removed)
			}
		})
	}

	t.Run("a method that existed before answers nothing new", func(t *testing.T) {
		old := base + "\nfunc (S) helper(xs []int) error " + guard
		now := head + call(total, "e.helper(xs)") + "func (S) helper(xs []int) error " + guard
		v := judged(t, removalRepo(t, map[string]string{"g.go": old}, map[string]string{"g.go": now}))
		if got := removedOf(v); strings.Join(got, "|") != gone {
			t.Errorf("removed = %q, want [%s]", got, gone)
		}
	})

	t.Run("a discarded result is judged as it is for a function", func(t *testing.T) {
		verdict := func(c, decl string) string {
			h := head + call(discarded, c) + decl + " " + guard
			return strings.Join(removedOf(judged(t, removalRepo(t, map[string]string{"g.go": base}, map[string]string{"g.go": h}))), "|")
		}
		fn, m := verdict("helper(xs)", "func helper(xs []int) error"), verdict("e.helper(xs)", "func (S) helper(xs []int) error")
		if fn != m {
			t.Errorf("function: %q, method: %q", fn, m)
		}
		// main lets a discarded call answer for a function; that rule is not widened or narrowed here.
		if fn != "" {
			t.Errorf("a discarded call of a function is a removal now: %q", fn)
		}
	})
}
