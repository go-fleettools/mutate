package main

import (
	"go/build"
	"go/importer"
	"go/token"
	"go/types"
	"path"
	"strings"
	"testing"
)

// #87: go-vcs/gitproto#61 made `(objects.ID, error)` `(objects.ID, fs.FileMode, error)`
// with a 0 in every guard, and each was reported as removed: 0 was read as the zero of
// the predeclared number types only.

func TestInsertedZeroOfAStandardNumber(t *testing.T) {
	type side struct{ imports, results, ret string }
	plain := side{"", "(ID, error)", "ID{}, err"}
	for _, c := range []struct {
		name       string
		base, head side
		want       bool
	}{
		{"gitproto#61", plain, side{`import "io/fs"`, "(ID, fs.FileMode, error)", "ID{}, 0, err"}, true},
		{"renamed import", plain, side{`import iofs "io/fs"`, "(ID, iofs.FileMode, error)", "ID{}, 0, err"}, true},
		{"raw string path", plain, side{"import `io/fs`", "(ID, fs.FileMode, error)", "ID{}, 0, err"}, true},
		{"beside another import", plain, side{`import ("os"; "io/fs")`, "(ID, fs.FileMode, error)", "ID{}, 0, err"}, true},
		{"in front", side{"", "error", "err"}, side{`import "time"`, "(time.Duration, error)", "0, err"}, true},

		{"not the zero", plain, side{`import "io/fs"`, "(ID, fs.FileMode, error)", "ID{}, 1, err"}, false},
		{"a local", plain, side{`import "io/fs"`, "(ID, fs.FileMode, error)", "ID{}, mode, err"}, false},
		{"the error changed", plain, side{`import "io/fs"`, "(ID, fs.FileMode, error)", "ID{}, 0, nil"}, false},
		{"another package of that name", plain, side{`import "example.com/fs"`, "(ID, fs.FileMode, error)", "ID{}, 0, err"}, false},
		{"another package given that name", plain, side{`import fs "example.com/x"`, "(ID, fs.FileMode, error)", "ID{}, 0, err"}, false},
		{"the name went to another package", plain, side{`import (iofs "io/fs"; fs "example.com/x")`, "(ID, fs.FileMode, error)", "ID{}, 0, err"}, false},
		{"no import", plain, side{"", "(ID, fs.FileMode, error)", "ID{}, 0, err"}, false},
		{"dot import", plain, side{`import . "io/fs"`, "(ID, FileMode, error)", "ID{}, 0, err"}, false},
		{"blank import", plain, side{`import _ "io/fs"`, "(ID, fs.FileMode, error)", "ID{}, 0, err"}, false},
		{"a type not in the table", plain, side{`import "io/fs"`, "(ID, fs.FileInfo, error)", "ID{}, 0, err"}, false},
		{"a package not in the table", plain, side{`import "example.com/x"`, "(ID, x.Mode, error)", "ID{}, 0, err"}, false},

		{"the same import on both sides",
			side{`import "io/fs"`, "(fs.FileMode, error)", "0, err"},
			side{`import "io/fs"`, "(fs.FileMode, fs.FileMode, error)", "0, 0, err"}, true},
		{"an old result of that name was another type",
			side{`import fs "example.com/x"`, "(fs.FileMode, error)", "0, err"},
			side{`import "io/fs"`, "(fs.FileMode, fs.FileMode, error)", "0, 0, err"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			base := firstRef(t, c.base.imports+"\n"+fnSrc(c.base.results, c.base.ret))
			head := firstRef(t, c.head.imports+"\n"+fnSrc(c.head.results, c.head.ret))
			if got := inserted(base, head); got != c.want {
				t.Errorf("inserted = %v, want %v", got, c.want)
			}
		})
	}
}

// Every entry of the table is a number on every system, in a package whose name is
// the last element of its path: what numbersOf takes for granted.
func TestStdNumbersAreNumbers(t *testing.T) {
	was := build.Default
	defer func() { build.Default = was }()
	build.Default.CgoEnabled = false
	build.Default.ToolTags = nil // the experiments of this machine's architecture
	for _, sys := range []string{"linux/amd64", "darwin/arm64", "windows/amd64", "openbsd/amd64", "plan9/386", "js/wasm"} {
		build.Default.GOOS, build.Default.GOARCH, _ = strings.Cut(sys, "/")
		imp := importer.ForCompiler(token.NewFileSet(), "source", nil)
		for from, names := range stdNumbers {
			pkg, err := imp.Import(from)
			if err != nil {
				t.Fatalf("%s: %s: %v", sys, from, err)
			}
			if pkg.Name() != path.Base(from) {
				t.Errorf("%s: package %s is named %s", sys, from, pkg.Name())
			}
			for _, name := range names {
				obj, ok := pkg.Scope().Lookup(name).(*types.TypeName)
				if !ok {
					t.Errorf("%s: %s.%s is no type", sys, from, name)
					continue
				}
				if b, ok := obj.Type().Underlying().(*types.Basic); !ok || b.Info()&types.IsNumeric == 0 {
					t.Errorf("%s: %s.%s is no number", sys, from, name)
				}
			}
		}
	}
}
