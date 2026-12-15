package main

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// storeForDoors: the names declared at package store's top that the doors
// (web, mcp, main, wikitest, and every other package not a layer of the
// wiki) may name as store.X. They are the 36 names the wiki forwarded to
// them as wiki.X (storenames.go, gone since Wiki holds its Store as a
// named field) but Opener, which is main's (storeForMain). The store's
// methods and fields aren't listed: a door reaches them on the wiki's own
// Store (wk.Store.X), as it reached them as wk.X before. The package
// exports no variable (TestEveryStoreNameIsOnAList), so a door can't write
// the store's state through a name of this list.
var storeForDoors = []string{
	// Types a door is handed by the wiki's store, or fills.
	"Config", "GitResult", "MailConfig", "SpooledMail", "Throttle", "TryOutcome", "UsageDay",
	// Constants: roles, names of files and folders, a try's outcomes, the usage's form, the version.
	"AppName", "FormatFileName", "ImportDirName", "ImportedName", "PublicEdit", "PublicView", "SourceURL",
	"TryNeither", "TryRight", "TryWrong", "UsageDateFormat", "UsageDays", "Version", "Visitor", "WikiFormat",
	// Pure functions, and the error a held folder lock is (a constant, told by errors.Is).
	"Environ", "ErrFolderTaken", "FormatSize", "IsHelp", "Itoa", "NewThrottle", "NewToken", "ReadFormatFile",
	"ServerZone", "StateDirIn", "TrimNewlines",
	// Locks of a file and of the wiki's folder, which main and a transfer take.
	"LockFile", "LockFolder",
}

// storeNotForDoors: the rest of package store's exported top-level names,
// which only the wiki and its layers (and store's own code and tests,
// wikitest as storeForWikitest says, main as storeForMain) may name.
var storeNotForDoors = []string{
	// The constructors and the type: a door that made a Store of its own
	// (store.New, store.NewIn, or &store.Store{}) would have a second store
	// on the wiki's folder beside the wiki's, writing its files and git
	// unlocked against it: data loss. A door uses the wiki's, wk.Store,
	// without naming its type.
	"New", "NewIn", "Store",
	// The opener in use: a door holding it could open the wiki's database
	// a second time (OpenerInUse().Open): data loss. wikitest and main's
	// tests ask it which store they run on.
	"OpenerInUse",
	// The store a build keeps the wiki in and its opener: main's alone
	// (storeForMain). A web handler that set it while the server runs
	// would flip the store under the open wiki (drafts, landings, the
	// other store's checks): data loss.
	"UseStore", "Opener",
	// The session key's file (access), the mail's credentials (privacy), a
	// throttle's key.
	"SecretKey", "LoadMail", "PairKey",
	// The database's files and name, the format's steps, a start's kinds,
	// a landing and its steps, the spool's bound, a line of a mail.
	"DBFiles", "DBName", "FirstFormat", "SpacesFormat", "NameNow", "Named", "NotNamed", "StartKind",
	"Landing", "Step", "StepCommit", "StepSync", "StepTell", "StepWrite", "SpoolMax", "OneLine",
	// The history's and files' readers and what they hand the layers.
	"ChangeTime", "FilesOf", "OwnFolder", "Commit", "CommitMark", "FileChange", "GitEntry", "HistoryReader",
	"LogEntry", "Pages", "Removal", "Settings", "SettingsLock", "UncommittedFile", "User",
}

// storeForWikitest: what wikitest (go/internal/wiki/wikitest), which lands
// a test's pages as the wiki's tests do, may name of store beside
// storeForDoors: the database's name, a landing and its step, and the
// opener in use; main's tests may name OpenerInUse too (usestore_test.go,
// which checks what main's useStore set).
var storeForWikitest = []string{"DBName", "Landing", "Step", "StepCommit", "OpenerInUse"}

// storeForMain: what package main (go/), its tests included, may name of
// store beside storeForDoors: UseStore and the Opener it takes, as main
// sets the store a build keeps the wiki in once at its start (useStore,
// pickStore), as it did through wiki.UseStore; not the web's or the
// tools' code. Their sqlitestore-tagged tests call UseStore too
// (storeForSQLiteTests).
var storeForMain = []string{"UseStore", "Opener"}

