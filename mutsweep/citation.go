package main

// The citations of a Mutant-Equivalent proof (equivalent.go) are CHECKED, not just
// shaped. A citation `path:line` or `path:line-line` is valid when either
//
//  1. path is a file of the pushed tree (a blob of one of the commits the push
//     sends), or
//  2. path is `<module>/<file>` of a module REQUIRED by the pushed go.mod, and the
//     file exists in GOMODCACHE at the version go.mod pins;
//
// and, in both cases, the path holds no "." or ".." element and the line (range)
// lies inside the file. Anything else is no citation: a proof that cites a file
// that does not exist proves nothing.

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/mod/module"
)

// maxCitedFile bounds the size of a cited file that is read to count its lines.
const maxCitedFile = 32 << 20

// maxCitations bounds the citations of one proof that are checked: a proof that
// holds more is refused (citationsOK).
const maxCitations = 16

// cite is one citation of a proof: a path and a line range (to == from for one line).
type cite struct {
	path     string
	from, to int
}

// citationRE is one citation: a path, a colon and a line or a line range. The path
// is made of file-name characters and must hold a "." or a "/", so that "x:1" or a
// bare number is not one; it is preceded by the start or a separator, so that the
// tail of a URL or of "a:b:3" is not one.
var citationRE = regexp.MustCompile(`(?:^|[\s(\[,;])([A-Za-z0-9_@+./~-]+):([1-9][0-9]*)(?:-([1-9][0-9]*))?(?:$|[\s)\],;.:])`)

// citations is the citations of proof that are well formed: the range does not
// descend. It reads the shape only.
func citations(proof string) []cite {
	var out []cite
	for _, m := range citationRE.FindAllStringSubmatch(proof, -1) {
		if !strings.ContainsAny(m[1], "./") {
			continue
		}
		from, err := strconv.Atoi(m[2])
		if err != nil {
			continue
		}
		to := from
		if m[3] != "" {
			if to, err = strconv.Atoi(m[3]); err != nil || to < from {
				continue
			}
		}
		out = append(out, cite{path: m[1], from: from, to: to})
	}
	return out
}

// hasCitation says whether proof holds at least one well-formed citation.
func hasCitation(proof string) bool { return len(citations(proof)) > 0 }

// cleanCitedPath says whether p is a plain relative slash path: no "." or ".."
// element, no empty one, no leading slash.
func cleanCitedPath(p string) bool {
	return p != "" && path.Clean(p) == p && !strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "../") && p != ".."
}

// lineCount is the number of lines of b: a last line without its newline counts.
func lineCount(b []byte) int {
	n := bytes.Count(b, []byte{'\n'})
	if len(b) > 0 && b[len(b)-1] != '\n' {
		n++
	}
	return n
}

// citationsOK says whether at least one of proof's citations is valid in the tree of
// one of tips (HEAD when none), under root.
//
// A proof of more than maxCitations citations is refused whole: each citation costs
// git processes per pushed tip, and the running time of the hook is not the author's
// to choose.
func citationsOK(root string, tips []string, declFile, proof string) bool {
	return citationsBudgeted(root, tips, declFile, proof, &gitBudget{left: maxProofGit})
}

// maxProofGit bounds the git processes one proof may cost when it is checked alone;
// maxEquivGit bounds all the proofs of one hook run (survivors x citations x tips).
// A budget that runs out REFUSES the proof being read: it is never judged in part.
const (
	maxProofGit = 64
	maxEquivGit = 256
)

// gitBudget counts the git processes the citations may start.
type gitBudget struct {
	left int
	out  bool // a read was refused for want of budget
}

// git runs one git command against the budget.
func (b *gitBudget) git(root string, args ...string) ([]byte, error) {
	if b.left <= 0 {
		b.out = true
		return nil, errGitBudget
	}
	b.left--
	return gitOut(root, args...)
}

var errGitBudget = errors.New("git budget of the citations exhausted")

// citationsBudgeted is citationsOK drawing its git processes from b. The tips are
// distinct, and the go.mod nearest the declared file is read once per tip, not once
// per citation.
func citationsBudgeted(root string, tips []string, declFile, proof string, b *gitBudget) bool {
	if tips == nil {
		tips = []string{"HEAD"}
	}
	cs := citations(proof)
	if len(cs) > maxCitations {
		return false
	}
	c := &citer{root: root, tips: distinct(tips), decl: declFile, b: b, mods: map[string]map[string]string{}}
	for _, ct := range cs {
		if !cleanCitedPath(ct.path) {
			continue
		}
		if c.inTree(ct) || c.inModule(ct) {
			return true
		}
		if b.out {
			return false
		}
	}
	return false
}

