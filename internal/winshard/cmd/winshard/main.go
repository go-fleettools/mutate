// Command winshard runs one shard of this module's tests (see package winshard).
//
//	winshard matrix                       workflow matrix + shard count, for $GITHUB_OUTPUT
//	winshard run -shard N [-shards M] [-pkgs ./...] [-digest-file F] -- <go test flags>
//	winshard agree [-shards M] <dir>      every shard sent the same plan digest, or exit 1
//	winshard costs <go test -v log>...    a costs file, on stdout
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/go-fleettools/mutate/internal/winshard"
)

var (
	osExit    = os.Exit
	loadCosts = winshard.EmbeddedCosts // replaceable, so a test can make it fail
)

func main() { osExit(run(os.Args[1:], os.Stdout, os.Stderr, goRunner)) }

func goRunner(args []string, w io.Writer) error {
	cmd := exec.Command("go", args...)
	cmd.Stdout = w
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func run(args []string, out, errw io.Writer, runner winshard.Runner) int {
	if len(args) == 0 {
		fmt.Fprintln(errw, "usage: winshard matrix | run -shard N -- <go test flags> | costs <log>")
		return 2
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.SetOutput(errw)
	shards := fs.Int("shards", winshard.Shards, "number of shards")
	switch args[0] {
	case "matrix":
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		m, err := winshard.Matrix(*shards)
		if err != nil {
			fmt.Fprintln(errw, "winshard:", err)
			return 2
		}
		fmt.Fprint(out, m)
		return 0
	case "costs":
		if len(args) < 2 {
			fmt.Fprintln(errw, "usage: winshard costs <go test -v log>...")
			return 2
		}
		var log []byte
		for _, p := range args[1:] {
			b, err := os.ReadFile(p)
			if err != nil {
				fmt.Fprintln(errw, "winshard:", err)
				return 1
			}
			log = append(log, b...)
			log = append(log, '\n')
		}
		s, err := winshard.ParseLog(log)
		if err != nil {
			fmt.Fprintln(errw, "winshard:", err)
			return 1
		}
		fmt.Fprint(out, s)
		return 0
	case "run":
		shard := fs.Int("shard", 0, "this shard, 1-based (required)")
		pkgs := fs.String("pkgs", "./...", "packages, space separated")
		digestFile := fs.String("digest-file", "", "write the plan digest here, for `winshard agree`")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		if *shard == 0 {
			fmt.Fprintln(errw, "winshard: -shard is required (no default: a default would silently run one shard only)")
			return 2
		}
		costs, err := loadCosts()
		if err != nil {
			fmt.Fprintln(errw, "winshard:", err)
			return 1
		}
		digest, err := winshard.Run(runner, strings.Fields(*pkgs), *shard, *shards, fs.Args(), costs, out)
		code := 0
		if err != nil {
			fmt.Fprintln(errw, "winshard:", err)
			code = 1
		}
		if *digestFile != "" && digest != "" {
			if werr := os.WriteFile(*digestFile, []byte(winshard.DigestFile(*shard, *shards, digest)), 0o644); werr != nil {
				fmt.Fprintln(errw, "winshard:", werr)
				code = 1
			}
		}
		return code
	case "agree":
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		if fs.NArg() != 1 {
			fmt.Fprintln(errw, "usage: winshard agree [-shards M] <dir of digest-*.txt>")
			return 2
		}
		names, err := filepath.Glob(filepath.Join(fs.Arg(0), "digest-*.txt"))
		if err != nil {
			fmt.Fprintln(errw, "winshard:", err)
			return 1
		}
		files := map[string]string{}
		for _, p := range names {
			b, err := os.ReadFile(p)
			if err != nil {
				fmt.Fprintln(errw, "winshard:", err)
				return 1
			}
			files[filepath.Base(p)] = string(b)
		}
		if err := winshard.Agree(files, *shards); err != nil {
			fmt.Fprintln(errw, "winshard:", err)
			return 1
		}
		fmt.Fprintf(out, "winshard: %d shards agree on one plan\n", *shards)
		return 0
	}
	fmt.Fprintf(errw, "winshard: unknown command %q\n", args[0])
	return 2
}
