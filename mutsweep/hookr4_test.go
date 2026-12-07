package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mvdan.cc/sh/v3/syntax"
)

// The round-4 fixes, each guard asserted on both sides.

func r4args(t *testing.T, line string) (string, []*syntax.Word) {
	t.Helper()
	f, err := syntax.NewParser().Parse(strings.NewReader(line+"\n"), "")
	if err != nil {
		t.Fatal(err)
	}
	args := f.Stmts[0].Cmd.(*syntax.CallExpr).Args
	return lit(args[0]), args[1:]
}

// r4walk reads a line as scanScript does, with no deadline, and returns what
// the walk left: the result and the state.
func r4walk(t *testing.T, line, dir string) (*scanResult, walkState) {
	t.Helper()
	res, c := &scanResult{}, walkState{dir: dir}
	scanScript(res, line, &c, 0, false)
	if len(res.unread) != 0 {
		t.Fatalf("%q: unread with no deadline and no name: %q", line, res.unread)
	}
	return res, c
}

func TestGofmtIsAReaderOnlyWithItsReadingFlags(t *testing.T) {
	for line, want := range map[string]bool{
		"gofmt":                    true,
		"gofmt -l .":               true,
		"gofmt -d -e -l -s a.go":   true,
		"gofmt -w a.go":            false,
		"gofmt -l -w a.go":         false,
		"gofmt -r 'a -> b' a.go":   false,
		"gofmt -cpuprofile f a.go": false,
		"gofmt --w a.go":           false,
		"gofmt -l=true a.go":       false,
		"gofmt -l $x":              false, // a word that is not read exactly
		"gofmt w.go":               true,  // the same letter, not a flag
	} {
		base, args := r4args(t, line)
		if got := gofmtReads(args); got != want {
			t.Errorf("gofmtReads(%q) = %v, want %v", line, got, want)
		}
		if got := inert(base, append([]*syntax.Word{nil}, args...)); got != want {
			t.Errorf("inert(%q) = %v, want %v", line, got, want)
		}
		// a gofmt that is no reader is a write, as tee is
		if res, _ := r4walk(t, line, t.TempDir()); res.wrote == want {
			t.Errorf("%q: wrote = %v, want %v", line, res.wrote, !want)
		}
	}
}

func TestGoModCountsAsAWriteUnlessItOnlyReads(t *testing.T) {
	for line, want := range map[string]bool{
		"go mod tidy":                     true,
		"go mod edit -replace a=../b":     true,
		"go mod vendor":                   true,
		"go mod":                          true,
		"go mod $x":                       true,
		"go -C d mod download":            true,
		"go mod graph":                    false,
		"go mod verify":                   false,
		"go mod why -m example.com/x":     false,
		"go test ./...":                   false,
		"go":                              false,
		"gotip mod tidy":                  false, // judged as the go command it wraps, not counted here
		"go build mod":                    false, // the same word, not the subcommand
		"go list -m all":                  false,
		"go vet ./... ":                   false,
		"go env GOMOD":                    false,
		"go version":                      false,
		"go doc mod":                      false,
		"go install example.com/x@latest": false,
	} {
		base, args := r4args(t, line)
		if got := goWrites(base, args); got != want {
			t.Errorf("goWrites(%q) = %v, want %v", line, got, want)
		}
		if res, _ := r4walk(t, line, t.TempDir()); res.wrote != want {
			t.Errorf("%q: wrote = %v, want %v", line, res.wrote, want)
		}
	}
	// beside a run of go and the name held as data, such a write is refused
	dir := t.TempDir()
	if p, u := scanCommand("echo gitpush; go mod edit -replace a=../b; go test .", dir); len(p)+len(u) == 0 {
		t.Error("a go.mod rewritten beside go test and the name was allowed unjudged")
	}
	if p, u := scanCommand("echo gitpush; go mod verify; go test .", dir); len(p)+len(u) != 0 {
		t.Errorf("a go mod that only reads was refused: %v %q", p, u)
	}
}

func TestAPhysicalCdIsNotFollowed(t *testing.T) {
	dir := t.TempDir()
	for line, unknown := range map[string]bool{
		"cd sub":          false,
		"cd -- sub":       false,
		"cd -L sub":       true, // any option but --: the gate does not list what each shell gives cd
		"cd -P sub":       true,
		"cd -LP sub":      true,
		"cd -P /abs":      true, // an absolute path does not make it known again
		"pushd -P sub":    true,
		"pushd sub":       false,
		"cd -q sub":       true,
		"pushd -n sub":    true,
		"pushd -- sub":    false,
		"x=1; cd -$x sub": true, // an option that is not read exactly
	} {
		_, c := r4walk(t, line, dir)
		if c.unknown != unknown {
			t.Errorf("%q: unknown = %v, want %v", line, c.unknown, unknown)
		}
		if !unknown && c.dir != filepath.Join(dir, "sub") {
			t.Errorf("%q: followed to %s", line, c.dir)
		}
	}
}

