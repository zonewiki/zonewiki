package main

import (
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A Go test lives in the lowest package whose code it reaches. For each
// Test or Fuzz function of a package P, the names of Zonewiki's it reaches
// are sorted by the folder that declares them: functions, methods (a
// promoted one is its declaring package's: cn.CreateTask is tasks'),
// package-level variables and constants; not types (a parameter's type says
// nothing) nor fields (wk.Store.Cfg is plumbing) nor locals. A name declared in a
// _test.go file (a helper, a test's table) or in wikitest is followed into
// its declaration, and what that reaches counts. The fixtures
// (testHomeFixtures), which make the wiki, store, access, content, search,
// tools or web under test, layouttest, which spells the test paths, and
// branchlocktest, which locks a branch against commits, are neither counted
// nor followed: counted, every wiki test would name the wiki, and a test
// locking a branch would seem to reach a folder its package doesn't import. A test that reaches something of P
// belongs; one that reaches nothing of P and only packages P imports
// fails, naming the one of them that imports the others. One that reaches nothing of
// Zonewiki's (the standard library only) isn't flagged, nor one that reaches
// go/ast, go/parser or go/types: a guard, which reads the code rather than
// runs it. Not seen: wiki code a test runs only through a hook the wiki
// installs (store's commit hook, content's TaskWritten), which such a test
// is listed for in testHomeToday; a call by reflection; a test file go
// build leaves out here.
//
// Each folder is type-checked as go test builds it: P's code with its
// internal tests, then its external tests (P_test) against that, with what
// imports P (wikitest) checked again against it. Everything else comes from
// readTypedSource, checked once for all guards. A folder that doesn't
// type-check fails the guard, and so does finding fewer tests than
// testHomeLeast says in a folder: a guard that read nothing would pass.
func TestTestsLiveInTheLowestPackage(t *testing.T) {
	g := newTestHomeGraph(t)
	found, counted := map[string]string{}, map[string]int{}
	for _, dir := range g.testDirs() {
		tests := g.reachedByTests(dir)
		counted[dir] = len(tests)
		for test, named := range tests {
			if home := g.homeOf(dir, named); home != "" {
				found[dir+" "+test] = home
			}
		}
	}
	for _, dir := range slices.Sorted(maps.Keys(testHomeLeast)) {
		if counted[dir] < testHomeLeast[dir] {
			t.Fatalf("%d tests found in %s, fewer than the %d of testHomeLeast: the guard would pass what it didn't read", counted[dir], dir, testHomeLeast[dir])
		}
	}
	for _, k := range slices.Sorted(maps.Keys(found)) {
		if testing.Verbose() {
			t.Logf("%s -> %s", k, found[k]) // today's flags, for testHomeToday
		}
		if _, ok := testHomeToday[k]; !ok {
			t.Errorf("%s reaches nothing of its own package, only of %s: it belongs there (or, about a hook its package installs, say why in testHomeToday)", k, found[k])
		}
	}
	for _, k := range slices.Sorted(maps.Keys(testHomeToday)) {
		if found[k] == "" {
			t.Errorf("%s: in testHomeToday, and it reaches its own package now (or is gone): take the entry out", k)
		}
	}
}

// testHomeLeast: fewer tests than each folder holds (2026-12-12, after the
// moves: wiki 267, content 315, store 125, search 43, news 30; after
// spaces' move, wiki 80 and spaces 192; 2026-12-15, after content's
// tests of one layer moved to it: content 143, shared 23, pages 286,
// tasks 177; after the access piece's moves out of the wiki, wiki 73),
// with room for the wiki's and the store's to move down.
var testHomeLeast = map[string]int{"internal/search": 38, "internal/news": 26, "internal/spaces": 180, "internal/wiki": 67, "internal/content": 130, "internal/shared": 20, "internal/pages": 270, "internal/tasks": 165, "internal/store": 110}

// testHomeFixtures: what makes a test's wiki, store, access, content,
// search, tools or web, by folder and name; reaching it says nothing about
// what is tested.
var testHomeFixtures = map[string]bool{
	"internal/wiki/wikitest New": true, "internal/wiki testWiki": true, "internal/wiki NewWikiIn": true,
	"internal/content testContent": true, "internal/content NewIn": true, "internal/content New": true,
	"internal/shared testShared": true, "internal/shared New": true,
	"internal/pages testPages": true, "internal/pages New": true,
	"internal/tasks testTasks": true, "internal/tasks New": true,
	"internal/search testSearch": true, "internal/search New": true,
	"internal/news testNews": true, "internal/news New": true,
	"internal/spaces testSpaces": true, "internal/spaces New": true,
	"internal/access testAccess": true, "internal/access NewIn": true,
	"internal/store testStore": true, "internal/store NewIn": true, "internal/store New": true,
	"internal/mcp toolsFor": true, "internal/web web": true, "internal/web New": true, "internal/web newServer": true,
}

// pagesAndTasksInContent: why a test that reaches nothing of content's
// own code is in content all the same: it reaches pages and tasks both
// (a move's links in task files, a page's lists), and content is the
// lowest package that imports the two.
const pagesAndTasksInContent = "reaches pages and tasks both, nothing of content's own: no package below content imports the two"

// testHomeToday: "folder Test" of the tests TestTestsLiveInTheLowestPackage
// flags, and why each is where it is: "moves to" its home until it is
// moved, or what of its package it reaches that the guard can't see (a
// hook). A list that only gets shorter.
var testHomeToday = map[string]string{
	"internal/spaces TestTwoRootsRefusedAcrossStores":                                "its last space row went with 4e2 (space end across stores, now spaceendacross_test.go); the tag rename, undo and list move rows went with 4h1, 4h2 and 4g2; the row left (a note filed into another store's space) is pages' MoveQuicknote: goes with that row",
	"internal/shared TestTaskCarryingUploadsMovesAcrossStores":                       "shared's hook carryTaskFiles (the task store's Carry, installed by NewAccess), which the guard can't see: its copy into dev and removal of main's upload are what the sequence lands",
	"internal/shared TestTaskCarryingUploadsCopyFailsRefused":                        "shared's hook carryTaskFiles (Carry, installed by NewAccess), which the guard can't see: its copy, not MayFail, is what refuses the move",
	"internal/shared TestTaskCarryingUploadsRemovalFailsPending":                     "shared's hook carryTaskFiles (Carry, installed by NewAccess), which the guard can't see: its removal, not MayFail, is what stays pending for the start",
	"internal/shared TestTaskCarryingUploadsRemovalLandsAfterAnEdit":                 "shared's hook carryTaskFiles (Carry, installed by NewAccess), which the guard can't see: its copy and pending removal are what the start judges",
	"internal/shared TestTaskMoveBack4g3UploadStillThere":                            "shared's hook carryTaskFiles (Carry, installed by NewAccess), which the guard can't see: its upload moved back onto the old one is the case",
	"internal/shared TestTaskMoveBack4b4StrayFileKeptBeside":                         "shared's hook carryTaskFiles (Carry, installed by NewAccess), which the guard can't see: its upload moved back onto a stray file is the case",
	"internal/shared TestTaskCarrying5RestoredNewStoreKeepsTheOldCopy":               "shared's hook carryTaskFiles (Carry, installed by NewAccess), which the guard can't see: its copy and pending removal, the new copy then reset away, are what the start judges",
	"internal/search TestTheGrepReadsTheStoreForWhoSeesIt":                           "content's grep, held here because search's suite is the lowest that runs on the SQLite store (searchstore_sqlite_test.go): moves to content when content's does (B6.8b3)",
	"internal/wiki/wikitest TestWithGroupsMakesEachUsersStore":                       "wikitest's own helper WithGroups, which the guard counts as no package's code (a helper package): its test is wikitest's",
	"internal/wiki/wikitest TestNewLeavesMainsSecretFolderUnshared":                  "wikitest's own helper New and its settings, which the guard counts as no package's code (a helper package): its test is wikitest's",
	"internal/wiki/wikitest TestImportOpWikiKeepsAHistory":                           "wikitest's own helper ImportOpWiki, which the guard counts as no package's code (a helper package): its test is wikitest's",
	"internal/wiki/wikitest TestSemanticPagesAreMainsPages":                          "wikitest's own fixture SemanticPages through its helper New, which the guard counts as no package's code (a helper package): its test is wikitest's",
	"internal/wiki/wikitest TestWikitestNewRefusesRelInNoStore":                      "wikitest's own helper New and its check at the test's end (storetest.PagesInStores), which the guard counts as no package's code (a helper package): its test is wikitest's",
	"internal/wiki/wikitest TestByHandPutsAPageInTheWikisStore":                      "wikitest's own helpers ByHand and OnDiskOnly, which the guard counts as no package's code (a helper package): their test is wikitest's",
	"internal/wiki/wikitest TestLandTextsLandsThroughTheWikisStore":                  "wikitest's own helper LandTexts, which the guard counts as no package's code (a helper package): its test is wikitest's",
	"internal/wiki/wikitest TestSequenceStepHelpersRunOnceAtTheirStep":               "wikitest's own hooks AfterSequenceGain and AtSequenceIntent (each a store.Steps it installs), which the guard counts as no package's code: their test is wikitest's",
	"internal/wiki/wikitest TestDoorsTwinsHoldEachPlacesPage":                        "wikitest's own helpers DoorsTwins, DoorsAims and DoorsFiles, which the guard counts as no package's code (a helper package): their test is wikitest's",
	"internal/wiki/wikitest TestSourceTrailerCommitCommitsItsPage":                   "wikitest's own helper SourceTrailerCommit, which the guard counts as no package's code (a helper package): its test is wikitest's",
	"internal/wiki/wikitest TestConfigWikiSpacesTakesUpTheSpacesFiles":               "wikitest's own helper ConfigWikiSpaces, which the guard counts as no package's code (a helper package): its test is wikitest's",
	"internal/content TestOnSQLiteDraftWriterIsTheEntrysWriter":                      "pages' DraftWriter on the SQLite store: content's suite is the lowest that opens one (writersOnSQLite); pages' own case is git's (TestDraftWriterIsToldWhoSeesThePage)",
	"internal/content TestAContentsTaskStoreHooksAreItsOwn":                          "reaches content's TaskFiles.Carry hook, a call through a field the guard can't see",
	"internal/content TestTheMetaEntrySaysWhatItSaidOfTheEmbeds":                     "names pages' code only, and reads what the tasks' kinds find in a page, which content.New hands to the pages (testPages gives them none)",
	"internal/content TestAMainSpaceRenameRepointsHerPrivateLink":                    pagesAndTasksInContent,
	"internal/content TestAMoveRepointsAnotherPlacesTaskFileAfterItsLeftover":        pagesAndTasksInContent,
	"internal/content TestAMoveRepointsTheMoversOwnLinks":                            pagesAndTasksInContent,
	"internal/content TestAMovedPageAndANoteKeepTheirListsThroughTheKinds":           pagesAndTasksInContent,
	"internal/content TestAMovedPageKeepsItsLists":                                   pagesAndTasksInContent,
	"internal/content TestAMovesTaskLinksAreRepointedPastAnotherPlacesBadFile":       pagesAndTasksInContent,
	"internal/content TestAMovesTaskLinksLandInTheMoversCommit":                      pagesAndTasksInContent,
	"internal/content TestANarrowedMainSpaceKeepsOutsidersLinks":                     pagesAndTasksInContent,
	"internal/content TestAPageAndATaskAreSyncedWithZoneSync":                        pagesAndTasksInContent,
	"internal/content TestAPlainListNameInAPrivateSpaceIsTheSpaces":                  pagesAndTasksInContent,
	"internal/content TestARenameCommitsOthersDraftsOnlyOfWhatItWrites":              pagesAndTasksInContent,
	"internal/content TestASQLiteTaskWriteRefusesWhereTheLeftoversWritersCantBeRead": pagesAndTasksInContent,
	"internal/content TestASyncedSaveStoppedBeforeGitStaysADraft":                    pagesAndTasksInContent,
	"internal/content TestATasksLinkFollowsAMoveOnlyInTheSpaceThePageEnters":         pagesAndTasksInContent,
	"internal/content TestAnAppendedNoteKeepsItsLists":                               pagesAndTasksInContent,
	"internal/content TestOnSQLiteARenameCommitsOthersTaskDraftsOnlyOfWhatItWrites":  pagesAndTasksInContent,
	"internal/content TestTheWikisDayIsItsTimezones":                                 pagesAndTasksInContent,
	"internal/spaces TestAListMovesOnlyBetweenPlacesTheMoverWrites":                  "reaches content only, through testSpaces' spaces: moves to internal/content (T1)",
	"internal/spaces TestAPrivateSpacesPagesStayInTheirUsersSight":                   "reaches content only, through testSpaces' spaces: moves to internal/content (T1)",
	"internal/spaces TestAPrivateSpacesUploadIsKnownByItsAddress":                    "reaches content only, through testSpaces' spaces: moves to internal/content (T1)",
	"internal/spaces TestCanManageListNeedsWrite":                                    "reaches content only, through testSpaces' spaces: moves to internal/content (T1)",
	"internal/spaces TestHistoryHidesAListNameByTheFilesWithoutACommit":              "reaches content only, through testSpaces' spaces: moves to internal/content (T1)",
	"internal/spaces TestHistoryHidesAListNameWhenASpacesRegistryCantBeRead":         "reaches content only, through testSpaces' spaces: moves to internal/content (T1)",
	"internal/spaces TestHistoryHidesAListNameWhenSpacesCantBeListed":                "reaches content only, through testSpaces' spaces: moves to internal/content (T1)",
	"internal/spaces TestHistoryHidesTheNameOfAListOfASpaceUnseen":                   "reaches content only, through testSpaces' spaces: moves to internal/content (T1)",
	"internal/spaces TestHistoryNamesAListMovedToWhereTheReaderSees":                 "reaches content only, through testSpaces' spaces: moves to internal/content (T1)",
	"internal/wiki TestACommitsHookDoesNotWaitForTheTaskView":                        "reaches the wiki's commit hook",
	"internal/wiki TestAGeneralIsMadeByItsPlacesOwnersAlone":                         "moves to internal/spaces (T1)",
	"internal/wiki TestAMadeSpacesListsAreNamedOnlyToWhoSeesThem":                    "moves to internal/spaces (T1)",
	"internal/wiki TestAPlaceNobodyNamedIsNoOnes":                                    "reaches search's PlaceOfDoc, and names pages.ImportInto, which search's tests may not import (searchTestImports, TestOnlyTheWikiMakes/Pages)",
	"internal/wiki TestRescanStartRefusedOnFirstScanFailure":                         "Zonewiki's start (OpenFolder, StartFromSettings) run in a child process of the test binary (startKindChildRun), which the guard can't see",
	"internal/wiki TestStartNewWikiMainThenFileThroughStart":                         "Zonewiki's start (OpenFolder, StartFromSettings) run in a child process of the test binary (startKindChildRun), which the guard can't see",
	"internal/wiki TestStartNewWikiMainLeftThroughStart":                             "Zonewiki's start (OpenFolder, StartFromSettings) run in a child process of the test binary (startKindChildRun), which the guard can't see",
	"internal/wiki TestInitStartWithoutTerminal":                                     "Zonewiki's start under --init (OpenFolder's InitFolder and its question, initAsk) run in a child process of the test binary (startKindChildRun), which the guard can't see",
	"internal/wiki TestStartRefusesWhatItDoesNotServe":                               "Zonewiki's start (OpenFolder, StartFromSettings) run in a child process of the test binary (startKindChildRun), which the guard can't see",
	"internal/wiki TestStartWritesNothingBeforeLock":                                 "Zonewiki's start (OpenFolder, StartFromSettings) run in a child process of the test binary (startKindChildRun), which the guard can't see",
	"internal/wiki TestAMentionIsToldOnceWhenAPageGainsIt":                           "reaches the wiki's commit hook",
	"internal/wiki TestAReloadThatDropsTheLoginKeepsIt":                              "moves to internal/spaces (T1)",
	"internal/wiki TestASignupLinkSpentMeanwhileMakesNoSecondUser":                   "moves to internal/spaces (T1)",
	"internal/wiki TestAUserRemovedByHandLosesTheirConnections":                      "moves to internal/spaces (T1)",
	"internal/wiki TestChangeSettingsEndsAFormerAdminsLinks":                         "reaches start's settings hook (settingsTaken), which hands the change to spaces",
	"internal/wiki TestANewNoshareTagHidesItsPageBeforeTheConnectionsSweep":          "holds start's settings hooks (settingsSwapped, settingsTaken): content's noshare answers forgotten before the connections' sweep",
	"internal/wiki TestANewNoshareTagHidesItsPageBeforeSettingsTaken":                "holds start's hook settingsSwapped: content's noshare answers forgotten with the swap, before settingsTaken",
	"internal/wiki TestEveryMoveToAnotherSpaceStartsTheHistory":                      "moves to internal/spaces (T1)",
	"internal/wiki TestEveryoneIsNoGroupsName":                                       "moves to internal/spaces (T1)",
	"internal/wiki TestFocusCases":                                                   "reads testdata/focus_cases.json; tasklogic may import no os (layers guard)",
	"internal/wiki TestNoLoginLineLoggedAndDroppedAtAWrite":                          "moves to internal/spaces (T1)",
	"internal/wiki TestReloadClearsNoshare":                                          "moves to internal/spaces (T1)",
	"internal/wiki TestReloadDoesNotCommit":                                          "moves to internal/spaces (T1)",
	"internal/wiki TestReloadSettings":                                               "moves to internal/spaces (T1)",
	"internal/wiki TestRequireEmailIdleLoggedAsItsReasonChanges":                     "moves to internal/spaces (T1)",
	"internal/wiki TestShareTargetsYesIsTheMovesYes":                                 "moves to internal/spaces (T1)",
	"internal/wiki TestSpacesStartLinesBeforeNaming":                                 "moves to internal/spaces (T1)",
	"internal/wiki TestTheMainSpaceEndsNotByHand":                                    "moves to internal/spaces (T1)",
}

// testHomeSource: what a test that reads the code (go/ast, go/parser,
// go/types) is marked by among the folders it reaches.
const testHomeSource = "(source)"

// testHomeGraph: Zonewiki's packages as go test builds each folder's, and
// the declarations of the test helpers and wikitest, to follow a name into.
type testHomeGraph struct {
	t      *testing.T
	shared *internalImporter          // readTypedSource's: the standard library and Zonewiki's code without tests
	pkgs   map[string]*types.Package  // by import path, those checked here (wikitest, a folder main doesn't import)
	files  map[string]*testHomeFiles  // by folder, parsed once, so a package checked again keeps its positions
	lower  map[string]map[string]bool // by folder, the folders it imports, directly or through another
	decls  map[token.Pos]ast.Node     // a helper's declaration, by its name's position
	info   *types.Info
}

// testHomeFiles: a folder's files go build takes, split into its package's,
// its internal tests' and its external tests'.
type testHomeFiles struct{ src, internal, external []*ast.File }

func newTestHomeGraph(t *testing.T) *testHomeGraph {
	readTypedSource(t)
	return &testHomeGraph{t: t, shared: typedSource.im, pkgs: map[string]*types.Package{}, files: map[string]*testHomeFiles{},
		lower: map[string]map[string]bool{}, decls: map[token.Pos]ast.Node{}, info: &types.Info{Uses: map[*ast.Ident]types.Object{}}}
}

// testHomeDir and testHomePath turn an import path into its folder under
// go/ and back; the main package is ".".
func testHomeDir(path string) string {
	if path == "main" {
		return "."
	}
	return strings.TrimPrefix(path, "zonewiki/")
}

func testHomePath(dir string) string {
	if dir == "." {
		return "main"
	}
	return "zonewiki/" + dir
}

// testHomeHelpers: the packages of helpers for tests alone, whose
// declarations are followed as a _test.go file's are: wikitest, and
// sharedtest (the page writes' lock held for a test).
var testHomeHelpers = map[string]bool{"internal/wiki/wikitest": true, "internal/shared/sharedtest": true}

// Import: the standard library and Zonewiki's code from readTypedSource;
// testHomeHelpers, and a folder it didn't read, checked here.
func (g *testHomeGraph) Import(p string) (*types.Package, error) {
	if !strings.HasPrefix(p, "zonewiki/") {
		pkg, err := g.shared.std.Import(p)
		if err != nil {
			g.t.Fatalf("the package %s couldn't be type-checked from its source: %v", p, err)
		}
		return pkg, nil
	}
	if pkg := g.pkgs[p]; pkg != nil {
		return pkg, nil
	}
	if pkg := g.shared.pkgs[p]; pkg != nil && !testHomeHelpers[testHomeDir(p)] {
		return pkg, nil
	}
	files := g.parsed(testHomeDir(p))
	g.pkgs[p] = g.check(p, files.src, g)
	if testHomeHelpers[testHomeDir(p)] {
		g.index(files.src)
	}
	return g.pkgs[p], nil
}

// lowerOf: the folders dir's code imports, directly or through another.
func (g *testHomeGraph) lowerOf(dir string) map[string]bool {
	if lower := g.lower[dir]; lower != nil {
		return lower
	}
	pkg := typedSource.s.pkg
	if dir != "." {
		pkg, _ = g.Import(testHomePath(dir))
	}
	lower := map[string]bool{}
	for _, imp := range pkg.Imports() {
		if d, ok := strings.CutPrefix(imp.Path(), "zonewiki/"); ok {
			lower[d] = true
			maps.Copy(lower, g.lowerOf(d))
		}
	}
	g.lower[dir] = lower
	return lower
}

// check type-checks files as the package path; a type error fails the test,
// since a name left unresolved would let anything pass.
func (g *testHomeGraph) check(path string, files []*ast.File, im types.Importer) *types.Package {
	var errs []string
	conf := types.Config{Importer: im, Error: func(err error) { errs = append(errs, err.Error()) }}
	pkg, _ := conf.Check(path, g.shared.s.fset, files, g.info)
	if len(errs) > 0 || pkg == nil {
		g.t.Fatalf("%s didn't type-check (%d errors), so the guard can't tell what a test reaches:\n%s",
			path, len(errs), strings.Join(errs[:min(10, len(errs))], "\n"))
	}
	return pkg
}

// parsed: dir's files go build takes, parsed once.
func (g *testHomeGraph) parsed(dir string) *testHomeFiles {
	if files := g.files[dir]; files != nil {
		return files
	}
	names, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil || len(names) == 0 {
		g.t.Fatalf("no Go files read in %s (%v): the guard would read nothing there", dir, err)
	}
	files := &testHomeFiles{}
	for _, name := range names {
		if ok, err := build.Default.MatchFile(dir, filepath.Base(name)); err != nil {
			g.t.Fatal(err)
		} else if !ok {
			continue
		}
		f, err := parser.ParseFile(g.shared.s.fset, name, nil, 0)
		if err != nil {
			g.t.Fatal(err)
		}
		switch {
		case !strings.HasSuffix(name, "_test.go"):
			files.src = append(files.src, f)
		case strings.HasSuffix(f.Name.Name, "_test"):
			files.external = append(files.external, f)
		default:
			files.internal = append(files.internal, f)
		}
	}
	g.files[dir] = files
	return files
}

// testDirs: the folders under go/ that hold a test file.
func (g *testHomeGraph) testDirs() []string {
	var dirs []string
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && p != "." && (d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".")) {
			return filepath.SkipDir
		}
		if dir := filepath.ToSlash(filepath.Dir(p)); !d.IsDir() && strings.HasSuffix(p, "_test.go") && !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
		return nil
	})
	if err != nil || len(dirs) == 0 {
		g.t.Fatalf("no folder with tests found (%v): the guard would pass what it didn't read", err)
	}
	return dirs
}

