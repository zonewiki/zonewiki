package guards

import (
	"go/ast"
	"go/parser"
	"go/token"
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
// Zonewiki: what its row of layers lists.
func sqliteMayImport(path, p string) bool {
	return layerRefuses(layerOf(sqliteStoreFolder), strings.TrimPrefix(p, "zonewiki/"), strings.HasSuffix(path, "_test.go")) == ""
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
	f, err := parseGo(token.NewFileSet(), name, parser.ImportsOnly|parser.ParseComments)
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