// storeForSQLiteTests: what a door's test built only with the tag
// sqlitestore (a *_sqlite_test.go of the web, the tools or main) may name
// of store beside storeForDoors: such a test runs its package on the
// SQLite store, so it sets the opener (UseStore, Opener), asks which is in
// use (OpenerInUse) and finds the database's file (DBName). Its package's
// code may not, nor a test every build runs.
var storeForSQLiteTests = []string{"UseStore", "Opener", "OpenerInUse", "DBName"}

// storeLayerFolders: the store and the layers above it, which hold the
// one store and may name all of package store.
var storeLayerFolders = []string{"internal/store", "internal/access", "internal/shared", "internal/pages", "internal/tasks",
	"internal/content", "internal/search", "internal/news", "internal/spaces", "internal/wiki"}

// TestOnlyTheWikiMakesTheStore: no package of go/ but the store and the
// layers above it up to the wiki (storeLayerFolders), tests included, names
// a name declared at package store's top that storeForDoors doesn't list;
// wikitest storeForWikitest's names too, main storeForMain's, and main's
// tests OpenerInUse, a door's sqlitestore-tagged tests storeForSQLiteTests'.
// Each package is type-checked with its tests and a use is matched by the
// object it names, so a name of a door's own spelled the same doesn't
// count. The files built only with a tag (today the sqlitestore ones:
// main's sqlitestore.go, otherstorecommands_sqlite_test.go and
// pickstore_sqlite_test.go, the web's and the tools' *_sqlite_test.go)
// aren't type-checked: their store.X is read as written, an identifier
// store (or the import's own name) that the file doesn't declare, so a
// name reached another way there (a value of a store type) isn't seen.
// TestEveryStoreNameIsOnAList holds the lists themselves.
func TestOnlyTheWikiMakesTheStore(t *testing.T) {
	readTypedSource(t)
	shared := typedSource.im
	im := &internalImporter{t: t, pkgs: maps.Clone(shared.pkgs), std: shared.std,
		s: &source{fset: shared.s.fset, files: map[string]*ast.File{}, info: &types.Info{}}}
	st := im.pkgs["zonewiki/internal/store"]
	if st == nil {
		t.Fatal("package store wasn't read: the guard would pass whatever the source says")
	}
	lookup := func(names []string) map[types.Object]bool {
		objs := map[types.Object]bool{}
		for _, name := range names {
			objs[st.Scope().Lookup(name)] = true
		}
		return objs
	}
	allowed, forWikitest, forMain, forSQLite := lookup(storeForDoors), lookup(storeForWikitest), lookup(storeForMain),
		lookup(storeForSQLiteTests)
	inUse := st.Scope().Lookup("OpenerInUse")
	found, uses := map[string][]string{}, 0 // uses: of package store's names, so a store read apart from the doors' fails
	var checked []string
	tagged := map[string]int{} // by folder, the files built only with a tag, read as written
	// check: obj, of package store, named at pos in dir, found unless a list lets dir name it.
	check := func(dir string, obj types.Object, pos token.Pos, sqliteTest bool) {
		if obj.Parent() != st.Scope() || !obj.Exported() || allowed[obj] {
			return
		}
		at := im.s.fset.Position(pos)
		if dir == "internal/wiki/wikitest" && forWikitest[obj] || dir == "." && forMain[obj] ||
			dir == "." && obj == inUse && strings.HasSuffix(at.Filename, "_test.go") || sqliteTest && forSQLite[obj] {
			return
		}
		found[obj.Name()] = append(found[obj.Name()], fmt.Sprintf("%s:%d", at.Filename, at.Line))
	}
	for _, dir := range goFolders(t) {
		if slices.Contains(storeLayerFolders, dir) {
			continue
		}
		info := checkLayerFolderWithTests(t, im, dir)
		checked = append(checked, dir)
		for id, obj := range info.Uses {
			if f, ok := obj.(*types.Func); ok {
				obj = f.Origin()
			}
			if obj.Pkg() == st {
				uses++
				check(dir, obj, id.Pos(), false)
			}
		}
		// The files built only with a tag (sqlitestore), which no check
		// here type-checks: their store.X read as written.
		names, _ := filepath.Glob(filepath.Join(dir, "*.go"))
		for _, name := range names {
			if match, err := build.Default.MatchFile(dir, filepath.Base(name)); err != nil || match {
				continue // read above (an error failed checkLayerFolderWithTests)
			}
			f, err := parser.ParseFile(im.s.fset, name, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			tagged[dir]++
			for _, spec := range f.Imports {
				local := "store"
				if spec.Name != nil {
					local = spec.Name.Name
				}
				if strings.Trim(spec.Path.Value, `"`) != "zonewiki/internal/store" {
					continue
				}
				if local == "." {
					t.Errorf("%s imports package store with a dot: its names would be read bare, unseen by this guard; "+
						"import it as store.", name)
				}
				ast.Inspect(f, func(n ast.Node) bool {
					if sel, ok := n.(*ast.SelectorExpr); ok {
						if id, ok := sel.X.(*ast.Ident); ok && id.Name == local && id.Obj == nil {
							if obj := st.Scope().Lookup(sel.Sel.Name); obj != nil {
								check(dir, obj, sel.Pos(), strings.HasSuffix(name, "_sqlite_test.go"))
							} else {
								t.Errorf("%s names store.%s, which package store doesn't declare", name, sel.Sel.Name)
							}
						}
					}
					return true
				})
			}
		}
	}
	for _, dir := range []string{".", "internal/web", "internal/mcp"} {
		if tagged[dir] == 0 {
			t.Fatalf("no file of %s built only with a tag was read (its sqlitestore tests are): the guard would pass "+
				"whatever they name of store", dir)
		}
	}
	for _, dir := range []string{".", "internal/web", "internal/mcp", "internal/wiki/wikitest"} {
		if !slices.Contains(checked, dir) {
			t.Fatalf("%s wasn't checked: the guard would pass whatever it says", dir)
		}
	}
	if uses == 0 {
		t.Fatal("no name of package store was found used in the packages checked (main's store.UseStore is one): the " +
			"store read isn't the one they import, so the guard would pass whatever the source says")
	}
	for _, name := range slices.Sorted(maps.Keys(found)) {
		slices.Sort(found[name])
		t.Errorf("store.%s is named outside the wiki and its layers (%s): only the wiki makes and holds the Store, and a "+
			"door names of package store only what storeForDoors lists (storedoors_guard_test.go). Use the wiki's "+
			"(wk.Store), or, if a door needs the name and it can't make, open or write a store, put it on "+
			"storeForDoors with why.", name, strings.Join(found[name], ", "))
	}
}

// TestEveryStoreNameIsOnAList: each exported name at package store's top
// is on storeForDoors or on storeNotForDoors, not on both, each name of the
// two is still declared there, storeForWikitest lists only names of
// storeNotForDoors, and none is a variable: a door could write one (the
// opener, the folder lock's error, the environment), which no use check
// here holds. Without it a name exported later would be open to the doors,
// or a renamed one would drop out of the guard unseen.
func TestEveryStoreNameIsOnAList(t *testing.T) {
	readTypedSource(t)
	st := typedSource.im.pkgs["zonewiki/internal/store"]
	if st == nil {
		t.Fatal("package store wasn't read: the guard would pass whatever the source says")
	}
	listed := map[string]string{}
	for list, names := range map[string][]string{"storeForDoors": storeForDoors, "storeNotForDoors": storeNotForDoors} {
		for _, name := range names {
			if other, ok := listed[name]; ok {
				t.Errorf("%s is on %s and on %s: it is on one list once.", name, other, list)
			}
			if obj := st.Scope().Lookup(name); obj == nil || !obj.Exported() {
				t.Errorf("%s lists %s, which package store doesn't declare (exported): take it out, or name what it is now.", list, name)
			}
			listed[name] = list
		}
	}
	for list, names := range map[string][]string{"storeForWikitest": storeForWikitest, "storeForMain": storeForMain,
		"storeForSQLiteTests": storeForSQLiteTests} {
		for _, name := range names {
			if listed[name] != "storeNotForDoors" {
				t.Errorf("%s lists %s, which isn't on storeNotForDoors: list it there too, or take it out.", list, name)
			}
		}
	}
	for _, name := range st.Scope().Names() {
		if !ast.IsExported(name) {
			continue
		}
		if _, ok := st.Scope().Lookup(name).(*types.Var); ok {
			t.Errorf("package store exports the variable %s: every package that imports store could write it. Make it "+
				"a function, a constant or unexported (with a function that sets it, as UseStore).", name)
		}
		if _, ok := listed[name]; !ok {
			t.Errorf("package store exports %s, which is on neither storeForDoors nor storeNotForDoors: put it on "+
				"storeNotForDoors (only the wiki and its layers may name it), or, if a door needs it, on storeForDoors with why.", name)
		}
	}
}