// testHomeWith: the importer an external test sees, its package with the
// internal tests, and what imports that package (wikitest) checked again
// against it, as go test builds them.
type testHomeWith struct {
	g     *testHomeGraph
	path  string
	pkg   *types.Package
	again map[string]*types.Package
}

func (w testHomeWith) Import(p string) (*types.Package, error) {
	if p == w.path {
		return w.pkg, nil
	}
	if pkg := w.again[p]; pkg != nil {
		return pkg, nil
	}
	if dir, ok := strings.CutPrefix(p, "zonewiki/"); ok && w.g.lowerOf(dir)[testHomeDir(w.path)] {
		w.again[p] = w.g.check(p, w.g.parsed(dir).src, w)
		return w.again[p], nil
	}
	return w.g.Import(p)
}

// reachedByTests: each test of dir, and the folders of the names it reaches.
func (g *testHomeGraph) reachedByTests(dir string) map[string]map[string]bool {
	for helpers := range testHomeHelpers {
		g.Import(testHomePath(helpers)) // their helpers are followed
	}
	files, path := g.parsed(dir), testHomePath(dir)
	var withInternal *types.Package
	if len(files.internal) > 0 {
		withInternal = g.check(path, append(slices.Clone(files.src), files.internal...), g)
	} else if dir == "." {
		withInternal = typedSource.s.pkg
	} else {
		withInternal, _ = g.Import(path)
	}
	if len(files.external) > 0 {
		g.check(path+"_test", files.external, testHomeWith{g, path, withInternal, map[string]*types.Package{}})
	}
	out := map[string]map[string]bool{}
	for _, f := range append(slices.Clone(files.internal), files.external...) {
		g.index([]*ast.File{f})
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil && fd.Name.Name != "TestMain" &&
				(strings.HasPrefix(fd.Name.Name, "Test") || strings.HasPrefix(fd.Name.Name, "Fuzz")) {
				out[fd.Name.Name] = map[string]bool{}
			}
		}
	}
	for _, f := range append(slices.Clone(files.internal), files.external...) {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && out[fd.Name.Name] != nil && fd.Recv == nil {
				g.reach(fd.Body, out[fd.Name.Name], map[ast.Node]bool{})
			}
		}
	}
	return out
}

