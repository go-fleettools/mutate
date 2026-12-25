package main

// Round 5 of the review of #62: the rules of recover.go asserted on both sides,
// beside the reviewers' own tests (review62_test.go, security62_test.go).

import (
	"errors"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// r5write is write into a directory it makes first.
func r5write(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, dir, name, body)
}

// The stat guard of boundedRead, on both sides: an absent file is an error that
// IS fs.ErrNotExist (moduleOf climbs on exactly that) with no bytes, and a
// present one is its bytes with no error.
func TestR5BoundedReadStatGuard(t *testing.T) {
	dir := t.TempDir()
	body, err := boundedRead(filepath.Join(dir, "absent.go"))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("absent file: err = %v, want fs.ErrNotExist", err)
	}
	if body != nil {
		t.Errorf("absent file: %d bytes, want none", len(body))
	}
	write(t, dir, "here.go", "package x\n")
	body, err = boundedRead(filepath.Join(dir, "here.go"))
	if err != nil {
		t.Errorf("present file: %v", err)
	}
	if string(body) != "package x\n" {
		t.Errorf("present file: read %q", body)
	}
	// A directory is there, and is not a regular file.
	if _, err = boundedRead(dir); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("directory: err = %v, want a refusal", err)
	}
	if errors.Is(err, fs.ErrNotExist) {
		t.Errorf("directory: the refusal reads as an absent file, which moduleOf would climb past")
	}
}

// The size bound of one file, at the bound and one byte over.
func TestR5BoundedReadSize(t *testing.T) {
	old := maxGoFileSize
	t.Cleanup(func() { maxGoFileSize = old })
	dir := t.TempDir()
	write(t, dir, "a.go", "package x\n")
	maxGoFileSize = int64(len("package x\n"))
	if _, err := boundedRead(filepath.Join(dir, "a.go")); err != nil {
		t.Errorf("at the bound: %v", err)
	}
	maxGoFileSize--
	if _, err := boundedRead(filepath.Join(dir, "a.go")); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Errorf("one byte over: err = %v, want a refusal", err)
	}
}

// The total bounds: at the bound the scan answers, one over it refuses.
func TestR5TotalBound(t *testing.T) {
	const test = "package x\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) { F() }\n"
	files := map[string]string{"go.mod": modFile, "x.go": lib, "x_test.go": test}
	total := int64(len(lib) + len(test))
	oldF, oldB := maxScanFiles, maxScanBytes
	t.Cleanup(func() { maxScanFiles, maxScanBytes = oldF, oldB })

	for _, tt := range []struct {
		name   string
		files  int
		bytes  int64
		refuse bool
	}{
		{"both at the bound", 2, total, false},
		{"one file over", 1, total, true},
		{"one byte over", 2, total - 1, true},
	} {
		maxScanFiles, maxScanBytes = tt.files, tt.bytes
		_, _, err := scanTree(t, files, ".")
		if tt.refuse && (err == nil || !strings.Contains(err.Error(), "in all")) {
			t.Errorf("%s: err = %v, want the total bound's refusal", tt.name, err)
		}
		if !tt.refuse && err != nil {
			t.Errorf("%s: %v", tt.name, err)
		}
	}
}

// The directories of the module count against the total too.
func TestR5TotalBoundCountsDirectories(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"a", "b", "c"} {
		r5write(t, filepath.Join(root, d), "x.go", "package "+d+"\n")
	}
	old := maxScanFiles
	t.Cleanup(func() { maxScanFiles = old })
	maxScanFiles = 4 // the root and three directories
	dirs, err := diskTree(root)
	if err != nil || len(dirs) != 4 {
		t.Errorf("at the bound: %d directories, err %v; want 4 and none", len(dirs), err)
	}
	maxScanFiles = 3
	if _, err := diskTree(root); err == nil || !strings.Contains(err.Error(), "in all") {
		t.Errorf("one directory over: err = %v, want the total bound's refusal", err)
	}
}

