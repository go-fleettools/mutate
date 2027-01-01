package main

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"path"
	"slices"
	"strings"
)

// codeDecls counts what a file declares that can hold code: its functions, by
// funcKey, and its package variables whose value holds a function literal, by
// name. plain counts its other package-level names; takes are its takers.
func codeDecls(name string, src []byte) (code, plain map[string]int, takes []taker, err error) {
	f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, nil, nil, err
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
	return out, plainDecls(f, out), takersOf(f), nil
}

// plainDecls counts the package-level constants, types and variables of f that code
// does not hold.
func plainDecls(f *ast.File, code map[string]int) map[string]int {
	out := map[string]int{}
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
	return out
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
// base had it there, on those platforms. A plain one holds no code (plainDecls). One
// with a from is no declaration but a type that takes methods from another as it did
// not then (newTakers, uncovered); dot when that other may be of another package though
// its name does not say so, or be predeclared.
type arrival struct {
	file, name string
	inBase     bool
	plain      bool
	from       string
	dot        bool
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
	named     map[string]namedRead    // by the draft's commit and the lost function's names
	changed   map[string]bool         // the files not as the base has them; nil until read
	own       map[typeAt]bool         // ownTypes
}

// namedRead is what stillNamed said.
type namedRead struct {
	why string
	err error
}

func newHeadRead(ref, base string) *headRead {
	return &headRead{ref: ref, base: base, files: map[string]headFile{}, news: map[string]arrivalsRead{}, named: map[string]namedRead{}, own: map[typeAt]bool{}}
}

// changedGo is one .go file that is not in the head as a draft's tree had it; gone
// when the head has none. A blob id is "" where there is none to read.
type changedGo struct {
	file, draft, head string
	gone              bool
}

// changedSince lists the .go files that the head has not as they were in rev.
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
		c := changedGo{file: fields[i+1], draft: blob(meta[2]), gone: blob(meta[1]) == ""}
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
	decls, plain map[string]int // codeDecls
	takes        []taker
	on           []bool
	tags         string // buildTags
}

// newOn says whether d is, or may be, built where old is not. Which builds a tag of
// its own adds is not in the text, so two constraints that hold one are alike only when
// they are the same.
func (d builtDecls) newOn(old builtDecls) bool {
	return !covers(old.on, d.on) || d.tags != old.tags
}

// buildTags is the build constraints of the file name with these bytes, those of its name
// among them, when one holds a tag that a build may be given (-tags), else "": two files
// with the same are built in the same builds. A file its name hides from the go command
// is in none, whatever its tags.
func buildTags(name string, src []byte) string {
	if base := path.Base(name); strings.HasPrefix(base, "_") || strings.HasPrefix(base, ".") {
		return ""
	}
	exprs, _ := constraintsOf(src)
	exprs = append(nameConstraints(name), exprs...)
	var all []string
	custom := false
	for _, x := range exprs {
		all = append(all, x.String())
		custom = custom || !onlyPlatforms(x)
	}
	if !custom {
		return ""
	}
	return strings.Join(all, "\n")
}

