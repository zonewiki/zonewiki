package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"maps"
	"slices"
	"strings"
	"testing"
)

// storeForDoors: the names declared at package store's top that the doors
// (web, mcp, main, wikitest, and every other package not a layer of the
// wiki) may name as store.X. They are the 36 names the wiki forwarded to
// them as wiki.X (storenames.go, gone since Wiki holds its Store as a
// named field), and UseStore, which wiki.UseStore was. The store's methods
// and fields aren't listed: a door reaches them on the wiki's own Store
// (wk.Store.X), as it reached them as wk.X before. The package exports no
// variable (TestEveryStoreNameIsOnAList), so a door can't write the store's
// state through a name of this list; UseStore sets the store a build keeps
// the wiki in, which main does once at its start, as it did through
// wiki.UseStore.
var storeForDoors = []string{
	// Types a door is handed by the wiki's store, or fills.
	"Config", "GitResult", "MailConfig", "Opener", "SpooledMail", "Throttle", "TryOutcome", "UsageDay",
	// Constants: roles, names of files and folders, a try's outcomes, the usage's form, the version.
	"AppName", "FormatFileName", "ImportDirName", "ImportedName", "PublicEdit", "PublicView", "SourceURL",
	"TryNeither", "TryRight", "TryWrong", "UsageDateFormat", "UsageDays", "Version", "Visitor", "WikiFormat",
	// Pure functions, and the error a held folder lock is (a constant, told by errors.Is).
	"Environ", "ErrFolderTaken", "FormatSize", "IsHelp", "Itoa", "NewThrottle", "NewToken", "ReadFormatFile",
	"ServerZone", "StateDirIn", "TrimNewlines",
	// Locks of a file and of the wiki's folder, which main and a transfer take.
	"LockFile", "LockFolder",
	// The store a build keeps the wiki in (main, before anything opens it).
	"UseStore",
}

// storeNotForDoors: the rest of package store's exported top-level names,
// which only the wiki and its layers (and store's own code and tests, and
// wikitest as storeForWikitest says) may name.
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

// storeLayerFolders: the store and the layers above it, which hold the
// one store and may name all of package store.
var storeLayerFolders = []string{"internal/store", "internal/access", "internal/shared", "internal/pages", "internal/tasks",
	"internal/content", "internal/search", "internal/news", "internal/spaces", "internal/wiki"}

// TestOnlyTheWikiMakesTheStore: no package of go/ but the store and the
// layers above it up to the wiki (storeLayerFolders), tests included, names
// a name declared at package store's top that storeForDoors doesn't list;
// wikitest storeForWikitest's names too, and main's tests OpenerInUse. Each
// package is type-checked with its tests and a use is matched by the
// object it names, so a name of a door's own spelled the same doesn't
// count. What it doesn't see: files built only with the tag sqlitestore,
// which aren't type-checked: main's sqlitestore.go and
// otherstorecommands_sqlite_test.go, the web's ownchange_sqlite_test.go,
// pagereadssqlite_sqlite_test.go and suiteonsqlite_sqlite_test.go, the
// tools' mcpsqlite_sqlite_test.go and suiteonsqlite_sqlite_test.go (they
// name UseStore, Opener, and in tests OpenerInUse and DBName);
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
	allowed, forWikitest, inUse := lookup(storeForDoors), lookup(storeForWikitest), st.Scope().Lookup("OpenerInUse")
	found, uses := map[string][]string{}, 0
	var checked []string
	for _, dir := range goFolders(t) {
		if slices.Contains(storeLayerFolders, dir) {
			continue
		}
		info := checkLayerFolderWithTests(t, im, dir)
		checked, uses = append(checked, dir), uses+len(info.Uses)
		for id, obj := range info.Uses {
			if f, ok := obj.(*types.Func); ok {
				obj = f.Origin()
			}
			if obj.Pkg() != st || obj.Parent() != st.Scope() || !obj.Exported() || allowed[obj] {
				continue
			}
			at := im.s.fset.Position(id.Pos())
			if dir == "internal/wiki/wikitest" && forWikitest[obj] || dir == "." && obj == inUse && strings.HasSuffix(at.Filename, "_test.go") {
				continue
			}
			found[obj.Name()] = append(found[obj.Name()], fmt.Sprintf("%s:%d", at.Filename, at.Line))
		}
	}
	for _, dir := range []string{".", "internal/web", "internal/mcp", "internal/wiki/wikitest"} {
		if !slices.Contains(checked, dir) {
			t.Fatalf("%s wasn't checked: the guard would pass whatever it says", dir)
		}
	}
	if uses == 0 {
		t.Fatal("no name was found used in the packages checked: the guard would pass whatever the source says")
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
	for _, name := range storeForWikitest {
		if listed[name] != "storeNotForDoors" {
			t.Errorf("storeForWikitest lists %s, which isn't on storeNotForDoors: list it there too, or take it out.", name)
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
