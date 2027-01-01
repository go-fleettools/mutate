package main

import (
	"errors"
	"go/build"
	"io"
	"io/fs"
	"math/rand/v2"
	"path"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// goBuilds says whether go/build itself takes the file f with these bytes on a platform;
// ok is false when it refuses the file.
func goBuilds(f, src, goos, arch string, cgo bool) (built, ok bool) {
	files := fstest.MapFS{f: {Data: []byte(src)}}
	ctxt := build.Default
	ctxt.GOOS, ctxt.GOARCH, ctxt.CgoEnabled = goos, arch, cgo
	ctxt.BuildTags, ctxt.ToolTags = nil, nil
	ctxt.JoinPath = path.Join
	ctxt.IsDir = func(string) bool { return true }
	ctxt.ReadDir = func(string) (infos []fs.FileInfo, err error) {
		info, err := files.Stat(f)
		return []fs.FileInfo{info}, err
	}
	ctxt.OpenFile = func(p string) (io.ReadCloser, error) { return files.Open(path.Base(p)) }
	_, err := ctxt.ImportDir("/g", 0)
	var none *build.NoGoError
	return err == nil, err == nil || errors.As(err, &none)
}

// TestBuiltOnIsWhatGoBuildBuilds holds builtOn to go/build over headers put together from
// the pieces that decide where a constraint counts.
func TestBuiltOnIsWhatGoBuildBuilds(t *testing.T) {
	pieces := []string{
		"\n", "\r\n", "// text\n", "//go:build linux\n", "\t//go:build linux\r\n", "//go:build !linux && cgo\n",
		"// +build linux\n", "//+build !cgo\n", "// +build &&\n", "/*\n", "*/\n", "/* x */\n", "/* x */ /*\n",
		"*/ //go:build linux\n", "/* x */ // y\n", "package g is described here.\n",
		"// go:build linux\n", "//go:buildlinux\n",
	}
	tails := []string{
		"package g\n", "package g\n\nimport \"C\"\n", "package g; import `C`\n",
		"package g\n\nimport \"errors\"\n", "package documentation\n",
		"package g\n\nimport (\n\t\"errors\"\n\t\"C\"\n)\n", "package g\n\nimport \"c\"\n",
		"package g\n\n//go:build linux\n\nimport \"errors\"\n",
	}
	names := []string{"n.go", "n_linux.go", "n_darwin_amd64.go"}
	var headers []string
	for _, a := range pieces {
		headers = append(headers, a)
		for _, b := range pieces {
			headers = append(headers, a+b)
			for _, c := range pieces {
				headers = append(headers, a+b+c)
			}
		}
	}
	rnd := rand.New(rand.NewPCG(1, 2))
	for range 3000 {
		var h strings.Builder
		for range 4 + rnd.IntN(5) {
			h.WriteString(pieces[rnd.IntN(len(pieces))])
		}
		headers = append(headers, h.String())
	}
	amd64 := slices.Index(buildArch, "amd64")
	count := map[bool]int{}
	wrong := 0
	for i, h := range headers {
		src := h + tails[i%len(tails)]
		if i%7 == 0 {
			src = "\ufeff" + src
		}
		f := names[max(0, i%11-8)]
		on := builtOn(f, []byte(src))
		for _, goos := range []string{"linux", "darwin"} {
			for c, cgo := range []bool{false, true} {
				want, ok := goBuilds(f, src, goos, "amd64", cgo)
				if !ok {
					continue
				}
				count[want]++
				at := 2*(slices.Index(buildOS, goos)*len(buildArch)+amd64) + c
				if got := on != nil && on[at]; got != want && wrong < 10 {
					wrong++
					t.Errorf("%s %q on %s, cgo %v: built %v, go/build says %v", f, src, goos, cgo, got, want)
				}
			}
		}
	}
	// A test that go/build answered one way, or not at all, compares nothing.
	if count[true] < 1000 || count[false] < 1000 {
		t.Errorf("go/build answered %v, want 1000 of each", count)
	}
}

// Several //go:build lines are a file the go command refuses: which one was meant is not
// known.
func TestBuiltOnSeveralConstraintLinesAreUnread(t *testing.T) {
	for src, want := range map[string]bool{
		"//go:build linux\n\npackage g\n":                             true,
		"//go:build linux\n// +build linux\n\npackage g\n":            true,
		"//go:build linux\n//go:build linux\n\npackage g\n":           false,
		"// +build linux\n// +build amd64\n\npackage g\n":             true,
		"/*\n//go:build linux\n*/\n\n//go:build linux\n\npackage g\n": true,
	} {
		if _, read := constraintsOf([]byte(src)); read != want {
			t.Errorf("%q: read %v, want %v", src, read, want)
		}
	}
}