// index keeps the declarations of files' functions, methods, variables and
// constants by their names' positions.
func (g *testHomeGraph) index(files []*ast.File) {
	for _, f := range files {
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				g.decls[d.Name.Pos()] = d
			case *ast.GenDecl:
				for _, s := range d.Specs {
					if vs, ok := s.(*ast.ValueSpec); ok {
						for _, n := range vs.Names {
							g.decls[n.Pos()] = vs
						}
					}
				}
			}
		}
	}
}

// reach adds to named the folder of each Zonewiki name n uses, following a
// helper's into its declaration (seen: those followed already).
func (g *testHomeGraph) reach(n ast.Node, named map[string]bool, seen map[ast.Node]bool) {
	if n == nil || seen[n] {
		return
	}
	seen[n] = true
	ast.Inspect(n, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		obj := g.info.Uses[id]
		if obj == nil || obj.Pkg() == nil {
			return true
		}
		if p := obj.Pkg().Path(); p == "go/ast" || p == "go/parser" || p == "go/types" {
			named[testHomeSource] = true
		}
		if p := obj.Pkg().Path(); p != "main" && !strings.HasPrefix(p, "zonewiki") {
			return true
		}
		switch o := obj.(type) {
		case *types.TypeName, *types.PkgName, *types.Label, *types.Builtin, *types.Nil:
			return true
		case *types.Var:
			if o.IsField() {
				return true
			}
		}
		file := g.shared.s.fset.Position(obj.Pos()).Filename
		dir := filepath.ToSlash(filepath.Dir(file))
		if testHomeFixtures[dir+" "+obj.Name()] || dir == "internal/layouttest" || dir == "internal/branchlocktest" {
			return true // layouttest only spells the layout's paths, branchlocktest only locks a branch: neither is a home
		}
		if strings.HasSuffix(file, "_test.go") || testHomeHelpers[dir] {
			d := g.decls[obj.Pos()]
			if d == nil && obj.Parent() == obj.Pkg().Scope() {
				g.t.Fatalf("%s %s: no declaration recorded, so the guard can't tell what it reaches", dir, obj.Name())
			}
			g.reach(d, named, seen) // a helper or a test's table: what it reaches counts
			return true
		}
		if obj.Parent() != nil && obj.Parent() != obj.Pkg().Scope() {
			return true // a local of the package's code (a closure's)
		}
		named[dir] = true
		return true
	})
}

// homeOf: where a test of dir that reaches the folders named belongs, if it
// reaches nothing of dir and only folders dir imports; "" if it belongs.
func (g *testHomeGraph) homeOf(dir string, named map[string]bool) string {
	if named[dir] || named[testHomeSource] || len(named) == 0 {
		return ""
	}
	for d := range named {
		if !g.lowerOf(dir)[d] {
			return ""
		}
	}
	// The one of them that imports the others, or none.
	dirs := slices.Sorted(maps.Keys(named))
home:
	for _, h := range dirs {
		for _, d := range dirs {
			if d != h && !g.lowerOf(h)[d] {
				continue home
			}
		}
		return h
	}
	return "a package importing " + strings.Join(dirs, " and ")
}
