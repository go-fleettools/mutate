package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"slices"
	"strings"
)

// codeDecls counts what a file declares that can hold code: its functions, by
// funcKey, and its package variables whose value holds a function literal, by
// name.
func codeDecls(name string, src []byte) (map[string]int, error) {
	f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			out[funcKey(d)]++
		case *ast.GenDecl:
			if d.Tok != token.VAR {
				continue
			}
			for _, spec := range d.Specs {
				vs := spec.(*ast.ValueSpec)
				if !slices.ContainsFunc(vs.Values, holdsFuncLit) {
					continue
				}
				for _, n := range vs.Names {
					out[n.Name]++
				}
			}
		}
	}
	return out, nil
}

func holdsFuncLit(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		_, lit := n.(*ast.FuncLit)
		found = found || lit
		return !found
	})
	return found
}

// arrival is a declaration the head has and a draft's tree did not have in that
// file; inBase when the base had it there.
type arrival struct {
	file, name string
	inBase     bool
}

type arrivalsRead struct {
	list []arrival
	err  error
}

// headRead is what headGone reads of the head, each thing once.
type headRead struct {
	ref, base string // ref "" is the working tree
	files     map[string]headFile
	news      map[string]arrivalsRead // by the draft's commit
}

func newHeadRead(ref, base string) *headRead {
	return &headRead{ref: ref, base: base, files: map[string]headFile{}, news: map[string]arrivalsRead{}}
}

// changedGo is one .go file of the head that differs from a draft's tree. A blob
// id is "" where there is none to read.
type changedGo struct {
	file, draft, head string
}

// changedSince lists the .go files of the head that are not as they were in rev.
func (t *trees) changedSince(rev, ref string) ([]changedGo, error) {
	args := []string{"diff", "--raw", "-z", "--no-abbrev", "--no-renames", "--no-ext-diff", "--end-of-options", rev}
	if ref != "" {
		args = append(args, ref)
	}
	raw, err := t.git(append(args, "--", "*.go")...)
	if err != nil {
		return nil, err
	}
	blob := func(id string) string {
		if strings.Trim(id, "0") == "" {
			return ""
		}
		return id
	}
	var out []changedGo
	fields := strings.Split(string(raw), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		// ":<mode> <mode> <id> <id> <status>"
		meta := strings.Fields(fields[i])
		if len(meta) != 5 {
			return nil, fmt.Errorf("git diff said %q", fields[i])
		}
		if strings.Trim(meta[1], "0") == "" {
			continue // the head has no such file
		}
		c := changedGo{file: fields[i+1], draft: blob(meta[2])}
		if ref != "" {
			// The working tree is read from the disk: git has not hashed it.
			c.head = blob(meta[3])
		}
		out = append(out, c)
	}
	if ref != "" {
		return out, nil
	}
	others, err := t.git("ls-files", "-z", "--others", "--exclude-standard", "--", "*.go")
	if err != nil {
		return nil, err
	}
	for _, f := range bytes.Split(others, []byte{0}) {
		if len(f) > 0 {
			out = append(out, changedGo{file: string(f)})
		}
	}
	return out, nil
}

// baseBlobs is the blob id the base holds at each of the files it has.
func (t *trees) baseBlobs(base string, changed []changedGo) (map[string]string, error) {
	out := map[string]string{}
	for chunk := range slices.Chunk(changed, lsChunk) {
		args := []string{"ls-tree", "-z", base, "--"}
		for _, c := range chunk {
			args = append(args, literal(c.file))
		}
		list, err := t.git(args...)
		if err != nil {
			return nil, err
		}
		for _, line := range strings.Split(string(list), "\x00") {
			meta, name, _ := strings.Cut(line, "\t")
			if f := strings.Fields(meta); len(f) == 3 {
				out[name] = f[2]
			}
		}
	}
	return out, nil
}

// arrivals lists what the head declares and the tree of rev did not. Anything
// that cannot be read or parsed is an error, never a shorter list.
func (t *trees) arrivals(rev, ref, base string) ([]arrival, error) {
	if rev == "" {
		return nil, errors.New("the draft's commit is not known")
	}
	changed, err := t.changedSince(rev, ref)
	if err != nil {
		return nil, fmt.Errorf("the head could not be read: %w", err)
	}
	inBase, err := t.baseBlobs(base, changed)
	if err != nil {
		return nil, fmt.Errorf("the base could not be read: %w", err)
	}
	var ids []string
	for _, c := range changed {
		for _, id := range []string{c.draft, c.head, inBase[c.file]} {
			if id != "" {
				ids = append(ids, id)
			}
		}
	}
	blobs, err := gitBlobs(t.root, ids)
	if err != nil {
		return nil, fmt.Errorf("a file changed since the draft could not be read: %w", err)
	}
	content := map[string][]byte{}
	for i, id := range ids {
		content[id] = blobs[i]
	}
	var out []arrival
	for _, c := range changed {
		src := content[c.head]
		if ref == "" {
			if src, err = (source{root: t.root}).read(c.file); err != nil {
				return nil, fmt.Errorf("%s could not be read: %w", c.file, err)
			}
		}
		now, err := codeDecls(c.file, src)
		if err != nil {
			return nil, fmt.Errorf("%s could not be parsed", c.file)
		}
		var draft, from map[string]int
		if c.draft != "" {
			if draft, err = codeDecls(c.file, content[c.draft]); err != nil {
				return nil, fmt.Errorf("%s of the draft could not be parsed", c.file)
			}
		}
		if id := inBase[c.file]; id != "" {
			if from, err = codeDecls(c.file, content[id]); err != nil {
				return nil, fmt.Errorf("%s of the base could not be parsed", c.file)
			}
		}
		for _, name := range slices.Sorted(maps.Keys(now)) {
			if now[name] > draft[name] {
				out = append(out, arrival{c.file, name, now[name] <= from[name]})
			}
		}
	}
	return out, nil
}

// bareName is a funcKey without its receiver.
func bareName(key string) string { return key[strings.LastIndex(key, ".")+1:] }

// heirs are the arrivals that could be the lost function, known by names
// ("file\x00key"): one of its bare name, or one the base did not have either. A
// new declaration of a _test.go file is no heir of code that was in the package,
// for the go tool never builds that file into it.
func heirs(names []string, news []arrival) []string {
	bare := map[string]bool{}
	lostInTest := false
	for _, name := range names {
		file, in, _ := strings.Cut(name, "\x00")
		bare[bareName(in)] = true
		lostInTest = lostInTest || strings.HasSuffix(file, "_test.go")
	}
	var out []string
	for _, a := range news {
		unnamed := !a.inBase && (lostInTest || !strings.HasSuffix(a.file, "_test.go"))
		if bare[bareName(a.name)] || unnamed {
			out = append(out, a.file+":"+a.name)
		}
	}
	return out
}

// saidHeirs is how many heirs a refusal names before counting the rest.
const saidHeirs = 3

func mayLiveOn(heirs []string) string {
	more := ""
	if n := len(heirs) - saidHeirs; n > 0 {
		heirs, more = heirs[:saidHeirs], fmt.Sprintf(" and %d more", n)
	}
	return "the function may live on as " + strings.Join(heirs, ", ") + more
}