// readDecls reads one version of the file name; of says which one in an error.
func readDecls(name, of string, src []byte) (builtDecls, error) {
	if _, read := constraintsOf(src); !read {
		return builtDecls{}, fmt.Errorf("a build constraint of %s%s could not be read", name, of)
	}
	decls, plain, takes, err := codeDecls(name, src)
	if err != nil {
		return builtDecls{}, fmt.Errorf("%s%s could not be parsed", name, of)
	}
	return builtDecls{decls, plain, takes, builtOn(name, src), buildTags(name, src)}, nil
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
	was, is := declaredOn{}, declaredOn{}
	for _, c := range changed {
		var now, draft, from builtDecls
		switch {
		case c.gone:
		case ref == "":
			src, err := source{root: t.root}.read(c.file)
			if err != nil {
				return nil, fmt.Errorf("%s could not be read: %w", c.file, err)
			}
			if now, err = readDecls(c.file, "", src); err != nil {
				return nil, err
			}
		default:
			if now, err = t.blobDecls(c.file, "", c.head, content[c.head]); err != nil {
				return nil, err
			}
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
		wider, inBaseToo := now.newOn(draft), !now.newOn(from)
		note := func(now, draft, base map[string]int, plain bool) {
			for _, name := range slices.Sorted(maps.Keys(now)) {
				if now[name] > draft[name] || wider {
					out = append(out, arrival{file: c.file, name: name, inBase: now[name] <= base[name] && inBaseToo, plain: plain})
				}
			}
		}
		note(now.decls, draft.decls, from.decls, false)
		note(now.plain, draft.plain, from.plain, true)
		out = append(out, newTakers(c.file, now.takes, draft.takes, from.takes, wider, inBaseToo)...)
		was.add(c.file, draft)
		is.add(c.file, now)
	}
	more, err := t.uncovered(ref, was, is)
	return append(out, more...), err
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

// key is the function key ("file\x00funcKey") refOf made r from.
func (r funcRef) key() string {
	if r.recv == "" {
		return r.file + "\x00" + r.name
	}
	return r.file + "\x00" + r.recv + "." + r.name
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
	// named says what of the head still gives its name a meaning, though nothing
	// above declares it anew (stillNamed). Asked only when all the above is empty.
	named string
}

func (s survival) gone() bool {
	return len(s.sameName) == 0 && len(s.renamed) == 0 && s.unread == "" && s.named == ""
}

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
// under any name moves gave it, for anything new that could be it (heirs), and, when
// there is neither, for what still names it (stillNamed). h holds the head and the base.
func (t *trees) funcGone(h *headRead, old string, moves [][2]string, fn string) (s survival) {
	names := aliases(moves, fn)
	if s = t.declared(h, old, names); !s.gone() {
		return s
	}
	on, err := t.heldOn(old, names)
	if err != nil {
		s.unread = err.Error()
		return s
	}
	key := fmt.Sprint(old, "\x01", strings.Join(names, "\x01"), on)
	n, read := h.named[key]
	if !read {
		n.why, n.err = t.stillNamed(h, old, names, on)
		h.named[key] = n
	}
	if n.err != nil {
		s.unread = n.err.Error()
	}
	s.named = n.why
	return s
}

// declared is what the head declares that may be the function of the tree old known
// by names ("file\x00key"): the function where it was, and the arrivals (heirs).
func (t *trees) declared(h *headRead, old string, names []string) (s survival) {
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

// heldOn is the platforms the tree rev builds a function on, known by names
// ("file\x00key"): those of every file that holds it there under one of them, for a
// file it had left by then, or had not reached, says nothing of where it was built. It
// is nil, not known, when platformsAt does not know those of one, or none holds it.
func (t *trees) heldOn(rev string, names []string) (on []bool, err error) {
	reads := newHeadRead(rev, "")
	for _, name := range names {
		if t.absentUnder(reads, []string{name}) {
			continue
		}
		at, err := t.platformsAt(rev, name)
		if err != nil {
			return nil, err
		}
		if at == nil {
			return nil, nil
		}
		on = builtByEither(on, at)
	}
	return on, nil
}

// platformsAt is platformsOf for the file of fn ("file\x00key") in the tree rev; nil
// when that tree has no such file.
func (t *trees) platformsAt(rev, fn string) ([]bool, error) {
	file, _, _ := strings.Cut(fn, "\x00")
	if err := t.count(); err != nil {
		return nil, err
	}
	src, err := source{root: t.root, ref: rev}.read(file)
	if err != nil {
		return nil, nil
	}
	return platformsOf(file, src), nil
}

// platformsOf is builtOn for a file whose constraints speak of platforms alone. It is
// nil, not known, for one that holds a tag a build may be given (-tags), or a
// constraint that does not parse: where such a file is built is not in its text.
func platformsOf(file string, src []byte) []bool {
	exprs, read := constraintsOf(src)
	for _, x := range exprs {
		read = read && onlyPlatforms(x)
	}
	if !read {
		return nil
	}
	return builtOn(file, src)
}

// onlyPlatforms says whether every tag of x is one builtOn decides.
func onlyPlatforms(x constraint.Expr) bool {
	switch x := x.(type) {
	case *constraint.NotExpr:
		return onlyPlatforms(x.X)
	case *constraint.AndExpr:
		return onlyPlatforms(x.X) && onlyPlatforms(x.Y)
	case *constraint.OrExpr:
		return onlyPlatforms(x.X) && onlyPlatforms(x.Y)
	case *constraint.TagExpr:
		return x.Tag == "unix" || x.Tag == "cgo" || slices.Contains(buildOS, x.Tag) || slices.Contains(buildArch, x.Tag)
	}
	return false
}

// stillNamed says which file of the head may still reach a function of the lost
// one's name, though the head declares none anew: through a call, a declaration that
// already stood beside it, a dot import, or a receiver type that takes methods from
// another (promotes). names are the lost function's ("file\x00key"), old the tree that
// had it. It is "" when there is none.
//
// A call of a method that was lost is of another type's now when the type it is called
// on is one of three: a receiver, which may take it from elsewhere (promotes); a type
// that had it from a receiver in old and stands as it stood, beside another type
// (embeddedBeside); or one that takes methods from a type it did not take them from
// (takenAnew).
//
// A file the push left as the base has it counts only when the base's own package
// named the function: otherwise what it names is what it named before the push. One
// built on no platform of on never counts: the function was not there to be named.
func (t *trees) stillNamed(h *headRead, old string, names []string, on []bool) (string, error) {
	own := &ownTypes{t: t, ref: h.ref, known: h.own}
	for _, name := range names {
		file, key, _ := strings.Cut(name, "\x00")
		dir, lost := path.Dir(file), refOf(file, key)
		known, err := t.fileNaming(h.base, lost.name, nil, func(f string) bool { return path.Dir(f) == dir })
		if err != nil {
			return "", err
		}
		if known == "" && h.changed == nil {
			list, err := t.changedSince(h.base, h.ref)
			if err != nil {
				return "", fmt.Errorf("the head could not be read: %w", err)
			}
			h.changed = map[string]bool{}
			for _, c := range list {
				h.changed[c.file] = true
			}
		}
		at, err := t.fileNaming(h.ref, lost.name, on, func(f string) bool { return known != "" || h.changed[f] })
		if err != nil {
			return "", err
		}
		if at != "" {
			return "the function may live on: " + at + " still names " + lost.name, nil
		}
		if lost.recv == "" {
			continue
		}
		recvs, err := t.receivers(old, dir, lost.recv)
		if err != nil {
			return "", err
		}
		var held []typeAt
		for _, lost.recv = range recvs {
			held = append(held, typeAt{dir, lost.recv})
			at, err = t.fileWhere(h.ref, lost.recv, on, func(f string) bool { return path.Dir(f) == dir }, func(f *ast.File) bool {
				return promotes(f, lost.recv, lost.name, own.in(dir))
			})
			err = cmp.Or(err, own.err)
			if err != nil {
				return "", err
			}
			if at != "" {
				return "the function may live on: " + lost.recv + " of " + at + " may take " + lost.name + " from another type", nil
			}
		}
		held, err = t.carriers(old, held)
		if err != nil {
			return "", err
		}
		at, err = t.embeddedBeside(own, held, lost.name, on)
		if err != nil {
			return "", err
		}
		if at != "" {
			return "the function may live on: " + at + " beside another type that may give " + lost.name, nil
		}
		why, err := t.takenAnew(own, h.news[old].list, lost, recvs, held, on)
		if err != nil || why != "" {
			return why, err
		}
	}
	return "", nil
}

// embeddedBeside says which file of the tree of own has a struct that embeds one of
// held, the types that had the lost method, beside another type that may have one of
// that name: the struct had the method from the first, and has it from the other now,
// though nothing names it. A type that embeds one of held alone, or is another name for
// it, is looked for in its turn. Types are told by name: one of another package that
// has the same name counts, where it is written pkg.Name.
func (t *trees) embeddedBeside(own *ownTypes, held []typeAt, method string, on []bool) (string, error) {
	from := slices.Clone(held)
	for i := 0; i < len(from); i++ {
		of, in := from[i], ""
		// fileWhere asks for a file's name, then for its syntax.
		every := func(file string) bool {
			in = path.Dir(file)
			return true
		}
		at, err := t.fileWhere(own.ref, of.name, on, every, func(f *ast.File) bool {
			carriers, beside := embedsOf(f, of.name, in == of.dir, method, own.in(in))
			for _, name := range carriers {
				if n := (typeAt{in, name}); !slices.Contains(from, n) {
					from = append(from, n)
				}
			}
			return beside
		})
		err = cmp.Or(err, own.err)
		if err != nil {
			return "", err
		}
		if at != "" {
			return at + " embeds " + of.name, nil
		}
	}
	return "", nil
}

// embedsOf lists the types of f that have the methods of the type name by embedding it
// or by being it, and says whether a struct of f embeds it beside a type that may have
// a method called method. The bare name is that type in its own package, which own
// says f is of, and under a dot import. declared is that of mayGive.
func embedsOf(f *ast.File, name string, own bool, method string, declared func(string) bool) (carriers []string, beside bool) {
	for _, i := range f.Imports {
		own = own || i.Name != nil && i.Name.Name == "."
	}
	is := func(e ast.Expr) bool {
		switch e := bareType(e).(type) {
		case *ast.Ident:
			return own && e.Name == name
		case *ast.SelectorExpr:
			return e.Sel.Name == name
		}
		return false
	}
	embeds := func(e ast.Expr) bool {
		s, _ := e.(*ast.StructType)
		return s != nil && slices.ContainsFunc(s.Fields.List, func(f *ast.Field) bool { return len(f.Names) == 0 && is(f.Type) })
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.TypeSpec:
			if e := bareType(n.Type); is(e) || embeds(e) {
				carriers = append(carriers, n.Name.Name)
			}
		case *ast.StructType:
			beside = beside || embeds(n) && slices.ContainsFunc(n.Fields.List, func(f *ast.Field) bool {
				return len(f.Names) == 0 && !is(f.Type) && mayGive(f.Type, method, true, declared)
			})
		}
		return true
	})
	return carriers, beside
}

// bareType is e without what does not change whose methods it has: parentheses, a
// pointer, and the arguments of a generic type.
func bareType(e ast.Expr) ast.Expr {
	for {
		switch x := e.(type) {
		case *ast.ParenExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.IndexListExpr:
			e = x.X
		default:
			return e
		}
	}
}

// mayGive says whether a type that embeds e, or is defined from it, may have a method
// called method from it. What a type has is not looked up: any named one may, but for
// the basic types, and those of another package when foreign is false. A package may
// declare a type of its own under a basic one's name, which declared tells.
func mayGive(e ast.Expr, method string, foreign bool, declared func(name string) bool) bool {
	switch e := bareType(e).(type) {
	case *ast.Ident:
		_, basic := types.Universe.Lookup(e.Name).(*types.TypeName)
		return !basic || e.Name == "error" && method == "Error" || declared(e.Name)
	case *ast.SelectorExpr:
		return foreign
	}
	return false
}

// fileNaming is the first .go file of ref that in accepts, built on a platform of on,
// that holds name as an identifier, or "".
func (t *trees) fileNaming(ref, name string, on []bool, in func(file string) bool) (string, error) {
	return t.fileWhere(ref, name, on, in, func(f *ast.File) bool {
		found := false
		ast.Inspect(f, func(n ast.Node) bool {
			id, _ := n.(*ast.Ident)
			found = found || id != nil && id != f.Name && id.Name == name
			return !found
		})
		return found
	})
}

// fileWhere is the first .go file of ref ("" is the working tree) that in accepts,
// whose text holds the word, that a platform of on builds and whose syntax is accepts,
// or "". A nil on, or a file whose own platforms are not known, asks nothing of them.
// A file that cannot be read or parsed is an error, never a file passed over.
func (t *trees) fileWhere(ref, word string, on []bool, in func(file string) bool, is func(*ast.File) bool) (string, error) {
	args := []string{"grep", "-l", "-z", "-a", "-w", "-F", "--full-name", "--no-color", "--no-recurse-submodules"}
	if ref == "" {
		args = append(args, "--untracked")
	}
	args = append(args, "-e", word)
	if ref != "" {
		args = append(args, ref)
	}
	out, err := t.git(append(args, "--", "*.go")...)
	if err != nil {
		// git grep that finds nothing exits 1 and says nothing; one that could not
		// read a file says so.
		if strings.HasSuffix(err.Error(), ": exit status 1: ") {
			return "", nil
		}
		return "", fmt.Errorf("the files that name %s could not be listed: %w", word, err)
	}
	for _, file := range strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		if ref != "" {
			file = strings.TrimPrefix(file, ref+":")
		}
		if !in(file) {
			continue
		}
		if err := t.count(); err != nil {
			return "", err
		}
		src, err := source{root: t.root, ref: ref}.read(file)
		if err != nil {
			return "", fmt.Errorf("%s could not be read: %w", file, err)
		}
		if apart(on, platformsOf(file, src)) {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), file, src, parser.SkipObjectResolution)
		if err != nil {
			return "", fmt.Errorf("%s could not be parsed", file)
		}
		if is(f) {
			return file, nil
		}
	}
	return "", nil
}