// diskTree: what it leaves out, and an absent root.
func TestR5DiskTree(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"a", "a/deep", "testdata/t", "vendor/v", ".hidden", "_under", "nested/sub"} {
		r5write(t, filepath.Join(root, filepath.FromSlash(d)), "x.go", "package x\n")
	}
	r5write(t, filepath.Join(root, "nested"), "go.mod", "module nested\n")
	dirs, err := diskTree(root)
	if err != nil {
		t.Fatal(err)
	}
	var rel []string
	for _, d := range dirs {
		r, _ := filepath.Rel(root, d)
		rel = append(rel, filepath.ToSlash(r))
	}
	wantSites(t, "tree", rel, []string{".", "a", "a/deep"})

	dirs, err = diskTree(filepath.Join(root, "absent"))
	if err != nil || len(dirs) != 0 {
		t.Errorf("absent root: %v, err %v; want empty and no error", dirs, err)
	}
}

func TestR5SkippedDir(t *testing.T) {
	for name, want := range map[string]bool{
		"testdata": true, "vendor": true, ".git": true, "_x": true,
		"a": false, "testdata2": false, "vendored": false, "x_": false, "x.y": false,
	} {
		if got := skippedDir(name); got != want {
			t.Errorf("skippedDir(%q) = %v, want %v", name, got, want)
		}
	}
}

// A file that does not parse refuses, test or not, in the swept directory or in
// another package of the module: the scan does not answer for what it cannot read.
func TestR5UnparsableFileRefuses(t *testing.T) {
	const test = "package x\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) { F() }\n"
	const broken = "package x\n\nfunc G( {\n"
	for name, files := range map[string]map[string]string{
		"non-test file of the swept directory": {"go.mod": modFile, "x.go": lib, "x_test.go": test, "bad.go": broken},
		"test file of the swept directory":     {"go.mod": modFile, "x.go": lib, "x_test.go": test, "bad_test.go": broken},
		"file of another package":              {"go.mod": modFile, "x.go": lib, "x_test.go": test, "other/bad.go": broken},
	} {
		calls, _, err := scanTree(t, files, ".")
		if err == nil || !strings.Contains(err.Error(), "cannot read this file") {
			t.Errorf("%s: err = %v, want a refusal", name, err)
		}
		if len(calls) != 0 {
			t.Errorf("%s: sites %v beside the refusal", name, calls)
		}
	}
	// The same tree without the broken file answers.
	if _, _, err := scanTree(t, map[string]string{"go.mod": modFile, "x.go": lib, "x_test.go": test}, "."); err != nil {
		t.Errorf("clean tree: %v", err)
	}
}

func TestR5Unvouched(t *testing.T) {
	for _, tt := range []struct {
		words    string
		bad      string
		patterns string
	}{
		{"", "", ""},
		{"./...", "", "./..."},
		{"-v -race -short -failfast -cover -count=1 ./a ./b", "", "./a ./b"},
		{"-count 1 -run TestA -timeout 30m -tags x -p 2 -parallel 2 -cpu 1 .", "", "."},
		{"--count=1 -test.v -test.run X .", "", "."},
		// The value of a value flag is not a pattern, and not a flag.
		{"-run -json .", "", "."},
		{"-run=-json .", "", "."},
		{"-json ./...", "-json", ""},
		{". -json", "-json", "."},
		{"-modfile=x.mod .", "-modfile=x.mod", ""},
		{"-modfile x.mod .", "-modfile", ""},
		{"-toolexec x .", "-toolexec", ""},
		{"-exec x .", "-exec", ""},
		{"-overlay o.json .", "-overlay", ""},
		{"-C dir .", "-C", ""},
		{"-gcflags=-N .", "-gcflags=-N", ""},
		{"-ldflags=-s .", "-ldflags=-s", ""},
		{"-c .", "-c", ""},
		{"-o x .", "-o", ""},
		{"-list . .", "-list", ""},
		{"-x .", "-x", ""},
		{"-n .", "-n", ""},
		{"-work .", "-work", ""},
		{"-unknown", "-unknown", ""},
		// After -args the words belong to the test binary.
		{". -args -json -toolexec x", "", "."},
		{". --args -json", "", "."},
		{"-json -args", "-json", ""},
	} {
		bad, patterns := unvouched(strings.Fields(tt.words))
		if bad != tt.bad || strings.Join(patterns, " ") != tt.patterns {
			t.Errorf("unvouched(%q) = %q, %q; want %q, %q", tt.words, bad, patterns, tt.bad, tt.patterns)
		}
	}
}

