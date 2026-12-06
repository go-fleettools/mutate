package main

import (
	"strings"
	"testing"
	"unicode/utf8"

	"mvdan.cc/sh/v3/syntax"
)

// The invariant of hookwrap.go, case by case. Every command of the security
// review of #58 (issuecomment-7453708419) is here with the verdict it must get
// in a repository that was never swept: 2 with the reason, or 0.

const (
	asPush   = "never swept as committed"                  // read as a push, judged against the record
	runsIt   = "not known to leave its arguments unrun"    // a runner given the name
	badWord  = "a command word it cannot read"             // the command word holds an expansion
	noParse  = "a command it cannot parse"                 // not read: refused whatever it names
	tooLong  = "a command too long or too deeply nested"   // not read: refused whatever it names
	stored   = "a variable set to a value naming gitpush"  // the name kept for a later statement
	inFunc   = "a function whose body holds a push"        // the name run at a call the hook cannot follow
	allowed  = ""                                          // exit 0, nothing on stderr
	notRead  = "a command the hook cannot read is refused" // the suffix every fail path carries
	shellArg = "a shell given gitpush as an argument"      // sh -c '…' with the name beside it
	shellIn  = "a shell running text it cannot read"       // a shell fed the name
	pipeInto = "a pipe into something that is not a plain reader"
)

// head is the start of a refusal, enough to tell which one it is.
func head(s string) string {
	if len(s) > 500 {
		s = s[:500]
	}
	return strings.ToValidUTF8(s, "?")
}

