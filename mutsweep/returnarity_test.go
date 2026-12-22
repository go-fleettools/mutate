package main

import (
	"strings"
	"testing"
)

// #80: a function that gains a result keeps every guard it had. The hook read
// `return nil, err` made `return nil, nil, err` as a removed refusal.

func arityFn(sig, a, b string) string {
	return "package g\n\nfunc F(a, b int) " + sig + " {\n\tif a < 0 {\n\t\t" + a + "\n\t}\n\tif b < 0 {\n\t\t" + b + "\n\t}\n\treturn 1, nil\n}\n"
}

// The witness: the function gains a result, the guards keep their conditions
// and still return the same error or terminal value; the hook lets the push by.
func TestAFunctionThatGainsAResultKeepsItsGuardsInTheHook(t *testing.T) {
	base := arityFn("(int, error)", "return 0, ErrA", "return 0, nil")
	head := arityFn("(int, string, error)", "return \"\", 0, ErrA", "return \"\", 0, nil")
	work := removalRepo(t, map[string]string{"g.go": base}, map[string]string{"g.go": head})
	// The return line of each guard was edited, so the push owes a sweep of both
	// (a guard is changed when any line of its span is): that is the only refusal.
	code, msg, why := hookOn(t, work, "gitpush origin hook-return-arity")
	if code != 2 || strings.Contains(msg+why, "removed") || !strings.Contains(msg+why, "2 changed refusal(s) never swept as committed") {
		t.Fatalf("a gained result was read as a removed refusal: exit %d, %q, %q", code, msg, why)
	}
	if got := removedOf(judged(t, work)); len(got) != 0 {
		t.Fatalf("a gained result was judged a removal: %q", got)
	}
}

// A deleted function's guard is answered by a NEW function only with the same
// body, exactly: an unrelated function with the same condition and one more
// leading zero result is not that guard.
func TestAnUnrelatedNewFunctionWithAnExtraZeroDoesNotAnswerADeletedGuard(t *testing.T) {
	base := arityFn("(int, error)", "return 0, ErrA", "return 0, ErrA")
	head := strings.Replace(arityFn("(int, int, error)", "return 0, 0, ErrA", "return 0, 0, ErrA"), "func F(", "func G(", 1)
	v := judged(t, removalRepo(t, map[string]string{"g.go": base}, map[string]string{"g.go": head}))
	want := []string{"g.go:F  if a < 0", "g.go:F  if b < 0"}
	if got := removedOf(v); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("removed = %q, want %q", got, want)
	}
}

