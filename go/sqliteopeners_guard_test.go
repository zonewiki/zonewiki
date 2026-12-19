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

// TestEveryTestsSQLiteHookIsSet: each variable without a value that a
// test file of go/ declares at its package's top with sqlite in its name,
// any case, of a function type, a named type or a bool (writersSQLiteOpen,
// mcpSQLiteUse, web's suiteOnSQLite …: the tests on the SQLite store skip
// while it is unset), is set in a top-level func init of a test file of
// the same folder that only the tag sqlitestore builds: its plain name
// assigned something other than nil. Without that the SQLite variants
// skip in every build, the tagged run too, and nothing says so
// (2026-12-19: shared's, pages' and tasks' never ran). Every file is
// parsed whatever its tags.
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
				switch v.Type.(type) {
				case *ast.FuncType, *ast.Ident, *ast.SelectorExpr:
				default:
					continue
				}
				if len(v.Values) > 0 {
					continue
				}
				for _, n := range v.Names {
					if strings.Contains(strings.ToLower(n.Name), "sqlite") {
						declared[dir+" "+n.Name] = fset.Position(n.Pos())
					}
				}
			}
		}
		if !sqliteTagged(f) {
			return nil
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || fn.Name.Name != "init" || fn.Body == nil {
				continue
			}
			for _, st := range fn.Body.List {
				a, ok := st.(*ast.AssignStmt)
				if !ok || a.Tok != token.ASSIGN || len(a.Lhs) != len(a.Rhs) {
					continue
				}
				for i, l := range a.Lhs {
					l, ok := l.(*ast.Ident)
					if r, isNil := a.Rhs[i].(*ast.Ident); ok && !(isNil && r.Name == "nil") {
						set[dir+" "+l.Name] = true
					}
				}
			}
		}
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
			t.Errorf("%s: %s is set in no test file of its folder under //go:build sqlitestore: its tests on the SQLite store skip in every build. Set it by its name, to something other than nil, in a func init of a *_sqlite_test.go with that build line.", pos, strings.SplitN(k, " ", 2)[1])
		}
	}
}