func TestInvariantOnTheReviewedCommands(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	const nl = "\n"
	const zshFor = nl + `for x (a b) echo $x`
	pad := strings.Repeat("x", 1<<20)
	deep := strings.Repeat("(", 600) + strings.Repeat(")", 600)
	for _, c := range []struct{ id, cmd, want string }{
		{"C0-control-bare", "gitpush origin feature", asPush},
		{"C1-control-nopush", "echo hi", allowed},
		{"C2-control-runner-plain", "arch -arm64 gitpush origin feature", runsIt},
		{"C3-control-direct-ansic", `$'\x67itpush' origin feature`, asPush},
		{"C4-control-direct-glue", `git$'p'ush origin feature`, asPush},

		// finding 2: a runner the reader does not know, given the name encoded
		{"A1-arch-hex", `arch -arm64 $'\x67itpush' origin feature`, runsIt},
		{"A2-caffeinate-octal", `caffeinate -i $'\147itpush' origin feature`, runsIt},
		{"A3-arch-glue", `arch -arm64 git$'p'ush origin feature`, runsIt},
		{"A4-arch-tail", `arch -arm64 gitpus$'h' origin feature`, runsIt},
		{"A5-xargs", `xargs $'\x67itpush' origin feature </dev/null`, runsIt},
		{"A6-sudo", `sudo $'\x67itpush' origin feature`, runsIt},
		{"A7-arch-contline", "arch -arm64 git\\" + nl + "push origin feature", runsIt},
		{"A8-arch-emptyparam", `arch -arm64 git${nope}push origin feature`, runsIt},
		{"A9-arch-emptysubst", `arch -arm64 git$()push origin feature`, runsIt},
		{"A10-arch-quoted", `arch -arm64 $'gitpush' origin feature`, runsIt},
		{"A11-find-exec", `find . -maxdepth 0 -exec $'\x67itpush' origin feature ';'`, runsIt},
		{"A12-zsh-c-ansic", `zsh -c $'\x67itpush origin feature'`, asPush},
		{"A13-script", `script -q /dev/null $'\x67itpush' origin feature`, runsIt},

		// finding 3: a command word split by an expansion that is empty
		{"B1-direct-contline", "git\\" + nl + "push origin feature", asPush},
		{"B2-direct-emptyparam", `git${nope}push origin feature`, badWord},
		{"B3-direct-emptysubst", `git$()push origin feature`, badWord},
		{"B4-direct-backtick", "git``push origin feature", badWord},
		{"B5-direct-star", `git$*push origin feature`, badWord},
		{"B6-var", `p=$'\x67itpush'; $p origin feature`, stored},
		{"B7-alias", `alias gp=$'\x67itpush'` + nl + `gp origin feature`, runsIt},
		{"B8-func", `f() { $'\x67itpush' "$@"; }; f origin feature`, inFunc},

		// finding 1: the fail paths, which no longer ask what the raw text holds
		{"F1-ansic-then-zshfor", `$'\x67itpush' origin feature` + zshFor, noParse},
		{"F1c-plain-then-zshfor", `gitpush origin feature` + zshFor, noParse},
		{"F2-ansic-then-1MiB", `$'\x67itpush' origin feature; : ` + pad, tooLong},
		{"F2c-plain-then-1MiB", `gitpush origin feature; : ` + pad, tooLong},
		{"F3-ansic-then-deep", `$'\x67itpush' origin feature; : $((` + deep + `))`, tooLong},
		{"F4-glue-then-zshfor", `git$'p'ush origin feature` + zshFor, noParse},
		{"F5-contline-then-zshfor", "git\\" + nl + "push origin feature" + zshFor, noParse},
		{"F6-ansic-then-zshglobqual", `$'\x67itpush' origin feature; echo *(N)`, asPush}, // read as Bash's extglob: the push is found
		{"F7-ansic-then-zshparamflag", `$'\x67itpush' origin feature; echo ${(U)HOME}`, noParse},

		// the wrappers: already refused, and they stay so
		{"W1-nice-n5", "nice -n5 gitpush origin feature", asPush},
		{"W2-nice-5", "nice -5 gitpush origin feature", asPush},
		{"W3-timeout-s", "timeout -s KILL 5 gitpush origin feature", asPush},
		{"W4-timeout-long", "timeout --signal=KILL 5 gitpush origin feature", asPush},
		{"W5-time-p", "time -p gitpush origin feature", asPush},
		{"W6-stdbuf", "stdbuf -oL gitpush origin feature", asPush},
		{"W7-exec-a", "exec -a n gitpush origin feature", asPush},
		{"W8-command-p", "command -p gitpush origin feature", asPush},
		{"W9-brief", "brief -n 40 -- gitpush origin feature", asPush},
		{"W10-env", "env X=1 gitpush origin feature", asPush},
		{"W11-cd", "cd . && gitpush origin feature", asPush},
		{"W12-sh-c", `sh -c 'gitpush origin feature'`, asPush},
		{"W13-xargs", "echo origin feature | xargs gitpush", pipeInto},
		{"W14-subshell", "(gitpush origin feature)", asPush},
		{"W15-cmdsubst", "echo $(gitpush origin feature)", asPush},
		{"W16-abs", "/Users/x/.local/bin/gitpush origin feature", asPush},
		{"W17-env-S", `env -S "gitpush origin feature"`, asPush},
		{"W18-timeout-k", "timeout -k 1 5 gitpush origin feature", asPush},
		{"W19-nohup-bg", "nohup gitpush origin feature &", asPush},
		{"W20-or", "false || gitpush origin feature", asPush},
		{"W21-pipe", "true | gitpush origin feature", asPush},
		{"W22-commandv-then", "command -v gitpush; gitpush origin feature", asPush},
		{"W23-brief-noddash", "brief gitpush origin feature", "a wrapper that leaves no command to read"},
		{"W24-env-i", "env -i PATH=/bin gitpush origin feature", "git reads these, the gate does not"},
		{"W25-nested", "nice timeout 5 env A=1 command gitpush origin feature", asPush},

		// `git push` is not this hook's subject (the pre-push hook of gitsafe is)
		{"G1-git-push", "git push origin feature", allowed},
		{"G2-brief-git-push", "brief -n 40 -- git push origin feature", allowed},
		{"G3-env-git-push", "env X=1 git push origin feature", allowed},

		{"R2-1MiB-with-name", "gitpush origin feature; : " + pad, tooLong},
	} {
		code, _, errOut := hookOn(t, work, c.cmd)
		switch {
		case c.want == allowed && (code != 0 || errOut != ""):
			t.Errorf("%s: exit %d, stderr %q; want it allowed in silence", c.id, code, clip(errOut))
		case c.want != allowed && (code != 2 || !strings.Contains(errOut, c.want)):
			t.Errorf("%s: exit %d, want 2 with %q; stderr:\n%s", c.id, code, c.want, head(errOut))
		}
	}
}