func TestWhatAReturnCarriesBesideItsLastResultIsNotARefusal(t *testing.T) {
	sig2, sig3 := "(int, error)", "(int, int, error)"
	for _, tc := range []struct {
		name       string
		base, head string
		removed    []string
	}{
		{"nil, err gains a nil",
			arityFn(sig2, "return nil, err", "return nil, nil"), arityFn(sig3, "return nil, nil, err", "return nil, nil, nil"), nil},
		{"a zero added in front of a kept value",
			arityFn(sig2, "return ts, err", "return ts, err"), arityFn(sig3, "return nil, ts, err", "return false, ts, err"), nil},
		{"a zero string and a zero number added",
			arityFn(sig2, "return ts, err", "return ts, err"), arityFn(sig3, "return \"\", 0, ts, err", "return 0.0, \"\", ts, err"), nil},
		// A leading value that changed is a changed return, whatever the arity.
		{"false made true",
			arityFn(sig2, "return false, nil", "return false, nil"), arityFn(sig2, "return true, nil", "return false, nil"),
			[]string{"g.go:F  if a < 0  (its returned value or error changed)"}},
		{"one identifier swapped for another",
			arityFn(sig2, "return x, err", "return x, err"), arityFn(sig2, "return y, err", "return x, err"),
			[]string{"g.go:F  if a < 0  (its returned value or error changed)"}},
		{"a local added beside a kept value is a changed return",
			arityFn(sig2, "return ts, nil", "return ts, nil"), arityFn(sig3, "return ts, sk, nil", "return ts, sk, nil"),
			[]string{"g.go:F  if a < 0  (its returned value or error changed)", "g.go:F  if b < 0  (its returned value or error changed)"}},
		{"err alone becomes nil, err",
			arityFn("error", "return err", "return err"), arityFn(sig2, "return nil, err", "return nil, err"), nil},
		// A function that LOSES a result changes what its guards say: `false, nil`
		// denied, `nil` allows; the code `0` of `0, ErrA` is gone.
		{"a bool deny loses its result and becomes a nil allow",
			arityFn("(bool, error)", "return false, nil", "return false, nil"), arityFn("error", "return nil", "return nil"),
			[]string{"g.go:F  if a < 0  (its returned value or error changed)", "g.go:F  if b < 0  (its returned value or error changed)"}},
		{"a zero code is lost",
			arityFn(sig2, "return 0, ErrA", "return 0, ErrA"), arityFn("error", "return ErrA", "return ErrA"),
			[]string{"g.go:F  if a < 0  (its returned value or error changed)", "g.go:F  if b < 0  (its returned value or error changed)"}},
		// The shape of the block decides, not only its results: the same results behind
		// other code are a changed refusal, at a gained arity or an unchanged one.
		{"the same results behind other code, one result gained",
			arityFn(sig2, "return nil, err", "return nil, nil"), arityFn(sig3, "x := 1; _ = x; return nil, nil, err", "return nil, nil, nil"),
			[]string{"g.go:F  if a < 0  (its returned value or error changed)"}},
		{"the same results behind other code, arity unchanged",
			arityFn(sig2, "return nil, err", "return nil, nil"), arityFn(sig2, "x := 1; _ = x; return nil, err", "return nil, nil"),
			[]string{"g.go:F  if a < 0  (its returned value or error changed)"}},
		// The value added in front of every kept result must be a zero: a non-zero
		// one changes what the function returns on the refusal.
		{"a non-zero value added in front of every kept result",
			arityFn(sig2, "return ts, err", "return ts, err"), arityFn(sig3, "return sk, ts, err", "return sk, ts, err"),
			[]string{"g.go:F  if a < 0  (its returned value or error changed)", "g.go:F  if b < 0  (its returned value or error changed)"}},
		// The two ways a guard is matched inside a function that still exists, with
		// a result gained: its condition edited in place (answered, not removed),
		// and two guards merged into one `||`.
		{"a condition edited in place and a zero result gained",
			arityFn(sig2, "return 0, ErrA", "return 0, ErrA"),
			strings.Replace(arityFn(sig3, "return 0, 0, ErrA", "return 0, 0, ErrA"), "if a < 0", "if a <= 0", 1), nil},
		{"two guards merged into one || and a zero result gained",
			arityFn(sig2, "return 0, ErrA", "return 0, ErrA"),
			"package g\n\nfunc F(a, b int) (int, int, error) {\n\tif a < 0 || b < 0 {\n\t\treturn 0, 0, ErrA\n\t}\n\treturn 1, 1, nil\n}\n", nil},
		// The refusal signal moving into a new leading result is not seen: a
		// right-aligned error is the same error. Documents the current behaviour.
		{"the error moves into a new leading result",
			arityFn("error", "return ErrA", "return ErrA"), arityFn("(error, error)", "return nil, ErrA", "return nil, ErrA"), nil},
		// A function literal in a return is compared exactly: the added nil would be
		// held for any other result, so this is the row that the `!plain` guard of
		// bodyShape decides.
		{"a function literal in a return is compared exactly",
			arityFn(sig2, "return nil, func() error { return ErrA }()", "return nil, nil"),
			arityFn(sig3, "return nil, nil, func() error { return ErrA }()", "return nil, nil, nil"),
			[]string{"g.go:F  if a < 0  (its returned value or error changed)"}},
		// An unchanged guard is the same refusal even when its return holds a
		// function literal (which has no shape): equal bodies are decided first.
		{"an unchanged guard with a function literal stays",
			arityFn(sig2, "return nil, func() error { return ErrA }()", "return nil, nil"),
			arityFn(sig3, "return nil, func() error { return ErrA }()", "return nil, nil"), nil},
		// Controls.
		{"the return replaced by an assignment",
			arityFn(sig2, "return nil, err", "return nil, nil"), arityFn(sig3, "x := 1; _ = x", "return nil, nil, nil"),
			[]string{"g.go:F  if a < 0"}},
		{"nil, err made a nil error",
			arityFn(sig2, "return nil, err", "return nil, nil"), arityFn(sig3, "return nil, nil, nil", "return nil, nil, nil"),
			[]string{"g.go:F  if a < 0  (its returned value or error changed)"}},
		{"a different returned error",
			arityFn(sig2, "return nil, ErrA", "return nil, nil"), arityFn(sig3, "return nil, nil, ErrB", "return nil, nil, nil"),
			[]string{"g.go:F  if a < 0  (its returned value or error changed)"}},
		{"a call before the last result is a changed return",
			arityFn(sig2, "return f(), err", "return nil, nil"), arityFn(sig3, "return g(), nil, err", "return nil, nil, nil"),
			[]string{"g.go:F  if a < 0  (its returned value or error changed)"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := judged(t, removalRepo(t, map[string]string{"g.go": tc.base}, map[string]string{"g.go": tc.head}))
			if got := removedOf(v); strings.Join(got, "|") != strings.Join(tc.removed, "|") {
				t.Errorf("removed = %q, want %q", got, tc.removed)
			}
		})
	}
}
