package guards

import (
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The guards read the folders their lists name: heldFolders (the code the
// access guards hold), the packages held() names among them (whose names
// the guards ask for) and
// catalogFiles (the catalog's texts). A folder of go/ (package main's
// aside) on none of them would pass every one of those guards unread: a
// package moved out of the wiki (search) would take its checks out of the
// guards' sight. So each list names every such folder, or says in its Not
// list why it leaves one out, and a new folder fails until one of the two
// does.

// heldFoldersNot: the folders of go/ the access guards don't read
// (not in heldFolders), each with why: none decides who sees or changes
// what, or holds what is told to whom.
var heldFoldersNot = map[string]string{
	"guards":                     "the guards themselves, tests alone, not the server's code; those that hold a door's tests to the wiki read them too",
	"internal/asker":             "who asks: its HasSpace, HasPrivate and Narrowed only take away what a user sees, and it imports nothing of Zonewiki, so it names no place; its User (and Asker{Name: …}) makes an asker of any name, so who may be whom is the callers', held by TestAskersAreMadeInFewPlaces, and Everyone's name by TestOnlyTheseReadEveryonesTasks",
	"internal/atomicfile":        "writes a file whole; knows no reader",
	"internal/clientregex":       "a pattern as a regexp with its limits: matches the text it is handed, knows no page and no reader",
	"internal/slots":             "how many pieces of work run at once, counted by a user's name it is handed; what the work reads is its callers'",
	"internal/commitwords":       "the words of the commit subjects; who is told of a commit is history's and the wiki's",
	"internal/embeds":            "the kinds of embed and their registry, naming no place and no reader; a kind's words for a reader (the task kind's Words) are declared where what it names lives, in content",
	"internal/encoder":           "the embedding model's arithmetic",
	"internal/gitrepo":           "runs git; what is made of its answers is the store's and history's",
	"internal/jsonobj":           "reads JSON a member at a time",
	"internal/mdimport":          "turns a folder of notes into pages; knows no users",
	"internal/mdtext":            "markdown source text, pure functions on strings",
	"internal/oplog":             "the log on stderr, for whoever runs Zonewiki",
	"internal/refusal":           "the refusal's type; its texts are held by catalogFiles",
	"internal/render":            "a page's text as HTML; what it may show comes in Env from the web",
	"internal/said":              "the catalog's types",
	"internal/semantic":          "indexes everything, knowing no wiki and no asker; the wiki's search cuts each answer to the asker's set",
	"internal/settingsfile":      "the settings file's format; who is who is people's",
	"internal/sqlitestore":       "built only with the tag sqlitestore, which the typed guards don't read; it imports of Zonewiki the storage interface, pagefiles (which reads no file) and textdiff, answers what is there under the name rules the wiki hands it, and nothing but its tests opens it",
	"internal/taskfiles":         "the task files and their lock; a read given an Asker is filtered by it (the Places hook); its Everyone and the reads that ask no one (Every, Find, OpenOf, OwnerTasksStrict, Archives, Unfiled; EveryOwner, Files, IDsLocked) read every owner's tasks, or names, files and ids, and so do PlanFiledLocked (a list rename's filing of its owner's tasks) and its Look, TaskIn, ReadStrict, ReadLenient and PlanFilesLocked, which read a file by its path; each use held by TestOnlyTheseReadEveryonesTasks; a read of an owner the caller names (ReadLists) is the caller's to ask",
	"internal/taskmodel":         "a task's fields and file format; knows no users",
	"internal/textdiff":          "a pure diff of two texts it is handed; it says nothing to a person and reads no file",
	"internal/textmerge":         "a pure three-way merge, or line diff, of the texts it is handed; it says nothing to a person and reads no file",
	"internal/textsearch":        "BM25 over the docs it is handed; which index an asker reads is the wiki's search",
	"internal/tokenizer":         "the model's tokenizer",
	"internal/wiki/wikitest":     "the tests' wiki and helpers, not the server's code",
	"internal/probetest":         "the tests' probe of a place its asker can't see (its names, files and look), not the server's code; it imports of Zonewiki only asker",
	"internal/layouttest":        "the tests' spelling of where the layout keeps things, not the server's code; it imports of Zonewiki only place and taskfiles",
	"internal/modetest":          "the tests' probe of a file's mode, not the server's code; it imports nothing of Zonewiki",
	"internal/branchlocktest":    "the tests' lock of a repository's branch, so git refuses a commit, not the server's code; it imports nothing of Zonewiki",
	"internal/plaintest":         "the tests' plain helpers, not the server's code; it imports nothing of Zonewiki",
	"internal/testlogtrim":       "trims go test's log of the files the tests asked for, not the server's code; it imports nothing of Zonewiki",
	"internal/spacerepo":         "git work on one space's repository, whose folder it is handed: it writes no page and names no reader; which repository, and who may ask, is the store's and above it",
	"internal/store/storetest":   "the tests' store (its opener, git turned on, the doubles that fail) and settings helpers, not the server's code",
	"internal/access/accesstest": "the layers' tests' helpers (pages, users, spaces' files and settings put in a test's wiki), not the server's code",
	"internal/shared/sharedtest": "the tests' hold of the page writes' lock, not the server's code; it imports of Zonewiki only shared",
	"internal/wikiarchive":       "the file a whole wiki moves in, read and written whole by the commands",

	// The storage plan's (B4.1).
	"internal/storage":             "the storage interface's types, scopes and errors, and the stamp of a file's facts it is handed: a leaf that knows no reader and names no place",
	"internal/storage/storagetest": "the stores' contract tests and their name rules, not the server's code",
	"internal/gitstore":            "the git store: what is on disk under the name rules the wiki hands it; who sees what is asked above it, and nothing above the store imports it",
	// The storage router's (design-router 1.1, 1.2).
	"internal/router":            "the stores a wiki is kept in, one per space's folder, seen as one (Router: a rel routed to its store, a listing asked of each) through the prefix adapter (names translated between a store and the wiki), knowing no reader and naming no place; nothing imports it yet",
	"internal/router/routertest": "the prefix adapter's reverse, for the stores' contract tests, not the server's code",
}

// heldUnnamed: the folders of heldFolders whose package held() leaves out,
// each with why: the guards read their files, but a name of theirs isn't
// asked for as the packages' own (lookup, function).
var heldUnnamed = map[string]string{
	".":                   "package main: s.pkg, not one of held()'s",
	"internal/tasksyntax": "its files are read (packageFiles); no guard asks for a name of its as the packages' own",
	"internal/tasklogic":  "its files are read (packageFiles); no guard asks for a name of its as the packages' own",
	"internal/history":    "its files are read (packageFiles); no guard asks for a name of its as the packages' own",
	"internal/adopt":      "its files are read (packageFiles); no guard asks for a name of its as the packages' own",
	"internal/pagefiles":  "its files are read (packageFiles); no guard asks for a name of its as the packages' own",
	"internal/pagedisk":   "its files are read (packageFiles); s.pagedisk holds it for the storage ratchet alone",
}

// TestTheGuardsListsNameEveryFolder: every folder of go/ but package
// main's (go/internal/'s, and one made beside it: go/cmd/x) is in
// heldFolders or heldFoldersNot, never in both; every folder of heldFolders is a package of held() or in
// heldUnnamed; every messages*.go of those folders is one of catalogFiles';
// and every entry of heldFoldersNot is a folder that is there. (That every
// folder has its place among the layers, TestImportsGoDown holds.) And no guard
// lists a folder but through gotree_guard_test.go's functions.
func TestTheGuardsListsNameEveryFolder(t *testing.T) {
	noGuardListsFoldersItself(t)
	var dirs []string
	for _, dir := range goFolders(t) {
		if dir != "." { // package main: in heldFolders; its exports are none
			dirs = append(dirs, dir)
		}
	}
	if len(dirs) < 30 {
		t.Fatalf("only %d folders of go/ found: the guard would pass whatever the lists leave out", len(dirs))
	}
	for _, dir := range dirs {
		_, out := heldFoldersNot[dir]
		switch in := slices.Contains(heldFolders, dir); {
		case !in && !out:
			t.Errorf("%s is neither in heldFolders nor in heldFoldersNot: the guards that read heldFolders would pass its code unread. "+
				"Add it to heldFolders, or say in heldFoldersNot why they needn't read it.", dir)
		case in && out:
			t.Errorf("%s is in both heldFolders and heldFoldersNot: take it out of heldFoldersNot.", dir)
		}
	}
	for _, dir := range slices.Sorted(maps.Keys(heldFoldersNot)) {
		if !slices.Contains(dirs, dir) {
			t.Errorf("heldFoldersNot names %s, which isn't a folder of go/ with Go files: take it out.", dir)
		}
	}

	s := readTypedSource(t)
	named := map[string]bool{}
	for _, p := range s.held() {
		if p == nil {
			t.Fatal("a package of held() wasn't read: the guards would find none of its names")
		}
		named[strings.TrimPrefix(p.Path(), "zonewiki/")] = true
	}
	for _, dir := range heldFolders {
		if _, out := heldUnnamed[dir]; named[dir] == out {
			t.Errorf("%s: in heldFolders, and held() names its package: %v, heldUnnamed lists it: %v. A folder held is one of the two: "+
				"add its package to the source's fields and held(), or say in heldUnnamed why its names aren't asked for.", dir, named[dir], out)
		}
	}
	for _, dir := range slices.Sorted(maps.Keys(heldUnnamed)) {
		if !slices.Contains(heldFolders, dir) {
			t.Errorf("heldUnnamed names %s, which isn't in heldFolders: take it out.", dir)
		}
	}

	catalogs := 0
	for _, dir := range dirs {
		names, _ := globGo(filepath.Join(dir, "messages*.go"))
		for _, name := range names {
			name = filepath.ToSlash(name)
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			catalogs++
			if !slices.ContainsFunc(catalogFiles, func(pattern string) bool { ok, _ := path.Match(pattern, name); return ok }) {
				t.Errorf("%s isn't one of catalogFiles': the texts said there would pass the catalog's guard unheld. Add it to catalogFiles.", name)
			}
		}
	}
	if catalogs < len(catalogFiles) {
		t.Fatalf("only %d catalog files found: the guard would pass whatever the others say", catalogs)
	}
}

// heldFoldersNotReach: the packages that say who someone is or where a
// page is kept (asker, people, place) a folder of heldFoldersNot reaches
// all the same, through its imports, as "folder package", each with why
// it still needn't be read. A folder that reaches one unlisted holds
// something of who sees what, and its reason there may no longer be true.
var heldFoldersNotReach = map[string]string{
	// The storage plan's (B4.1).
	"internal/gitstore internal/asker":             "through pagefiles (its line ends; the links of a path the store follows itself); it names no one and is handed its name rules",
	"internal/gitstore internal/people":            "through pagefiles (its line ends; the links of a path the store follows itself); it names no one and is handed its name rules",
	"internal/gitstore internal/place":             "through pagefiles (its line ends; the links of a path the store follows itself); it names no place and is handed its name rules",
	"internal/spacerepo internal/asker":            "through history (its authors' addresses) and place; it names no one",
	"internal/spacerepo internal/people":           "through history (its authors' addresses); it names no one",
	"internal/spacerepo internal/place":            "the name of a store's ignore file, which a new repository gets",
	"internal/sqlitestore internal/asker":          "through pagefiles (its line ends); it names no one and is handed its name rules",
	"internal/sqlitestore internal/people":         "through pagefiles (its line ends); it names no one and is handed its name rules",
	"internal/sqlitestore internal/place":          "through pagefiles (its line ends); it names no place and is handed its name rules",
	"internal/storage/storagetest internal/asker":  "the stores' contract tests, not the server's code",
	"internal/storage/storagetest internal/people": "the stores' contract tests, not the server's code",
	"internal/storage/storagetest internal/place":  "the stores' contract tests, not the server's code",

	"internal/taskfiles internal/asker":          "its reads take an Asker and keep to what the Places hook gives it; its reads that ask no one are held by TestOnlyTheseReadEveryonesTasks",
	"internal/wiki/wikitest internal/asker":      "the tests' wiki, not the server's code",
	"internal/probetest internal/asker":          "the tests' probe's askers (bob, alice narrowed), not the server's code",
	"internal/layouttest internal/asker":         "the tests' spelling of the layout's paths, through place, not the server's code",
	"internal/layouttest internal/place":         "the tests' spelling of the layout's paths, from place's names, not the server's code",
	"internal/store/storetest internal/asker":    "the tests' lists landed as Zonewiki's own asker, not the server's code",
	"internal/store/storetest internal/people":   "the tests' settings files and their users, not the server's code",
	"internal/store/storetest internal/place":    "the tests' git turned on, through store, not the server's code",
	"internal/access/accesstest internal/asker":  "the layers' tests' helpers, through access, not the server's code",
	"internal/access/accesstest internal/people": "the layers' tests' helpers: a test's users and settings, not the server's code",
	"internal/access/accesstest internal/place":  "the layers' tests' helpers, through access, not the server's code",
	"internal/shared/sharedtest internal/asker":  "the tests' hold of the page writes' lock, through shared, not the server's code",
	"internal/shared/sharedtest internal/people": "the tests' hold of the page writes' lock, through shared, not the server's code",
	"internal/shared/sharedtest internal/place":  "the tests' hold of the page writes' lock, through shared, not the server's code",
	"internal/wiki/wikitest internal/people":     "the tests' wiki, not the server's code",
	"internal/wiki/wikitest internal/place":      "the tests' wiki, not the server's code",
}

// TestTheGuardsListsReasonsStillHold: what the Not lists' reasons rest on
// is still so. A folder of heldFoldersNot reaches (imports, itself or
// through what it imports) none of asker, people and place but as
// heldFoldersNotReach lists.
func TestTheGuardsListsReasonsStillHold(t *testing.T) {
	knows := []string{"internal/asker", "internal/people", "internal/place"}
	reached := 0
	for _, dir := range slices.Sorted(maps.Keys(heldFoldersNot)) {
		for _, k := range knows {
			reach := importsReach(t, "zonewiki/"+dir, "zonewiki/"+k)
			_, listed := heldFoldersNotReach[dir+" "+k]
			switch {
			case reach && !listed:
				t.Errorf("%s, on heldFoldersNot, reaches %s now: what it does may decide who sees what. Put it in heldFolders, "+
					"or say in heldFoldersNotReach why it still needn't be read.", dir, k)
			case !reach && listed:
				t.Errorf("heldFoldersNotReach lists %s %s, which it doesn't reach: take it out.", dir, k)
			}
			if reach {
				reached++
			}
		}
	}
	if reached == 0 {
		t.Fatal("no folder of heldFoldersNot reaches asker, people or place: importsReach would pass whatever they import")
	}
	for k := range heldFoldersNotReach {
		if dir, _, _ := strings.Cut(k, " "); heldFoldersNot[dir] == "" {
			t.Errorf("heldFoldersNotReach lists %s, which isn't on heldFoldersNot: take it out.", k)
		}
	}
}

// noGuardListsFoldersItself: a guard's own Glob or walk starts in go/guards,
// where a path from go/ finds nothing: a guard that would pass unread.
func noGuardListsFoldersItself(t *testing.T) {
	t.Helper()
	names, err := globGo("guards/*.go")
	if err != nil || len(names) < 30 {
		t.Fatalf("only %d files of the guards found (%v)", len(names), err)
	}
	for _, name := range names {
		if name == "guards/gotree_guard_test.go" {
			continue
		}
		fset := token.NewFileSet()
		f, err := parseGo(fset, name, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok && slices.Contains([]string{"filepath.Glob", "filepath.Walk", "filepath.WalkDir", "os.ReadDir", "os.DirFS"}, id.Name+"."+sel.Sel.Name) {
					t.Errorf("%s: %s.%s starts in go/guards and finds nothing of go/'s: use globGo or walkGo", fset.Position(sel.Pos()), id.Name, sel.Sel.Name)
				}
			}
			return true
		})
	}
}

