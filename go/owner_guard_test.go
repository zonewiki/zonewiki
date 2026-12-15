package main

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// Whose tasks and lists are is a type, taskmodel.Owner, which alone knows
// how an owner is written (internal/taskmodel/owner.go: "" the shared one,
// a user's name, "@<group>" a group's). Everywhere else an owner is made by
// its constructors (SharedOwner, UserOwner, SpaceOwner, PrivateSpaceOwner,
// ParseOwner for one read from text) and asked by its methods (Shared, User, Group, Personal,
// Private), so a new kind of owner, or another way to write one, changes
// that file and no other. Owner is a string underneath (its text is a map's
// key, a sort's order and JSON as it was), so the compiler lets a string
// through where an owner is wanted; this guard counts, outside that file, in
// the package and in go/internal/ (the task store too), every place an owner
// is treated as text:
//
//   - a conversion between an owner and a string, either way (Owner(name),
//     string(o), []byte(o));
//   - a string constant used as an owner (o == "", t.Owner = "alice",
//     Owner: "@dev", a case "" of a switch on an owner, a constant of the
//     code's own given to an owner), also where a function of the standard
//     library makes it one (slices.Contains(owners, "alice"),
//     cmp.Or(o, "alice"));
//   - an owner's text (o.String()) compared, switched on, indexed, sliced or
//     measured (len), or handed to a function of package strings;
//   - an owner indexed, sliced, ranged over, measured (len), added to (+,
//     +=) or spread into an append (append(b, o...));
//   - text put together with + (UserOwner("@" + g)), or a constant that
//     starts with "@", handed to UserOwner, SpaceOwner, PrivateSpaceOwner or
//     ParseOwner;
//   - the helpers an owner was read by before it was a type (GroupOf,
//     privateOwner), by their names.
//
// The list is today's exceptions, which only gets shorter, as the other
// guards' (holdTo). Not seen: an owner formatted (fmt's verbs, an error's
// text) or written through an interface (JSON, a template), which is how it
// is shown and not read; an owner's text used other than by comparison,
// len or package strings (o.String()+"x" == "x", slices.Contains of a
// []string, a regular expression matched on it), or kept in a variable and
// compared later; text put together other than by + and handed to a
// constructor (fmt.Sprint, strings.Join, a variable); an owner converted
// inside a generic function over ~string; an owner's user compared with an
// asker's name (u, ok := o.User(); ok && u == user.Name), which is
// TestWhatIsTheirsIsAskedInOnePlace's question (it catches that line, and
// misses the comparison on a line of its own); a file go build leaves out
// here (another system's, ctime_other.go); and the tests, which write
// owners as constants.
func TestAnOwnerIsAskedNotSpelled(t *testing.T) {
	s, owner := readTypedSource(t)
	model := owner.(*types.Named).Obj().Pkg()
	stringMethod, _, _ := types.LookupFieldOrMethod(owner, false, nil, "String")
	isOwner := func(e ast.Expr) bool {
		tv, ok := s.info.Types[e]
		return ok && tv.Type != nil && types.Identical(tv.Type, owner)
	}
	isText := func(e ast.Expr) bool { // o.String()
		call, ok := ast.Unparen(e).(*ast.CallExpr)
		if !ok {
			return false
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		return ok && s.info.Selections[sel] != nil && s.info.Selections[sel].Obj() == stringMethod
	}
	builtin := func(fun ast.Expr, name string) bool {
		id, ok := ast.Unparen(fun).(*ast.Ident)
		b, isBuiltin := s.info.Uses[id].(*types.Builtin)
		return ok && isBuiltin && b.Name() == name
	}
	isMaker := func(fun ast.Expr) bool { // taskmodel.UserOwner, SpaceOwner, PrivateSpaceOwner, ParseOwner
		var id *ast.Ident
		switch f := ast.Unparen(fun).(type) {
		case *ast.Ident:
			id = f
		case *ast.SelectorExpr:
			id = f.Sel
		}
		return id != nil && slices.ContainsFunc([]string{"UserOwner", "SpaceOwner", "PrivateSpaceOwner", "ParseOwner"}, func(name string) bool {
			return s.info.Uses[id] != nil && s.info.Uses[id] == model.Scope().Lookup(name)
		})
	}
	spelled := func(e ast.Expr) bool { // "@" + g, or "@dev"
		tv := s.info.Types[e]
		if tv.Value != nil {
			return tv.Value.Kind() == constant.String && strings.HasPrefix(constant.StringVal(tv.Value), "@")
		}
		bin, ok := ast.Unparen(e).(*ast.BinaryExpr)
		return ok && bin.Op == token.ADD
	}
	found := s.outside(ownerFile, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			fun := s.info.Types[x.Fun]
			if fun.IsType() && len(x.Args) == 1 {
				return types.Identical(fun.Type, owner) != isOwner(x.Args[0])
			}
			if builtin(x.Fun, "len") && len(x.Args) == 1 {
				return isOwner(x.Args[0]) || isText(x.Args[0])
			}
			if builtin(x.Fun, "append") && x.Ellipsis.IsValid() {
				return isOwner(x.Args[len(x.Args)-1])
			}
			if isMaker(x.Fun) {
				return slices.ContainsFunc(x.Args, spelled)
			}
			if sel, ok := x.Fun.(*ast.SelectorExpr); ok && s.imported(sel, "strings", sel.Sel.Name) {
				return slices.ContainsFunc(x.Args, func(a ast.Expr) bool { return isOwner(a) || isText(a) })
			}
		case *ast.BasicLit:
			return isOwner(x)
		case *ast.Ident:
			if slices.Contains([]string{"GroupOf", "privateOwner"}, x.Name) {
				return true
			}
			c, ok := s.info.Uses[x].(*types.Const)
			return ok && isOwner(x) && !types.Identical(c.Type(), owner)
		case *ast.BinaryExpr:
			switch x.Op {
			case token.ADD:
				return isOwner(x)
			case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
				return isText(x.X) || isText(x.Y)
			}
		case *ast.AssignStmt:
			return x.Tok == token.ADD_ASSIGN && isOwner(x.Lhs[0])
		case *ast.IndexExpr:
			return isOwner(x.X) || isText(x.X)
		case *ast.SliceExpr:
			return isOwner(x.X) || isText(x.X)
		case *ast.RangeStmt:
			return isOwner(x.X)
		case *ast.SwitchStmt:
			return x.Tag != nil && isText(x.Tag)
		}
		return false
	})
	holdTo(t, ownerFile, found, map[string]int{}, "an owner treated as text (converted to or from a string, compared with one, taken apart or put together)",
		"Make an owner with taskmodel.SharedOwner, UserOwner(name), SpaceOwner(group), PrivateSpaceOwner(user, space), or ParseOwner(text) for one read from text, "+
			"and ask it: Shared(), User(), Space(), Group(), Personal(), Private(); compare two owners with ==. Write one with String() only where text is "+
			"wanted (a key, a message). Who sees an owner's tasks is OwnerPlace(owner)'s to say, in go/internal/access/place.go. "+
			"What no method answers yet becomes a method of Owner in internal/taskmodel/owner.go.")
}

