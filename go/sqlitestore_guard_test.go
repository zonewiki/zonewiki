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
// (sqliteDriverModules), but for a test file under the same tag that
// opens the store (sqliteTaggedTestOpens), or write the driver's import path in a string; the
// store imports of Zonewiki only what storageLayerImports names for it,
// since the typed guards don't read it. So Zonewiki's own build (no tag) links neither
// and its go.mod naming the driver changes no byte of the binary. Every Go
// file of go/ is parsed as it is (go/parser), whatever its build tags, as
// TestOnlyTheMatrixBuildHasAFaultPoint does: the typed guards read only
// what go build takes, testdata/ too. ./run.sh binaries checks the built binaries too
// (go version -m names no module but goldmark, x/text and x/sys).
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
				if !mayName && !sqliteTaggedTestOpens(path, p, f) {
					t.Errorf("%s imports %s: only %s and %s may, under //go:build sqlitestore.", fset.Position(imp.Pos()), p, sqliteMainFile, sqliteStoreFolder)
				}
			}
		}
		if mayName {
			sqlitePagefilesPure(t, fset, f)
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

// sqliteTaggedTestOpens: path is a test file beginning with //go:build
// sqlitestore that imports the store p (never the driver): a package's
// tests run on the SQLite store under the tag (taskfiles'
// tasksfilesstore_sqlite_test.go), which no build of Zonewiki takes.
func sqliteTaggedTestOpens(path, p string, f *ast.File) bool {
	return strings.HasSuffix(path, "_test.go") && p == "zonewiki/"+sqliteStoreFolder && sqliteTagged(f)
}

// sqliteTaggedTestMayImport: name, a test file of the folder dir that
// begins with //go:build sqlitestore, may import p: the store, the
// storage interface, layouttest (the layout's paths, which reach no wiki), the store and storetest (whose opener the test
// sets, storetest.UseStore, main's store.UseStore, so that its wikis are
// kept in SQLite: store.NewIn, wiki.NewWikiIn), or the
// package under test (dir's own; the root's, what sqliteMainFile
// imports, sqliteMainMayImport): it opens the SQLite store for the
// package's tests (sqliteTaggedTestOpens), and holds nothing else that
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

// sqlitePagefilesPure: f, a file of the store, names of pagefiles only
// its pure half's line ends (Newlines): the typed guards don't read the
// store, so its reach into pagefiles' disk half is held here. pagefiles
// is known by its import path, under every name the file imports it by:
// a dot import, which would name its functions bare, fails.
func sqlitePagefilesPure(t *testing.T, fset *token.FileSet, f *ast.File) {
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
		return
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if x, ok := sel.X.(*ast.Ident); ok && x.Name != "_" && x.Name != "." && names[x.Name] && sel.Sel.Name != "Newlines" {
				t.Errorf("%s: pagefiles.%s in the SQLite store, which may name of pagefiles only Newlines (its pure half's line ends).", fset.Position(sel.Pos()), sel.Sel.Name)
			}
		}
		return true
	})
}

// onlyYetToday: storagetest's onlyYet as it is, line by line: the
// operations a store lacks yet, a list that only gets shorter.
var onlyYetToday = map[string]int{}

// TestStoresLackOnlyWhatOnlyYetSaid: storagetest's onlyYet (an operation
// of storage.Store a store lacks, and the piece that brings it) holds no
// line onlyYetToday doesn't: RunStore fails a line whose operation the
// store has, this a line that is new. Read with go/parser.
func TestStoresLackOnlyWhatOnlyYetSaid(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "internal/storage/storagetest/land.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string][]string{}
	ast.Inspect(f, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok || len(spec.Names) != 1 || spec.Names[0].Name != "onlyYet" || len(spec.Values) != 1 {
			return true
		}
		lit, ok := spec.Values[0].(*ast.CompositeLit)
		if !ok {
			t.Fatalf("%s: onlyYet is no map literal: the guard can't read it", fset.Position(spec.Pos()))
		}
		for _, el := range lit.Elts {
			kv := el.(*ast.KeyValueExpr)
			key, _ := strconv.Unquote(kv.Key.(*ast.BasicLit).Value)
			piece, _ := strconv.Unquote(kv.Value.(*ast.BasicLit).Value)
			found[key] = append(found[key], piece)
		}
		return false
	})
	if len(found) == 0 && len(onlyYetToday) != 0 {
		t.Fatal("no onlyYet in storagetest/land.go: the guard would pass whatever the source says")
	}
	holdTo(t, nil, found, onlyYetToday, "an operation of storage.Store a store lacks yet (storagetest's onlyYet)",
		"Give the store the operation and its contract (storagetest.RunStore) rather than a line on onlyYet.")
}