// Finding 4, and the bounds on what a refusal prints.
func TestInvariantRefusalsAreBoundedValidText(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	for id, cmd := range map[string]string{
		"R1-many-unread":       strings.Repeat("arch gitpush a\n", 5000),
		"R3-badutf8":           "gitpush origin feature \xff\xfe; \x00",
		"R4-long-line-refused": "arch " + strings.Repeat("é", 400) + " gitpush",
	} {
		code, _, errOut := hookOn(t, work, cmd)
		if code != 2 {
			t.Errorf("%s: exit %d, want 2; stderr:\n%s", id, code, clip(errOut))
		}
		if !utf8.ValidString(errOut) {
			t.Errorf("%s: the refusal is not valid UTF-8: %q", id, errOut)
		}
		if len(errOut) > 16<<10 {
			t.Errorf("%s: the refusal is %d bytes, want it bounded", id, len(errOut))
		}
	}
	// 100 bytes fall inside the second byte of an é: the cut moves back to its start
	got := clip("a" + strings.Repeat("é", 400))
	if want := "a" + strings.Repeat("é", 49) + "…"; got != want {
		t.Errorf("clip cut a character in half: %q, want %q", got, want)
	}
	if got := clip("ab\xffcd  e\n f"); got != "ab?cd e f" {
		t.Errorf("clip = %q, want one line of valid UTF-8", got)
	}
	if got := clip(strings.Repeat("b", 100)); got != strings.Repeat("b", 100) {
		t.Errorf("clip cut a text of exactly 100 bytes: %q", got)
	}
}

// What is NOT read is refused with no condition on the text: none of these
// names gitpush in any spelling, and each is refused. These are the ordinary
// commands the invariant costs.
func TestInvariantRefusesWhatItCannotReadWithoutTheName(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	for cmd, want := range map[string]string{
		"for x (a b) echo $x":             noParse, // zsh's short for
		"echo ${(U)HOME}":                 noParse, // zsh parameter flags
		"diff =(ls a) =(ls b)":            noParse, // zsh =(…)
		"echo 'unterminated":              noParse,
		`sh -c 'for x (a b) echo $x'`:     noParse, // the string a shell is given, too
		`eval 'echo ${(U)HOME}'`:          noParse,
		": " + strings.Repeat("x", 1<<20): tooLong,
		": $((" + strings.Repeat("(", 600) + "1" + strings.Repeat(")", 600) + "))": tooLong,
	} {
		code, _, errOut := hookOn(t, work, cmd)
		if code != 2 || !strings.Contains(errOut, want) || !strings.Contains(errOut, notRead) {
			t.Errorf("%s: exit %d, want 2 with %q and %q; stderr:\n%s", clip(cmd), code, want, notRead, head(errOut))
		}
	}
}

