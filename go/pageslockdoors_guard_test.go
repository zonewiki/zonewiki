package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// pagesLockDoors: where the page writes' lock may be taken
// (Shared.WithPagesLocked): the doors, which hand its value (PagesHeld)
// down to what writes pages, package web and package main (this folder's
// own files), and the wiki's start, which writes the home page before
// any door is open. A layer below takes no lock of its own: it is handed
// the value, a parameter of each of its writes.
var pagesLockDoors = []string{"internal/web/", "internal/wiki/startup.go"}

// pagesLockFree: what may name it beside the doors: its own package's
// declaration (go/internal/shared/pagesheld.go, which declares it and
// isn't a use) and sharedtest, the tests' way to hold the lock.
var pagesLockFree = []string{"internal/shared/pagesheld.go", "internal/shared/sharedtest/"}

// TestOnlyTheDoorsTakeThePagesLock: no Go file go build takes (tests
// aren't counted, nor testdata) names WithPagesLocked as a selector
// (x.WithPagesLocked, a call or a method value) outside pagesLockDoors,
// this folder's package main and pagesLockFree. It reads every file by
// syntax, whatever its build tags, so a file of another system or of a
// tag is seen too. What it doesn't see: the lock reached by another name
// (an interface's method of another name the Shared's satisfies, a
// function value handed up from a door), or by reflection.
func TestOnlyTheDoorsTakeThePagesLock(t *testing.T) {
	doors := 0
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		p = filepath.ToSlash(p)
		if d.IsDir() && (p == "testdata" || strings.HasSuffix(p, "/testdata") || p == "vendor") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || pagesLockAllowed(p, pagesLockFree) {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		door := !strings.Contains(p, "/") && f.Name.Name == "main" || pagesLockAllowed(p, pagesLockDoors)
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "WithPagesLocked" {
				if door {
					doors++
				} else {
					t.Errorf("%s: takes the page writes' lock (WithPagesLocked), which only a door does (%s, package main): "+
						"take a PagesHeld as the first parameter instead, from the door that calls it", p, strings.Join(pagesLockDoors, ", "))
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if doors == 0 {
		t.Error("no door takes the page writes' lock: the walk read nothing, or the lock is taken by another name now")
	}
}

// pagesLockAllowed: p is one of the paths listed, or under one of the
// folders (ending in /).
func pagesLockAllowed(p string, listed []string) bool {
	for _, l := range listed {
		if p == l || strings.HasSuffix(l, "/") && strings.HasPrefix(p, l) {
			return true
		}
	}
	return false
}
