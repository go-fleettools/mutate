package main

import (
	"strings"
	"testing"
)

// The cover-profile reader, the `go test -list` reader and the command-line
// reader of covselect.go are parsers of text this tool does not write, and #61
// brought them in with fixtures only. These targets hold what must be true of
// EVERY input; the seeds are the committed corpus.

func FuzzParseProfile(f *testing.F) {
	for _, s := range []string{
		"",
		"mode: set\n",
		"mode: set\nx/x.go:3.1,5.2 1 1\nx/x.go:6.1,8.2 1 0\n",
		"mode: atomic\nx/x.go:3.1,5.2 1 4294967295\n",
		// Past int64, past int32 (a 32-bit build), and negative.
		"mode: count\nx/x.go:3.1,5.2 1 99999999999999999999999\n",
		"mode: count\nx/x.go:2147483648.1,2147483649.2 1 2147483648\n",
		"mode: set\nx/x.go:-3.1,-1.2 1 -1\n",
		// A drive letter, a name with a colon, no name, no block.
		"mode: set\nC:\\x\\x.go:3.1,5.2 1 1\n",
		"mode: set\na:b:c.go:3.1,5.2 1 1\n",
		"mode: set\n:3.1,5.2 1 1\n",
		"mode: set\nx/x.go:\n",
		"mode: set\nx/x.go\n",
		"mode: set\r\nx/x.go:3.1,5.2 1 1\r\n",
		"mode: set\nx/x.go:3.1,5.2 1 1 trailing\n",
		"garbage",
		"mode: set\n" + strings.Repeat("x/x.go:3.1,5.2 1 1\n", 2000),
	} {
		f.Add([]byte(s), 4)
	}
	f.Fuzz(func(t *testing.T, b []byte, line int) {
		blocks, err := parseProfile(b)
		if err != nil {
			if blocks != nil {
				t.Fatalf("an error came with blocks: %v", err)
			}
			return
		}
		if !strings.HasPrefix(string(b), "mode: ") {
			t.Fatalf("a profile with no mode line was read")
		}
		// Never more blocks than lines: nothing is invented from one line.
		total := 0
		for name, bs := range blocks {
			if name == "" {
				t.Fatalf("a block under no file name")
			}
			total += len(bs)
			// covers answers true only by a block that says so itself.
			if blockCovers(bs, line) {
				held := false
				for _, k := range bs {
					held = held || (k.count > 0 && k.start <= line && line <= k.end)
				}
				if !held {
					t.Fatalf("line %d is covered by no block of %v", line, bs)
				}
			}
		}
		if lines := strings.Count(string(b), "\n"); total > lines {
			t.Fatalf("%d blocks from %d lines", total, lines)
		}
	})
}

func FuzzListedTests(f *testing.F) {
	for _, s := range []string{
		"",
		"TestB\nTestA\nTestA\nExampleX\nFuzzY\nBenchmarkZ\nok  \tx\t0.01s\n",
		"Test with space\nhelper\n\n",
		"TestA\r\nTestB\r\n",
		"Test\n",
		strings.Repeat("TestA\n", 3000),
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, out []byte) {
		names := listedTests(out)
		seen := map[string]bool{}
		for i, n := range names {
			if n == "" || strings.ContainsAny(n, " \t\n") {
				t.Fatalf("name %q", n)
			}
			if !strings.HasPrefix(n, "Test") && !strings.HasPrefix(n, "Example") && !strings.HasPrefix(n, "Fuzz") {
				t.Fatalf("%q is not a test, an example or a fuzz target", n)
			}
			if seen[n] {
				t.Fatalf("%q twice", n)
			}
			seen[n] = true
			if i > 0 && names[i-1] > n {
				t.Fatalf("not sorted: %q before %q", names[i-1], n)
			}
		}
	})
}

func FuzzParseGoTest(f *testing.F) {
	for _, s := range []string{
		"go test",
		"go test ./...",
		"go test -race -count=1 -timeout 30s ./a ./b",
		"go test -run X ./...",
		"go test -timeout",
		"go test -coverprofile=c.out .",
		"go test -args -run X",
		"/usr/local/go/bin/go.exe test --json=true -",
		"make test",
		"go",
		"",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, line string) {
		cmd := strings.Fields(line)
		g, why := parseGoTest(cmd)
		if why != "" {
			return
		}
		if len(g.pkgs) == 0 {
			t.Fatalf("no package for %q", cmd)
		}
		// Nothing is dropped or invented: flags and packages are the command's own
		// words, in order within each kind.
		if n := len(g.flags) + len(g.pkgs); n != len(cmd)-2 && !(len(cmd)-2 == n-1 && g.pkgs[0] == ".") {
			t.Fatalf("%q read as flags %q packages %q", cmd, g.flags, g.pkgs)
		}
		// The mutant's command is the flags, then the selection, then the packages.
		argv := g.selected([]string{"TestA"})
		at := len(argv) - len(g.pkgs)
		if at < 4 || argv[at-3] != "-failfast" || argv[at-2] != "-run" || argv[at-1] != "^(TestA)$" {
			t.Fatalf("selection misplaced in %q", argv)
		}
		for i, p := range g.pkgs {
			if argv[at+i] != p {
				t.Fatalf("packages moved in %q", argv)
			}
		}
	})
}
