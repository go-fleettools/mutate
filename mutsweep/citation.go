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
	if tips == nil {
		tips = []string{"HEAD"}
	}
	cs := citations(proof)
	if len(cs) > maxCitations {
		return false
	}
	for _, c := range cs {
		if !cleanCitedPath(c.path) {
			continue
		}
		if citedInTree(root, tips, c) || citedInModule(root, tips, declFile, c) {
			return true
		}
	}
	return false
}

// inside says whether the cited range lies in a file of n lines.
func (c cite) inside(n int) bool { return c.from >= 1 && c.to >= c.from && c.to <= n }

// citedInTree: the file is a blob of a pushed commit and holds the lines.
func citedInTree(root string, tips []string, c cite) bool {
	for _, tip := range tips {
		kind, err := gitOut(root, "cat-file", "-t", tip+":"+c.path)
		if err != nil || strings.TrimSpace(string(kind)) != "blob" {
			continue
		}
		blob, err := gitOut(root, "show", tip+":"+c.path)
		if err == nil && c.inside(lineCount(blob)) {
			return true
		}
	}
	return false
}

// nearestGoMod reads, at tip, the go.mod nearest to declFile: its own directory's,
// then each parent's up to the repository root.
func nearestGoMod(root, tip, declFile string) ([]byte, error) {
	// A declared file outside the tree (".." or absolute) names no directory of it:
	// only the root's go.mod is left to try.
	dir := path.Dir(path.Clean(filepath.ToSlash(declFile)))
	var parts []string
	if dir != "." && dir != ".." && !strings.HasPrefix(dir, "../") && !path.IsAbs(dir) {
		parts = strings.Split(dir, "/")
	}
	for n := len(parts); n >= 0; n-- {
		p := strings.Join(append(parts[:n:n], "go.mod"), "/")
		if b, err := gitOut(root, "show", tip+":"+p); err == nil {
			return b, nil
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
	cache := modCacheDir()
	if cache == "" {
		return false
	}
	for _, tip := range tips {
		gomod, err := nearestGoMod(root, tip, declFile)
		if err != nil {
			continue
		}
		best, ver := "", ""
		for mod, v := range requiredModules(gomod) {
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