// Every name of the allowlists is accepted in both spellings, and a value flag
// takes exactly one word.
func TestR5UnvouchedLists(t *testing.T) {
	for name := range goTestBool {
		bad, patterns := unvouched([]string{"-" + name, "./p"})
		if bad != "" || len(patterns) != 1 || patterns[0] != "./p" {
			t.Errorf("-%s ./p: bad %q, patterns %q", name, bad, patterns)
		}
	}
	for name := range goTestValue {
		bad, patterns := unvouched([]string{"-" + name, "value", "./p"})
		if bad != "" || len(patterns) != 1 || patterns[0] != "./p" {
			t.Errorf("-%s value ./p: bad %q, patterns %q", name, bad, patterns)
		}
		bad, patterns = unvouched([]string{"-" + name + "=value", "./p"})
		if bad != "" || len(patterns) != 1 || patterns[0] != "./p" {
			t.Errorf("-%s=value ./p: bad %q, patterns %q", name, bad, patterns)
		}
	}
	for _, name := range []string{"json", "overlay", "modfile", "toolexec", "exec", "C", "c", "o", "list", "gcflags", "ldflags"} {
		if goTestBool[name] || goTestValue[name] {
			t.Errorf("-%s is vouched for", name)
		}
	}
}

// Every word of GOFLAGS is a flag, each judged alone (GOFLAGS has no
// `-flag value` form): a word that is not one refuses.
func TestR5GoflagsRefusal(t *testing.T) {
	for words, want := range map[string]string{
		"":                        "",
		"-count=1 -v":             "",
		"-run -json":              "-json",
		"-v -modfile=x.mod":       "-modfile=x.mod",
		"{ \"GOFLAGS\": \"-v\" }": "{",
		"-v word":                 "word",
	} {
		if got := goflagsRefusal(strings.Fields(words)); got != want {
			t.Errorf("goflagsRefusal(%q) = %q, want %q", words, got, want)
		}
	}
}

func TestR5FlagRefusalText(t *testing.T) {
	got := flagRefusal("-json", "in GOFLAGS")
	if !strings.HasPrefix(got, "-json in GOFLAGS is refused") {
		t.Errorf("flagRefusal = %q", got)
	}
}

func TestR5EnvRefusal(t *testing.T) {
	for _, name := range []string{"GOTRACEBACK", "GOWORK", "GONOSUMDB", "GOPATH", "GOMODCACHE", "GOPROXY", "GOPRIVATE", "GOROOT", "GOSOMETHING"} {
		if got := envRefusal(name); !strings.HasPrefix(got, name+" set by the command is refused") {
			t.Errorf("envRefusal(%s) = %q, want a refusal", name, got)
		}
	}
	for name := range goEnvKnown {
		if got := envRefusal(name); got != "" {
			t.Errorf("envRefusal(%s) = %q, want none", name, got)
		}
	}
	for _, name := range []string{"HOME", "CGO_ENABLED", "PATH", "TZ", "gotraceback", ""} {
		if got := envRefusal(name); got != "" {
			t.Errorf("envRefusal(%q) = %q, want none", name, got)
		}
	}
	if goEnvKnown["GOTRACEBACK"] {
		t.Error("GOTRACEBACK is vouched for")
	}
}

func TestR5LocalPattern(t *testing.T) {
	for p, want := range map[string]bool{
		".": true, "./x": true, "./...": true, "./x/...": true, "./x/y": true, "./x/y/...": true, "./": true,
		"./x...": false, "../x": false, "./../x": false, "./x/../../y": false, "all": false, "...": false,
		"example.com/m/x": false, "x": false, "": false, "./x/.../y": false, "./.../x": false, "..": false,
		"/abs": false, "std": false,
	} {
		if got := localPattern(p); got != want {
			t.Errorf("localPattern(%q) = %v, want %v", p, got, want)
		}
	}
}