// importsReach: whether the package path imports target, itself or
// through any package of Zonewiki it imports (its tests aside), so a
// test may not import a package that sits on top of target.
func importsReach(t *testing.T, path, target string) bool {
	t.Helper()
	seen := map[string]bool{}
	var reach func(p string) bool
	reach = func(p string) bool {
		if seen[p] || !strings.HasPrefix(p, "zonewiki/") {
			return false
		}
		seen[p] = true
		names, _ := globGo(filepath.Join(strings.TrimPrefix(p, "zonewiki/"), "*.go"))
		if len(names) == 0 {
			t.Fatalf("no Go files for %s: whether it imports %s can't be told", p, target)
		}
		for _, name := range names {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			f, err := parseGo(token.NewFileSet(), name, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, im := range f.Imports {
				q, _ := strconv.Unquote(im.Path.Value)
				if q == target || reach(q) {
					return true
				}
			}
		}
		return false
	}
	return reach(path)
}

// unbuiltStandIns: by folder, the files go build leaves out on Linux, where
// the guards run, of the folders whose code the typed guards read as
// written (the wiki's, the store's, the access layer's). Each is another
// system's stand-in for a file beside it (ctime_linux.go,
// filelock_unix.go, ownfolder_unix.go) and holds no more than it.
var unbuiltStandIns = map[string][]string{
	"internal/access": {},
	"internal/store":  {"bootid_darwin.go", "bootid_other.go", "ctime_other.go", "diskfree_darwin.go", "diskfree_other.go", "filelock_other.go", "mount_other.go", "mount_unixother.go", "ownfolder_other.go", "renamenew_other.go"},
	"internal/wiki":   {},
}

// TestUnbuiltFilesAreStandIns: on Linux, the files of a folder of
// unbuiltStandIns that the typed source leaves out (go build's choice) are
// exactly those it lists. A file of logic only another system builds would
// pass the typed guards unread, so any other file left out fails; a file
// that is built again comes out of the list.
func TestUnbuiltFilesAreStandIns(t *testing.T) {
	if build.Default.GOOS != "linux" {
		t.Skip("unbuiltStandIns is Linux's, where the guards run")
	}
	s := readTypedSource(t)
	for _, dir := range slices.Sorted(maps.Keys(unbuiltStandIns)) {
		names, _ := globGo(dir + "/*.go")
		if len(names) == 0 {
			t.Fatalf("no Go files in %s: the guard would read nothing there", dir)
		}
		for _, name := range names {
			file := filepath.Base(name)
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			if read := s.files[dir+"/"+file] != nil; read == slices.Contains(unbuiltStandIns[dir], file) {
				t.Errorf("%s/%s: go build takes it here: %v, and unbuiltStandIns says the opposite. "+
					"A file only another system builds isn't read by the guards: keep in it no more than a stand-in "+
					"for a file Linux builds, and list it in unbuiltStandIns; a file that is built again comes out of the list.",
					dir, file, read)
			}
		}
	}
}
