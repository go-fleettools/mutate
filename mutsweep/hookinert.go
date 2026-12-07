package main

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// The inert list is EXACT and small: the readers a statement that names
// gitpush may hold, each with the options it is known to take. Any other
// command, and any option not listed, is refused: a list of the dangerous would
// be a list of the known.

// optSpec is the option allowlist of one reader.
type optSpec struct {
	flags  string   // short flags that take no value
	valued string   // short flags that take a value (glued, or the next word)
	longs  []string // long options; one ending in "=" takes a value (glued or the next word)
	digits bool     // -5, -20: a count
}

var (
	grepSpec = optSpec{
		flags:  "EFGHIPRTUVZabchilnoqrsvwxzL",
		valued: "efmABCdD",
		longs: []string{"recursive", "line-number", "ignore-case", "files-with-matches", "count", "invert-match",
			"word-regexp", "fixed-strings", "extended-regexp", "include=", "exclude=", "exclude-dir=", "regexp=",
			"max-count=", "context=", "after-context=", "before-context=", "color=", "colour=", "no-filename",
			"with-filename", "quiet", "silent", "only-matching", "files-without-match", "null", "text",
			"binary-files=", "line-regexp", "no-messages", "no-ignore-case", "perl-regexp"},
		digits: true,
	}
	rgSpec = optSpec{
		flags:  "FHILSUVZachilnoqsuvwxz",
		valued: "ABCMNefgjmrtT",
		longs: []string{"line-number", "ignore-case", "files-with-matches", "count", "invert-match", "word-regexp",
			"fixed-strings", "type=", "type-not=", "glob=", "iglob=", "files", "hidden", "no-ignore", "smart-case",
			"max-depth=", "follow", "multiline", "json", "heading", "no-heading", "column", "sort=", "threads=",
			"stats", "count-matches", "only-matching", "no-filename", "with-filename", "files-without-match",
			"regexp=", "max-count=", "context=", "after-context=", "before-context=", "color=", "colors=",
			"line-regexp", "no-messages", "quiet", "case-sensitive", "no-line-number", "text", "null"},
		digits: true,
	}
	catSpec  = optSpec{flags: "AbeEnstTuv"}
	wcSpec   = optSpec{flags: "clmwL", longs: []string{"lines", "words", "bytes", "chars"}}
	headSpec = optSpec{flags: "qvz", valued: "cn", longs: []string{"lines=", "bytes=", "quiet", "silent"}, digits: true}
	sedSpec  = optSpec{flags: "nErs"}
	cpSpec   = optSpec{flags: "fiplnRrvaX"}
	// mkdir makes directories and runs nothing (`mkdir -p cmd/gitpush`).
	mkdirSpec = optSpec{flags: "pv", valued: "m", longs: []string{"parents", "verbose", "mode="}}

	// Looking a name or a file up: none of these options runs a program.
	whichSpec = optSpec{flags: "as", longs: []string{"all", "skip-alias"}}
	typeSpec  = optSpec{flags: "afpPtvwsV"}
	fileSpec  = optSpec{flags: "bhiIkLnNprsSvzZdE", valued: "F", longs: []string{"brief", "mime", "mime-type",
		"mime-encoding", "dereference", "no-dereference", "keep-going", "uncompress", "special-files", "separator="}}
	sumSpec = optSpec{flags: "bcqstUvwzp0", valued: "a", longs: []string{"binary", "check", "text", "tag", "warn",
		"status", "quiet", "strict", "zero", "ignore-missing", "portable", "universal", "algorithm="}}
	diffSpec = optSpec{flags: "abBdEHiNpqrstTuwyZ", valued: "CUWFIxXDSL", longs: []string{"brief", "text", "recursive",
		"new-file", "ignore-case", "ignore-space-change", "ignore-all-space", "ignore-blank-lines", "side-by-side",
		"strip-trailing-cr", "report-identical-files", "minimal", "unidirectional-new-file", "unified=", "context=",
		"color=", "exclude=", "label=", "normal", "show-c-function", "speed-large-files"}}
	cmpSpec = optSpec{flags: "bls", valued: "ino", longs: []string{"print-bytes", "verbose", "silent", "quiet",
		"ignore-initial=", "bytes="}}
)

var sedScript = regexp.MustCompile(`^[0-9$]+(,[0-9$]+)?[pd]$`)

// inertTools are our Go programs that never run a text argument.
var inertTools = toSet("agentsync", "priorart", "ghissue", "ghpr", "recur", "ghget", "fleetverbs")

