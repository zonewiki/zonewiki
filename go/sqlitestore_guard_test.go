package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// sqliteStoreFolder, sqliteMainFile, sqliteDriver: the SQLite store's
// package, the one file of package main that names it, and the driver's
// module, which only a build with the tag sqlitestore may hold.
const (
	sqliteStoreFolder = "internal/sqlitestore"
	sqliteMainFile    = "sqlitestore.go"
	sqliteDriver      = "modernc.org/sqlite"
)

// TestOnlyTheTaggedBuildHasTheDriver: every file of sqliteStoreFolder, its
// tests too, and sqliteMainFile begin with //go:build sqlitestore, and
// they alone import the store, the driver or another module it pulls in
// (sqliteDriverModules), or write the driver's import path in a string; the
// store imports of Zonewiki only what storageLayerImports names for it,
// since the typed guards don't read it. So Zonewiki's own build (no tag) links neither
// and its go.mod naming the driver changes no byte of the binary. Every Go
// file of go/ is parsed as it is (go/parser), whatever its build tags, as
// TestOnlyTheMatrixBuildHasAFaultPoint does: the typed guards read only
// what go build takes, testdata/ too. ./run.sh binaries checks the built binaries too
// (go version -m names no module but goldmark and x/text).
func TestOnlyTheTaggedBuildHasTheDriver(t *testing.T) {
	fset, seen, mods := token.NewFileSet(), map[string]bool{}, sqliteDriverModules(t)
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != "." && strings.HasPrefix(d.Name(), ".") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		path = filepath.ToSlash(path)
		mayName := path == sqliteMainFile || strings.HasPrefix(path, sqliteStoreFolder+"/")
		if mayName {
			seen[path] = true
			if !sqliteTagged(f) {
				t.Errorf("%s doesn't begin with //go:build sqlitestore: Zonewiki's own build would hold the SQLite store.", path)
			}
		}
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			if mayName && path != sqliteMainFile && strings.HasPrefix(p, "zonewiki/") && !sqliteMayImport(path, p) {
				t.Errorf("%s imports %s: the store imports of Zonewiki only what storageLayerImports names for it (its tests also storageLayerTestImports'), since the typed guards (layers, access) don't read a file built only with the tag.", fset.Position(imp.Pos()), p)
			}
			if sqliteNamed(p, mods) {
				seen[path+" "+p] = true
				if !mayName {
					t.Errorf("%s imports %s: only %s and %s may, under //go:build sqlitestore.", fset.Position(imp.Pos()), p, sqliteMainFile, sqliteStoreFolder)
				}
			}
		}
		if mayName || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING && strings.Contains(lit.Value, sqliteDriver) {
				t.Errorf("%s: %s names the driver outside %s and %s.", fset.Position(lit.Pos()), lit.Value, sqliteMainFile, sqliteStoreFolder)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !seen[sqliteMainFile+" zonewiki/"+sqliteStoreFolder] || !seen[sqliteStoreFolder+"/open.go "+sqliteDriver] {
		t.Fatalf("%s doesn't import the store, or %s/open.go the driver (%v): the guard would pass whatever the source says. Name the files that do.", sqliteMainFile, sqliteStoreFolder, seen)
	}
}

// sqliteMayImport: whether the store's file path may import p of
// Zonewiki: the store itself, or what storageLayerImports names for its
// folder (a test also storageLayerTestImports').
func sqliteMayImport(path, p string) bool {
	return p == "zonewiki/"+sqliteStoreFolder || storageLayerImports[sqliteStoreFolder][p] != "" ||
		strings.HasSuffix(path, "_test.go") && storageLayerTestImports[sqliteStoreFolder][p] != ""
}

// sqliteNamed: whether an import path is a package of one of mods (the
// driver's modules), or the store.
func sqliteNamed(p string, mods []string) bool {
	for _, m := range mods {
		if p == m || strings.HasPrefix(p, m+"/") {
			return true
		}
	}
	return p == "zonewiki/"+sqliteStoreFolder
}

// sqliteDriverModules: the modules go.mod names that a released binary
// may not link, every one but scripts/released-modules.sh's ALLOWED: the
// driver and what it pulls in (modernc.org/libc …). Fails where either
// file can't be read, or the list misses the driver or its libc.
func sqliteDriverModules(t *testing.T) []string {
	t.Helper()
	gomod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile("../scripts/released-modules.sh")
	if err != nil {
		t.Fatal(err)
	}
	allowed := regexp.MustCompile(`(?m)^ALLOWED="([^"]+)"$`).FindSubmatch(script)
	if allowed == nil {
		t.Fatal(`scripts/released-modules.sh has no line ALLOWED="…": the guard can't tell the driver's modules from the release's`)
	}
	var mods []string
	for _, m := range regexp.MustCompile(`(?m)^(?:require )?\t?(\S+) v\d\S*`).FindAllSubmatch(gomod, -1) {
		if name := string(m[1]); !strings.Contains(" "+string(allowed[1])+" ", " "+name+" ") {
			mods = append(mods, name)
		}
	}
	if !slices.Contains(mods, sqliteDriver) || !slices.Contains(mods, "modernc.org/libc") {
		t.Fatalf("go.mod's modules beyond the release's are %v, without %s or modernc.org/libc: the guard would pass an import of them", mods, sqliteDriver)
	}
	return mods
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