// ownerFile: the file that knows how an owner is written, as the source
// names it (readTypedSource).
var ownerFile = []string{"internal/taskmodel/owner.go"}

// readTypedSource: the package's source but its tests, and that of every
// package in go/internal/ it imports (and those import), parsed and
// type-checked together, so that a type of one (taskmodel.Owner) is known
// in the others: a file of the package by its name, one of go/internal/ by
// its path from go/ ("internal/taskfiles/lists.go"). Every other package
// (the standard library, the modules go.mod requires) is type-checked from
// its source too (go/importer's "source"), so that what goes through one
// keeps its type (slices.Contains(owners, "alice"): the "alice" is an
// owner). Files are taken as go build takes them (build constraints: the
// system, cgo, GOEXPERIMENT). Every type error fails the test: a name left
// unresolved would let anything pass. owner: the type taskmodel.Owner.
//
// The source is read and checked once for a test run, by the first guard
// that asks, and the guards after it are handed the same: checking it is
// most of what such a guard takes, and none of them changes what it reads.
// A first reading that failed fails each of them.
func readTypedSource(t *testing.T) (*source, types.Type) {
	t.Helper()
	typedSource.once.Do(func() { typedSource.s, typedSource.owner, typedSource.im = checkTypedSource(t) })
	if typedSource.s == nil {
		t.Fatal("the source couldn't be read and type-checked (the first guard to ask says why)")
	}
	c := *typedSource.s // the maps stay shared and are only read; t and known are the asking test's
	c.t, c.known = t, map[string]bool{}
	return &c, typedSource.owner
}