// optionsRead walks the words of a reader: ok is false when an option is not
// in the spec, or a word that may be one cannot be read. operands are the words
// that are not options (after the options' values).
func optionsRead(args []*syntax.Word, sp optSpec) (operands []*syntax.Word, ok bool) {
	for i := 0; i < len(args); i++ {
		o := operandOf(args[i])
		t := o.text
		if !o.ok && (t == "" || strings.HasPrefix(t, "-")) {
			return nil, false // a word that may be an option, unread
		}
		if !o.ok || !strings.HasPrefix(t, "-") || t == "-" {
			operands = append(operands, args[i])
			continue
		}
		if t == "--" {
			return append(operands, args[i+1:]...), true
		}
		if strings.HasPrefix(t, "--") {
			name, _, glued := strings.Cut(t[2:], "=")
			switch {
			case slices.Contains(sp.longs, name) && !glued:
			case slices.Contains(sp.longs, name+"="):
				if !glued {
					i++ // the value is the next word
				}
			default:
				return nil, false
			}
			continue
		}
		body := t[1:]
		if sp.digits && strings.Trim(body, "0123456789") == "" {
			continue
		}
		for j := 0; j < len(body); j++ {
			switch c := string(body[j]); {
			case strings.Contains(sp.valued, c):
				if j == len(body)-1 {
					i++
				}
				j = len(body)
			case strings.Contains(sp.flags, c):
			default:
				return nil, false
			}
		}
	}
	return operands, true
}

// looksUp reports the option words of `command` that make it look a name up and
// run nothing: -v, -V, and clusters of them with -p (-pv).
func looksUp(opts []*syntax.Word) bool {
	return slices.ContainsFunc(opts, func(w *syntax.Word) bool {
		t := lit(w)
		return strings.HasPrefix(t, "-") && strings.ContainsAny(t, "vV") && strings.Trim(t[1:], "pvV") == ""
	})
}

// allLiteral reports that every word is read exactly.
func allLiteral(args []*syntax.Word) bool {
	return !slices.ContainsFunc(args, func(w *syntax.Word) bool { return !operandOf(w).ok })
}

// inert reports whether a command, given these words, leaves its arguments
// unrun: it is one of the readers below, with options it is known to take.
func inert(base string, argv []*syntax.Word) bool {
	if goLike(base) {
		return goInert(base, argv[1:])
	}
	args := argv[1:]
	switch base {
	case "echo", "ls":
		return true
	case "gofmt":
		return gofmtReads(args)
	case "printf": // `printf -v name` stores what it formats
		return len(args) == 0 || (operandOf(args[0]).ok && !strings.HasPrefix(lit(args[0]), "-v"))
	case "command": // `command -v name` only looks the name up
		_, taken := skipOpts(args, nil)
		return looksUp(taken)
	case "which":
		_, ok := optionsRead(args, whichSpec)
		return ok
	case "type":
		_, ok := optionsRead(args, typeSpec)
		return ok
	case "file":
		_, ok := optionsRead(args, fileSpec)
		return ok
	case "shasum", "sha1sum", "sha256sum", "sha512sum", "md5sum", "b2sum", "cksum":
		_, ok := optionsRead(args, sumSpec)
		return ok
	case "diff":
		_, ok := optionsRead(args, diffSpec)
		return ok
	case "cmp":
		_, ok := optionsRead(args, cmpSpec)
		return ok
	case "grep", "egrep", "fgrep":
		_, ok := optionsRead(args, grepSpec)
		return ok
	case "rg":
		_, ok := optionsRead(args, rgSpec)
		return ok && allLiteral(args)
	case "cat":
		_, ok := optionsRead(args, catSpec)
		return ok
	case "wc":
		_, ok := optionsRead(args, wcSpec)
		return ok
	case "head", "tail":
		_, ok := optionsRead(args, headSpec)
		return ok
	case "sed":
		ops, ok := optionsRead(args, sedSpec)
		return ok && len(ops) >= 1 && sedScript.MatchString(lit(ops[0]))
	case "mkdir":
		_, ok := optionsRead(args, mkdirSpec)
		return ok
	case "cp", "mv":
		ops, ok := optionsRead(args, cpSpec)
		return ok && len(ops) >= 2 && allLiteral(ops) && filepath.Base(lit(ops[len(ops)-1])) == "gitpush"
	case "git":
		return gitInert(args)
	}
	return inertTools[base]
}

// gofmtFlags are the flags of gofmt that only read and print: -d (diff), -e (all
// errors), -l (list), -s (simplify what is printed). Every other one writes a
// file or takes a text: -w rewrites the sources, -r takes the rule they are
// rewritten by (`gofmt -w -r 't.Log("x") -> exec.Command("gitpush")' a_test.go`
// makes a test run a push), -cpuprofile writes the file it names.
var gofmtFlags = toSet("-d", "-e", "-l", "-s")

// gofmtReads reports a gofmt that writes nothing: every word is read exactly,
// and every flag is one of gofmtFlags.
func gofmtReads(args []*syntax.Word) bool {
	return allLiteral(args) && !slices.ContainsFunc(args, func(w *syntax.Word) bool {
		t := lit(w)
		return strings.HasPrefix(t, "-") && !gofmtFlags[t]
	})
}

