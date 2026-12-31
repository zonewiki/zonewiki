package guards

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Zonewiki's Go code is packages whose imports point down only, so that
// what each holds can be read, tested and changed without those above it.
// layers says each package's level; what a package is, its doc.go. Two of
// one level (pages and tasks, news and search) import neither the other.
// Most imports up the compiler refuses as a cycle; the levels refuse one
// before the cycle is there. What a lower package needs of one above is
// handed to it (render.Env, semantic.Source, the store's and the tasks'
// hooks).
//
// HTTP is the web's: an operation or a tool is handed what it needs of a
// request (who asks, the form's values) and says what it did or why it
// refused; the web's handler reads the request and writes the response.

// layerRow: a package under go/ and what it may import of Zonewiki.
type layerRow struct {
	dir   string // from go/, "." for package main, "zonefiles" for the module's own (public/, docs/)
	level int    // it imports packages of a lower level only
	// testsOnly: made for tests: only tests, and other packages made for
	// them, import it.
	testsOnly bool
	// http: the names of net/http its files but the tests may use, "*" for
	// all; empty: nothing of it imports net/http.
	http []string
	// by: the only packages whose files, tests too, import it; nil: any.
	by []string
	// not: what its code (not its tests) may not import though it is lower,
	// since that would pass an access question by, or, in a row with noFiles,
	// read or write files for it.
	not []string
	// only: all it may import, its tests testsToo besides; nil: what its
	// level allows.
	only []string
	// testsToo: what its tests import besides, though not lower or though by
	// leaves it out.
	testsToo []string
	// noFiles: it reads no file: imports neither os, io/fs nor a package of
	// osBesides, and of path/filepath names nothing of filepathReads.
	noFiles bool
	// os: the names of package os its files but the tests may use, and they
	// import none of osBesides; nil: any.
	os []string
}

