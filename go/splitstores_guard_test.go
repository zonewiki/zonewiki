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
// no server may do until a wiki is kept so from its start. Every Go file
// is read; a use is a selector named SplitStores, called or not (a method
// value), of any receiver (an embedding's too: pg.SplitStores), in a file
// not ending _test.go but splitStoresHelper, the tests' helper
// (wikitest.OnSpaceStores), which only tests import.
func TestOnlyTestsSplitStores(t *testing.T) {
	read := 0
	for _, dir := range goFolders(t) {
		files, err := filepath.Glob(dir + "/*.go")
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") || filepath.ToSlash(file) == splitStoresHelper {
				continue
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, file, nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			read++
			ast.Inspect(f, func(n ast.Node) bool {
				if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "SplitStores" {
					t.Errorf("%s: SplitStores outside a test: the stores a wiki is kept in are set as it starts, never changed under it", fset.Position(sel.Pos()))
				}
				return true
			})
		}
	}
	if read == 0 {
		t.Fatal("no Go file read: the guard would pass whatever the source says")
	}
}

// splitStoresHelper: the one file besides the tests that splits a wiki
// among stores: wikitest's OnSpaceStores, for the tests of every package.
const splitStoresHelper = "internal/wiki/wikitest/spacestores.go"
