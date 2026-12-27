package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"slices"
	"strings"
)

// codeDecls counts what a file declares that can hold code: its functions, by
// funcKey, and its package variables whose value holds a function literal, by
// name. It adds the other package-level names to plain (plainDecls).
func codeDecls(name string, src []byte, plain map[string]int) (map[string]int, error) {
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
	plainDecls(f, out, plain)
	return out, nil
}

// plainDecls counts in out the package-level constants, types and variables of f
// that code does not hold.
func plainDecls(f *ast.File, code, out map[string]int) {
	for _, d := range f.Decls {
		g, _ := d.(*ast.GenDecl)
		if g == nil {
			continue
		}
		for _, spec := range g.Specs {
			var names []*ast.Ident
			switch s := spec.(type) {
			case *ast.ValueSpec:
				names = s.Names
			case *ast.TypeSpec:
				names = []*ast.Ident{s.Name}
			}
			for _, n := range names {
				if code[n.Name] == 0 {
					out[n.Name]++
				}
			}
		}
	}
}

func holdsFuncLit(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		_, lit := n.(*ast.FuncLit)
		found = found || lit
		return true
	})
	return found
}

// headFile is one file of the head as funcGone read it: its functions, none when
// the file is absent; unread when it could not be read or parsed.
type headFile struct {
	fns    map[string]*fnRefusals
	unread bool
}

// arrival is a declaration the head has and a draft's tree did not have in that
// file, or did not build on every platform the head builds it on; inBase when the
// base had it there, on those platforms. A plain one holds no code (plainDecls).
type arrival struct {
	file, name string
	inBase     bool
	plain      bool
}

type arrivalsRead struct {
	list []arrival
	err  error
}

// headRead is what funcGone reads of the head, each thing once.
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

// builtDecls is one version of a file: what it declares and the platforms that
// build it (builtOn). The zero value is a file that is not there.
type builtDecls struct {
	code, plain map[string]int // codeDecls
	on          []bool
}

// readDecls reads one version of the file name; of says which one in an error.
func readDecls(name, of string, src []byte) (builtDecls, error) {
	if _, read := constraintsOf(src); !read {
		return builtDecls{}, fmt.Errorf("a build constraint of %s%s could not be read", name, of)
	}
	plain := map[string]int{}
	code, err := codeDecls(name, src, plain)
	if err != nil {
		return builtDecls{}, fmt.Errorf("%s%s could not be parsed", name, of)
	}
	return builtDecls{code, plain, builtOn(name, src)}, nil
}

// blobDecls is readDecls of the blob id at the path name, read once for all the
// drafts that ask.
func (t *trees) blobDecls(name, of, id string, src []byte) (builtDecls, error) {
	k := id + "\x00" + name
	d, read := t.decls[k]
	if !read {
		var err error
		if d, err = readDecls(name, of, src); err != nil {
			return builtDecls{}, err
		}
		if t.decls == nil {
			t.decls = map[string]builtDecls{}
		}
		t.decls[k] = d
	}
	return d, nil
}

// arrivals lists what the head declares and the tree of rev did not, or declares
// for platforms that tree did not. Anything that cannot be read or parsed is an
// error, never a shorter list.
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
	content := map[string][]byte{}
	var ids []string
	for _, c := range changed {
		for _, id := range []string{c.draft, c.head, inBase[c.file]} {
			_, asked := content[id]
			_, read := t.decls[id+"\x00"+c.file]
			if id != "" && !asked && !read {
				content[id] = nil
				ids = append(ids, id)
			}
		}
	}
	if len(ids) > 0 {
		blobs, err := t.blobs(ids)
		if err != nil {
			return nil, fmt.Errorf("a file changed since the draft could not be read: %w", err)
		}
		for i, id := range ids {
			content[id] = blobs[i]
		}
	}
	var out []arrival
	for _, c := range changed {
		var now, draft, from builtDecls
		if ref == "" {
			src, err := source{root: t.root}.read(c.file)
			if err != nil {
				return nil, fmt.Errorf("%s could not be read: %w", c.file, err)
			}
			if now, err = readDecls(c.file, "", src); err != nil {
				return nil, err
			}
		} else if now, err = t.blobDecls(c.file, "", c.head, content[c.head]); err != nil {
			return nil, err
		}
		if c.draft != "" {
			if draft, err = t.blobDecls(c.file, " of the draft", c.draft, content[c.draft]); err != nil {
				return nil, err
			}
		}
		if id := inBase[c.file]; id != "" {
			if from, err = t.blobDecls(c.file, " of the base", id, content[id]); err != nil {
				return nil, err
			}
		}
		wider, inBaseToo := !covers(draft.on, now.on), covers(from.on, now.on)
		note := func(now, draft, base map[string]int, plain bool) {
			for _, name := range slices.Sorted(maps.Keys(now)) {
				if now[name] > draft[name] || wider {
					out = append(out, arrival{c.file, name, now[name] <= base[name] && inBaseToo, plain})
				}
			}
		}
		note(now.code, draft.code, from.code, false)
		note(now.plain, draft.plain, from.plain, true)
	}
	return out, nil
}

