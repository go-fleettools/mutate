package main

import (
	"maps"
	"testing"
)

// Only a package variable is looked into, however deep it holds its function
// literal; an import, a type and a constant are passed over.
//
// This file sorts early among the tests, so that a failure here is read as an
// assertion before another test reaches the same code and stops the run.
func TestCodeDeclsPassesOverWhatIsNoVariable(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("codeDecls panicked: %v", r)
		}
	}()
	src := "package g\n\nimport \"fmt\"\n\ntype T struct{ f func() }\n\nconst c = 1\n\n" +
		"var nested = []T{{f: func() {}}}\n\nvar passed = fmt.Sprint(1, func() {})\n\n" +
		"var first, plain = func() {}, 2\n\nvar none = []int{1}\n"
	plain := map[string]int{}
	got, err := codeDecls("m.go", []byte(src), plain)
	want := map[string]int{"nested": 1, "passed": 1, "first": 1, "plain": 1}
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("counted %v (%v), want %v", got, err, want)
	}
	if want := map[string]int{"T": 1, "c": 1, "none": 1}; !maps.Equal(plain, want) {
		t.Errorf("plain names %v, want %v", plain, want)
	}
}