// apart says whether a and b, both known, have no platform in common.
func apart(a, b []bool) bool {
	if a == nil || b == nil {
		return false
	}
	for i := range a {
		if a[i] && b[i] {
			return false
		}
	}
	return true
}

// promotes says whether f declares the type recv so that it may have a method name it
// does not declare: an alias, a type defined from another, or one that embeds a type.
// What a type of another package has is not looked up; a name that is not exported
// is never had from there. declared is that of mayGive.
func promotes(f *ast.File, recv, name string, declared func(string) bool) bool {
	from := func(e ast.Expr) bool { return mayGive(e, name, ast.IsExported(name), declared) }
	embeds := func(l *ast.FieldList) bool {
		return slices.ContainsFunc(l.List, func(f *ast.Field) bool { return len(f.Names) == 0 && from(f.Type) })
	}
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		s, _ := n.(*ast.TypeSpec)
		if s == nil || s.Name.Name != recv {
			return true
		}
		switch e := ast.Unparen(s.Type).(type) {
		case *ast.StructType:
			found = found || embeds(e.Fields)
		case *ast.InterfaceType:
			found = found || embeds(e.Methods)
		default:
			found = found || from(e)
		}
		return true
	})
	return found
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
		case a.from != "":
			// It declares nothing: takenAnew judges it.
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