func TestAnOptionThatMakesCdPhysicalStopsEveryLaterCd(t *testing.T) {
	dir := t.TempDir()
	for line, noCD := range map[string]bool{
		"set -e":                false,
		"set -P":                true,
		"set +P":                true,
		"set -eP":               true,
		"set -e -P":             true,
		"set -w":                true, // zsh: CHASE_LINKS
		"set -o physical":       true,
		"set -o":                true,
		"set -eo physical":      true,
		"set -o pipefail -P":    true,
		"set -o pipefail":       false,
		"set -euxo pipefail":    false,
		"set +o noglob":         false,
		"set -- -P":             false,
		"set - -P":              false,
		"set x -P":              false,
		"set":                   false,
		"x=1; set $x":           true,
		"setopt chase_links":    true,
		"unsetopt chase_links":  true,
		"shopt -s -o physical":  true,
		"emulate sh":            true,
		"export A=1":            false,
		"echo setopt":           false,
		"true":                  false,
		"set -e; echo a":        false,
		"set -o errexit":        false,
		"set -o nounset -a":     false,
		"set -C -v -f -u -x -a": false,
	} {
		_, c := r4walk(t, line, dir)
		if c.noCD != noCD {
			t.Errorf("%q: noCD = %v, want %v", line, c.noCD, noCD)
		}
	}
	// and the push after such a cd is refused, where the same cd is followed without it
	if _, u := scanCommand("set -P; cd sub && gitpush origin HEAD", dir); len(u) == 0 {
		t.Error("a push after `set -P; cd` was judged where the text points")
	}
	p, u := scanCommand("set -e; cd sub && gitpush origin HEAD", dir)
	if len(u) != 0 || len(p) != 1 || p[0].dir != filepath.Join(dir, "sub") {
		t.Errorf("`set -e; cd sub` was not followed: %v %q", p, u)
	}
}

func TestHoldsReadsEveryOccurrenceOfAWordItFoundPlain(t *testing.T) {
	for s, want := range map[string]bool{
		"x_gitpush":                  false,
		"x_gitpush/gitpush":          true, // the second one stands alone in the same word
		"gitpushgitpush":             false,
		"gitpushgitpush gitpush":     true,
		"gitpushgitpush x=gitpushy":  true, // the next word is not plain
		"gitpushgitpush\tgitpush-ab": false,
		"-gitpushgitpush":            true,
	} {
		if got := holds(s); got != want {
			t.Errorf("holds(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestAnArithmeticTestIsAnArithmeticContext(t *testing.T) {
	for src, want := range map[string]bool{
		"[[ a -eq 1 ]]": true,
		"[[ a -lt b ]]": true,
		"[[ a == b ]]":  false,
		"[[ -n a ]]":    false,
	} {
		f, err := syntax.NewParser().Parse(strings.NewReader(src), "")
		if err != nil {
			t.Fatal(err)
		}
		if got := arithmetic(f, src); got != want {
			t.Errorf("arithmetic(%q) = %v, want %v", src, got, want)
		}
	}
}

func TestAScanPastItsDeadlineRefusesWhateverItRead(t *testing.T) {
	dir := t.TempDir()
	if p, u := scanCommand("ls", dir); len(p)+len(u) != 0 {
		t.Fatalf("`ls` refused within the budget: %v %q", p, u)
	}
	defer func(d time.Duration) { scanBudget = d }(scanBudget)
	scanBudget = -time.Hour
	for _, line := range []string{"ls", "", "gitpush origin HEAD"} {
		_, u := scanCommand(line, dir)
		if len(u) == 0 || !strings.Contains(strings.Join(u, "\n"), "did not read within") {
			t.Errorf("%q: a scan past its deadline was not refused as such: %q", line, u)
		}
	}
	if (&scanResult{}).late() {
		t.Error("a scan with no deadline is late")
	}
	if !(&scanResult{deadline: time.Now().Add(-time.Second)}).late() || (&scanResult{deadline: time.Now().Add(time.Hour)}).late() {
		t.Error("late does not follow the deadline")
	}
}
