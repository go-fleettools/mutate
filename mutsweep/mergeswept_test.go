package main

import "testing"

// removed.go mergeSwept: a refusal the base side says and a sweep also vouched for
// is said once, and it carries where the guard went when only the sweep knows.
func TestMergeSweptSaysOneRemovalOnceWithWhereItWent(t *testing.T) {
	plain := removal{file: "a.go", fn: "f", cond: "ok"}
	where := plain
	where.unswept = spot{file: "a.go", fn: "h", line: 7}
	other := spot{file: "a.go", fn: "k", line: 9}
	why, late := plain, plain
	why.kept, late.kept = "the first reason", "a later reason"
	both := plain
	both.kept = "the first reason; a later reason"

	cases := []struct {
		name        string
		gone, swept []removal
		want        []removal
	}{
		{"the sweep knows where", []removal{plain}, []removal{where}, []removal{where}},
		{"the base side already knows where", []removal{where}, []removal{{file: "a.go", fn: "f", cond: "ok", unswept: other}}, []removal{where}},
		{"the sweep does not know where", []removal{where}, []removal{plain}, []removal{where}},
		{"a refusal only the sweep says", nil, []removal{where}, []removal{where}},
		{"only the sweep knows why it was kept", []removal{plain}, []removal{why}, []removal{why}},
		{"a later reason is said after the one already there", []removal{why}, []removal{late}, []removal{both}},
		{"the same reason is said once", []removal{why}, []removal{why}, []removal{why}},
		{"a new refusal brings its own reason", nil, []removal{why}, []removal{why}},
	}
	for _, c := range cases {
		got := mergeSwept(append([]removal(nil), c.gone...), c.swept)
		if len(got) != len(c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: got %v, want %v", c.name, got, c.want)
			}
		}
	}
}
