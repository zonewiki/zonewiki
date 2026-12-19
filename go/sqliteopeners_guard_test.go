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

// TestEveryTestsSQLiteHookIsSet: each variable of a function type that a
// test file of go/ declares at its package's top with SQLite in its name
// (writersSQLiteOpen, mcpSQLiteUse …: the tests on the SQLite store skip
// while it is nil) is set in a test file of the same folder that only the
// tag sqlitestore builds. Without one the SQLite variants skip in every
// build, the tagged run too, and nothing says so (2026-12-19: shared's,
// pages' and tasks' never ran). Every file is parsed whatever its tags.
func TestEveryTestsSQLiteHookIsSet(t *testing.T) {
	fset := token.NewFileSet()
	declared := map[string]token.Position{} // folder + " " + name
	set := map[string]bool{}
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != "." && (strings.HasPrefix(d.Name(), ".") || d.Name() == "testdata") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		dir := filepath.ToSlash(filepath.Dir(path))
		for _, decl := range f.Decls {
			g, ok := decl.(*ast.GenDecl)
			if !ok || g.Tok != token.VAR {
				continue
			}
			for _, spec := range g.Specs {
				v := spec.(*ast.ValueSpec)
				if _, isFunc := v.Type.(*ast.FuncType); !isFunc || len(v.Values) > 0 {
					continue
				}
				for _, n := range v.Names {
					if strings.Contains(n.Name, "SQLite") {
						declared[dir+" "+n.Name] = fset.Position(n.Pos())
					}
				}
			}
		}
		if !sqliteTagged(f) {
			return nil
		}
		ast.Inspect(f, func(n ast.Node) bool {
			a, ok := n.(*ast.AssignStmt)
			if !ok || a.Tok != token.ASSIGN {
				return true
			}
			for _, l := range a.Lhs {
				switch l := l.(type) {
				case *ast.Ident:
					set[dir+" "+l.Name] = true
				case *ast.SelectorExpr:
					set[dir+" "+l.Sel.Name] = true
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(declared) == 0 {
		t.Fatal("no test declares a SQLite hook: the guard reads nothing")
	}
	for k, pos := range declared {
		if !set[k] {
			t.Errorf("%s: %s is set in no test file of its folder under //go:build sqlitestore: its tests on the SQLite store skip in every build. Set it in an init of a *_sqlite_test.go with that build line.", pos, strings.SplitN(k, " ", 2)[1])
		}
	}
}