// layers: every package under go/, from the bottom. A new one goes above
// what it imports and below what imports it.
var layers = []layerRow{
	{dir: "internal/branchlocktest", level: 0, testsOnly: true},
	{dir: "internal/modetest", level: 0, testsOnly: true},
	{dir: "internal/plaintest", level: 0, testsOnly: true},
	{dir: "internal/testlogtrim", level: 0, testsOnly: true},

	{dir: "internal/clientregex", level: 0, noFiles: true},
	{dir: "internal/slots", level: 0, noFiles: true},

	{dir: "internal/asker", level: 1},
	{dir: "internal/atomicfile", level: 1},
	{dir: "internal/commitwords", level: 1},
	{dir: "internal/encoder", level: 1},
	{dir: "internal/jsonobj", level: 1},
	{dir: "internal/mdtext", level: 1},
	{dir: "internal/oplog", level: 1},
	{dir: "internal/said", level: 1},
	{dir: "internal/storage", level: 1},
	{dir: "internal/textdiff", level: 1},
	{dir: "internal/textsearch", level: 1},
	{dir: "internal/tokenizer", level: 1},

	{dir: "internal/embeds", level: 2},
	// Git run in a repository, past the store that says what a reader sees.
	{dir: "internal/gitrepo", level: 2, by: []string{".", "internal/gitstore", "internal/history", "internal/spacerepo", "internal/store", "internal/store/storetest"}},
	{dir: "internal/probetest", level: 2, testsOnly: true},
	{dir: "internal/refusal", level: 2},
	{dir: "internal/render", level: 2},
	{dir: "internal/router", level: 2, by: []string{"internal/router/routertest", "internal/store"},
		testsToo: []string{"internal/gitrepo", "internal/gitstore", "internal/place"}}, // its tests' stores on two roots
	{dir: "internal/settingsfile", level: 2},
	{dir: "internal/taskmodel", level: 2},
	{dir: "internal/textmerge", level: 2},
	// A whole wiki as one file, whoever may see what in it.
	{dir: "internal/wikiarchive", level: 2, by: []string{".", "internal/wiki"}},

	{dir: "internal/mdimport", level: 3},
	{dir: "internal/router/routertest", level: 3, testsOnly: true},
	// It indexes everything and knows no asker: search cuts its answers.
	{dir: "internal/semantic", level: 3, http: []string{"Client", "MethodGet", "NewRequestWithContext", "ProxyFromEnvironment", "StatusOK", "Transport"}, // the download of its model
		by: []string{".", "internal/content", "internal/mcp", "internal/search", "internal/shared", "internal/tasks", "internal/wiki", "internal/wiki/wikitest"}},
	{dir: "internal/taskfiles", level: 3, testsToo: []string{"internal/gitstore"}}, // its tests' store

	{dir: "internal/place", level: 4, noFiles: true,
		not: []string{"internal/atomicfile", "internal/mdimport", "internal/settingsfile", "internal/storage"}},

	{dir: "internal/layouttest", level: 5, testsOnly: true},
	{dir: "internal/people", level: 5, not: []string{"internal/taskfiles"}},

	{dir: "internal/tasksyntax", level: 6},

	{dir: "internal/history", level: 7, not: []string{"internal/taskfiles"}},
	{dir: "internal/pagefiles", level: 7, noFiles: true,
		not: []string{"internal/atomicfile", "internal/mdimport", "internal/people", "internal/settingsfile", "internal/taskfiles"}},
	{dir: "internal/tasklogic", level: 7, noFiles: true,
		not: []string{"internal/atomicfile", "internal/mdimport", "internal/settingsfile", "internal/storage", "internal/taskfiles"}},

	// The pages' files on the disk: it reads them and writes none.
	{dir: "internal/pagedisk", level: 8, os: []string{"ErrNotExist", "ReadFile", "Stat"},
		not: []string{"internal/atomicfile", "internal/mdimport", "internal/people", "internal/settingsfile", "internal/taskfiles"}},
	{dir: "internal/storage/storagetest", level: 8, testsOnly: true},

	// The stores answer what is there, asking no one; the wiki's store
	// alone opens them, so nothing above it reads or writes past it.
	{dir: "internal/gitstore", level: 9, by: []string{"internal/sqlitestore", "internal/store"},
		not: []string{"internal/asker", "internal/people", "internal/place", "internal/taskfiles"}},
	// Git work on one space's repository, its folder handed in: the store
	// finds it, and nothing above reaches it past the store.
	{dir: "internal/spacerepo", level: 9, by: []string{"internal/store"},
		not: []string{"internal/asker", "internal/people", "internal/taskfiles"}},
	// Built with the tag sqlitestore alone, which most typed guards don't
	// read: so all it imports is listed (sqliteMayImport asks the same row).
	{dir: sqliteStoreFolder, level: 10, by: []string{"."},
		only:     []string{"internal/pagefiles", "internal/storage", "internal/textdiff"},
		testsToo: []string{"internal/gitstore", "internal/layouttest", "internal/modetest", "internal/router/routertest", "internal/storage/storagetest"}},

	{dir: "internal/store", level: 10},
	{dir: "internal/store/storetest", level: 11, testsOnly: true},
	{dir: "internal/access", level: 12},
	// The layers' tests' helpers, which write past every check of who may:
	// for the tests of the layers alone, no door's; the layers above content
	// and wikitest for WriteGroupSpaces. Its own tests' wiki is wikitest's.
	{dir: "internal/access/accesstest", level: 13, testsOnly: true,
		by: []string{"internal/content", "internal/news", "internal/pages", "internal/search", "internal/shared", "internal/spaces", "internal/tasks",
			"internal/wiki", "internal/wiki/wikitest"},
		testsToo: []string{"internal/wiki/wikitest"}},
	{dir: "zonefiles", level: 13},
	{dir: "internal/shared", level: 14},
	{dir: "internal/shared/sharedtest", level: 15, testsOnly: true},
	{dir: "internal/pages", level: 16},
	{dir: "internal/tasks", level: 16},
	{dir: "internal/content", level: 17},
	{dir: "internal/news", level: 18, not: []string{"internal/taskfiles"}},
	{dir: "internal/search", level: 18, not: []string{"internal/history", "internal/people"}},
	{dir: "internal/spaces", level: 19, not: []string{"internal/search"}},

	// A stopped wiki's: the commands hand them its folder, and they ask no one.
	{dir: "internal/adopt", level: 21, by: []string{"."},
		not: []string{"internal/access", "internal/content", "internal/history", "internal/news", "internal/pages", "internal/search", "internal/shared", "internal/spaces", "internal/tasks"}},

	{dir: "internal/wiki", level: 22, testsToo: []string{"internal/wiki/wikitest"}},
	{dir: "internal/wiki/wikitest", level: 23, testsOnly: true},

	// The doors ask the wiki. What they name of the layers under it is on
	// their marks (doorsRules); these they don't name at all.
	{dir: "internal/mcp", level: 24,
		not: []string{"internal/content", "internal/people", "internal/settingsfile", "internal/spaces", "internal/storage", "internal/taskfiles", "internal/tasks"}},
	{dir: "internal/web", level: 25, http: []string{"*"}, not: []string{"internal/content"}},
	{dir: ".", level: 26, http: []string{"Client", "StatusOK", "Transport"}, // the health command's client
		not: []string{"internal/access", "internal/content", "internal/taskfiles"}},

	// The guards: they read the source of all of it.
	{dir: "guards", level: 27, testsOnly: true, http: []string{"*"}}, // the mux that says which pattern a path meets
}