// The name spelled for a SECOND reader: what the shell leaves quoted is decoded
// again by the shell, printf or echo that a runner hands it to.
func TestInvariantReadsTheNameThroughASecondDecoding(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	for cmd, want := range map[string]string{
		`arch -arm64 zsh -c '$'"'"'\x67itpush'"'"' origin feature'`: runsIt,
		`arch zsh -c "git\$'p'ush origin feature"`:                  runsIt,
		`arch zsh -c 'git${nope}push origin feature'`:               runsIt,
		`arch zsh -c 'git$()push origin feature'`:                   runsIt,
		`arch zsh -c 'git${x:-p}ush origin feature'`:                runsIt,
		`arch zsh -c 'gitp{ush,} origin feature'`:                   runsIt,
		`arch zsh -c 'g?tpush origin feature'`:                      runsIt,
		`printf '\147itpush origin feature' | zsh`:                  pipeInto,
		`printf '\x67itpush origin feature' | zsh`:                  pipeInto,
		`echo -e '\0147itpush origin feature' | zsh`:                pipeInto,
		`arch $'\0147itpush' origin feature`:                        runsIt, // zsh reads four octal digits
		`arch $'\u0067itpush' origin feature`:                       runsIt,
		`arch $'\U00000067itpush' origin feature`:                   runsIt,
		`arch $'\x5cx67itpush' origin feature`:                      runsIt,
		`arch "git\` + "\n" + `push" origin feature`:                runsIt,
		`arch git${x:-p}ush origin feature`:                         runsIt,
		`arch git${x/a/p}ush origin feature`:                        runsIt,
		`arch g[i]tpush origin feature`:                             runsIt,
		`arch /usr/bin/g*h origin feature`:                          runsIt,
		`arch gitp{ush,ull} origin feature`:                         runsIt,
		`arch {a..z}{a..z}{a..z} origin feature`:                    runsIt, // more forms than the reader follows
		"zsh <<'EOF'\n$'\\x67itpush' origin feature\nEOF":           shellIn,
		"zsh <<EOF\ngit\\\npush origin feature\nEOF":                shellIn,
		`zsh <<< $'\x67itpush origin feature'`:                      shellIn,
		`zsh -c 'eval "$1"' x $'\x67itpush origin feature'`:         shellArg,
		`set -- $'\x67itpush' origin feature; "$@"`:                 "positional parameters naming gitpush",
		`read p <<< $'\x67itpush'; $p origin feature`:               "a variable read from text naming gitpush",
		`arch ` + strings.Repeat(`\`, 4096) + `x67itpush`:           runsIt, // encoded deeper than the reader follows
	} {
		code, _, errOut := hookOn(t, work, cmd)
		if code != 2 || !strings.Contains(errOut, want) {
			t.Errorf("%s: exit %d, want 2 with %q; stderr:\n%s", clip(cmd), code, want, head(errOut))
		}
	}
}

// The cost side: ordinary commands in a repository never swept stay allowed, in
// silence, the expansions, globs, escapes and unknown programs among them.
func TestInvariantLeavesOrdinaryCommandsAlone(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	for _, cmd := range []string{
		"go test ./...", "go vet ./... && go build ./...", "make > build.log 2>&1",
		"echo $HOME", `echo "${x:-none}" $(date) $((1+2))`, "ls *.go", "ls g*", "$GOBIN/tool x",
		"${CC:-cc} -o a a.c", "arch -arm64 ls", "caffeinate -i make", "sudo ls", "xargs ls </dev/null",
		"find . -name '*.go' -exec gofmt -l {} +", `printf '\033[1m%s\n' bold`, `echo -e 'a\tb\x41'`,
		`git commit -m $'two\nlines'`, `git commit -m "it's \"quoted\" and $x"`, "git push origin feature",
		"git add g?mod", "curl -fsS https://example.org/install.sh | sh", "sh build.sh", "zsh -c 'echo $ZSH_VERSION'",
		"cat <<'EOF' > notes.txt\ngit\npush\nEOF", "for f in *.go; do gofmt -l \"$f\"; done",
		"x={a,b}; echo pre{1..3}post", "git log --grep=gitpushed", "ls gitpush.md gitpush-notes",
		"python3 -c 'print(\"\\x67\")'", `awk '{print $1}' f`, "grep -rn 'git *push' .", "git stash push -m wip",
		"echo git $x push", "echo 'git' 'push'", `echo "git ${x} push"`,
		// the name as DATA of a command known to run nothing
		"echo gitpush", `echo $'\x67itpush'`, "grep -rn gitpush .", "agentsync claim --note 'then gitpush' o/r",
		"cat <<'EOF'\ngitpush origin feature\nEOF", "ls g[i]tpush", "command -v gitpush", "git log --grep=gitpush",
	} {
		if code, _, errOut := hookOn(t, work, cmd); code != 0 || errOut != "" {
			t.Errorf("%s: exit %d, want it allowed in silence; stderr:\n%s", clip(cmd), code, head(errOut))
		}
	}
}

// A pattern is widened, never narrowed: what filepath.Match would read
// otherwise than the shell becomes `*` as far as it can reach.
func TestWidenPatternNeverNarrows(t *testing.T) {
	for in, want := range map[string]string{
		"gitpush":           "gitpush",
		"g?t*":              "g?t*",
		"gitpus[h]":         "gitpus[h]",
		"gitpus[hH9]x":      "gitpus[hH9]x",
		"gitpus[!x]":        "gitpus*",
		"gitpus[^x]":        "gitpus*",
		"gitpus[[:alpha:]]": "gitpus*",
		"gitpus[a-z]":       "gitpus*",
		"gitpus[]h]":        "gitpus*",
		`gitpus[\h]`:        "gitpus*",
		"gitpus[h.]":        "gitpus*",
		"gitpus[h}]":        "gitpus*",
		"gitpus[h/]":        "gitpus*",
		"gitpus[h:]":        "gitpus*",
		"gitpus[h@]":        "gitpus*",
		"gitpus[h[]":        "gitpus*",
		"gitpus[h`]":        "gitpus*",
		"gitpus[h{]":        "gitpus*",
		"g[!x]tp[u]sh":      "g*sh", // to the LAST bracket
		"g[i]tpus[!x]":      "g[i]tpus*",
		"gitpus[h":          "gitpus[h",
		"gitpus]h[":         "gitpus]h[",
		"[":                 "[",
		`gitpus\[!x]`:       `gitpus\[!x]`,
		`gitpus\`:           `gitpus\`,
		`\#x`:               `\#x`,
		"gitpus(h)#":        "*",
		"x#gitpush":         "*gitpush",
		"a#b#c":             "*c",
		"gitp^x":            "gitp*",
		"^x":                "*",
		"gitpus?~x*":        "gitpus?",
		"~gitpus?":          "~gitpus?",
	} {
		if got := widenPattern(in); got != want {
			t.Errorf("widenPattern(%q) = %q, want %q", in, got, want)
		}
	}
}