// distinct is s without its repeated words, in order.
func distinct(s []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, w := range s {
		if !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	return out
}

// citer is the state of one proof's check.
type citer struct {
	root, decl string
	tips       []string
	b          *gitBudget
	mods       map[string]map[string]string // tip -> the modules its nearest go.mod requires
}

// inside says whether the cited range lies in a file of n lines.
func (c cite) inside(n int) bool { return c.from >= 1 && c.to >= c.from && c.to <= n }

// citedInTree: the file is a blob of a pushed commit and holds the lines.
func citedInTree(root string, tips []string, c cite) bool {
	return (&citer{root: root, tips: tips, b: &gitBudget{left: maxProofGit}}).inTree(c)
}

// inTree is citedInTree: one `cat-file blob` per tip, which fails for a tree, a
// gitlink or a missing path.
func (r *citer) inTree(c cite) bool {
	for _, tip := range r.tips {
		blob, err := r.b.git(r.root, "cat-file", "blob", tip+":"+c.path)
		if err != nil {
			if r.b.out {
				return false
			}
			continue
		}
		if c.inside(lineCount(blob)) {
			return true
		}
	}
	return false
}

// nearestGoMod reads, at tip, the go.mod nearest to declFile: its own directory's,
// then each parent's up to the repository root.
func nearestGoMod(root, tip, declFile string) ([]byte, error) {
	return nearestGoModB(&gitBudget{left: maxProofGit}, root, tip, declFile)
}

func nearestGoModB(b *gitBudget, root, tip, declFile string) ([]byte, error) {
	// A declared file outside the tree (".." or absolute) names no directory of it:
	// only the root's go.mod is left to try.
	dir := path.Dir(path.Clean(filepath.ToSlash(declFile)))
	var parts []string
	if dir != "." && dir != ".." && !strings.HasPrefix(dir, "../") && !path.IsAbs(dir) {
		parts = strings.Split(dir, "/")
	}
	for n := len(parts); n >= 0; n-- {
		p := strings.Join(append(parts[:n:n], "go.mod"), "/")
		out, err := b.git(root, "cat-file", "blob", tip+":"+p)
		if err == nil {
			return out, nil
		}
		if b.out {
			return nil, err
		}
	}
	return nil, os.ErrNotExist
}

// requiredModules reads the require directives of a go.mod: module path -> version.
func requiredModules(gomod []byte) map[string]string {
	req := map[string]string{}
	inBlock := false
	for _, line := range strings.Split(string(gomod), "\n") {
		if i := strings.Index(line, "//"); i >= 0 {
			line = line[:i]
		}
		f := strings.Fields(line)
		switch {
		case len(f) == 0:
		case inBlock && f[0] == ")":
			inBlock = false
		case inBlock && len(f) >= 2:
			req[f[0]] = f[1]
		case f[0] == "require" && len(f) == 2 && f[1] == "(":
			inBlock = true
		case f[0] == "require" && len(f) >= 3:
			req[f[1]] = f[2]
		}
	}
	return req
}

// escapeModPath is the module cache's case encoding: an upper-case letter is "!"
// and its lower-case letter.
func escapeModPath(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsUpper(r) {
			b.WriteByte('!')
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// modCacheDir is GOMODCACHE: the variable, else what `go env` says. It is a
// variable so a test can name a cache of its own.
var modCacheDir = func() string {
	if d := os.Getenv("GOMODCACHE"); d != "" {
		return d
	}
	if out, err := exec.Command("go", "env", "GOMODCACHE").Output(); err == nil {
		return strings.TrimSpace(string(out))
	}
	return ""
}

// underDir says whether file lies strictly under dir, once both are cleaned.
func underDir(dir, file string) bool {
	rel, err := filepath.Rel(dir, file)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// citedInModule: the file is `<module>/<file>` of a module the pushed go.mod
// requires, found in the module cache at the pinned version, holding the lines.
//
// The go.mod is the one nearest the DECLARED file (declFile, repo-relative): a
// nested module's own go.mod, else a parent's, up to the root.
func citedInModule(root string, tips []string, declFile string, c cite) bool {
	return (&citer{root: root, tips: tips, decl: declFile, b: &gitBudget{left: maxProofGit}, mods: map[string]map[string]string{}}).inModule(c)
}

// required is the modules the go.mod nearest the declared file requires at tip,
// read once per tip.
func (r *citer) required(tip string) (map[string]string, bool) {
	if m, ok := r.mods[tip]; ok {
		return m, m != nil
	}
	gomod, err := nearestGoModB(r.b, r.root, tip, r.decl)
	if err != nil {
		if !r.b.out {
			r.mods[tip] = nil // no go.mod: nothing to read again
		}
		return nil, false
	}
	m := requiredModules(gomod)
	r.mods[tip] = m
	return m, true
}

func (r *citer) inModule(c cite) bool {
	cache := modCacheDir()
	if cache == "" {
		return false
	}
	for _, tip := range r.tips {
		req, ok := r.required(tip)
		if !ok {
			continue
		}
		best, ver := "", ""
		for mod, v := range req {
			// A module path or a version the go command would refuse names no cache
			// directory: "v1/../../x" is a walk out of GOMODCACHE, not a version.
			if module.Check(mod, v) != nil {
				continue
			}
			if strings.HasPrefix(c.path, mod+"/") && len(mod) > len(best) {
				best, ver = mod, v
			}
		}
		if best == "" {
			continue
		}
		modDir := filepath.Join(cache, filepath.FromSlash(escapeModPath(best)+"@"+escapeModPath(ver)))
		file := filepath.Join(modDir, filepath.FromSlash(strings.TrimPrefix(c.path, best+"/")))
		if !underDir(cache, file) {
			continue
		}
		st, err := os.Stat(file)
		if err != nil || !st.Mode().IsRegular() || st.Size() > maxCitedFile {
			continue
		}
		f, err := os.Open(file)
		if err != nil {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(f, maxCitedFile+1))
		f.Close()
		if err == nil && c.inside(lineCount(b)) {
			return true
		}
	}
	return false
}