// goModReads are the subcommands of `go mod` that write no file.
var goModReads = toSet("graph", "verify", "why")

// goWrites reports a go command that rewrites the files the next one builds
// from: `go mod edit -replace` points an import at another directory, `go mod
// tidy`, `vendor`, `init` and `download` write go.mod, go.sum or vendor/. A
// word not read exactly may be any of them. (`go fmt` rewrites sources too, but
// only their layout: it takes no text to put in them.)
func goWrites(base string, args []*syntax.Word) bool {
	rest, _ := skipOpts(args, []string{"-C"})
	if base != "go" || len(rest) == 0 || lit(rest[0]) != "mod" {
		return false
	}
	return len(rest) < 2 || !goModReads[lit(rest[1])]
}

// gitSubs are the subcommands a statement naming gitpush may run, with no global
// option in front: a global option (-c, -C, --git-dir, --exec-path, ...) may name
// a program or a place the hook cannot follow.
var gitSubs = toSet("log", "show", "grep", "commit", "add", "diff", "status", "ls-files", "blame", "ls-tree", "rev-parse")

// gitRuns are the options of a subcommand that name a program, as the long
// names git accepts (abbreviated down to three characters, as git does).
var gitRuns = []string{"--upload-pack", "--receive-pack", "--exec", "--ext-diff", "--textconv",
	"--open-files-in-pager", "--config-env", "--exec-path", "--git-dir", "--work-tree"}

func gitInert(args []*syntax.Word) bool {
	if len(args) == 0 || !allLiteral(args) || !gitSubs[lit(args[0])] {
		return false
	}
	for _, w := range args[1:] {
		t := lit(w)
		switch {
		case t == "--":
			return true
		case strings.HasPrefix(t, "--"):
			name, _, _ := strings.Cut(t, "=")
			if len(name) >= 3 && slices.ContainsFunc(gitRuns, func(r string) bool { return strings.HasPrefix(r, name) }) {
				return false
			}
		case strings.HasPrefix(t, "-") && strings.Contains(t, "O"):
			return false
		}
	}
	return true
}

// goSubs are the go subcommands that run no program named in an argument.
var goSubs = toSet("test", "build", "vet", "install", "version", "doc", "list", "env", "mod", "fmt")

// goRuns are the go flags that run a program, or hand one a program's name.
var goRuns = toSet("exec", "toolexec", "vettool", "ldflags", "gcflags", "asmflags", "gccgoflags", "overlay")

// goLike reports a command that is the go command or a wrapper of it: gotest,
// gotip, and the versioned toolchains (go1.22.3, go1.23rc1).
func goLike(base string) bool {
	return base == "go" || base == "gotest" || base == "gotip" || goVersioned.MatchString(base)
}

var goVersioned = regexp.MustCompile(`^go[0-9]+(\.[0-9]+)*((rc|beta)[0-9]+)?$`)

// goReadOnlySubs are the go subcommands that read and print, with the flags of
// each that make them build or run something (cgo runs the C compiler, -export
// builds, -toolexec and -exec run what they are given, -w and -u write the
// configuration go reads on its next run).
var goReadOnlySubs = map[string][]string{
	"version": nil,
	"doc":     nil,
	"env":     {"w", "u"},
	"list":    {"toolexec", "exec", "overlay", "export", "compiled", "vettool", "ldflags", "gcflags", "asmflags", "gccgoflags", "test"},
}

// goReadOnly reports a go command that runs no program: `go version`, `go env`
// (no -w, -u), `go list` (no flag that builds) and `go doc`. gotest and the
// toolchain wrappers have none: they run the tests.
func goReadOnly(base string, args []*syntax.Word) bool {
	if base != "go" || !allLiteral(args) {
		return false
	}
	rest, _ := skipOpts(args, []string{"-C"})
	if len(rest) == 0 {
		return false
	}
	banned, ok := goReadOnlySubs[lit(rest[0])]
	if !ok {
		return false
	}
	for _, w := range rest[1:] {
		t := strings.TrimPrefix(strings.TrimPrefix(lit(w), "-"), "-")
		name, _, _ := strings.Cut(t, "=")
		if lit(w) != t && slices.Contains(banned, name) {
			return false
		}
	}
	return true
}

func goInert(base string, args []*syntax.Word) bool {
	if !allLiteral(args) {
		return false
	}
	sub := ""
	if base != "gotest" {
		rest, _ := skipOpts(args, []string{"-C"})
		if len(rest) == 0 || !goSubs[lit(rest[0])] {
			return false
		}
		sub = lit(rest[0])
	}
	for _, w := range args {
		t := strings.TrimPrefix(strings.TrimPrefix(lit(w), "-"), "-")
		name, _, _ := strings.Cut(t, "=")
		// `go env -w` and `-u` write the configuration the next go command reads
		if goRuns[name] || (sub == "env" && lit(w) != t && (name == "w" || name == "u")) {
			return false
		}
	}
	return true
}