// layerOf: the row of the package dir, nil if layers has none.
func layerOf(dir string) *layerRow {
	for i := range layers {
		if layers[i].dir == dir {
			return &layers[i]
		}
	}
	return nil
}

// TestImportsGoDown: every Go file under go/, whatever its build tags,
// package main's tests aside, imports of Zonewiki only what
// its package's row of layers lets it; every package has a row.
func TestImportsGoDown(t *testing.T) {
	dirs := goFolders(t)
	if len(dirs) < 30 {
		t.Fatalf("only %d folders of go/ found: the guard would pass what it didn't read", len(dirs))
	}
	for _, row := range layers {
		if row.dir != "zonefiles" && !slices.Contains(dirs, row.dir) {
			t.Errorf("layers names %s, which has no Go files: take it out", row.dir)
		}
		for _, other := range slices.Concat(row.by, row.not, row.only, row.testsToo) {
			if layerOf(other) == nil {
				t.Errorf("layers' row of %s names %s, which has no row: name what it is now", row.dir, other)
			}
		}
	}
	for _, dir := range dirs {
		row := layerOf(dir)
		if row == nil {
			t.Errorf("%s has no row in layers (layers_guard_test.go): give it one, above what it imports and below what imports it", dir)
			continue
		}
		names, _ := globGo(filepath.Join(dir, "*.go"))
		for _, name := range names {
			if dir != "." || !strings.HasSuffix(name, "_test.go") {
				checkLayerFile(t, row, name)
			}
		}
	}
}

// checkLayerFile: TestImportsGoDown for one file of row's package.
func checkLayerFile(t *testing.T, row *layerRow, name string) {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parseGo(fset, name, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	test := strings.HasSuffix(name, "_test.go")
	for _, im := range f.Imports {
		path, _ := strconv.Unquote(im.Path.Value)
		if path == "net/http" || strings.HasPrefix(path, "net/http/") {
			checkLayerHTTP(t, fset, row, f, im, path, test)
		}
		if !test {
			checkLayerDisk(t, fset, row, f, im, path)
		}
		if path != "zonewiki" && path != "zonefiles" && !strings.HasPrefix(path, "zonewiki/") {
			continue
		}
		if why := layerRefuses(row, strings.TrimPrefix(path, "zonewiki/"), test); why != "" && !sqliteTaggedTestMayImport(t, row.dir, name, path) {
			t.Errorf("%s imports %s: %s (layers, layers_guard_test.go). Ask the wiki or the layer that owns it, "+
				"have it handed in from above, or move what both need into a lower package.", name, path, why)
		}
	}
}

// osBesides: a file read or written past package os, by the start of the
// import's path.
var osBesides = []string{"io/ioutil", "os/exec", "syscall", "golang.org/x/sys/"}

// checkLayerDisk: the file f of row's package, no test, which imports path
// (im), keeps to row's noFiles and os.
func checkLayerDisk(t *testing.T, fset *token.FileSet, row *layerRow, f *ast.File, im *ast.ImportSpec, path string) {
	t.Helper()
	besides := slices.ContainsFunc(osBesides, func(p string) bool { return strings.HasPrefix(path, p) })
	if row.noFiles {
		why := row.dir + " reads no file; what does is above it"
		if besides || path == "os" || path == "io/fs" {
			t.Errorf("%s imports %s: %s", fset.Position(im.Pos()), path, why)
		}
		if path == "path/filepath" {
			checkLayerNames(t, fset, f, im, path, func(name string) bool { return !slices.Contains(filepathReads, name) }, why)
		}
	}
	if row.os != nil {
		why := row.dir + " reads files and writes none: of package os it uses only " + strings.Join(row.os, ", ")
		if besides {
			t.Errorf("%s imports %s: %s", fset.Position(im.Pos()), path, why)
		}
		if path == "os" {
			checkLayerNames(t, fset, f, im, path, func(name string) bool { return slices.Contains(row.os, name) }, why)
		}
	}
}

// filepathReads: what of path/filepath asks the disk; the rest is
// arithmetic on paths.
var filepathReads = []string{"Abs", "EvalSymlinks", "Glob", "Walk", "WalkDir"}

// checkLayerNames: the file f, which imports the package path (im), names
// of it only what may says; why ends the message.
func checkLayerNames(t *testing.T, fset *token.FileSet, f *ast.File, im *ast.ImportSpec, path string, may func(name string) bool, why string) {
	t.Helper()
	local := path[strings.LastIndex(path, "/")+1:]
	if im.Name != nil {
		local = im.Name.Name
	}
	if local == "." {
		t.Errorf("%s imports %s with a dot, and the guard couldn't tell what it names: import it by its name; %s", fset.Position(im.Pos()), path, why)
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == local && !may(sel.Sel.Name) {
				t.Errorf("%s names %s of %s: %s", fset.Position(sel.Pos()), sel.Sel.Name, path, why)
			}
		}
		return true
	})
}