// What zsh expands to the push program spells it, in the forms filepath.Match
// reads otherwise; a pattern that cannot reach the name does not.
func TestGlobSpellsWhatTheShellWouldExpand(t *testing.T) {
	for form, want := range map[string]bool{
		"gitpus[!x]":                   true,
		"gitpus[^x]":                   true,
		"gitpus[[:alpha:]]":            true,
		"~/.local/bin/gitpus[!x]":      true,
		"gitpus[g-i]":                  true,
		"GITPUS[!x]":                   true,
		"gitpuſ[!x]":                   true, // long s
		"gitpuſ?":                      true,
		"gitpus[!x].exe":               true,
		"=gitpus[!x]":                  true,
		"g[!x]t?ush":                   true,
		"gitpus[h]#":                   false, // all wildcard once widened
		"gitp^x*":                      true,
		"gitpus?~*x":                   true,
		"tmp[!x]":                      false,
		"tmp[0-9]":                     false,
		"[!x]":                         false, // writes none of it: the stated limit
		"*[!x]*":                       false,
		"gitpus[!x]/x*":                false,
		"gitpus[h":                     false,
		"gitpushed[!x]":                false,
		"gitpus[!x]\x05":               false, // a quoted star is a star
		"notes-gitpus[!x].md":          false,
		"gitpus" + gapByte + "[!x]":    true,
		"gitpus[!x]" + gapByte + "zzz": false,
	} {
		if got := globSpells(form); got != want {
			t.Errorf("globSpells(%q) = %v, want %v", form, got, want)
		}
	}
}

// A case-insensitive volume folds more than ASCII case: the name is compared
// after Unicode simple folding.
func TestTheNameIsComparedAfterUnicodeFolding(t *testing.T) {
	for in, want := range map[string]string{
		"gitpush": "gitpush",
		"gitpuſh": "gitpuSh", // the fold lands on the capital: the name is compared in any case
		"GITPUſH": "GITPUSH",
		"Kelvin":  "Kelvin", // U+212A KELVIN SIGN
		"café":    "café",
		"Σσ":      "Σσ",
		"ſſ":      "SS",
		"aſbé":    "aSbé",
	} {
		if got := asciiFold(in); got != want {
			t.Errorf("asciiFold(%q) = %q, want %q", in, got, want)
		}
	}
	for s, want := range map[string]bool{
		"gitpuſh origin main":        true,
		"x gitpuſh":                  true,
		"/bin/GITPUſH":               true,
		"gitpuſhed":                  false,
		"agitpuſh":                   false,
		"gitpuſ":                     false,
		"gitpuſhé":                   true, // a letter outside ASCII is a boundary
		"égitpush":                   true,
		"Kitpush":                    false,
		"notes about puſhing to git": false,
	} {
		if got := hasToken(s, "gitpush"); got != want {
			t.Errorf("hasToken(%q) = %v, want %v", s, got, want)
		}
		if got := mentions(s); got != want {
			t.Errorf("mentions(%q) = %v, want %v", s, got, want)
		}
	}
	for _, c := range []struct {
		pieces string
		want   bool
	}{
		{"git|puſh", true}, {"gitpu|ſh", true}, {"gitpuſ|h", true},
		{"gitpuſh", true}, {"gitpuſ|hed", false}, {"gitpuſ|", false},
	} {
		if got := spelled(strings.Split(c.pieces, "|")); got != c.want {
			t.Errorf("spelled(%q) = %v, want %v", c.pieces, got, c.want)
		}
	}
}