// typedSource: what readTypedSource read, for the guards after the first.
var typedSource struct {
	once  sync.Once
	s     *source
	owner types.Type
	im    *internalImporter // its packages, for TestTheStoreIsReachedThroughTheWiki
}

// readTaggedSource: readTypedSource's reading of the build with the tag
// sqlitestore (go/sqlitestore.go and the SQLite store, which Zonewiki's
// own build leaves out), read once for a test run as that is; for the
// guards that hold the tagged build too.
func readTaggedSource(t *testing.T) *source {
	t.Helper()
	taggedSource.once.Do(func() { taggedSource.s, _, _ = checkTypedSource(t, "sqlitestore") })
	if taggedSource.s == nil {
		t.Fatal("the tagged build's source couldn't be read and type-checked (the first guard to ask says why)")
	}
	c := *taggedSource.s
	c.t, c.known = t, map[string]bool{}
	return &c
}

// taggedSource: what readTaggedSource read.
var taggedSource struct {
	once sync.Once
	s    *source
}

// checkTypedSource does readTypedSource's reading and checking, of the
// build with tags (none: Zonewiki's own).
func checkTypedSource(t *testing.T, tags ...string) (*source, types.Type, *internalImporter) {
	t.Helper()
	s := &source{fset: token.NewFileSet(), files: map[string]*ast.File{}, info: &types.Info{
		Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}, Types: map[ast.Expr]types.TypeAndValue{}}}
	ctx := build.Default
	ctx.BuildTags = append(slices.Clone(ctx.BuildTags), tags...)
	im := &internalImporter{s: s, t: t, ctx: &ctx, pkgs: map[string]*types.Package{}, std: importer.ForCompiler(s.fset, "source", nil)}
	if len(tags) > 0 {
		im.std = driverExports{importer.ForCompiler(s.fset, "source", nil), importer.ForCompiler(s.fset, "gc", driverExport)}
	}
	files := im.parse(".")
	conf := types.Config{Importer: im, Error: im.failed}
	s.pkg, _ = conf.Check("main", s.fset, files, s.info)
	if len(im.errs) > 0 {
		t.Fatalf("the source didn't type-check (%d errors), so the guard can't tell an owner by its type:\n%s",
			len(im.errs), strings.Join(im.errs[:min(len(im.errs), 10)], "\n"))
	}
	model := im.pkgs["zonewiki/internal/taskmodel"]
	s.wiki = im.pkgs["zonewiki/internal/wiki"]
	s.store = im.pkgs["zonewiki/internal/store"]
	s.access = im.pkgs["zonewiki/internal/access"]
	s.content = im.pkgs["zonewiki/internal/content"]
	s.shared = im.pkgs["zonewiki/internal/shared"]
	s.tasks = im.pkgs["zonewiki/internal/tasks"]
	s.pages = im.pkgs["zonewiki/internal/pages"]
	s.search = im.pkgs["zonewiki/internal/search"]
	s.news = im.pkgs["zonewiki/internal/news"]
	s.spaces = im.pkgs["zonewiki/internal/spaces"]
	s.mcp = im.pkgs["zonewiki/internal/mcp"]
	s.web = im.pkgs["zonewiki/internal/web"]
	s.place = im.pkgs["zonewiki/internal/place"]
	s.people = im.pkgs["zonewiki/internal/people"]
	s.pagefiles = im.pkgs["zonewiki/internal/pagefiles"]
	if s.pkg == nil || model == nil || model.Scope().Lookup("Owner") == nil || s.files[ownerFile[0]] == nil ||
		im.pkgs["zonewiki/internal/taskfiles"] == nil || s.wiki == nil || s.store == nil || s.access == nil || s.content == nil || s.shared == nil || s.pages == nil || s.tasks == nil || s.search == nil || s.news == nil || s.spaces == nil || s.mcp == nil || s.web == nil || s.place == nil || s.people == nil || s.pagefiles == nil || s.function("OwnerPlace") == nil ||
		s.pkg.Imports() == nil || len(s.info.Types) == 0 {
		t.Fatal("the packages' names weren't resolved: the guard would pass whatever the source says")
	}
	return s, model.Scope().Lookup("Owner").Type(), im
}

