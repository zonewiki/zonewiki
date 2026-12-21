package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// Only tests split the wiki among stores (store.Store's SplitStores):
// it changes the stores under a running wiki, reopening its pages, which
// no server may do until a wiki is kept so from its start. Only tests
// put pages in by hand (store.Store's PagesByHand): it writes with no
// access check, author, hook or page lock, and on SQLite closes the pages
// under a running wiki. Every Go file is read; a use is a selector named
// as a key of testsOnly, called or not (a method value), of any receiver
// (an embedding's too: pg.SplitStores), in a file not ending _test.go but
// the name's helper, which only tests import.
func TestOnlyTestsSplitStores(t *testing.T) {
	read := 0
	for _, dir := range goFolders(t) {
		files, err := filepath.Glob(dir + "/*.go")
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, file, nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			read++
			ast.Inspect(f, func(n ast.Node) bool {
				if sel, ok := n.(*ast.SelectorExpr); ok {
					if helper, kept := testsOnly[sel.Sel.Name]; kept && filepath.ToSlash(file) != helper {
						t.Errorf("%s: %s outside a test: only tests may change a wiki's stores or put pages in by hand under it", fset.Position(sel.Pos()), sel.Sel.Name)
					}
				}
				return true
			})
		}
	}
	if read == 0 {
		t.Fatal("no Go file read: the guard would pass whatever the source says")
	}
}

// testsOnly: each tests-only method and the one file besides the tests
// that may call it, the helper the tests of every package share:
// wikitest's OnSpaceStores splits a wiki among stores; wikitest's New and
// ImportOpWiki put a test's pages in by hand.
var testsOnly = map[string]string{
	"SplitStores": "internal/wiki/wikitest/spacestores.go",
	"PagesByHand": "internal/wiki/wikitest/wikitest.go",
}