// layerRefuses: why a file of row's package, a test or not, may not import
// the package dir; "" if it may.
func layerRefuses(row *layerRow, dir string, test bool) string {
	to := layerOf(dir)
	switch {
	case dir == row.dir || test && slices.Contains(row.testsToo, dir):
		return ""
	case to == nil:
		return dir + " has no row in layers"
	case to.testsOnly && !test && !row.testsOnly:
		return dir + " is made for tests, and only they import it"
	case row.only != nil && !slices.Contains(row.only, dir):
		return row.dir + " imports only what its row lists"
	case to.by != nil && !slices.Contains(to.by, row.dir):
		return "only " + strings.Join(to.by, ", ") + " may import " + dir
	case !test && slices.Contains(row.not, dir):
		return "the row of " + row.dir + " says it may not, though " + dir + " is lower"
	case to.level >= row.level:
		return dir + " isn't below " + row.dir
	}
	return ""
}

// checkLayerHTTP: the file f of row's package, which imports path (net/http
// or a package under it), may, and names of net/http only what row.http
// lists. A test of a package that may import it may use all of it.
func checkLayerHTTP(t *testing.T, fset *token.FileSet, row *layerRow, f *ast.File, im *ast.ImportSpec, path string, test bool) {
	t.Helper()
	at := fset.Position(im.Pos())
	if len(row.http) == 0 {
		t.Errorf("%s imports %s: only the web serves HTTP. What this needs of a request is handed to it; "+
			"the web (go/internal/web) reads the request and writes the answer.", at, path)
		return
	}
	if test || slices.Contains(row.http, "*") {
		return
	}
	local := "http"
	if im.Name != nil {
		local = im.Name.Name
	}
	if path != "net/http" || local == "." {
		t.Errorf("%s imports %s so: %s is a client of net/http and no more, and names it as a package", at, path, row.dir)
		return
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == local && !slices.Contains(row.http, sel.Sel.Name) {
				t.Errorf("%s names http.%s: %s uses of net/http only %s; a handler, a route or a server is the web's (go/internal/web)",
					fset.Position(sel.Pos()), sel.Sel.Name, row.dir, strings.Join(row.http, ", "))
			}
		}
		return true
	})
}

// storageOptionalPieces: the optional pieces of a store (storage's
// caps.go and grep.go), each reached by its XOf in package storage.
var storageOptionalPieces = map[string]bool{"Grepper": true, "Remote": true, "SpaceEraser": true, "Upkeep": true}

// TestOptionalStorePiecesAreAskedInStorage: no file under go/ outside
// go/internal/storage asks a store for an optional piece by a type
// assertion or a type switch (x.(storage.Grepper), case storage.Upkeep):
// it asks storage's GrepperOf, SpaceEraserOf or UpkeepOf, so a store
// that gains or loses one is asked about it in one place. A store's own
// tests may assert one (they test that store). The storage package is
// found under the name its import gives it; a type alias, an interface of
// the same methods declared elsewhere or an anonymous one is not caught
// (a syntax check can't see through them).
func TestOptionalStorePiecesAreAskedInStorage(t *testing.T) {
	fset, files := readEveryGoFile(t)
	// storageName: the name a file gives the storage package, its own
	// unless the import renames it (st "zonewiki/internal/storage").
	storageName := func(f *ast.File) string {
		for _, imp := range f.Imports {
			if strings.Trim(imp.Path.Value, `"`) != "zonewiki/internal/storage" {
				continue
			}
			if imp.Name != nil {
				return imp.Name.Name
			}
			return "storage"
		}
		return ""
	}
	for path, f := range files {
		if strings.HasPrefix(path, "internal/storage/") {
			continue
		}
		name := storageName(f)
		if name == "" {
			continue
		}
		asked := func(e ast.Expr) bool {
			sel, ok := e.(*ast.SelectorExpr)
			if !ok {
				return false
			}
			pkg, ok := sel.X.(*ast.Ident)
			return ok && pkg.Name == name && storageOptionalPieces[sel.Sel.Name]
		}
		ast.Inspect(f, func(n ast.Node) bool {
			var found []ast.Expr
			switch n := n.(type) {
			case *ast.TypeAssertExpr:
				found = append(found, n.Type)
			case *ast.CaseClause:
				found = append(found, n.List...)
			}
			for _, e := range found {
				if asked(e) {
					t.Errorf("%s: a store asked for %s by its type: ask storage's %sOf (go/internal/storage/caps.go), "+
						"which alone asks a store by type", fset.Position(e.Pos()), e.(*ast.SelectorExpr).Sel.Name, e.(*ast.SelectorExpr).Sel.Name)
				}
			}
			return true
		})
	}
}