// bareName is a funcKey without its receiver.
func bareName(key string) string { return key[strings.LastIndex(key, ".")+1:] }

// funcRef is a declaration of the head; recv is "" but for a method.
type funcRef struct{ file, recv, name string }

// refOf is the funcRef of a funcKey of file.
func refOf(file, key string) funcRef {
	name := bareName(key)
	return funcRef{file, strings.TrimSuffix(strings.TrimSuffix(key, name), "."), name}
}

func (r funcRef) String() string {
	if r.recv == "" {
		return r.file + ":" + r.name
	}
	return r.file + ":" + r.recv + "." + r.name
}

// survival is what in the head may still be a lost function, each reason apart.
type survival struct {
	// sameName are the head's declarations of its bare name: where it was, or new
	// since the old tree.
	sameName []funcRef
	// renamed are the other new declarations that may be the function renamed:
	// those the base did not have, outside _test.go files unless the lost
	// function was in one.
	renamed []funcRef
	// unread says what could not be read; the two lists are then not complete.
	unread string
	// inPlace: one of sameName is under a name the function had.
	inPlace bool
}

func (s survival) gone() bool { return len(s.sameName) == 0 && len(s.renamed) == 0 && s.unread == "" }

// headFile reads one file of the head, once.
func (t *trees) headFile(reads *headRead, file string) headFile {
	h, read := reads.files[file]
	if !read {
		src, err := []byte(nil), t.count()
		if err == nil {
			src, err = source{root: t.root, ref: reads.ref}.read(file)
		}
		if err != nil {
			// Asking whether it is absent is one more read.
			h.unread = t.count() != nil || !t.missingAt(reads.ref, file)
		} else {
			h.fns, err = funcsOf(path.Dir(file), path.Base(file), src)
			h.unread = err != nil
		}
		reads.files[file] = h
	}
	return h
}

// absentUnder says whether the head has a function under none of names
// ("file\x00key"). It reads the files themselves, since a head without guards in a
// function says nothing about whether it has the function. A file that cannot be
// read or parsed is not an absence.
func (t *trees) absentUnder(reads *headRead, names []string) bool {
	for _, name := range names {
		file, in, _ := strings.Cut(name, "\x00")
		h := t.headFile(reads, file)
		if h.unread || h.fns[in] != nil {
			return false
		}
	}
	return true
}

// standing is why names are not absent: the functions the head has under them, up
// to the first file that could not be read.
func (t *trees) standing(reads *headRead, names []string) (s survival) {
	for _, name := range names {
		file, in, _ := strings.Cut(name, "\x00")
		f := t.headFile(reads, file)
		if f.unread {
			s.unread = file + " could not be read"
			return s
		}
		if f.fns[in] != nil {
			s.inPlace = true
			s.sameName = append(s.sameName, refOf(file, in))
		}
	}
	return s
}

// funcGone looks in the head for the function fn ("file\x00key") of the tree old,
// under any name moves gave it, and for anything new that could be it (heirs). h
// holds the head and the base.
func (t *trees) funcGone(h *headRead, old string, moves [][2]string, fn string) (s survival) {
	names := aliases(moves, fn)
	if !t.absentUnder(h, names) {
		s = t.standing(h, names)
	}
	if s.unread != "" {
		return s
	}
	news, read := h.news[old]
	if !read {
		news.list, news.err = t.arrivals(old, h.ref, h.base)
		h.news[old] = news
	}
	if news.err != nil {
		s.unread = news.err.Error()
		return s
	}
	same, renamed := heirs(names, news.list)
	for _, r := range same {
		if !slices.Contains(s.sameName, r) {
			s.sameName = append(s.sameName, r)
		}
	}
	s.renamed = renamed
	return s
}

// heirs are the arrivals that could be the lost function, known by names
// ("file\x00key"): those of its bare name, and the others the base did not have
// either, but for the plain ones, which hold no code to be a renamed function's. A
// new declaration of a _test.go file is no rename of code that was in the package,
// for the go tool never builds that file into it.
func heirs(names []string, news []arrival) (sameName, renamed []funcRef) {
	bare := map[string]bool{}
	lostInTest := false
	for _, name := range names {
		file, in, _ := strings.Cut(name, "\x00")
		bare[bareName(in)] = true
		lostInTest = lostInTest || strings.HasSuffix(file, "_test.go")
	}
	for _, a := range news {
		switch {
		case bare[bareName(a.name)]:
			sameName = append(sameName, refOf(a.file, a.name))
		case !a.plain && !a.inBase && (lostInTest || !strings.HasSuffix(a.file, "_test.go")):
			renamed = append(renamed, refOf(a.file, a.name))
		}
	}
	return sameName, renamed
}

// saidHeirs is how many heirs a refusal names before counting the rest.
const saidHeirs = 3

func mayLiveOn(heirs []funcRef) string {
	var said []string
	for _, r := range heirs[:min(len(heirs), saidHeirs)] {
		said = append(said, r.String())
	}
	more := ""
	if n := len(heirs) - saidHeirs; n > 0 {
		more = fmt.Sprintf(" and %d more", n)
	}
	return "the function may live on as " + strings.Join(said, ", ") + more
}
