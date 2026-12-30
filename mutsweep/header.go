package main

import (
	"go/build/constraint"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
)

// constraintsOf are the build constraints a file's text puts on it, read as go/build
// reads them (parseFileHeader, shouldBuild): a //go:build line outside a block comment
// controls alone, else the +build lines a blank line parts from what follows them do. A
// file that imports "C" is built with cgo only, one of package documentation never.
//
// read is false when a line does not parse, and it is then not among them, or when there
// are several //go:build lines, a file the go command refuses.
func constraintsOf(src []byte) (exprs []constraint.Expr, read bool) {
	text := strings.TrimPrefix(string(src), "\ufeff")
	lines, plus := headerLines(text)
	read = len(lines) <= 1
	if len(lines) == 0 {
		lines = plus
	}
	for _, line := range lines {
		x, err := constraint.Parse(line)
		if err != nil {
			read = false
			continue
		}
		exprs = append(exprs, x)
	}
	// What does not parse is not built at all; what was read of it still counts.
	f, _ := parser.ParseFile(token.NewFileSet(), "", text, parser.ImportsOnly)
	cgo := &constraint.TagExpr{Tag: "cgo"}
	for _, imp := range f.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p == "C" {
			exprs = append(exprs, cgo)
		}
	}
	if f.Name.Name == "documentation" {
		exprs = append(exprs, &constraint.AndExpr{X: cgo, Y: &constraint.NotExpr{X: cgo}})
	}
	return exprs, read
}

// headerLines are the constraint lines before the first text of src that is no comment:
// every //go:build line outside a block comment, and the +build lines of the leading run
// of // comments that a blank line of that run follows.
func headerLines(src string) (goBuild, plusBuild []string) {
	var pending []string // the +build lines that no blank line follows yet
	ended := false       // the leading run of // comments and blank lines is over
	in := false          // in a block comment
	for line := range strings.Lines(src) {
		line = strings.TrimSpace(line)
		if line == "" && !ended {
			plusBuild = append(plusBuild, pending...)
			pending = nil
		}
		ended = ended || line != "" && !strings.HasPrefix(line, "//")
		if !in && constraint.IsGoBuild(line) {
			goBuild = append(goBuild, line)
		}
		if !ended && constraint.IsPlusBuild(line) {
			pending = append(pending, line)
		}
		if line, in = afterComments(line, in); line != "" {
			break
		}
	}
	return goBuild, plusBuild
}

// afterComments is what a line holds after the comments it starts with, "" when nothing
// does. in says whether the line starts in a block comment, open whether the next does.
func afterComments(line string, in bool) (rest string, open bool) {
	for in || strings.HasPrefix(line, "/*") {
		if !in {
			line = line[len("/*"):]
		}
		_, after, closed := strings.Cut(line, "*/")
		line, in = strings.TrimSpace(after), !closed
		if in {
			break
		}
	}
	if strings.HasPrefix(line, "//") {
		line = ""
	}
	return line, in
}
