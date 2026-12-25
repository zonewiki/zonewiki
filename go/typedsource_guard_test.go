package main

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// readTypedSource: the package's source but its tests, and that of every
// package in go/internal/ it imports (and those import), parsed and
// type-checked together, so that a type of one (taskmodel.Owner) is known
// in the others: a file of the package by its name, one of go/internal/ by
// its path from go/ ("internal/taskfiles/lists.go"). Every other package
// (the standard library, the modules go.mod requires) is type-checked from
// its source too (go/importer's "source"), so that what goes through one
// keeps its type (slices.Clone(owners)[0] is an owner). Files are taken
// as go build takes them (build constraints: the system, cgo,
// GOEXPERIMENT). Every type error fails the test: a name left unresolved
// would let anything pass.
//
// The source is read and checked once for a test run, by the first guard
// that asks, and the guards after it are handed the same: checking it is
// most of what such a guard takes, and none of them changes what it reads.
// A first reading that failed fails each of them.
func readTypedSource(t *testing.T) *source {
	t.Helper()
	typedSource.once.Do(func() { typedSource.s, typedSource.im = checkTypedSource(t) })
	if typedSource.s == nil {
		t.Fatal("the source couldn't be read and type-checked (the first guard to ask says why)")
	}
	c := *typedSource.s // the maps stay shared and are only read; t and known are the asking test's
	c.t, c.known = t, map[string]bool{}
	return &c
}

// typedSource: what readTypedSource read, for the guards after the first.
var typedSource struct {
	once sync.Once
	s    *source
	im   *internalImporter // its packages, for TestTheStoreIsReachedThroughTheWiki
}

// readTaggedSource: readTypedSource's reading of the build with the tag
// sqlitestore (go/sqlitestore.go and the SQLite store, which Zonewiki's
// own build leaves out), read once for a test run as that is; for the
// guards that hold the tagged build too.
func readTaggedSource(t *testing.T) *source {
	t.Helper()
	taggedSource.once.Do(func() { taggedSource.s, _ = checkTypedSource(t, "sqlitestore") })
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

// testedFolder: a folder type-checked with its tests
// (checkLayerFolderWithTests), and the files read for it by their paths
// from go/ (its own, and those of packages first imported there).
type testedFolder struct {
	info  *types.Info
	files map[string]*ast.File
}

// testedFolders: what readTestedFolder read, for the guards after the first.
var testedFolders struct {
	im     *internalImporter
	byRead map[string]*testedFolder // by the folder and the files taken of it
}

// readTestedFolder: dir type-checked with its tests and the files of tags,
// against readTypedSource's packages, once for a test run: a guard that
// asks for the same files of dir is handed the same, and only reads it. A
// folder in which the tags take other files (faultpoints) is read for each
// choice. A reading that failed isn't kept, and its type errors fail every
// later one (internalImporter's errs).
func readTestedFolder(t *testing.T, dir string, tags ...string) *testedFolder {
	t.Helper()
	im := testedImporter(t)
	ctx := build.Default
	ctx.BuildTags = append(slices.Clone(ctx.BuildTags), tags...)
	names, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	key := dir
	for _, name := range names {
		if match, err := ctx.MatchFile(dir, filepath.Base(name)); err != nil {
			t.Fatal(err)
		} else if match {
			key += "\n" + name
		}
	}
	if folder := testedFolders.byRead[key]; folder != nil {
		return folder
	}
	im.s.files = map[string]*ast.File{}
	folder := &testedFolder{info: checkLayerFolderWithTests(t, im, dir, tags...), files: im.s.files}
	testedFolders.byRead[key] = folder
	return folder
}

// testedImporter: the packages readTestedFolder's folders are checked
// against, readTypedSource's and those only tests import; a failed import
// fails t.
func testedImporter(t *testing.T) *internalImporter {
	t.Helper()
	readTypedSource(t)
	if testedFolders.im == nil {
		typed := typedSource.im
		testedFolders.im = &internalImporter{pkgs: maps.Clone(typed.pkgs), std: typed.std,
			s: &source{fset: typed.s.fset, files: map[string]*ast.File{}, info: &types.Info{}}}
		testedFolders.byRead = map[string]*testedFolder{}
	}
	testedFolders.im.t = t
	return testedFolders.im
}

// checkTypedSource does readTypedSource's reading and checking, of the
// build with tags (none: Zonewiki's own).
func checkTypedSource(t *testing.T, tags ...string) (*source, *internalImporter) {
	t.Helper()
	s := &source{fset: token.NewFileSet(), files: map[string]*ast.File{}, info: &types.Info{
		Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}, Types: map[ast.Expr]types.TypeAndValue{}}}
	ctx := build.Default
	ctx.BuildTags = append(slices.Clone(ctx.BuildTags), tags...)
	im := &internalImporter{s: s, t: t, ctx: &ctx, pkgs: map[string]*types.Package{}, std: importer.ForCompiler(s.fset, "source", nil)}
	if len(tags) > 0 {
		im.std = driverExports{importer.ForCompiler(s.fset, "source", nil), importer.ForCompiler(s.fset, "gc", driverExport)}
	}
	s.im = im
	files := im.parse(".")
	conf := types.Config{Importer: im, Error: im.failed}
	s.pkg, _ = conf.Check("main", s.fset, files, s.info)
	if len(im.errs) > 0 {
		t.Fatalf("the source didn't type-check (%d errors), so the guards can't tell a name by its type:\n%s",
			len(im.errs), strings.Join(im.errs[:min(len(im.errs), 10)], "\n"))
	}
	s.wiki = im.pkgs["zonewiki/internal/wiki"]
	s.store = im.pkgs["zonewiki/internal/store"]
	s.access = im.pkgs["zonewiki/internal/access"]
	s.content = im.pkgs["zonewiki/internal/content"]
	s.shared = im.pkgs["zonewiki/internal/shared"]
	s.tasks = im.pkgs["zonewiki/internal/tasks"]
	s.taskfiles = im.pkgs["zonewiki/internal/taskfiles"]
	s.pages = im.pkgs["zonewiki/internal/pages"]
	s.search = im.pkgs["zonewiki/internal/search"]
	s.news = im.pkgs["zonewiki/internal/news"]
	s.spaces = im.pkgs["zonewiki/internal/spaces"]
	s.mcp = im.pkgs["zonewiki/internal/mcp"]
	s.web = im.pkgs["zonewiki/internal/web"]
	s.place = im.pkgs["zonewiki/internal/place"]
	s.people = im.pkgs["zonewiki/internal/people"]
	s.pagefiles = im.pkgs["zonewiki/internal/pagefiles"]
	if s.pkg == nil || im.pkgs["zonewiki/internal/taskmodel"] == nil || im.pkgs["zonewiki/internal/taskfiles"] == nil || s.wiki == nil || s.store == nil || s.access == nil || s.content == nil || s.shared == nil || s.pages == nil || s.tasks == nil || s.search == nil || s.news == nil || s.spaces == nil || s.mcp == nil || s.web == nil || s.place == nil || s.people == nil || s.pagefiles == nil || s.function("OwnerPlace") == nil ||
		s.pkg.Imports() == nil || len(s.info.Types) == 0 {
		t.Fatal("the packages' names weren't resolved: the guard would pass whatever the source says")
	}
	return s, im
}

// driverExports: the source importer, but for the SQLite driver's
// modules (modernc.org's), whose types come from their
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