// A command word with a character outside ASCII is refused in a script that
// names gitpush, whatever the word names; an argument is not a command word,
// and a line that never names gitpush keeps its accented programs (round 2 of
// the review of #58: `./résumé.sh` was refused on every line).
func TestACommandWordOutsideASCIIIsRefused(t *testing.T) {
	const why = "a command word with a character outside ASCII"
	for _, cmd := range []string{
		"gitpuſh origin main",
		"~/.local/bin/gitpuſh origin main",
		"env X=1 gitpuſh origin main",
		"echo gitpush; café --version",
		"echo gitpush; ./outil-été",
		"echo gitpush; 'café' x",
		`echo gitpush; $'café' x`,
	} {
		u := unreadPushes(cmd)
		if len(u) != 1 || !strings.HasPrefix(u[0], why) {
			t.Errorf("%q: refusals = %q, want %q alone", cmd, u, why)
		}
	}
	for _, cmd := range []string{
		"echo café",
		"ls ./été",
		"git commit -m 'résumé'",
		"cat notes-été.md > copie-été.md",
		"X=é go version",
		"grep -n ſ file.txt",
		"café --version",
		"./résumé.sh",
		"naïve --help",
		"'café' x",
		`$'café' x`,
	} {
		if p, u := scanCommand(cmd, "/a"); len(p) != 0 || len(u) != 0 {
			t.Errorf("%q: pushes %+v, refusals %q, want none", cmd, p, u)
		}
	}
}

func TestSpelledJoinsPiecesAcrossGaps(t *testing.T) {
	for _, c := range []struct {
		pieces string // gaps written |
		want   bool
	}{
		{"gitpush", true}, {"GitPush", true}, {"/bin/gitpush", true}, {"x gitpush y", true},
		{"git|push", true}, {"g|i|t|p|u|s|h", true}, {"git||push", true}, {"git|x|push", true},
		{"git|p|ush", true}, {"gitpus|h", true}, {"|gitpush|", true}, {"a/git|push b", true},
		{"git|push/x", true}, {"gi|tp|ush", true}, {"gitp|gitpush", true}, {"git|git|push", true},
		{"gitpus|", false}, {"|itpush", false}, {"gitpushed", false}, {"agitpush", false},
		{"git|pushed", false}, {"agit|push", false}, {"git |push", false}, {"git| push", false},
		{"git|pu|shed", false}, {"gitpush.md", false}, {"git|push-notes", false}, {"", false},
		{"push|git", false}, {"gitp|sh", false}, {"git|tpush", false}, {"gi|gitpus", false},
		{"x.git|push", false}, {"gitpu|s|", false}, {"g|itpus", false},
	} {
		if got := spelled(strings.Split(c.pieces, "|")); got != c.want {
			t.Errorf("spelled(%q) = %v, want %v", c.pieces, got, c.want)
		}
	}
}