// driverExports: the source importer, but for the SQLite driver's
// modules (sqliteDriverModules' modernc.org), whose types come from their
// export data (gc): read from source, the driver and its libc take most of
// a guard's time, and only their types are wanted.
type driverExports struct{ source, gc types.Importer }

func (d driverExports) Import(p string) (*types.Package, error) {
	if strings.HasPrefix(p, "modernc.org/") {
		return d.gc.Import(p)
	}
	return d.source.Import(p)
}

// driverExport: the export data of the package p, built by the go command
// with the tag sqlitestore.
func driverExport(p string) (io.ReadCloser, error) {
	out, err := exec.Command("go", "list", "-tags", "sqlitestore", "-export", "-f", "{{.Export}}", "--", p).Output()
	if err != nil {
		return nil, fmt.Errorf("go list -export %s: %w", p, err)
	}
	return os.Open(strings.TrimSpace(string(out)))
}

// internalImporter: a package of go/internal/ from its source, checked into
// the one source; any other package from its source by go/importer (std),
// apart from it: only its types are wanted.
type internalImporter struct {
	s    *source
	t    *testing.T
	ctx  *build.Context // the build whose files are taken (its tags); nil: build.Default
	pkgs map[string]*types.Package
	std  types.Importer
	errs []string
}

func (im *internalImporter) Import(p string) (*types.Package, error) {
	if pkg := im.pkgs[p]; pkg != nil {
		return pkg, nil
	}
	dir, ok := strings.CutPrefix(p, "zonewiki/")
	if !ok {
		pkg, err := im.std.Import(p)
		if err != nil {
			im.t.Fatalf("the package %s couldn't be type-checked from its source: %v", p, err)
		}
		im.pkgs[p] = pkg
		return pkg, nil
	}
	conf := types.Config{Importer: im, Error: im.failed}
	pkg, _ := conf.Check(p, im.s.fset, im.parse(dir), im.s.info)
	im.pkgs[p] = pkg
	return pkg, nil
}

// failed: a type error of the source, kept for readTypedSource.
func (im *internalImporter) failed(err error) { im.errs = append(im.errs, fmt.Sprint(err)) }

// parse: the files of the folder dir (relative to go/) but its tests, those
// go build takes (the importer's build context's MatchFile), each kept in the source under
// its path from go/.
func (im *internalImporter) parse(dir string) []*ast.File {
	names, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	var files []*ast.File
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		ctx := im.ctx
		if ctx == nil {
			ctx = &build.Default
		}
		if match, err := ctx.MatchFile(dir, filepath.Base(name)); err != nil {
			im.t.Fatal(err)
		} else if !match {
			continue
		}
		f, err := parser.ParseFile(im.s.fset, name, nil, 0)
		if err != nil {
			im.t.Fatal(err)
		}
		im.s.files[filepath.ToSlash(name)] = f
		files = append(files, f)
	}
	if len(files) == 0 {
		im.t.Fatalf("no Go files in %s: the guard would read nothing there", dir)
	}
	return files
}