func TestR5ModulePath(t *testing.T) {
	for _, tt := range []struct {
		name, body, want string
		ok               bool
	}{
		{"line", "module example.com/m\n\ngo 1.27\n", "example.com/m", true},
		{"line with a comment", "// head\nmodule example.com/m // trailing\n", "example.com/m", true},
		{"quoted", "module \"example.com/m\"\n", "example.com/m", true},
		{"raw quoted", "module `example.com/m`\n", "example.com/m", true},
		{"block", "module (\n\texample.com/m\n)\n", "example.com/m", true},
		{"block with blank and comment lines", "module (\n\n\t// c\n\texample.com/m // c\n\n)\n", "example.com/m", true},
		{"block quoted", "module (\n\t\"example.com/m\"\n)\n", "example.com/m", true},
		{"after another block", "require (\n\tmodule v1.0.0\n)\nmodule example.com/m\n", "example.com/m", true},
		{"after a go line", "go 1.27\nmodule example.com/m\n", "example.com/m", true},
		{"absent", "go 1.27\n", "", false},
		{"empty", "", "", false},
		{"only inside another block", "require (\n\tmodule v1.0.0\n)\n", "", false},
		{"no path", "module\n", "", false},
		{"two paths", "module a b\n", "", false},
		{"block with two paths", "module (\n\ta\n\tb\n)\n", "", false},
		{"block left open", "module (\n\ta\n", "", false},
		{"block empty", "module (\n)\n", "", false},
		{"block with two words", "module (\n\ta b\n)\n", "", false},
		{"block closed with more", "module (\n\ta\n) x\n", "", false},
		{"bad quote", "module \"a\n", "", false},
		{"empty quote", "module \"\"\n", "", false},
		{"parenthesis in the path", "module a(b\n", "", false},
	} {
		got, ok := modulePath(tt.body)
		if got != tt.want || ok != tt.ok {
			t.Errorf("%s: modulePath = %q, %v; want %q, %v", tt.name, got, ok, tt.want, tt.ok)
		}
	}
}

