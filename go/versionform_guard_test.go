package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// versionFormGitOnly: the files that may still ask history.ShaRE, each
// with why: what only the git store reads (its own history below the
// store, an imported repository's state).
var versionFormGitOnly = map[string]string{
	"transferstate.go": "an imported git repository's watch marks: the transfer commands are git's alone (Caps.Transfer)",
}

// A version a person or an assistant hands in (a URL's, a tool's
// argument, a mark's) is asked of the wiki's store's form
// (storage.VersionForm, Shared.Version, Shared.PageVersion) before it reaches the
// history, never of git's alone (history.ShaRE): a store that names its
// versions otherwise (the SQLite store's decimal ids) would have every
// revision, diff and restore refused. Only the history package itself,
// the store's git side (internal/store) and versionFormGitOnly may.
func TestVersionsHandedInAreAskedOfTheStore(t *testing.T) {
	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != "." && (strings.HasPrefix(d.Name(), ".") || path == filepath.Join("internal", "history") || path == filepath.Join("internal", "store")) {
			return fs.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || versionFormGitOnly[path] != "" {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		name := ""
		for _, imp := range f.Imports {
			if p, _ := strconv.Unquote(imp.Path.Value); p == "zonewiki/internal/history" {
				name = "history"
				if imp.Name != nil {
					name = imp.Name.Name
				}
			}
		}
		if name == "" {
			return nil
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "ShaRE" {
				if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == name {
					t.Errorf("%s: a version handed in is asked of the store's form (storage.VersionForm, Shared.Version, Shared.PageVersion), not of git's (history.ShaRE)", fset.Position(sel.Pos()))
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