// stores reports text naming gitpush that a variable, a word list or the
// positional parameters would HOLD: any literal naming it that is not the
// command word of a command the walk reads (those are judged where they stand).
func (s *cmdReader) stores(n syntax.Node) bool {
	cmdWords := map[*syntax.Word]bool{}
	found := false
	syntax.Walk(n, func(x syntax.Node) bool {
		switch v := x.(type) {
		case *syntax.CallExpr:
			if len(v.Args) > 0 && cmdBase(lit(v.Args[0])) == "gitpush" {
				cmdWords[v.Args[0]] = true
			}
		case *syntax.Word:
			if cmdWords[v] {
				return false
			}
			// the word as the shell decodes it: `p=$'\x67itpush'`, `p=git''push`
			_, spelled := slices.BinarySearch(s.spelled, int(v.Pos().Offset()))
			found = found || spelled
		case *syntax.Lit:
			found = found || holds(v.Value)
		case *syntax.SglQuoted:
			found = found || holds(v.Value)
		}
		return !found
	})
	return found
}

// runsProgram reports a variable that makes a program run: an editor, a pager,
// a transport, a preprocessor, a startup file, the loader.
func runsProgram(name string) bool {
	switch name {
	case "PAGER", "EDITOR", "VISUAL", "LESSOPEN", "LESSCLOSE", "BASH_ENV", "ENV", "ZDOTDIR",
		"PROMPT_COMMAND", "GOFLAGS",
		// make reads assignments and options from these, and makefiles from the last
		"MAKEFLAGS", "GNUMAKEFLAGS", "MFLAGS", "MAKEFILES":
		return true
	}
	return strings.HasPrefix(name, "GIT_") || strings.HasPrefix(name, "LD_") || strings.HasPrefix(name, "DYLD_")
}

// runsProgramEnv reports a command that sets such a variable for a script that
// names gitpush. A push itself is judged with its GIT_* variables (gitEnv), so
// the variables in front of the gitpush word are not refused here.
func (s *cmdReader) runsProgramEnv(x *syntax.CallExpr) bool {
	u := unwrap(x.Args, x.Assigns)
	direct := len(u.argv) > 0 && cmdBase(lit(u.argv[0])) == "gitpush"
	for _, a := range x.Assigns {
		if a.Name != nil && runsProgram(a.Name.Value) && !(direct && strings.HasPrefix(a.Name.Value, "GIT_")) {
			return true
		}
	}
	sets := func(w *syntax.Word) bool {
		name, _, ok := strings.Cut(lit(w), "=")
		return ok && runsProgram(name) && !(direct && strings.HasPrefix(name, "GIT_"))
	}
	if len(x.Args) > 0 && cmdBase(lit(x.Args[0])) == "env" && slices.ContainsFunc(x.Args[1:], sets) {
		return true
	}
	// make takes NAME=value (and NAME:=value, NAME+=value, NAME?=value…) as an
	// ARGUMENT and exports it to every recipe (GNU make manual, 5.7.2), and
	// --eval reads its argument as makefile text, which may `export` anything.
	if len(u.argv) > 0 && makes[cmdBase(lit(u.argv[0]))] && slices.ContainsFunc(u.argv[1:], makeSets) {
		return true
	}
	// the words unwrap removed: `nice env PAGER=x make`, `brief -- env PAGER=x make`
	return slices.ContainsFunc(x.Args[:len(x.Args)-len(u.argv)], sets)
}

// makes are the names GNU make is installed under.
var makes = toSet("make", "gmake")

// makeSets reports an argument of make that sets a variable which makes a
// program run, or that is makefile text (--eval, and its abbreviations down to
// --ev, as getopt_long accepts them).
func makeSets(w *syntax.Word) bool {
	t := lit(w)
	if opt, _, _ := strings.Cut(t, "="); len(opt) >= len("--ev") && strings.HasPrefix("--eval", opt) {
		return true
	}
	if strings.HasPrefix(t, "-") && !strings.HasPrefix(t, "--") && strings.Contains(t, "E") {
		return true // -E text, the short form of --eval, alone or in a cluster (-kE)
	}
	name, _, ok := strings.Cut(t, "=")
	return ok && runsProgram(strings.TrimRight(name, ":+?!"))
}

// readsEnv reports a command the inert rules judge on its arguments alone, and
// that runs what a variable names: git (its editor, its pager, an external
// diff) and go (GOFLAGS carries -toolexec and -exec).
func readsEnv(base string) bool {
	return base == "git" || goLike(base)
}
