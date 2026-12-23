package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// sqliteStoreFolder, sqliteMainFile: the SQLite store's package and the
// one file of package main that names it, built only with the tag
// sqlitestore. That no other build holds the driver is
// scripts/released-modules.sh's to say, of the program ./run.sh test
// builds and of each release's; what the tagged files import of Zonewiki,
// checkLayerFolderWithTests' (access_guard_test.go).
const (
	sqliteStoreFolder = "internal/sqlitestore"
	sqliteMainFile    = "sqlitestore.go"
)

// TestTheSQLiteStoreNamesOfPagefilesNewlinesAlone: no file of the SQLite
// store reaches pagefiles' disk half, whose writes the store's
// transactions don't know of (sqlitePagefilesPure).
func TestTheSQLiteStoreNamesOfPagefilesNewlinesAlone(t *testing.T) {
	names, _ := filepath.Glob(sqliteStoreFolder + "/*.go")
	fset, naming := token.NewFileSet(), 0
	for _, name := range names {
		f, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if sqlitePagefilesPure(t, fset, f) {
			naming++
		}
	}
	if naming == 0 {
		t.Fatalf("none of the %d files of %s imports pagefiles: the guard reads nothing", len(names), sqliteStoreFolder)
	}
}

// sqliteMainMayImport: what sqliteMainFile imports of Zonewiki, though
// the access guard can't read it (built with the tag only): the store it
// opens, the storage interface its opener names, and package store, whose
// Opener it hands main (store.UseStore, called in a file every build
// reads).
var sqliteMainMayImport = map[string]bool{
	"zonewiki/" + sqliteStoreFolder: true,
	"zonewiki/internal/storage":     true,
	"zonewiki/internal/store":       true,
}

// sqliteMayImport: whether the store's file path may import p of
// Zonewiki: the store itself, or what storageLayerImports names for its
// folder (a test also storageLayerTestImports').
func sqliteMayImport(path, p string) bool {
	return p == "zonewiki/"+sqliteStoreFolder || storageLayerImports[sqliteStoreFolder][p] != "" ||
		strings.HasSuffix(path, "_test.go") && storageLayerTestImports[sqliteStoreFolder][p] != ""
}

// sqliteTaggedTestMayImport: name, a test file of the folder dir that
// begins with //go:build sqlitestore, may import p: the store, the
// storage interface, layouttest (the layout's paths, which reach no wiki), the store and storetest (whose opener the test
// sets, storetest.UseStore, main's store.UseStore, so that its wikis are
// kept in SQLite: store.NewIn, wiki.NewWikiIn), or the
// package under test (dir's own; the root's, what sqliteMainFile
// imports, sqliteMainMayImport): it opens the SQLite store for the
// package's tests, and holds nothing else that
// could reach a wiki.
func sqliteTaggedTestMayImport(t *testing.T, dir, name, p string) bool {
	t.Helper()
	own := p == "zonewiki/"+dir || dir == "." && sqliteMainMayImport[p] // the root's: sqliteMainFile's own imports
	if !strings.HasSuffix(name, "_test.go") || p != "zonewiki/"+sqliteStoreFolder && p != "zonewiki/internal/storage" && p != "zonewiki/internal/store" && p != "zonewiki/internal/store/storetest" && p != "zonewiki/internal/layouttest" && !own {
		return false
	}
	f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly|parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	return sqliteTagged(f)
}

// sqliteTagged: whether f's comments before its package clause hold the
// line //go:build sqlitestore, alone (no other term).
func sqliteTagged(f *ast.File) bool {
	for _, g := range f.Comments {
		if g.Pos() > f.Package {
			break
		}
		for _, c := range g.List {
			if c.Text == "//go:build sqlitestore" {
				return true
			}
		}
	}
	return false
}

// sqlitePagefilesPure: f, a file of the store, names of pagefiles only
// its pure half's line ends (Newlines): the typed guards don't read the
// store, so its reach into pagefiles' disk half is held here. pagefiles
// is known by its import path, under every name the file imports it by:
// a dot import, which would name its functions bare, fails. It says whether
// f imports pagefiles.
func sqlitePagefilesPure(t *testing.T, fset *token.FileSet, f *ast.File) bool {
	t.Helper()
	names := map[string]bool{} // every name the file imports pagefiles under
	for _, imp := range f.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p != "zonewiki/internal/pagefiles" {
			continue
		}
		name := "pagefiles"
		if imp.Name != nil {
			name = imp.Name.Name
		}
		if name == "." {
			t.Errorf("%s: pagefiles imported with a dot in the SQLite store: its names would be bare, and the guard couldn't tell them. Import it by its name.", fset.Position(imp.Pos()))
		}
		names[name] = true
	}
	if len(names) == 0 {
		return false
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if x, ok := sel.X.(*ast.Ident); ok && x.Name != "_" && x.Name != "." && names[x.Name] && sel.Sel.Name != "Newlines" {
				t.Errorf("%s: pagefiles.%s in the SQLite store, which may name of pagefiles only Newlines (its pure half's line ends).", fset.Position(sel.Pos()), sel.Sel.Name)
			}
		}
		return true
	})
	return true
}