// moduleOf: the nearest go.mod above, an unreadable module line refuses, and a
// go.mod that is not a regular file refuses instead of being climbed past.
func TestR5ModuleOf(t *testing.T) {
	root := t.TempDir()
	write(t, root, "go.mod", "module (\n\texample.com/blk\n)\n")
	r5write(t, filepath.Join(root, "a", "b"), "x.go", "package b\n")
	got, mod, err := moduleOf(diskSource, filepath.Join(root, "a", "b"))
	if err != nil || mod != "example.com/blk" || realDir(got) != realDir(root) {
		t.Errorf("block form: root %q, module %q, err %v", got, mod, err)
	}

	bad := t.TempDir()
	write(t, bad, "go.mod", "go 1.27\n")
	if _, mod, err := moduleOf(diskSource, bad); err == nil || mod != "" || !strings.Contains(err.Error(), "no module path") {
		t.Errorf("no module line: module %q, err %v; want a refusal", mod, err)
	}

	odd := t.TempDir()
	if err := os.Mkdir(filepath.Join(odd, "go.mod"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := moduleOf(diskSource, odd); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("go.mod that is a directory: err = %v, want a refusal", err)
	}
}

func TestR5Unconditional(t *testing.T) {
	for _, tt := range []struct {
		name, src string
		want      bool
	}{
		{"x.go", "package x\n", true},
		{"x.go", "// Package x.\npackage x\n", true},
		{"x.go", "//go:build linux\n\npackage x\n", false},
		{"x.go", "// +build linux\n\npackage x\n", false},
		{"x.go", "//+build linux\n\npackage x\n", false},
		// After the package clause it is a comment, not a build line.
		{"x.go", "package x\n\n//go:build linux\n", true},
		{"x_linux.go", "package x\n", false},
		{"x_arm64.go", "package x\n", false},
		{"x_linux_arm64.go", "package x\n", false},
		{"x_helper.go", "package x\n", true},
		{"linux.go", "package x\n", true},
		{"x_linux_helper.go", "package x\n", true},
	} {
		f, err := parser.ParseFile(token.NewFileSet(), tt.name, tt.src, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		if got := unconditional(tt.name, f, []byte(tt.src)); got != tt.want {
			t.Errorf("unconditional(%s, %q) = %v, want %v", tt.name, tt.src, got, tt.want)
		}
	}
}

func TestR5PatternScope(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"a/b", "ab", "c"} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(d)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct {
		patterns string
		in       map[string]bool
	}{
		{"", map[string]bool{".": true, "a": false, "a/b": false}},
		{".", map[string]bool{".": true, "a": false}},
		{"./a", map[string]bool{".": false, "a": true, "a/b": false, "ab": false}},
		{"./a/...", map[string]bool{".": false, "a": true, "a/b": true, "ab": false, "c": false}},
		{"./...", map[string]bool{".": true, "a": true, "a/b": true, "ab": true, "c": true}},
		{"./a ./c", map[string]bool{"a": true, "c": true, "ab": false, ".": false}},
	} {
		in := patternScope(strings.Fields(tt.patterns), root)
		for d, want := range tt.in {
			if got := in(filepath.Join(root, filepath.FromSlash(d))); got != want {
				t.Errorf("patterns %q: directory %s in scope = %v, want %v", tt.patterns, d, got, want)
			}
		}
	}
}

func TestR5RunInRefusal(t *testing.T) {
	one, two := t.TempDir(), t.TempDir()
	write(t, one, "go.mod", "module example.com/one\n")
	r5write(t, filepath.Join(one, "sub"), "x.go", "package sub\n")
	write(t, two, "go.mod", "module example.com/two\n")
	g := []guard{{dir: one, file: "sub/x.go"}}
	if why := runInRefusal(g, one); why != "" {
		t.Errorf("-run-in the module root: %s", why)
	}
	if why := runInRefusal(g, filepath.Join(one, "sub")); why != "" {
		t.Errorf("-run-in a directory of the module: %s", why)
	}
	if why := runInRefusal(g, two); !strings.Contains(why, "is not in the module of") {
		t.Errorf("-run-in another module: %q, want a refusal", why)
	}
	write(t, two, "go.mod", "go 1.27\n")
	if why := runInRefusal(g, two); !strings.Contains(why, "no module path") {
		t.Errorf("-run-in a module with no path: %q, want a refusal", why)
	}
	if why := runInRefusal([]guard{{dir: two, file: "x.go"}}, one); !strings.Contains(why, "no module path") {
		t.Errorf("a swept file in a module with no path: %q, want a refusal", why)
	}
}

// readCommand end to end: the refusals, and the scope a clean command gives.
func TestR5ReadCommand(t *testing.T) {
	root := t.TempDir()
	write(t, root, "go.mod", modFile)
	r5write(t, filepath.Join(root, "a"), "a.go", "package a\n")
	t.Setenv("GOFLAGS", "")
	for _, tt := range []struct {
		cmd, want string
	}{
		{"go test -json ./...", "-json in the command is refused"},
		{"go test -modfile=x.mod ./...", "-modfile=x.mod in the command is refused"},
		{"go test -toolexec x ./...", "-toolexec in the command is refused"},
		{"go test -exec x ./...", "-exec in the command is refused"},
		{"go test -overlay=o.json ./...", "-overlay in the command or in GOFLAGS is refused"},
		{"go test example.com/m/a", "the package pattern example.com/m/a is refused"},
		{"go test ../x", "the package pattern ../x is refused"},
		{"env GOTRACEBACK=none go test ./...", "GOTRACEBACK set by the command is refused"},
		{"env GOWORK=off go test ./...", "GOWORK set by the command is refused"},
		{"env GOFLAGS=-json go test ./...", "-json in GOFLAGS is refused"},
		{"env GOFLAGS=-modfile=x.mod go test ./...", "-modfile=x.mod in GOFLAGS is refused"},
		{"env GOFLAGS=-overlay=o.json go test ./...", "-overlay in the command or in GOFLAGS is refused"},
		{"sh -c x", "the command is not"},
		{"go vet ./...", "the command is not"},
		{"go", "the command is not"},
		{"env -i go test ./...", "the command is not"},
		{"offload test -json ./...", "-json in the go test words is refused"},
		{"offload test --env GOTRACEBACK=none ./...", "GOTRACEBACK set by the command is refused"},
		{"offload test --pass GOTRACEBACK ./...", "GOTRACEBACK set by the command is refused"},
	} {
		why, scope := readCommand(strings.Fields(tt.cmd), root)
		if !strings.Contains(why, tt.want) {
			t.Errorf("%s: %q, want %q", tt.cmd, why, tt.want)
		}
		if scope != nil {
			t.Errorf("%s: a refusal came with a scope", tt.cmd)
		}
	}
	for cmd, in := range map[string]map[string]bool{
		"go test ./...":                   {".": true, "a": true},
		"go test":                         {".": true, "a": false},
		"go test -count=1 -run TestA ./a": {".": false, "a": true},
		"env GOMAXPROCS=2 TZ=UTC go test -v ./...":   {".": true, "a": true},
		"env GOFLAGS=-count=1 go test . -args -json": {".": true, "a": false},
	} {
		why, scope := readCommand(strings.Fields(cmd), root)
		if why != "" || scope == nil {
			t.Errorf("%s: refused (%q) or no scope", cmd, why)
			continue
		}
		for d, want := range in {
			if got := scope(filepath.Join(root, d)); got != want {
				t.Errorf("%s: directory %s in scope = %v, want %v", cmd, d, got, want)
			}
		}
	}
	// offload names no scope: every directory is read.
	if why, scope := readCommand(strings.Fields("offload test -v ./..."), root); why != "" || scope != nil {
		t.Errorf("offload test: %q, scope set = %v; want no refusal and no scope", why, scope != nil)
	}
	if why := buildRefusal(strings.Fields("go test -json ."), root); !strings.Contains(why, "-json") {
		t.Errorf("buildRefusal = %q", why)
	}
}

// A panic printed with no goroutine trace (GOTRACEBACK=none) is still a panic:
// the testing package's re-panic note, or the fault's signal line, says so.
func TestR5PanicWithoutTrace(t *testing.T) {
	const repanic = "--- FAIL: TestF (0.00s)\n" +
		"panic: runtime error: invalid memory address or nil pointer dereference [recovered, repanicked]\n" +
		"[signal SIGSEGV: segmentation violation code=0x2 addr=0x0 pc=0x1027c3a84]\n" +
		"FAIL\texample.com/m/a\t0.220s\nFAIL\n"
	if v, _ := classify([]byte(repanic), false); v != caughtByPanic {
		t.Errorf("re-panic with no trace: %v, want caught by PANIC", v)
	}
	const fault = "panic: runtime error: index out of range [3] with length 1\n" +
		"[signal SIGSEGV: segmentation violation]\nFAIL\texample.com/m/a\t0.2s\nFAIL\n"
	if v, _ := classify([]byte(fault), false); v != caughtByPanic {
		t.Errorf("fault with no trace: %v, want caught by PANIC", v)
	}
	// The word alone, with neither mark, is not evidence of a panic.
	const word = "--- FAIL: TestF (0.00s)\n    x_test.go:9: got 1, want 2\npanic: is a word here\nFAIL\texample.com/m/a\t0.2s\nFAIL\n"
	if v, _ := classify([]byte(word), false); v != caught {
		t.Errorf("the word alone: %v, want caught", v)
	}

	sig := []outLine{{text: "[signal SIGSEGV: segmentation violation]"}}
	for _, tt := range []struct {
		text string
		rest []outLine
		want bool
	}{
		{"panic: x [recovered, repanicked]", nil, true},
		{"panic: x [recovered]", nil, true},
		{"panic: x", sig, true},
		{"panic: x", nil, false},
		{"panic: x", []outLine{{text: "other"}, sig[0]}, false},
		{"panic: x", []outLine{{text: "  [signal SIGSEGV]"}}, false},
		{"  panic: x [recovered]", nil, false},
		{"    x_test.go:3: panic: x [recovered]", sig, false},
		{"a panic: x", sig, false},
	} {
		if got := untraced(tt.text, tt.rest); got != tt.want {
			t.Errorf("untraced(%q, %d lines) = %v, want %v", tt.text, len(tt.rest), got, tt.want)
		}
	}
}

// The children get GOTRACEBACK=single LAST, so an inherited `none` loses.
func TestR5ChildEnvTraceback(t *testing.T) {
	t.Setenv("GOTRACEBACK", "none")
	env := childEnv()
	if got := env[len(env)-1]; got != "GOTRACEBACK=single" {
		t.Errorf("last variable of the children = %q, want GOTRACEBACK=single", got)
	}
	found := false
	for _, kv := range env {
		found = found || kv == active+"=1"
	}
	if !found {
		t.Errorf("the children do not carry %s=1", active)
	}
}

const r5Head = "package x\n\nimport \"testing\"\n\n"

// A value returned by a call: what the callee RETURNS runs under the defer, its
// straight-line body ran before. A fail-now in the body alone is no site.
func TestR5ReturnedCleanup(t *testing.T) {
	const use = "func TestA(t *testing.T) {\n\tcleanup := setup(t)\n\tdefer cleanup()\n\tF()\n}\n"
	calls, _ := scan(t, map[string]string{
		"go.mod": modFile, "x.go": lib,
		"x_test.go": r5Head + "func setup(t *testing.T) func() {\n\tif testing.Short() {\n\t\tt.Fatal(\"setup\")\n\t}\n" +
			"\treturn func() {}\n}\n\n" + use,
	})
	wantSites(t, "fail-now in the straight-line body of setup", calls, nil)

	calls, _ = scan(t, map[string]string{
		"go.mod": modFile, "x.go": lib,
		"x_test.go": r5Head + "func setup(t *testing.T) func() {\n\treturn func() { t.FailNow() }\n}\n\n" + use,
	})
	wantSites(t, "fail-now in the function setup returns", calls, []string{"x_test.go:11"})
}

// A deferred call that reaches nothing which stops the goroutine is no site;
// t.Error and t.Log do not stop it.
func TestR5CleanDeferIsNoSite(t *testing.T) {
	calls, _ := scan(t, map[string]string{
		"go.mod": modFile, "x.go": lib,
		"x_test.go": r5Head + "func note(t *testing.T) { t.Log(\"done\") }\n\n" +
			"func TestA(t *testing.T) {\n\tdefer note(t)\n\tdefer func() { t.Errorf(\"x\") }()\n" +
			"\tt.Cleanup(func() { t.Log(\"x\") })\n\tF()\n}\n",
	})
	wantSites(t, "clean defers", calls, nil)
}

// Rule 5 on both sides: the tests of a package that reaches the swept one are
// read, those of a package that does not are not.
func TestR5OnlyPackagesThatReach(t *testing.T) {
	const rec = "import \"testing\"\n\nfunc TestR(t *testing.T) {\n\tdefer func() { recover() }()\n}\n"
	files := map[string]string{
		"go.mod":          modFile,
		"a/a.go":          "package a\n\nfunc F() {}\n",
		"a/a_test.go":     "package a\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) { F() }\n",
		"far/far.go":      "package far\n",
		"far/far_test.go": "package far\n\n" + rec,
	}
	calls, _, err := scanTree(t, files, "a")
	if err != nil {
		t.Fatal(err)
	}
	wantSites(t, "a package that does not reach the swept one", calls, nil)

	files["near/near.go"] = "package near\n\nimport \"example.com/m/a\"\n\nfunc G() { a.F() }\n"
	files["near/near_test.go"] = "package near\n\n" + rec
	calls, _, err = scanTree(t, files, "a")
	if err != nil {
		t.Fatal(err)
	}
	wantSites(t, "a package that reaches the swept one", calls, []string{"near/near_test.go:6"})
}

// The waiver, on both sides, for a site of another package's tests.
func TestR5WaiverInAnotherPackage(t *testing.T) {
	files := map[string]string{
		"go.mod":      modFile,
		"a/a.go":      "package a\n\nfunc F() {}\n",
		"b/b.go":      "package b\n\nimport \"example.com/m/a\"\n\nfunc G() { a.F() }\n",
		"b/b_test.go": "package b\n\nimport \"testing\"\n\nfunc TestR(t *testing.T) {\n\tdefer func() { recover() }() // mutsweep:recover-ok asserts a documented panic\n}\n",
	}
	calls, stray, err := scanTree(t, files, "a")
	if err != nil {
		t.Fatal(err)
	}
	wantSites(t, "waived site", calls, nil)
	wantSites(t, "waived site, stray", stray, nil)
}