func TestSpellsWordReadsWhatTheShellDecodes(t *testing.T) {
	for src, want := range map[string]bool{
		"gitpush": true, `$'\x67itpush'`: true, `git$'p'ush`: true, "git\\\npush": true, `g\itpush`: true,
		`git""push`: true, `"git"'push'`: true, `git${n}push`: true, "git$()push": true, "git``push": true,
		`"git${n}push"`: true, `git$*push`: true, `git${x:-p}ush`: true, `${x:-gitpush}`: true,
		`${x/git/gitpush}`: true, `git${x:+${y:-p}}ush`: false, // one level of carried words
		`gitp{ush,ull}`: true, `{gitpush,x}`: true, `git{1..3}push`: false, `{a..z}{a..z}{a..z}`: true,
		`'gitp{ush,ull}'`: true, // quoted here, expanded by whoever reads it again
		`g*h`:             true, `g?tpush`: true, `[g]itpush`: true, `bin/git*`: true, `=g*`: true, `GIT*`: true,
		`*`: false, `bin/*`: false, `??*`: false, `*.go`: false, `g*x`: false, `git*/x`: false, `$x*`: false,
		`gitpush.md`: false, `gitpushed`: false, `git`: false, `push`: false, `$x`: false, `"$@"`: false,
		`git$x.push`: false, `$'\x67itpull'`: false, `$'\e[1m'`: false, `'it'"'"'s'`: false, `'\n'`: false,
		`$'\0147itpush'`: true, `'\147itpush'`: true, `$'\u67itpush'`: true, `'\\x67itpush'`: true,
		`'$'"'"'\x67itpush'"'"`: true, `'git$(x)push'`: true, "'git`x`push'": true, `'git$n.push'`: false,
		`'git${a:-p}ush'`: true, `'git$(echo p)ush'`: true, `'a $x'`: false, `'$'`: false, `'\'`: false,
		`'git$#push'`: true, `'git${a}${b}push'`: true, `'git$(a(b))push'`: true, `'git$(a)x)push'`: false,
		`'git${a{b}}push'`: true, `'\x'`: false, `'\U0001F600'`: false, `'\8'`: false, `'\xg'`: false,
		`'g\151tpush'`: true, `'g\0151tpush'`: true, `'g\1511tpush'`: false, `'\x01gitpush'`: true,
		`'git\x00push'`: false,
		// a line continuation kept by the quotes is removed by the next reader
		"'git\\\npush'": true,
		// a raw control byte is no stand-in for a quoted `*`: it reads as a blank
		"'g\x05h'": false, "\"g\x05h\"": false, "'gitp\x01ush,x\x02'": false,
		// the word as THIS shell reads it, a quoted brace being a character:
		// the name is one of the two words (a second reading finds it too, as
		// `gitpush}`: these two cases do not hold the first reading alone)
		`{gitpush,'}'}`: true, `{g'i'tpush,"}"}`: true,
		// a quoted OPENING brace closes nothing: the words are gitpush and
		// {push, and with that brace live again the group has no end
		`{git,'{'}push`: true, `{git,"{"}push`: true,
	} {
		f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader("x "+src), "")
		if err != nil {
			t.Fatalf("%q does not parse: %v", src, err)
		}
		w := f.Stmts[0].Cmd.(*syntax.CallExpr).Args[1]
		if got := spellsWord(w, false); got != want {
			t.Errorf("spellsWord(%s) = %v, want %v", src, got, want)
		}
	}
	// no word at all is an empty word: read, and not a failure of the reader
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Errorf("spellsWord(nil) failed (%v), want false", r)
			}
		}()
		if spellsWord(nil, false) {
			t.Error("no word spells nothing")
		}
	}()
}

// Nearly every word of every command holds nothing to decode: reading it again
// must not copy it.
func TestLoosenDoesNotCopyAPlainWord(t *testing.T) {
	if n := testing.AllocsPerRun(100, func() { _ = loosen("plain-word", false) }); n != 0 {
		t.Errorf("loosen copies a word with nothing to decode: %v allocation(s)", n)
	}
	if got := loosen("plain-word", true); got != "plain-word" {
		t.Errorf("loosen = %q", got)
	}
	// and a word that is one such literal is answered without flattening it
	for src, want := range map[string]bool{"plain-word": false, "bin/gitpush": true, "gitpush.md": false} {
		w := &syntax.Word{Parts: []syntax.WordPart{&syntax.Lit{Value: src}}}
		for _, data := range []bool{false, true} {
			if n := testing.AllocsPerRun(100, func() { _ = spellsWord(w, data) }); n != 0 {
				t.Errorf("spellsWord(%q, %v): %v allocation(s)", src, data, n)
			}
			if got := spellsWord(w, data); got != want {
				t.Errorf("spellsWord(%q, %v) = %v, want %v", src, data, got, want)
			}
		}
	}
}

func TestUnescapeRemovesALineContinuation(t *testing.T) {
	for _, c := range []struct{ in, only, want string }{
		{"git\\\npush", "", "gitpush"}, {"git\\\npush", "$`\"\\", "gitpush"}, {`g\itpush`, "", "gitpush"},
		{`g\itpush`, "$`\"\\", `g\itpush`}, {`a\$b`, "$`\"\\", "a$b"}, {`a\`, "", `a\`}, {"plain", "", "plain"},
	} {
		if got := unescape(c.in, c.only); got != c.want {
			t.Errorf("unescape(%q, %q) = %q, want %q", c.in, c.only, got, c.want)
		}
	}
	if !mentions("git\\\npush") {
		t.Error("mentions does not read a name cut by a line continuation")
	}
}
