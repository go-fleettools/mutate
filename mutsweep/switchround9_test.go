package main

import (
	"strings"
	"testing"
)

// N1 (#91 review): a default whose zero is not recognised must never get a mutant equal
// to its own source. Each of these returns a zero the spelling or the missing imports
// hide, and every clause of the switch is asserted by an honest test.
func TestADefaultWhoseZeroCannotBeReadIsNotJudgedNotGivenAMutantEqualToItself(t *testing.T) {
	for _, tt := range []struct {
		name, src string
		siblings  map[string]string
	}{
		{"a constant of another package",
			"package g\n\nimport \"go/token\"\n\nfunc F(n int) token.Token {\n\tswitch {\n\tcase n > 0:\n\t\treturn token.ADD\n\tdefault:\n\t\treturn token.ILLEGAL\n\t}\n}\n", nil},
		{"a conversion of a constant to a type of another package",
			"package g\n\nimport \"time\"\n\nfunc F(n int) time.Duration {\n\tswitch {\n\tcase n > 0:\n\t\treturn time.Second\n\tdefault:\n\t\treturn time.Duration(0)\n\t}\n}\n", nil},
		{"an empty literal of a type of another package",
			"package g\n\nimport \"time\"\n\nfunc F(n int) time.Time {\n\tswitch {\n\tcase n > 0:\n\t\treturn time.Now()\n\tdefault:\n\t\treturn time.Time{}\n\t}\n}\n", nil},
		{"a variable declared with no value",
			"package g\n\nimport \"time\"\n\nfunc F(n int) time.Time {\n\tswitch {\n\tcase n > 0:\n\t\treturn time.Now()\n\tdefault:\n\t\tvar zero time.Time\n\t\treturn zero\n\t}\n}\n", nil},
		{"a constant two files declare under constraints that exclude each other",
			"package g\n\nfunc F(n int) Kind {\n\tswitch {\n\tcase n > 0:\n\t\treturn Small\n\tdefault:\n\t\treturn Unknown\n\t}\n}\n",
			map[string]string{
				"k.go":   "package g\n\ntype Kind int\n\nconst Small Kind = 5\n",
				"k_a.go": "//go:build plan9 && windows\n\npackage g\n\nconst Unknown Kind = 1\n",
				"k_b.go": "//go:build !(plan9 && windows)\n\npackage g\n\nconst Unknown Kind = 0\n",
			}},
		{"a constant of a file named for a platform",
			"package g\n\nfunc F(n int) Kind {\n\tswitch {\n\tcase n > 0:\n\t\treturn Small\n\tdefault:\n\t\treturn Unknown\n\t}\n}\n",
			map[string]string{
				"k.go":             "package g\n\ntype Kind int\n\nconst Small Kind = 5\n",
				"k_plan9.go":       "package g\n\nconst Unknown Kind = 1\n",
				"k_linux_arm64.go": "package g\n\nconst Unknown Kind = 0\n",
			}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := defaultOf(t, tt.src, tt.siblings)
			if !g.mustJudge || g.altTo != "" || g.remedy == "" {
				t.Fatalf("want a default that is NOT JUDGED with a remedy and no mutant, got mustJudge %v, mutation %q, remedy %q",
					g.mustJudge, g.altTo, g.remedy)
			}
		})
	}
}

// A zero in parentheses is read as the zero it is, and gets a mutant that differs.
func TestAParenthesisedZeroIsReadAsAZero(t *testing.T) {
	g := defaultOf(t, "package g\n\ntype P struct{ n int }\n\nfunc F(n int) P {\n\tswitch {\n\tcase n > 0:\n\t\treturn P{n: n}\n\tdefault:\n\t\treturn (P{})\n\t}\n}\n", nil)
	if !g.mustJudge {
		t.Fatalf("a default that returns a zero must be judged, got %+v", g)
	}
	if g.altTo == "" && g.remedy == "" {
		t.Fatalf("a zero default has a mutant or a remedy, got neither")
	}
	if g.altTo != "" && strings.Contains(g.altTo, "(P{})") {
		t.Fatalf("the mutant holds the zero the source holds: %q", g.altTo)
	}
}

// The controls: a default that returns what is plainly not a zero keeps its fallback.
func TestADefaultThatIsPlainlyNotAZeroKeepsItsMutant(t *testing.T) {
	for _, tt := range []struct{ name, src string }{
		{"a parameter", "package g\n\nfunc F(n int) int {\n\tswitch {\n\tcase n > 0:\n\t\treturn 1\n\tdefault:\n\t\treturn n\n\t}\n}\n"},
		{"an error of another package", "package g\n\nimport \"io\"\n\nfunc F(n int) (int, error) {\n\tswitch {\n\tcase n > 0:\n\t\treturn 1, nil\n\tdefault:\n\t\treturn 0, io.EOF\n\t}\n}\n"},
		{"a non-zero constant", "package g\n\nfunc F(n int) int {\n\tswitch {\n\tcase n > 0:\n\t\treturn 1\n\tdefault:\n\t\treturn 7\n\t}\n}\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := defaultOf(t, tt.src, nil)
			if g.mustJudge || g.remedy != "" {
				t.Fatalf("a default that is not a zero is a mutant, got mustJudge %v remedy %q", g.mustJudge, g.remedy)
			}
		})
	}
}

// N1, end to end: the default is asserted, and was reported SURVIVED with no remedy:
// the mutant was the source. It is NOT JUDGED, and says what to do.
func TestADefaultTheCheckerCannotReadIsNotJudgedEndToEnd(t *testing.T) {
	mutateBin := buildMutate(t)
	r := sweepClause(t, mutateBin, "package x\n\nimport \"time\"\n\nfunc F(n int) time.Duration {\n\tswitch {\n\tcase n > 0:\n\t\treturn time.Second\n\tdefault:\n\t\treturn time.Duration(0)\n\t}\n}\n",
		"package x\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) {\n\tif F(1) == 0 || F(0) != 0 {\n\t\tt.Fatal(\"wrong\")\n\t}\n}\n")
	if r.verdict != noVerdict || !strings.Contains(r.note, "return a constant or a literal") {
		t.Fatalf("verdict %q (%s), want %q with a remedy", r.verdict, r.note, noVerdict)
	}
}
