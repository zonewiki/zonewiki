package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Zonewiki's Go code is packages whose imports point down only, so that
// what each holds can be read, tested and changed without those above it.
// From the bottom:
//
//   - the leaf packages (go/internal/asker, mdtext, taskmodel, taskfiles,
//     textsearch …): one thing each, importing nothing of Zonewiki or only
//     other leaves.
//   - the markdown renderer (go/internal/render): markdown to HTML, math,
//     element ids, a page's headings, sections and checkboxes as the
//     parser finds them. Its rule keeps it from
//     importing more of Zonewiki than the leaf packages renderImports
//     names, or net/http.
//   - the semantic index (go/internal/semantic): a page's sections as
//     vectors of its model, kept fresh in the background, searched by
//     meaning. Its rule keeps it from importing more
//     of Zonewiki than semanticImports names, and from net/http but for
//     the client that downloads its model.
//   - the storage interface (go/internal/storage) and its stores (the git
//     store, go/internal/gitstore): what the wiki holds, as a store keeps
//     it, below the wiki's store, which is to hold one.
//     Its rule keeps each from importing more of
//     Zonewiki than storageLayerImports names for it, and from net/http.
//   - the wiki's store (go/internal/store): the commits, the settings in
//     effect and their reloading, the config, the mail spool, the storage
//     and usage counts. Its rule keeps it from importing
//     more of Zonewiki than storeImports names (leaves), and from net/http.
//   - the access layer (go/internal/access): places, who is in one, who
//     may see and change what, users, groups, connections, the guides'
//     readings. Its rule keeps it from importing
//     more of Zonewiki than accessImports names (the store and leaves),
//     and from net/http.
//   - search (go/internal/search): the wiki's search on content: its
//     indexes per place, who sees a document, the ranking, semantic search.
//     Its rule keeps it from importing more of
//     Zonewiki than searchImports names (content, the access layer, the
//     store and leaves), and from net/http.
//   - news (go/internal/news): the wiki's news on content, beside search:
//     watching, mentions, what is told and mailed, the morning's mail.
//     Its rule keeps it from importing more of
//     Zonewiki than newsImports names (content, the access layer, the
//     store and leaves), and from net/http.
//   - spaces (go/internal/spaces): the wiki's spaces on content and news:
//     spaces made, moved and given away, groups, sign-up, links, the
//     settings' edits, the naming of a wiki. Its rule
//     keeps it from importing more of Zonewiki than spacesImports names
//     (news, content, the access layer, the store and leaves; not search),
//     and from net/http.
//   - the wiki (go/internal/wiki): what runs at start (the upgrades,
//     imports, getting started), NewWiki, which makes a wiki of content,
//     search, news and spaces, the catalog's texts the doors and the start
//     say, and the names the doors read through it.
//     Its rule keeps it from importing
//     more of Zonewiki than wikiImports names (the leaf packages, the
//     store, the access layer, the renderer and the semantic index), and from net/http.
//   - the assistants' tools (go/internal/mcp): the MCP protocol, the tools
//     and their table. Its rule keeps them from
//     importing more of Zonewiki than mcpImports names (the wiki and leaf
//     packages), the web least of all, and from net/http: their HTTP door,
//     /mcp, is the web's.
//   - the web (go/internal/web): the routes and their handlers, the views
//     and templates, login, sessions, OAuth, the browser's files, the HTTP
//     door of the assistants (/mcp). Its rule keeps it
//     from importing more of Zonewiki than webImports names (the tools, the
//     wiki and leaf packages).
//   - package main (go/): the flags, the start-up, the command-line
//     commands. Its rule keeps its files (its tests
//     aside) from importing more than mainImports names: not the access
//     layer, and of the store only storeForDoors' names. Nothing can
//     import it.
//
// Each rule is a row of layerImportRules, which
// TestEveryLayerImportsOnlyItsList holds. No package can import one above
// it: Go refuses a cycle, and package main can't be imported at all. What
// the rules add is that each package imports no more than its list says, each import with why, so that none
// comes to lean on one it shouldn't (the tools on the web, the renderer on
// the wiki).
//
// Inside the wiki, which is one package, Go refuses nothing: any file may
// use what any other declares. No guard orders its files: the layers have
// moved out into packages, and what is left is the start and, below it, the
// catalog's messages and the *alias.go files, which declare only aliases.
//
// HTTP is the web's: no package below it serves HTTP, and package main
// neither (TestOnlyTheWebServesHTTP). An operation is handed what it needs
// of a request (who asks, the form's values) and says what it did or why
// it refused, a tool is handed who asks and its arguments, and the
// handler, in the web, reads the request and writes the response. The one
// client below the web is the semantic index's, which downloads its model;
// package main has one too, the health command's, and names no more of
// net/http.

// layerImportRule: what the Go files of one folder may import of Zonewiki
// and of the standard library, and how its lists are checked. A field left
// zero adds nothing: no test list, no file list, no more refused, net/http
// refused in every file.
type layerImportRule struct {
	dir         string            // the folder from go/ ("." for package main)
	allowed     map[string]string // what its files import of Zonewiki, besides the package itself, each with why
	testAllowed map[string]string // what its tests (_test.go) import besides, each with why
	lists       string            // the lists' names, which the failure names
	hint        string            // where what it may not import goes, which the failure says
	files       []string          // its files but the tests, held to the disk (packageFilesOnDisk)
	filesWhy    string            // what a file listed in files is, which the failure says
	refused     []string          // packages of the standard library it imports in no file, besides net/http
	// httpOK: whether the file (its base name) may import the net/http
	// package path; nil: no file may.
	httpOK      func(file, path string) bool
	httpNames   []string // the names of net/http its files but the tests use, if httpOK lets one import it (nil: any)
	sqliteTests bool     // its tests tagged sqlitestore may import what sqliteTaggedTestMayImport allows
	helperFiles bool     // a package made for tests (wikitest): every file of it counts as a test's
	skipTests   bool     // its tests aren't read (package main's: the guards, which read every package)
	testsBelow  bool     // each of testAllowed is below the wiki for tests, not the package, and doesn't import it
	// zonefilesOK, testZonefilesOK: whether allowed, testAllowed may name
	// zonefiles (Zonewiki's own files built into the binary).
	zonefilesOK, testZonefilesOK bool
	// listCheck: why the entry path of allowed (test false) or testAllowed
	// (test true) is wrong for this folder, "" if it isn't.
	listCheck func(t *testing.T, path string, test bool) string
}

// everyFile: an httpOK for a layer whose files all may import net/http (the
// web, which serves it, and package main, whose names of it
// TestOnlyTheWebServesHTTP holds).
func everyFile(string, string) bool { return true }

// layerImportRules: a rule for every guarded folder, from the bottom. The
// lists and their reasons are the maps below; a rule adds what is special
// to its folder.
func layerImportRules() []layerImportRule {
	notIn := func(list map[string]string, why string) func(*testing.T, string, bool) string {
		return func(_ *testing.T, path string, test bool) string {
			if !test && list[path] == "" {
				return why
			}
			return ""
		}
	}
	rules := []layerImportRule{
		{dir: "internal/render", allowed: renderImports, lists: "renderImports",
			hint: "What it needs of the wiki is handed to it in render.Env (a function the wiki sets, as LoadsFrom), " +
				"and a pure helper it needs lives in it or in a leaf package."},
		{dir: "internal/place", allowed: placeImports, lists: "placeImports", refused: []string{"os", "io/fs"},
			hint: "A place reads no file. What depends on the wiki's files, users or an asker is the access layer's (place.go, membership.go)."},
		{dir: "internal/people", allowed: peopleImports, lists: "peopleImports",
			hint: "What needs the wiki, an asker's limits or a request is the access layer's (membership.go, access.go)."},
		{dir: "internal/refusal", allowed: refusalImports, lists: "refusalImports", files: refusalPackage,
			filesWhy: "it is a refusal's, its catalog or its doc",
			hint:     "What a door answers for a refusal is the door's (refusalStatus and callMCPTool, in the web)."},
		{dir: "internal/textmerge", allowed: textmergeImports, lists: "textmergeImports",
			hint: "It merges the texts it is handed; whose they are and what is saved is content's."},
		{dir: "internal/pagefiles", allowed: pagefilesImports, lists: "pagefilesImports", files: pagefilesPackage,
			filesWhy: "it is files, paths or names, no operation",
			hint:     "Who may reach a file, and what is asked of the wiki, is above it."},
		{dir: "internal/tasksyntax", allowed: tasksyntaxImports, lists: "tasksyntaxImports", files: tasksyntaxPackage,
			filesWhy: "it is syntax, names or their catalog, no operation",
			hint:     "What reads or writes the wiki's files or asks the wiki is above it."},
		{dir: "internal/tasklogic", allowed: tasklogicImports, lists: "tasklogicImports", files: tasklogicPackage,
			filesWhy: "it is pure task logic or its catalog, no operation", refused: []string{"os", "io/ioutil"},
			hint: "It reads no file. What reads or writes the wiki's files or asks the wiki is above it."},
		{dir: "internal/history", allowed: historyImports, lists: "historyImports", files: historyPackage,
			filesWhy: "it is what Zonewiki makes of git's answers, no operation",
			hint:     "What asks the wiki or sees for a reader is above it."},
		{dir: "internal/semantic", allowed: semanticImports, lists: "semanticImports, semanticHTTP",
			httpOK:    func(file, path string) bool { return slices.Contains(semanticHTTP[file], path) },
			httpNames: semanticHTTPNames,
			hint: "What it needs of the wiki is handed to it in semantic.Source (a function the wiki sets, as Files or MinScore); " +
				"of net/http it is a client for its model's files (downloadModel, embed_model.go) and no more: serving is the web's."},
	}
	for _, dir := range slices.Sorted(maps.Keys(storageLayerImports)) {
		rules = append(rules, layerImportRule{dir: dir, allowed: storageLayerImports[dir], testAllowed: storageLayerTestImports[dir],
			lists: "storageLayerImports, storageLayerTestImports",
			hint:  "A store answers what is there; who sees it is decided above the store."})
	}
	return append(rules, []layerImportRule{
		{dir: "internal/store", allowed: storeImports, testAllowed: storeTestImports, lists: "storeImports, storeTestImports",
			sqliteTests: true, testsBelow: true,
			hint: "What a commit or a change of the settings does above it, it hears through its hooks."},
		{dir: "internal/access", allowed: accessImports, testAllowed: accessTestImports, lists: "accessImports, accessTestImports",
			sqliteTests: true, testsBelow: true,
			listCheck: notIn(wikiImports, "which the wiki doesn't import itself: access imports only what is below the wiki"),
			hint:      "What a write does above it, the wiki does after asking it."},
		{dir: "internal/reformat", allowed: reformatImports, testAllowed: reformatTestImports, lists: "reformatImports, reformatTestImports",
			hint: "The format's plan and rewrites are pure: what reads or writes the wiki's tree, git or the lock is the command's (go/format.go)."},
		{dir: "internal/adopt", allowed: adoptImports, lists: "adoptImports",
			hint: "Adopt's checks read the folder's files and nothing else: git, the stage, the locks and the space's file are the command's (go/adopt.go)."},
		{dir: "internal/shared", zonefilesOK: true, allowed: sharedImports, testAllowed: sharedTestImports, lists: "sharedImports, sharedTestImports",
			sqliteTests: true, testsBelow: true,
			listCheck: func(_ *testing.T, path string, test bool) string {
				if !test && (wikiImports[path] == "" || contentImports[path] == "" && path != "zonefiles" ||
					slices.Contains([]string{"zonewiki/internal/content", "zonewiki/internal/pages", "zonewiki/internal/tasks"}, path)) {
					return "which the wiki or content doesn't import itself, or which is above shared: shared imports only what is below content, and neither pages nor tasks"
				}
				return ""
			},
			hint: "Content, pages and tasks rest on it."},
		{dir: "internal/tasks", allowed: tasksImports, testAllowed: tasksTestImports, lists: "tasksImports, tasksTestImports",
			sqliteTests: true, testsBelow: true,
			listCheck: func(t *testing.T, path string, test bool) string {
				if !test && (contentImports[path] == "" || path == "zonewiki/internal/content" || path == "zonewiki/internal/pages" ||
					importsReach(t, path, "zonewiki/internal/tasks")) {
					return "which content doesn't import itself, or which is above the tasks or beside them: tasks imports only what is below content, and not pages"
				}
				return ""
			},
			hint: "Content is above the tasks, the pages beside them."},
		{dir: "internal/pages", allowed: pagesImports, testAllowed: pagesTestImports, lists: "pagesImports, pagesTestImports",
			sqliteTests: true, testsBelow: true,
			listCheck: func(t *testing.T, path string, test bool) string {
				if !test && (contentImports[path] == "" || path == "zonewiki/internal/content" || path == "zonewiki/internal/tasks" ||
					path == "zonewiki/internal/tasksyntax" || importsReach(t, path, "zonewiki/internal/pages")) {
					return "which content doesn't import itself, or which is above the pages or beside them: pages imports only what is below content, and neither the tasks nor the task syntax"
				}
				return ""
			},
			hint: "Content is above the pages, the tasks beside them."},
		{dir: "internal/content", zonefilesOK: true, allowed: contentImports, testAllowed: contentTestImports, lists: "contentImports, contentTestImports",
			sqliteTests: true, testsBelow: true,
			listCheck: notIn(wikiImports, "which the wiki doesn't import itself: content imports only what is below the wiki"),
			hint:      "What content needs from above comes in through its hooks (tasks.Hooks) or the store's."},
		{dir: "internal/search", zonefilesOK: true, allowed: searchImports, testAllowed: searchTestImports, lists: "searchImports, searchTestImports",
			sqliteTests: true, testsBelow: true,
			listCheck: func(_ *testing.T, path string, test bool) string {
				if wikiImports[path] == "" && !(test && (path == "zonewiki/internal/layouttest" || path == "zonewiki/internal/store/storetest")) {
					return "which the wiki doesn't import itself: search and its tests import only what is below the wiki (a test, layouttest and storetest too)"
				}
				return ""
			},
			hint: "What search needs of a wiki it reads through the Content it embeds."},
		{dir: "internal/news", zonefilesOK: true, allowed: newsImports, testAllowed: newsTestImports, lists: "newsImports, newsTestImports",
			sqliteTests: true, testsBelow: true,
			listCheck: func(_ *testing.T, path string, test bool) string {
				if wikiImports[path] == "" && !(test && testOnlyHelpers[path] != "") || path == "zonewiki/internal/search" {
					return "which the wiki doesn't import itself, or search: news and its tests import only what is below the wiki (a test, a test-only helper too: testOnlyHelpers), beside search"
				}
				return ""
			},
			hint: "What news needs of a wiki it reads through the Content it embeds."},
		{dir: "internal/spaces", zonefilesOK: true, allowed: spacesImports, testAllowed: spacesTestImports, lists: "spacesImports, spacesTestImports",
			sqliteTests: true, testsBelow: true,
			listCheck: func(_ *testing.T, path string, test bool) string {
				if !test && wikiImports[path] == "" || path == "zonewiki/internal/search" {
					return "which the wiki doesn't import itself, or search: spaces and its tests import only what is below the wiki, and not search"
				}
				return ""
			},
			hint: "What spaces needs of a wiki it reads through the Content it embeds, or of news through its news field."},
		{dir: "internal/wiki", zonefilesOK: true, allowed: wikiImports, testAllowed: wikiTestImports, lists: "wikiImports, wikiTestImports", sqliteTests: true,
			hint: "An operation is handed what it needs of a request (who asks, the form's values) and says what it did or why it refused; " +
				"what a tool or a handler does with its answer stays in the tools or the web; a pure helper the wiki needs lives in it or in a leaf package."},
		{dir: "internal/wiki/wikitest", zonefilesOK: true, allowed: wikitestImports, testAllowed: wikiTestImports, lists: "wikiImports, wikitestImports, wikiTestImports",
			helperFiles: true, hint: "A test's wiki and helpers import what the wiki's tests do."},
		{dir: "internal/mcp", allowed: mcpImports, testAllowed: mcpTestImports, lists: "mcpImports, mcpTestImports", sqliteTests: true,
			hint: "A tool is handed who asks and its arguments and answers with text; the HTTP door, /mcp, is the web's (mcpweb.go). " +
				"A pure helper the tools need lives in them, in the wiki or in a leaf package."},
		{dir: "internal/web", testZonefilesOK: true, allowed: webImports, testAllowed: webTestImports, lists: "webImports, webTestImports", sqliteTests: true,
			httpOK: everyFile,
			hint:   "What the start or a command does stays in package main; a pure helper the web needs lives in it, in the wiki or in a leaf package."},
		{dir: ".", zonefilesOK: true, allowed: mainImports, lists: "mainImports", skipTests: true, httpOK: everyFile,
			hint: "Never the access layer, and of the store only storeForDoors' names (storedoors_guard_test.go): or ask the wiki's operation."},
	}...)
}

// importFoldersNot: the folders of go/internal/ with no row in
// layerImportRules, each with why (TestTheGuardsListsNameEveryFolder holds
// that every folder is in one or the other). A leaf here is held by the
// lists of the layers that import it, not by its own.
var importFoldersNot = map[string]string{
	"internal/asker":             "a leaf: who asks; imports nothing of Zonewiki",
	"internal/atomicfile":        "a leaf: a file written whole; imports nothing of Zonewiki (its tests modetest)",
	"internal/commitwords":       "a leaf: the words of commit subjects; imports nothing of Zonewiki",
	"internal/embeds":            "a leaf: what an embed points to; imports mdtext alone",
	"internal/encoder":           "a leaf: the model's network; imports nothing of Zonewiki",
	"internal/gitrepo":           "a leaf: git run in a repository; imports nothing of Zonewiki",
	"internal/jsonobj":           "a leaf: JSON's values as text; imports nothing of Zonewiki",
	"internal/mdimport":          "a leaf: a folder of markdown notes planned for an import; imports mdtext alone",
	"internal/mdtext":            "a leaf: markdown source text; imports nothing of Zonewiki",
	"internal/probetest":         "a test's helper: the probe of a place its asker can't see; imports asker alone; imported by tests alone",
	"internal/layouttest":        "a test's helper: the layout's paths from place and taskfiles; imported by tests alone (TestTestOnlyLeavesAreForTestsAlone)",
	"internal/modetest":          "a test's helper, which testOnlyLeaves names and TestTestOnlyLeavesAreForTestsAlone holds",
	"internal/branchlocktest":    "a test's helper, which testOnlyLeaves names and TestTestOnlyLeavesAreForTestsAlone holds",
	"internal/oplog":             "a leaf: Zonewiki's log; imports nothing of Zonewiki",
	"internal/said":              "a leaf: the types of the catalog's texts; imports nothing of Zonewiki",
	"internal/settingsfile":      "a leaf: the settings file's format; imports atomicfile alone",
	"internal/store/storetest":   "a test's helper, which testOnlyHelpers names and TestTestOnlyLeavesAreForTestsAlone holds",
	"internal/shared/sharedtest": "a test's helper, which testOnlyHelpers names and TestTestOnlyLeavesAreForTestsAlone holds",
	"internal/taskfiles":         "a leaf: the task store's files; imports other leaves and the storage interface",
	"internal/taskmodel":         "a leaf: a task as the task store keeps it; imports jsonobj and mdtext",
	"internal/textdiff":          "a leaf: edit scripts and diffs; imports nothing of Zonewiki",
	"internal/textsearch":        "a leaf: words and the full-text index; imports nothing of Zonewiki",
	"internal/tokenizer":         "a leaf: the model's tokenizer; imports nothing of Zonewiki",
	"internal/wikiarchive":       "a leaf: a whole wiki as one file; imports nothing of Zonewiki",
}

// importFolders: the folders of go/internal/ layerImportRules has a row
// for.
func importFolders() []string {
	var dirs []string
	for _, rule := range layerImportRules() {
		if rule.dir != "." {
			dirs = append(dirs, rule.dir)
		}
	}
	return dirs
}

// TestEveryLayerImportsOnlyItsList: the files of each folder
// layerImportRules names, their tests too (but package main's), import of
// Zonewiki only what its rule allows, and of net/http only what httpOK
// gives a file; each list names packages of go/internal/ alone, and passes
// the rule's own checks.
func TestEveryLayerImportsOnlyItsList(t *testing.T) {
	for _, rule := range layerImportRules() {
		t.Run(rule.dir, func(t *testing.T) { checkLayerImportRule(t, rule) })
	}
}

// checkLayerImportRule: TestEveryLayerImportsOnlyItsList for one rule.
func checkLayerImportRule(t *testing.T, rule layerImportRule) {
	t.Helper()
	names, _ := filepath.Glob(filepath.Join(rule.dir, "*.go"))
	if len(names) == 0 {
		t.Fatalf("no files in %s: the guard would pass whatever it imports", rule.dir)
	}
	if rule.files != nil {
		if onDisk := packageFilesOnDisk(rule.dir); !slices.Equal(onDisk, rule.files) {
			t.Errorf("%s's files but the tests are %q, and its rule lists %q (layers_guard_test.go): list a new file there only if %s",
				rule.dir, onDisk, rule.files, rule.filesWhy)
		}
	}
	self := "zonewiki/" + filepath.ToSlash(rule.dir)
	fset := token.NewFileSet()
	for _, name := range names {
		ofTests := strings.HasSuffix(name, "_test.go")
		if ofTests && rule.skipTests {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		ofTests = ofTests || rule.helperFiles
		httpName := ""
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			allowed := rule.allowed[path] != "" || path == self || ofTests && rule.testAllowed[path] != "" ||
				rule.sqliteTests && sqliteTaggedTestMayImport(t, rule.dir, name, path)
			if (path == "zonewiki" || path == "zonefiles" || strings.HasPrefix(path, "zonewiki/")) && !allowed {
				t.Errorf("%s imports %s: %s imports of Zonewiki only what its rule allows (%s, layers_guard_test.go). %s",
					name, path, rule.dir, rule.lists, rule.hint)
			}
			if slices.Contains(rule.refused, path) {
				t.Errorf("%s imports %s, which its rule refuses (layers_guard_test.go): %s reads no file. %s", name, path, rule.dir, rule.hint)
			}
			if path != "net/http" && !strings.HasPrefix(path, "net/http/") {
				continue
			}
			if rule.httpOK == nil || !rule.httpOK(filepath.Base(name), path) {
				t.Errorf("%s imports %s: below the web nothing imports net/http (layers_guard_test.go). %s", name, path, rule.hint)
			} else if path == "net/http" {
				httpName = "http"
				if im.Name != nil {
					httpName = im.Name.Name
				}
			}
		}
		if httpName != "" && rule.httpNames != nil && !ofTests {
			checkLayerImportHTTPNames(t, rule, name, httpName)
		}
	}
	for path := range rule.allowed {
		checkLayerImportEntry(t, rule, path, false)
	}
	for path := range rule.testAllowed {
		checkLayerImportEntry(t, rule, path, true)
	}
}

// checkLayerImportHTTPNames: the file name, which imports net/http as
// httpName, uses no name of it but rule.httpNames.
func checkLayerImportHTTPNames(t *testing.T, rule layerImportRule, name, httpName string) {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == httpName && !slices.Contains(rule.httpNames, sel.Sel.Name) {
				t.Errorf("%s names http.%s: %s uses of net/http only %s (layers_guard_test.go). %s",
					fset.Position(sel.Pos()), sel.Sel.Name, rule.dir, strings.Join(rule.httpNames, ", "), rule.hint)
			}
		}
		return true
	})
}

// checkLayerImportEntry: the entry path of rule's allowed list (test false)
// or test list is a package of go/internal/ with Go files (or zonefiles,
// where the rule lets that list name it), not the package itself if it is
// of the allowed list, passes the rule's listCheck, and, for a test list
// the rule holds below, is below the wiki for tests and neither the
// package nor one that imports it.
func checkLayerImportEntry(t *testing.T, rule layerImportRule, path string, test bool) {
	t.Helper()
	list := "allowed"
	if test {
		list = "test"
	}
	self := "zonewiki/" + filepath.ToSlash(rule.dir)
	if path == "zonefiles" {
		if test && !rule.testZonefilesOK || !test && !rule.zonefilesOK {
			t.Errorf("%s's %s list (%s) names zonefiles, which its rule doesn't let it name: "+
				"Zonewiki's own files are the wiki's, the web's and package main's", rule.dir, list, rule.lists)
		}
	} else if names, _ := filepath.Glob(filepath.Join(strings.TrimPrefix(path, "zonewiki/"), "*.go")); !strings.HasPrefix(path, "zonewiki/internal/") || len(names) == 0 {
		t.Errorf("%s's %s list (%s) names %s, which is no package of go/internal/ with Go files", rule.dir, list, rule.lists, path)
	}
	if !test && path == self {
		t.Errorf("%s's allowed list (%s) names the package itself, which it may import anyway: take it out", rule.dir, rule.lists)
	}
	if rule.listCheck != nil {
		if why := rule.listCheck(t, path, test); why != "" {
			t.Errorf("%s's %s list (%s) names %s, %s", rule.dir, list, rule.lists, path, why)
		}
	}
	if test && rule.testsBelow && (!belowTheWikiForTests(path) || path == self || importsReach(t, path, self)) {
		t.Errorf("%s's test list (%s) names %s, which the wiki doesn't import itself, or which imports %s: "+
			"its tests import only what is below the wiki and below it", rule.dir, rule.lists, path, rule.dir)
	}
}

// renderImports: the packages of Zonewiki the renderer (go/internal/render)
// imports, each with why: leaf packages, which import nothing of Zonewiki
// themselves. Not package main (Go refuses that anyway), nor a package of
// the wiki, the tools or the web: the renderer is handed what it needs of
// them (render.Env).
var renderImports = map[string]string{
	"zonewiki/internal/mdtext": "markdown source text, which the parser agrees with: math, headings and their anchors, wikilinks, checkboxes, frontmatter",
}

// placeImports: the packages of Zonewiki a place (go/internal/place)
// imports, each with why: leaves. What a place is reads no file and knows
// no asker or wiki, so neither os nor any package above it.
var placeImports = map[string]string{
	"zonewiki/internal/mdtext":    "a wikilink's slug and whether it is written from the top, which a link resolves by (links.go)",
	"zonewiki/internal/taskfiles": "the tasks' folder, which a task's files' folder is in",
	"zonewiki/internal/taskmodel": "a task's owner, whose place OwnerFolder and FolderOwner give",
}

// peopleImports: the packages of Zonewiki who the people are
// (go/internal/people) imports, each with why: leaves. It reads the
// settings file and the spaces' files, so os is its; never the wiki, which
// asks it, nor anything above.
var peopleImports = map[string]string{
	"zonewiki/internal/asker":        "who asks, as a place's people are asked as themselves (UsersWhere)",
	"zonewiki/internal/mdtext":       "a space's title as a line of text, its hidden characters refused",
	"zonewiki/internal/oplog":        "Zonewiki's log, where the space book says what it can't read",
	"zonewiki/internal/place":        "what a place is, its kinds and the reserved names, whose member list is asked",
	"zonewiki/internal/said":         "the types of the catalog's texts, which its parsers and name rules say (messages.go)",
	"zonewiki/internal/settingsfile": "the settings file's and the spaces' files' format, read strictly",
}

// reformatImports: the packages of Zonewiki the format's pure parts
// (go/internal/reformat, design-6c) import, each with why. It reads the
// old layout itself (oldlayout.go), who reads a place with the wiki's own
// reading, so access is its (settled 13.17 D), and no tree, no git: the command hands it those. Of store
// only a folder's format file and journal (Status).
var reformatImports = map[string]string{
	"zonewiki/internal/access":     "the spaces the settings keep (SpacesKept, SpaceFilesUnread), and a place and its readers in the new layout (SettingsPlaceOf, PlaceReadersIn), free of an Access, and the connections' limits renamed (GrantsRenamed)",
	"zonewiki/internal/history":    "a page's last commit as the pages read it (LastCommitOf) and the last-change table's row and folder (LastChange, LastChangeDir), which the format writes",
	"zonewiki/internal/mdtext":     "a wikilink's parts and what is a task's embed, as the move's walk reads them",
	"zonewiki/internal/pagefiles":  "an upload's address and its link relative to a page under the new layout (UploadAddressURL, UploadHref), as the wiki writes them",
	"zonewiki/internal/pages":      "the walks that find a text's links (WalkFormatLinks, PageHref): the format writes no pattern of its own (design-6c section 11); a left draft's file (LeftDraft)",
	"zonewiki/internal/people":     "the settings the plan is made from",
	"zonewiki/internal/place":      "the new layout's folders and keys, links in it, and the names it reserves",
	"zonewiki/internal/spaces":     "the links' type (WelcomeLink), which a staged links file is parsed as before the switch (StagedStateError)",
	"zonewiki/internal/shared":     "the watch file's types (SeenAt, PageMention, MarkReadUndo, SpaceAsk, Watched), which the watch files are re-keyed in",
	"zonewiki/internal/storage":    "a repo's key and commit, as the tasks-checked mark names them; a version of the old history and its files (Change), which the last-change table is read from",
	"zonewiki/internal/store":      "the format file's reading and .zone's place, for how far a folder's format got (Status)",
	"zonewiki/internal/taskfiles":  "a list registry's type, whose pins and list_tabs are renamed (Registry)",
	"zonewiki/internal/taskmodel":  "a followed list's owner read from its key (ParseOwner) and written renamed",
	"zonewiki/internal/tasks":      "the tasks-checked mark's lines, read and written as a start does (TasksMarkHeads, TasksCheckedMark)",
	"zonewiki/internal/tasksyntax": "a list's address read and its rename's paths through texts and registries (RenameListInText, RenameRefs), which the format takes",
}

// adoptImports: the packages of Zonewiki adopt's pure parts
// (go/internal/adopt, design-8) import, each with why. They read a
// folder's files, never with git and never through a Store: of store
// only the system's answers the format asks too (storeForAdopt).
var adoptImports = map[string]string{
	"zonewiki/internal/atomicfile": "adopt's journal written whole (.zone/adopt.json), as the format's is",
	"zonewiki/internal/people":     "the state folder's name (StateDirName), under which the journal names its archive",
	"zonewiki/internal/place":      "the journal's key and folder checked as a store of format 4 (StoreOf), and a key's owner and names (FolderOwner, SpaceName, the reserved names)",
	"zonewiki/internal/reformat":   "a refusal's word and text, and all of a run's together (Refusal, Refused), as the format says them",
	"zonewiki/internal/storage":    "the name a store keeps for itself at a folder's top (.zone in any spelling: CleanRel)",
	"zonewiki/internal/store":      "the free room, the mount and whether Zonewiki's user may write (FreeBytes, SameMount, CanWrite), and the format file's name",
	"zonewiki/internal/taskfiles":  "the tasks' folder's name (DirName), which no space's top may hold",
	"zonewiki/internal/taskmodel":  "the owner a key names (place's FolderOwner), which says the kind of space adopted (KeyKind)",
}

// reformatTestImports: what the format's tests import besides: the
// settings of a wiki's folder as a start reads them (store.SettingsIn),
// and a test wiki, whose PlaceOf Moved agrees with.
var reformatTestImports = map[string]string{
	"zonewiki/internal/store":         "a wiki's settings and spaces' files read from its folder (SettingsIn), as the command will",
	"zonewiki/internal/wiki/wikitest": "a running wiki whose PlaceOf the plan's Moved is checked against",
}

// refusalImports: the packages of Zonewiki a refusal (go/internal/refusal)
// imports, each with why: leaves. A refusal is a kind and a text of the
// catalog; it knows no wiki, which refuses with it, nor anything above.
var refusalImports = map[string]string{
	"zonewiki/internal/said": "the types of the catalog's texts, a refusal's key and the text it says (messages.go)",
}

// refusalPackage: package refusal's files but its tests, held to the disk,
// so that a file added there is a choice: a refusal and its own text, no
// more.
var refusalPackage = []string{"internal/refusal/messages.go", "internal/refusal/refusal.go"}

// textmergeImports: the packages of Zonewiki the three-way merge
// (go/internal/textmerge) imports, each with why: a leaf. It merges the
// texts it is handed; whose they are and what is saved is content's.
var textmergeImports = map[string]string{
	"zonewiki/internal/textdiff": "each side's edit script against the base (Changes), and what git takes for binary (Binary)",
}

// pagefilesImports: the packages of Zonewiki the pages' files
// (go/internal/pagefiles: a page's file and path, page names, link targets,
// the walk of pages, upload names and moves, a folder's listing) import,
// each with why: leaves. It asks no wiki and no one's access; nothing above
// it.
var pagefilesImports = map[string]string{
	"zonewiki/internal/atomicfile": "a file written whole or not at all, which a page is (WriteText)",
	"zonewiki/internal/embeds":     "what a page's embeds point to (Ref), which its meta entry keeps",
	"zonewiki/internal/mdtext":     "markdown source text: a page's links, code and title, the space class of a link",
	"zonewiki/internal/oplog":      "Zonewiki's log, where a moved page that couldn't be written is told (MovedPageFailed)",
	"zonewiki/internal/place":      "what a place is, its folders and uploads, the users' mark, which a page's path and an upload's spell",
	"zonewiki/internal/refusal":    "an operation's refusal, its kind and its text of the catalog, which a bad page name is refused with",
	"zonewiki/internal/said":       "the types of the catalog's texts, which a page name's refusal says (messages.go)",
	"zonewiki/internal/storage":    "the storage interface's Stamp, which a listed page carries (PageStat)",
	"zonewiki/internal/tasksyntax": "the task syntax: the [[tasks: …]] embeds a page holds and the lists they name",
}

// pagefilesPackage: package pagefiles's files but its tests, held to the
// disk, so that a file added there is a choice: files, paths and names, no
// operation.
var pagefilesPackage = []string{"internal/pagefiles/folders.go", "internal/pagefiles/messages.go", "internal/pagefiles/pages.go",
	"internal/pagefiles/uploadlinks.go", "internal/pagefiles/uploads.go", "internal/pagefiles/writes.go"}

// tasksyntaxImports: the packages of Zonewiki the task syntax
// (go/internal/tasksyntax: the embeds' parameters and settings, list names,
// list addresses and references, the space list book) imports, each with
// why: leaves. It reads no file and asks no wiki, which hands it what it
// needs; nothing above it.
var tasksyntaxImports = map[string]string{
	"zonewiki/internal/asker":     "who asks, as a task in the asker's own lists is told apart (InMine)",
	"zonewiki/internal/jsonobj":   "JSON's values as text, which a view's tabs are read and written in (tasktabs.go)",
	"zonewiki/internal/mdtext":    "markdown source text: a task's title as plain text, the space class of a list's name",
	"zonewiki/internal/oplog":     "Zonewiki's log, where a setting it drops is written (ValidSettings)",
	"zonewiki/internal/people":    "the settings' yes words and the name of no group, which a setting and a list's place spell",
	"zonewiki/internal/place":     "what a place is and the reserved names, which a list's address and its place spell",
	"zonewiki/internal/refusal":   "an operation's refusal, its kind and its text of the catalog, which a bad list name or setting is refused with",
	"zonewiki/internal/said":      "the types of the catalog's texts, which its refusals and a list's place say (messages.go)",
	"zonewiki/internal/taskfiles": "the task store's registries and folder name, which a list's entry and a task's file are",
	"zonewiki/internal/taskmodel": "a task, its owner and its tags as the task store keeps them",
}

// tasksyntaxPackage: package tasksyntax's files but its tests, held to the
// disk, so that a file added there is a choice: syntax and names, no
// operation.
var tasksyntaxPackage = []string{"internal/tasksyntax/messages.go", "internal/tasksyntax/taskaddress.go", "internal/tasksyntax/tasklists.go",
	"internal/tasksyntax/tasks.go", "internal/tasksyntax/tasksyntax.go", "internal/tasksyntax/tasktabs.go", "internal/tasksyntax/words.go"}

// tasklogicImports: the packages of Zonewiki the task logic
// (go/internal/tasklogic: a task request's fields, order and positions,
// recurrence, comments and history caps, an undo of tasks, the news of a
// task for a reader, counts) imports, each with why: leaves. It reads no
// file and asks no wiki, which hands it the tasks and their histories.
var tasklogicImports = map[string]string{
	"zonewiki/internal/asker":       "who asks, whose name decides what a task's news tells them and what is given to others",
	"zonewiki/internal/commitwords": "the commit subjects a status change or a move of tasks says (StatusMessage, MovedMessage)",
	"zonewiki/internal/jsonobj":     "a request's JSON object, whose fields are read and checked",
	"zonewiki/internal/mdtext":      "markdown source text: wikilinks a backlink is found by, a comment's text cut short",
	"zonewiki/internal/people":      "the settings, which the users' kept counts were made under (UserCounts)",
	"zonewiki/internal/place":       "the user name's syntax, which a mention and a history entry's author spell",
	"zonewiki/internal/refusal":     "an operation's refusal, its kind and its text of the catalog, which a bad field or position is refused with",
	"zonewiki/internal/render":      "a heading's anchor as the parser makes it, which a backlink to a section names",
	"zonewiki/internal/said":        "the types of the catalog's texts (messages.go)",
	"zonewiki/internal/taskmodel":   "a task, its history, comments and recurrence as the task store keeps them",
	"zonewiki/internal/tasksyntax":  "the task syntax below it: list names and their places, a task's link and move, dates",
}

// tasklogicPackage: package tasklogic's files but its tests, held to the
// disk, so that a file added there is a choice: pure task logic, no
// operation.
var tasklogicPackage = []string{"internal/tasklogic/messages.go", "internal/tasklogic/tasklogic.go", "internal/tasklogic/tasks.go"}

// historyImports: the packages of Zonewiki the history's pure part
// (go/internal/history: commit marks and trailers, change facts, log
// records and entries, last change, version labels) imports, each with why:
// leaves. It asks no wiki and sees for no reader: what a reader may see of a
// commit is the wiki's, which hands it the paths.
var historyImports = map[string]string{
	"zonewiki/internal/atomicfile":  "the temporary files' glob, which git is told to leave out (ExcludeState), and a repository's attributes written whole or not at all",
	"zonewiki/internal/commitwords": "the words of Zonewiki's commit subjects, which a commit message and an undo's sentence say",
	"zonewiki/internal/gitrepo":     "git's result and repository, which a failed commit and the commit graph are told of",
	"zonewiki/internal/oplog":       "Zonewiki's log, where what git couldn't do is written",
	"zonewiki/internal/people":      "the state folder's name, which Zonewiki's own commits and git's exclusions spell",
	"zonewiki/internal/place":       "the upload folders and a task's folder name and the kept folders, which a commit's trailers and messages spell",
	"zonewiki/internal/storage":     "a version as the history keeps it, which a page's last commit is read from",
	"zonewiki/internal/taskmodel":   "a task as the task store keeps it, which a change's tasks are",
	"zonewiki/internal/tasksyntax":  "a task's short title, its file and a list's facts, which a change names",
}

// historyPackage: package history's files but its tests, held to the disk,
// so that a file added there is a choice: what Zonewiki makes of git's
// answers, no operation.
var historyPackage = []string{"internal/history/changes.go", "internal/history/gitstore.go", "internal/history/lastchange.go",
	"internal/history/trailers.go", "internal/history/versions.go", "internal/history/words.go"}

// semanticImports: the packages of Zonewiki the semantic index
// (go/internal/semantic) imports, each with why: leaf packages, which
// import nothing of Zonewiki themselves, and the renderer, which imports
// only leaves. Not package main, nor a package of the wiki, the tools or
// the web: the index is handed what it needs of the wiki (semantic.Source).
var semanticImports = map[string]string{
	"zonewiki/internal/encoder":    "the model's network, which turns a text's tokens into vectors",
	"zonewiki/internal/mdtext":     "markdown source text: the white space a paragraph and a link end at, and a page's title in the tests' stand-in for a wiki",
	"zonewiki/internal/render":     "a page's headings as the parser finds them, where its sections are cut (ChunkSections)",
	"zonewiki/internal/textsearch": "what a word is (prose is counted in word runes), a text's length in runes, and the words the tests' embedder knows",
	"zonewiki/internal/tokenizer":  "the model's tokenizer, a text as its tokens",
}

// semanticHTTP: what of net/http each file of the semantic index may
// import: the file that downloads the model is an HTTP client for its files
// (downloadModel), and its test serves them; no other file names net/http.
var semanticHTTP = map[string][]string{
	"embed_model.go":      {"net/http"},
	"embed_model_test.go": {"net/http", "net/http/httptest"},
}

// semanticHTTPNames: the names of net/http the file that downloads the
// model may use: a client, its transport and proxy, and the status of an
// answer. No server, handler, request or response writer.
var semanticHTTPNames = []string{"Client", "MethodGet", "NewRequestWithContext", "ProxyFromEnvironment", "StatusOK", "Transport"}

// storeImports: the packages of Zonewiki the wiki's store
// (go/internal/store: the commits, the settings in effect and their
// reloading, the config, the mail spool, the storage and usage counts)
// imports, each with why: leaves. Not the wiki (Go refuses that anyway: the
// wiki imports the store), nor the tools or the web: what a commit or a
// change of the settings does above, the store hears through the hooks the
// wiki hands it (store.New).
var storeImports = map[string]string{
	"zonewiki/internal/atomicfile":   "a file written so that no reader sees half of it: the usage counts, the format file, the session key",
	"zonewiki/internal/commitwords":  "the words of Zonewiki's commit subjects, which the store's own commits say",
	"zonewiki/internal/gitrepo":      "git run in the wiki's repository, under a time limit (gitstore.go)",
	"zonewiki/internal/history":      "what Zonewiki makes of git's answers: commit marks and trailers, log entries, change facts",
	"zonewiki/internal/mdtext":       "markdown source text: a line cut to a length without splitting a character (OneLine)",
	"zonewiki/internal/oplog":        "Zonewiki's log, where what the store couldn't do is written",
	"zonewiki/internal/pagefiles":    "the pages as files: whether a file or folder is there, a page's text read (a version's)",
	"zonewiki/internal/people":       "the settings, users and the spaces' files, which the store reads and puts in effect",
	"zonewiki/internal/place":        "the spaces' folder, which a settings check's message names",
	"zonewiki/internal/refusal":      "a refusal and its kind, which a write the wiki has no room for gets (CheckRoom)",
	"zonewiki/internal/said":         "the type of the catalog's texts (messages.go)",
	"zonewiki/internal/settingsfile": "the settings file's format, read strictly",
	"zonewiki/internal/storage":      "the storage interface, which the store is to hold a store of (storage plan B4)",
	"zonewiki/internal/gitstore":     "the git store, the store's backend for a wiki under git (storage plan B4)",
	"zonewiki/internal/router":       "the wiki's stores, one per space's folder, seen as one (OpenPages); a landing's one store (For)",
	"zonewiki/internal/tasksyntax":   "whether a changed file is a task file, which the usage counts tell apart (usageCommit)",
	"zonewiki/internal/taskfiles":    "the tasks' folder's name (DirName), by which --init tells a lost wiki's space from a folder of pages (initSpaceIn)",
}

// storageLayerImports: the packages of Zonewiki the storage interface
// and its stores import, by the folder from go/, each with why: the
// interface (go/internal/storage) none, a leaf; its contract tests
// (storagetest) and the git store (go/internal/gitstore) the interface
// and leaves. Not the store, access or anything above: a store answers
// what is there, and who sees it is decided above it. Their tests also
// what storageLayerTestImports names.
var storageLayerImports = map[string]map[string]string{
	"internal/storage": {},
	"internal/storage/storagetest": {
		"zonewiki/internal/storage":   "the interface the contract holds a store to",
		"zonewiki/internal/mdtext":    "the name rules' refused characters (BadNameRune), as access's",
		"zonewiki/internal/pagefiles": "the name rules' parts the file systems read as written (PagePart), as access's",
		"zonewiki/internal/place":     "the name rules' users' mark, and the users' folders the contract's wiki holds",
	},
	"internal/gitstore": {
		"zonewiki/internal/storage":    "the interface it is a store of",
		"zonewiki/internal/pagefiles":  "the pure half of the pages' files: line ends (Newlines), a path's links followed (ResolvePath); a write that stands uncommitted (NotCommitted)",
		"zonewiki/internal/atomicfile": "Land's texts staged and placed, its moves and removals, its folders synced, at the fault points of the matrix",
		"zonewiki/internal/gitrepo":    "the result of git, which the wiki's store runs for Land's commit (Git); git run in the wiki's repository, under a time limit: the history (historylog.go)",
	},
	"internal/router": {
		"zonewiki/internal/storage": "the interface its stores hold and it holds itself, a space's folder each (the prefix adapter: under)",
		"zonewiki/internal/oplog":   "a leaf: a store's failure in a listing over several logged with its key, which the error handed back doesn't name (ErrStore)",
	},
	"internal/router/routertest": {
		"zonewiki/internal/storage": "the interface the adapter's reverse holds",
		"zonewiki/internal/router":  "the adapter it reverses (Renamed, Below), so the kits run through it",
	},
	"internal/sqlitestore": {
		"zonewiki/internal/storage":   "the interface it is a store of",
		"zonewiki/internal/pagefiles": "the pure half of the pages' files: line ends (Newlines), as the git store's",
		"zonewiki/internal/textdiff":  "the history's diffs and line counts, as git's diff makes them (Diff, LogAsk.Lines)",
	},
}

// storageLayerTestImports: what the tests of storageLayerImports' folders
// may import besides, each with why.
var storageLayerTestImports = map[string]map[string]string{
	"internal/router": {
		"zonewiki/internal/gitstore": "the stores of the router's tests on two roots, real repositories",
		"zonewiki/internal/gitrepo":  "git run in those repositories, which the git store lands through",
		"zonewiki/internal/place":    "the wiki's layout of stores the router is handed (place.StoreOf in a store per space)",
	},
	"internal/gitstore": {
		"zonewiki/internal/storage/storagetest": "the contract every store's tests run",
		"zonewiki/internal/layouttest":          "the layout's paths a test spells its files by (layouttest), built on place and taskfiles",
		"zonewiki/internal/router/routertest":   "the router's prefix adapter and its reverse, which the contracts run through (Through)",
	},
	"internal/sqlitestore": {
		"zonewiki/internal/storage/storagetest": "the contract every store's tests run",
		"zonewiki/internal/layouttest":          "the layout's paths a test spells its files by (layouttest), built on place and taskfiles",
		"zonewiki/internal/gitstore":            "a tree loaded into the store read back as the git store reads it, and the two measured on one tree (BenchmarkStores)",
		"zonewiki/internal/modetest":            "whether a folder's mode holds against the test's process (FolderModeHolds), for the tests of what Zonewiki can't read",
		"zonewiki/internal/router/routertest":   "the router's prefix adapter and its reverse, which the contracts run through (Through)",
	},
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
	fset := token.NewFileSet()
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
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (path == filepath.Join("internal", "storage") || strings.HasPrefix(d.Name(), ".")) && path != "." {
			return fs.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		name := storageName(f)
		if name == "" {
			return nil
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
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// storeTestImports: what of Zonewiki the store's tests (its _test.go
// files) may import besides storeImports, each with why: only packages
// below the wiki (ones the wiki imports itself), never the wiki or a layer
// above it.
var storeTestImports = map[string]string{
	"zonewiki/internal/branchlocktest": "a repository that refuses every commit, its branch locked (Lock), for the tests of a commit git refuses",
	"zonewiki/internal/layouttest":     "the layout's paths a test spells its files by (layouttest), built on place and taskfiles",
	"zonewiki/internal/modetest":       "whether a folder's mode holds against the test's process (FolderModeHolds), for the tests of what Zonewiki can't read",
}

// testOnlyLeaves: the packages made for tests alone that the tests of a
// layer below the wiki may import though the wiki doesn't (it imports no
// test's helper), each with why: they import nothing of Zonewiki.
var testOnlyLeaves = map[string]string{
	"zonewiki/internal/modetest":       "a test's probe of a file's mode; imports nothing of Zonewiki",
	"zonewiki/internal/branchlocktest": "a test's lock of a repository's branch, so git refuses a commit; imports nothing of Zonewiki",
}

// testOnlyHelpers: the packages made for tests alone that import of
// Zonewiki shared, or what testOnlyHelperImports lists for it, which the
// tests of the layers above shared may import though the wiki doesn't,
// each with why.
var testOnlyHelpers = map[string]string{
	"zonewiki/internal/store/storetest":   "git turned on for a test's wiki made without it, its stores made repositories as a start with git makes them (GitOn), and which store the tests' wikis are kept in, set and asked (UseStore, OpenerInUse, KeptWhole), with the skips that go by it (OnDiskOnly, NotYet)",
	"zonewiki/internal/shared/sharedtest": "the page writes' lock held for a test that calls a layer's write as a door would (HoldPages)",
	"zonewiki/internal/layouttest":        "the layout's paths a test spells its files by (layouttest); imports of Zonewiki only place and taskfiles",
	"zonewiki/internal/probetest":         "the probe of a place its asker can't see (design 6e-probe): its places, files and look at the store; imports of Zonewiki only asker",
}

// testOnlyHelperImports: what of Zonewiki each of testOnlyHelpers may
// import in its own files, each with why not shared: a helper not named
// here imports shared alone.
var testOnlyHelperImports = map[string][]string{
	"zonewiki/internal/layouttest":      {"zonewiki/internal/place", "zonewiki/internal/taskfiles"},
	"zonewiki/internal/probetest":       {"zonewiki/internal/asker"},
	"zonewiki/internal/store/storetest": {"zonewiki/internal/store", "zonewiki/internal/gitrepo", "zonewiki/internal/history", "zonewiki/internal/place", "zonewiki/internal/storage"}, // the store's own calls a start makes repositories with
}

// helperMayImport: whether the test-only helper self may import path in
// its own files (testOnlyHelperImports, else shared alone).
func helperMayImport(self, path string) bool {
	if allowed, ok := testOnlyHelperImports[self]; ok {
		return slices.Contains(allowed, path)
	}
	return path == "zonewiki/internal/shared"
}

// belowTheWikiForTests: whether path is below the wiki for a layer's
// tests: a package the wiki imports, or one of testOnlyLeaves and
// testOnlyHelpers.
func belowTheWikiForTests(path string) bool {
	return wikiImports[path] != "" || testOnlyLeaves[path] != "" || testOnlyHelpers[path] != ""
}

// TestTestOnlyLeavesAreForTestsAlone: each of testOnlyLeaves is what its
// comment says: its own files import nothing of Zonewiki, and no file
// under go/ imports it but a test's (_test.go), so a layer's tests that
// may import it reach nothing above them through it, and no code of
// Zonewiki's leans on a test's helper. Each of testOnlyHelpers the same,
// but that its own files import of Zonewiki shared, or what
// testOnlyHelperImports lists for it, nothing else.
func TestTestOnlyLeavesAreForTestsAlone(t *testing.T) {
	fset := token.NewFileSet()
	read := 0
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && p != "." && (d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".")) {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") {
			return nil
		}
		f, err := parser.ParseFile(fset, p, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		read++
		self := "zonewiki/" + filepath.ToSlash(filepath.Dir(p))
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			if testOnlyLeaves[path] != "" && !strings.HasSuffix(p, "_test.go") {
				t.Errorf("%s imports %s, which testOnlyLeaves names (layers_guard_test.go): only a test's file may", p, path)
			}
			// wikitest's files are all a test's (its layer rule's helperFiles):
			// it may import storetest, which turns git on for its makers, and
			// probetest, whose places it puts in a test's wiki (ProbeWiki).
			if testOnlyHelpers[path] != "" && !strings.HasSuffix(p, "_test.go") && path != self &&
				(self != "zonewiki/internal/wiki/wikitest" || path != "zonewiki/internal/store/storetest" && path != "zonewiki/internal/probetest") {
				t.Errorf("%s imports %s, which testOnlyHelpers names (layers_guard_test.go): only a test's file may", p, path)
			}
			if testOnlyHelpers[self] != "" && !strings.HasSuffix(p, "_test.go") && path != self && !helperMayImport(self, path) &&
				(path == "zonewiki" || path == "zonefiles" || strings.HasPrefix(path, "zonewiki/")) {
				t.Errorf("%s imports %s: a package testOnlyHelpers names (layers_guard_test.go) imports of Zonewiki only what testOnlyHelperImports allows it (shared, else its list)", p, path)
			}
			if testOnlyLeaves[self] != "" && !strings.HasSuffix(p, "_test.go") && path != self &&
				(path == "zonewiki" || path == "zonefiles" || strings.HasPrefix(path, "zonewiki/")) {
				t.Errorf("%s imports %s: a package testOnlyLeaves names (layers_guard_test.go) imports nothing of Zonewiki", p, path)
			}
		}
		return nil
	})
	if err != nil || read == 0 {
		t.Fatalf("the Go files under go/ unread (%v): the guard would pass what it didn't read", err)
	}
	for path := range testOnlyLeaves {
		if names, _ := filepath.Glob(filepath.Join(strings.TrimPrefix(path, "zonewiki/"), "*.go")); len(names) == 0 {
			t.Errorf("testOnlyLeaves names %s, which has no Go files", path)
		}
	}
	for path := range testOnlyHelpers {
		if names, _ := filepath.Glob(filepath.Join(strings.TrimPrefix(path, "zonewiki/"), "*.go")); len(names) == 0 {
			t.Errorf("testOnlyHelpers names %s, which has no Go files", path)
		}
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
		names, _ := filepath.Glob(filepath.Join(strings.TrimPrefix(p, "zonewiki/"), "*.go"))
		if len(names) == 0 {
			t.Fatalf("no Go files for %s: whether it imports %s can't be told", p, target)
		}
		for _, name := range names {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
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

// accessImports: the packages of Zonewiki the access layer
// (go/internal/access: places, who is in one, who may see and change what,
// users, groups, connections, the guides' readings) imports, each with
// why: the store and leaves. Not the wiki (Go refuses that anyway: the
// wiki imports access), nor the tools or the web: what a write does above
// it, the wiki does after asking it.
var accessImports = map[string]string{
	"zonewiki/internal/asker":        "who asks, as every question of who may see or change something takes it",
	"zonewiki/internal/atomicfile":   "a file written so that no reader sees half of it: the connections, the unsaved task files' records",
	"zonewiki/internal/commitwords":  "the words of Zonewiki's commit subjects, which access's own commits say and a hidden name reads",
	"zonewiki/internal/history":      "what Zonewiki makes of git's answers: commit marks, trailers and change facts, which the past's readers are asked of",
	"zonewiki/internal/jsonobj":      "JSON read a member at a time: the unsaved task files' records",
	"zonewiki/internal/mdtext":       "markdown source text: the guides' imports, slugs",
	"zonewiki/internal/oplog":        "Zonewiki's log, where what access couldn't do is written",
	"zonewiki/internal/pagefiles":    "the pages as files: a page's file and path, the walk of pages",
	"zonewiki/internal/people":       "who the people are: the settings, users, groups, the spaces' files and member lists, which access asks",
	"zonewiki/internal/place":        "what a place is and where it is kept, which access asks of a place",
	"zonewiki/internal/refusal":      "a refusal and its kind, which a write refused gets (WriteRefused)",
	"zonewiki/internal/said":         "the type of the catalog's texts (messages.go)",
	"zonewiki/internal/settingsfile": "the settings file's format, read strictly, for a space's file",
	"zonewiki/internal/storage":      "the storage interface: the name rules access hands the store for the pages (pageRules)",
	"zonewiki/internal/store":        "the wiki's store, which Access embeds: the settings in effect, the config, commits",
	"zonewiki/internal/taskfiles":    "the task store, which Access makes and owns (TaskFiles)",
	"zonewiki/internal/taskmodel":    "a task and its owner, as the task store keeps them",
	"zonewiki/internal/tasksyntax":   "the task syntax: list names and addresses, the space list book",
	"zonewiki/internal/textsearch":   "the words of a name, which a commit message's hidden names are matched by",
}

// accessTestImports: what of Zonewiki the access layer's tests may import
// besides accessImports, each with why: only packages below the wiki that
// don't import access, never the wiki or a layer above it.
var accessTestImports = map[string]string{
	"zonewiki/internal/store/storetest": "git turned on for a test's wiki made without it, each store a repository as a start with git makes it (storetest.GitOn)",
	"zonewiki/internal/probetest":       "the probe of a place its asker can't see (design 6e-probe): its places, files and look at the store",
	"zonewiki/internal/modetest":        "whether a folder's mode holds against the test's process (FolderModeHolds), for the tests of what Zonewiki can't read",
}

// sharedImports: the packages of Zonewiki what pages and tasks both rest
// on (go/internal/shared: the landing of files, the questions of a move,
// the request, the watch file, the uploads, which Content embeds) imports,
// each with why: the access layer, the store and leaves, what the wiki
// imports itself. Not content (Go refuses that anyway: content imports
// shared), nor pages or tasks, which rest on it side by side, nor the tools
// or the web.
var sharedImports = map[string]string{
	"zonefiles":                     "Zonewiki's own files built into the binary: the browser code and the docs Help shows (files.go)",
	"zonewiki/internal/access":      "the access layer, which Shared embeds: who may see and change a page or a task",
	"zonewiki/internal/atomicfile":  "a file written so that no reader sees half of it: the watch files",
	"zonewiki/internal/commitwords": "the words of Zonewiki's commit subjects, which a landing's commits say",
	"zonewiki/internal/history":     "what Zonewiki makes of git's answers: commit marks, trailers",
	"zonewiki/internal/jsonobj":     "JSON read a member at a time: the watch file",
	"zonewiki/internal/oplog":       "Zonewiki's log, where what shared couldn't do is written",
	"zonewiki/internal/pagefiles":   "the pages as files: a page's file and path, its write, uploads",
	"zonewiki/internal/people":      "who the people are: the settings, users, groups, member lists",
	"zonewiki/internal/place":       "what a place is and where it is kept",
	"zonewiki/internal/refusal":     "a refusal and its kind, which a write refused gets",
	"zonewiki/internal/render":      "a page's text as HTML: the manual's headings",
	"zonewiki/internal/said":        "the type of the catalog's texts (messages.go)",
	"zonewiki/internal/semantic":    "the semantic index's settings the request keeps",
	"zonewiki/internal/storage":     "the storage interface: the pages read through the store (PageStore), their scopes and errors",
	"zonewiki/internal/store":       "the wiki's store, which Shared embeds: the settings in effect, commits",
	"zonewiki/internal/taskfiles":   "the task store, which the access layer owns: the task files a landing writes",
	"zonewiki/internal/tasklogic":   "the task logic: the task files' links a move rewrites",
	"zonewiki/internal/taskmodel":   "a task and its owner, as the task store keeps them",
	"zonewiki/internal/tasksyntax":  "the task syntax: list names and addresses a move's links and the watch file name",
	"zonewiki/internal/textsearch":  "a query's words, which the request keeps",
}

// sharedTestImports: what shared's tests (its _test.go files) may import
// besides sharedImports, each with why: only packages below the wiki that
// don't import shared.
var sharedTestImports = map[string]string{
	"zonewiki/internal/probetest":       "the probe of a place its asker can't see (design 6e-probe): its places, files and look at the store",
	"zonewiki/internal/branchlocktest":  "a repository that refuses every commit, its branch locked (Lock), for the tests of a commit git refuses",
	"zonewiki/internal/layouttest":      "the layout's paths a test spells its files by (layouttest), built on place and taskfiles",
	"zonewiki/internal/settingsfile":    "a settings file written or parsed as a test's wiki has it (configContent, zoneSettings), as content's tests do",
	"zonewiki/internal/store/storetest": "git turned on for a test's wiki made without it, each store a repository as a start with git makes it (storetest.GitOn)",
}

// tasksImports: the packages of Zonewiki the tasks (go/internal/tasks:
// tasks, lists, their syntax in page text, records, what a user has seen,
// which Content embeds) import, each with why: what pages and tasks both
// rest on (shared), the access layer, the store and leaves, what content
// imports itself. Not content (Go refuses that anyway: content imports
// tasks), nor pages, which sit beside the tasks, nor the tools or the web.
var tasksImports = map[string]string{
	"zonewiki/internal/access":      "the access layer, which Shared embeds: who may see and change a task or a list",
	"zonewiki/internal/atomicfile":  "a file written so that no reader sees half of it: the files of tasks seen, the records kept",
	"zonewiki/internal/commitwords": "the words of Zonewiki's commit subjects, which the tasks' commits say",
	"zonewiki/internal/embeds":      "the kinds of embed in page text, a leaf: the tasks' two kinds (taskkinds.go)",
	"zonewiki/internal/history":     "what Zonewiki makes of git's answers: commit marks, a task's changes",
	"zonewiki/internal/jsonobj":     "JSON read a member at a time: a task's request",
	"zonewiki/internal/mdtext":      "markdown source text: slugs, titles, links, tags",
	"zonewiki/internal/oplog":       "Zonewiki's log, where what the tasks couldn't do is written",
	"zonewiki/internal/pagefiles":   "the pages as files: a write said as made, a page's path a task names",
	"zonewiki/internal/people":      "who the people are: the settings, users, groups, member lists",
	"zonewiki/internal/place":       "what a place is and where it is kept",
	"zonewiki/internal/refusal":     "a refusal and its kind, which a write refused gets",
	"zonewiki/internal/render":      "a page's text as HTML: a task's notes",
	"zonewiki/internal/said":        "the type of the catalog's texts (messages.go)",
	"zonewiki/internal/semantic":    "the semantic index's settings a task's record keeps",
	"zonewiki/internal/shared":      "what pages and tasks both rest on (Shared), which Tasks embeds: the landing, the request, the watch file",
	"zonewiki/internal/storage":     "the storage interface: the task files' scopes and errors",
	"zonewiki/internal/store":       "the wiki's store: the settings in effect, commits",
	"zonewiki/internal/taskfiles":   "the task store, which the access layer owns",
	"zonewiki/internal/tasklogic":   "the task logic: a write's fields, a position, a task's counts and news",
	"zonewiki/internal/taskmodel":   "a task and its owner, as the task store keeps them",
	"zonewiki/internal/tasksyntax":  "the task syntax: list names, addresses, embeds, dates",
	"zonewiki/internal/textsearch":  "a query's words and a hit's excerpt",
}

// tasksTestImports: what the tasks' tests (their _test.go files) may
// import besides tasksImports, each with why: only packages below the wiki
// that don't import tasks.
var tasksTestImports = map[string]string{
	"zonewiki/internal/branchlocktest":    "a repository that refuses every commit, its branch locked (Lock), for the tests of a commit git refuses",
	"zonewiki/internal/layouttest":        "the layout's paths a test spells its files by (layouttest), built on place and taskfiles",
	"zonewiki/internal/modetest":          "whether a folder's mode holds against the test's process (FolderModeHolds), for the tests of what Zonewiki can't read or write",
	"zonewiki/internal/settingsfile":      "a settings file written or parsed as a test's wiki has it (configContent, zoneSettings), as content's tests do",
	"zonewiki/internal/shared/sharedtest": "the page writes' lock held for a test that calls a layer's write as a door would (HoldPages)",
	"zonewiki/internal/store/storetest":   "git turned on for a test's wiki made without it, each store a repository as a start with git makes it (storetest.GitOn)",
}

// pagesImports: the packages of Zonewiki the pages (go/internal/pages:
// pages, notes, folders, links, moves, merges, deleted pages, a page's
// versions, grep, which Content embeds) import, each with why: what pages
// and tasks both rest on (shared), the access layer, the store and leaves,
// what content imports itself. Not content (Go refuses that anyway:
// content imports pages), nor the tasks, which sit beside the pages, nor
// the task syntax, nor the tools or the web.
var pagesImports = map[string]string{
	"zonewiki/internal/access":      "the access layer, which Shared embeds: who may see and change a page",
	"zonewiki/internal/atomicfile":  "a file written so that no reader sees half of it: a draft left, an upload",
	"zonewiki/internal/commitwords": "the words of Zonewiki's commit subjects, which the pages' commits say",
	"zonewiki/internal/embeds":      "the kinds of embed in page text and their registry (Kinds), which the pages reach the tasks' kinds through",
	"zonewiki/internal/history":     "what Zonewiki makes of git's answers: commit marks, trailers, a page's changes, an undo",
	"zonewiki/internal/mdimport":    "a folder of markdown notes as an import plans it",
	"zonewiki/internal/mdtext":      "markdown source text: slugs, titles, headings, links, tags",
	"zonewiki/internal/oplog":       "Zonewiki's log, where what the pages couldn't do is written",
	"zonewiki/internal/pagefiles":   "the pages as files: a page's file and path, its write, uploads",
	"zonewiki/internal/people":      "who the people are: the settings, users, groups",
	"zonewiki/internal/place":       "what a place is and where it is kept",
	"zonewiki/internal/refusal":     "a refusal and its kind, which a write refused gets",
	"zonewiki/internal/render":      "a page's text as HTML: its headings, links and checkboxes",
	"zonewiki/internal/said":        "the type of the catalog's texts (messages.go)",
	"zonewiki/internal/shared":      "what pages and tasks both rest on (Shared), which Pages embeds: the landing, the request, the watch file, the uploads",
	"zonewiki/internal/storage":     "the storage interface: the pages read through the store (PageStore), their scopes and errors",
	"zonewiki/internal/store":       "the wiki's store: the settings in effect, commits",
	"zonewiki/internal/taskfiles":   "the task store, which the access layer owns: a move rewrites the links in the mover's task files (movelanding.go), an undo leaves the task files to the tasks (IsTaskFile)",
	"zonewiki/internal/tasklogic":   "the task logic's TaskUndo, a type only: the tasks an undo puts back ride in its plan (UndoPlan.Tasks), which content hands the tasks",
	"zonewiki/internal/textmerge":   "the three-way merge of a save and the page changed meanwhile (MergeText)",
}

// pagesTestImports: what the pages' tests (their _test.go files) may
// import besides pagesImports, each with why: only packages below the wiki
// that don't import pages.
var pagesTestImports = map[string]string{
	"zonewiki/internal/probetest":         "the probe of a place its asker can't see (design 6e-probe): its places, files and look at the store",
	"zonewiki/internal/shared/sharedtest": "the page writes' lock held for a test that calls a layer's write as a door would (HoldPages)",
	"zonewiki/internal/settingsfile":      "a settings file written or parsed as a test's wiki has it (configContent, zoneSettings), as content's tests do",
	"zonewiki/internal/taskmodel":         "a user's task-file folder a move's landing finds in its way (movelanding_test.go), named as the task store names it",
	"zonewiki/internal/layouttest":        "the layout's paths a test spells its files by (layouttest), built on place and taskfiles",
	"zonewiki/internal/store/storetest":   "git turned on for a test's wiki made without it, each store a repository as a start with git makes it (storetest.GitOn)",
}

// contentImports: the packages of Zonewiki content (go/internal/content:
// pages and tasks, which Wiki holds as its field Content) imports, each with why: what both
// rest on (shared), the access layer, the store and leaves, what the wiki
// imports itself. Not the wiki (Go refuses that anyway: the wiki imports
// content), nor the tools or the web.
var contentImports = map[string]string{
	"zonewiki/internal/access":      "the access layer, which Content embeds: who may see and change a page or a task",
	"zonewiki/internal/atomicfile":  "a file written so that no reader sees half of it: the watch files, the records kept",
	"zonewiki/internal/commitwords": "the words of Zonewiki's commit subjects, which content's commits say",
	"zonewiki/internal/embeds":      "the kinds of embed in page text and their registry, which the pages reach the tasks' kinds through",
	"zonewiki/internal/gitrepo":     "git run on the wiki's folder: a page's history, grep",
	"zonewiki/internal/history":     "what Zonewiki makes of git's answers: commit marks, trailers, a page's changes",
	"zonewiki/internal/jsonobj":     "JSON read a member at a time: a task's request",
	"zonewiki/internal/mdimport":    "a folder of markdown notes as an import plans it",
	"zonewiki/internal/mdtext":      "markdown source text: slugs, titles, headings, links, tags",
	"zonewiki/internal/oplog":       "Zonewiki's log, where what content couldn't do is written",
	"zonewiki/internal/pagefiles":   "the pages as files: a page's file and path, its write, uploads",
	"zonewiki/internal/people":      "who the people are: the settings, users, groups, member lists",
	"zonewiki/internal/place":       "what a place is and where it is kept",
	"zonewiki/internal/refusal":     "a refusal and its kind, which a write refused gets",
	"zonewiki/internal/render":      "a page's text as HTML: its headings, links and checkboxes",
	"zonewiki/internal/said":        "the type of the catalog's texts (messages.go)",
	"zonewiki/internal/semantic":    "the semantic index's settings a task's record keeps",
	"zonewiki/internal/shared":      "what pages and tasks both rest on (Shared), which Content embeds: the landing, the request, the watch file, the uploads",
	"zonewiki/internal/pages":       "the pages (Pages), which Content embeds: what a change or an undo of pages takes, a tag's rename in page text, the drafts committed at the exit",
	"zonewiki/internal/tasks":       "the tasks (Tasks), which Content embeds: a task store's hooks (Hooks), the tasks' kinds the pages are made with, what a change or an undo of tasks takes",
	"zonewiki/internal/storage":     "the storage interface: the pages read through the store (PageStore), their scopes and errors",
	"zonewiki/internal/store":       "the wiki's store, which Content embeds: the settings in effect, commits",
	"zonewiki/internal/taskfiles":   "the task store, which the access layer owns",
	"zonewiki/internal/tasklogic":   "the task logic: a write's fields, a position, a task's counts and news",
	"zonewiki/internal/taskmodel":   "a task and its owner, as the task store keeps them",
	"zonewiki/internal/tasksyntax":  "the task syntax: list names, addresses, embeds",
	"zonewiki/internal/textsearch":  "a query's words and a hit's excerpt",
	"zonewiki/internal/textmerge":   "the three-way merge of a save and the page changed meanwhile (MergeText)",
}

// contentTestImports: what of Zonewiki content's tests (its _test.go
// files) may import besides contentImports, each with why: only packages
// below the wiki that don't import content.
var contentTestImports = map[string]string{
	"zonewiki/internal/branchlocktest":    "a repository that refuses every commit, its branch locked (Lock), for the tests of a commit git refuses",
	"zonewiki/internal/layouttest":        "the layout's paths a test spells its files by (layouttest), built on place and taskfiles",
	"zonewiki/internal/shared/sharedtest": "the page writes' lock held for a test that calls a layer's write as a door would (HoldPages)",
	"zonewiki/internal/settingsfile":      "a settings file written or parsed as a test's wiki has it (configContent, zoneSettings)",
	"zonewiki/internal/modetest":          "whether a folder's mode holds against the test's process (FolderModeHolds), for the tests of what Zonewiki can't read",
	"zonewiki/internal/store/storetest":   "git turned on for a test's content made without it, each store a repository as a start with git makes it (storetest.GitOn)",
}

// searchImports: the packages of Zonewiki search (go/internal/search: the
// indexes, the ranking, semantic search, which Wiki holds as its field Search)
// imports, each with why: content, the access layer, the store and leaves,
// what the wiki imports itself. Not the wiki (Go refuses that anyway: the
// wiki imports search), nor the tools or the web.
var searchImports = map[string]string{
	"zonewiki/internal/atomicfile": "a file written whole into place: the query log without a deleted space's lines",
	"zonewiki/internal/access":     "the access layer: a place's label and icon in a result, who finds a place's docs",
	"zonewiki/internal/content":    "content, which Search embeds: the pages and tasks it indexes, who may see each",
	"zonewiki/internal/embeds":     "the registry of the kinds of embed (Kinds): a page's text with its embeds as their words to its readers (Words), and those of some kinds dropped (Strip)",
	"zonewiki/internal/shared":     "what content's pages and tasks rest on, which Content embeds: the request (Req), the newest versions",
	"zonewiki/internal/tasks":      "content's tasks, which Content embeds: a task's record (TaskRecord) and its search text",
	"zonewiki/internal/jsonobj":    "JSON read a member at a time: the query log's lines",
	"zonewiki/internal/storage":    "the storage interface's Stamp, which a page's docs are kept by and their index files keep",
	"zonewiki/internal/mdtext":     "markdown source text: titles, headings, sections, tags",
	"zonewiki/internal/oplog":      "Zonewiki's log, where an index file that can't be read or written is told",
	"zonewiki/internal/pagefiles":  "the pages as files: a page's text and its stat",
	"zonewiki/internal/place":      "what a place is, which a doc's index is chosen by",
	"zonewiki/internal/render":     "a page's sections as the parser finds them",
	"zonewiki/internal/semantic":   "the semantic index, which search hands its pages and tasks and asks by meaning",
	"zonewiki/internal/store":      "the wiki's store: the settings in effect, the state folder the index files are kept in",
	"zonewiki/internal/taskfiles":  "the task store, whose owners' files a start of the indexes reads",
	"zonewiki/internal/taskmodel":  "a task and its owner, as a task's doc names them",
	"zonewiki/internal/tasksyntax": "the task syntax: list names, a task's list in a result, sorted keys, the [[task:…]] a doc's flags are read with (searchdocs.go, semantic.go)",
	"zonewiki/internal/textsearch": "BM25 over a place's docs, its index files, the words of a query",
}

// searchTestImports: what of Zonewiki search's tests (its _test.go files)
// may import besides searchImports, each with why: only packages below the
// wiki that don't import search.
var searchTestImports = map[string]string{
	"zonewiki/internal/layouttest":      "the layout's paths a test spells its files by (layouttest), built on place and taskfiles",
	"zonewiki/internal/commitwords":     "the words of a task's commit, as a test makes its tasks (searchNewTask)",
	"zonewiki/internal/people":          "a test's settings with users (searchindex_test.go, testSearch)",
	"zonewiki/internal/store/storetest": "a test's pages held to be in a space's store (storetest.PagesInStores), and git turned on for a test's wiki made without it (storetest.GitOn)",
	"zonewiki/internal/history":         "the Changes a test asks of the content (history.ChangesOf), as the web asks them: what a user is shown of a space beside its search (storerenamed_test.go)",
}

// newsImports: the packages of Zonewiki news (go/internal/news: watching,
// mentions, what is told and mailed, which Wiki holds as its field News
// beside content and search) imports, each with why: content, the access layer, the store and
// leaves, what the wiki imports itself. Not search (news and search are
// siblings on content), nor the wiki (Go refuses that anyway: the wiki
// imports news), nor the tools or the web.
var newsImports = map[string]string{
	"zonewiki/internal/access":     "the access layer: who may see a page or task, as each person told or mailed is asked",
	"zonewiki/internal/atomicfile": "a file written so that no reader sees half of it: the morning mail's state, .zone/wake",
	"zonewiki/internal/content":    "content, which News embeds: the pages and tasks it tells of, the watch files, who may see each",
	"zonewiki/internal/shared":     "what content's pages and tasks rest on, which Content embeds: the watch file (Watched), the request (Req)",
	"zonewiki/internal/pages":      "content's pages, which Content embeds: whether a page is there (IsNoPage), for a mention's page",
	"zonewiki/internal/tasks":      "content's tasks, which Content embeds: a task's write (TaskWrite) and the names it mentions",
	"zonewiki/internal/history":    "what Zonewiki makes of git's answers: commit marks and log entries, who changed a page since a look",
	"zonewiki/internal/mdtext":     "markdown source text: titles, the @names a page mentions",
	"zonewiki/internal/oplog":      "Zonewiki's log, where a mail or a file that failed is told",
	"zonewiki/internal/pagefiles":  "the pages as files: a page's file and path",
	"zonewiki/internal/people":     "who the people are: the settings, users and their addresses, who can be told",
	"zonewiki/internal/place":      "what a place is, whose groups Tell… offers",
	"zonewiki/internal/store":      "the wiki's store: the settings in effect, the mail server, the state folder, a commit as its hook hands it",
	"zonewiki/internal/tasklogic":  "the task logic: a task's news for a reader, in the morning's mail and a task's mails",
	"zonewiki/internal/tasksyntax": "the task syntax: list names and a task's references, as a mail names them",
}

// newsTestImports: what of Zonewiki news's tests (its _test.go files) may
// import besides newsImports, each with why: only packages below the wiki
// that don't import news.
var newsTestImports = map[string]string{
	"zonewiki/internal/store/storetest": "git turned on for a test's wiki made without it, each store a repository as a start with git makes it (storetest.GitOn)",
	"zonewiki/internal/layouttest":      "the layout's paths a test spells its files by (layouttest), built on place and taskfiles",
	"zonewiki/internal/jsonobj":         "a task request's fields, as a test gives a task (digest_test.go)",
	"zonewiki/internal/settingsfile":    "a test's settings file written (newshelpers_test.go)",
	"zonewiki/internal/storage":         "a page's text landed through the store, whichever keeps the wiki (newsCommitText)",
	"zonewiki/internal/taskmodel":       "a test task's or list's owner, made by its constructors (tellwho_test.go, watchmoves_test.go)",
	"zonewiki/internal/probetest":       "the probe of a place its asker can't see (design 6e-probe): its places, files and look at the store",
}

// spacesImports: the packages of Zonewiki spaces (go/internal/spaces:
// spaces made, moved and given away, groups, sign-up, links, the
// settings' edits, the naming of a wiki, which Wiki holds as its field
// Spaces beside content, search and news) imports, each with why: news, content, the
// access layer, the store and leaves, what the wiki imports itself. Not
// search (spaces asks nothing of the indexes), nor the wiki (Go refuses
// that anyway: the wiki imports spaces), nor the tools or the web.
var spacesImports = map[string]string{
	"zonewiki/internal/access":       "the access layer: who may see, write or manage a place, a space or a list, asked for every operation",
	"zonewiki/internal/atomicfile":   "a file written so that no reader sees half of it: the links' and removed users' files",
	"zonewiki/internal/commitwords":  "the words of Zonewiki's commit subjects, which a space's move, end or share commits with",
	"zonewiki/internal/content":      "content, which Spaces embeds: the pages and tasks a space's operation moves, ends or shares",
	"zonewiki/internal/shared":       "what content's pages and tasks rest on, which Content embeds: a move's questions (AskError), the landing, the request",
	"zonewiki/internal/pages":        "content's pages, which Content embeds: a space's pages written and moved (PagesWrite, PageWrite), their refusals",
	"zonewiki/internal/tasks":        "content's tasks, which Content embeds: the refusal of a list changed meanwhile (msgListsChanged)",
	"zonewiki/internal/history":      "what Zonewiki makes of git's answers: whether a folder or a name has a history",
	"zonewiki/internal/news":         "news: whether an owner gets an ask's mail (Mails), the mail's footer",
	"zonewiki/internal/oplog":        "Zonewiki's log, where what a naming or a sweep couldn't do is told",
	"zonewiki/internal/pagefiles":    "the pages as files: a space's folder and its pages, moved or deleted",
	"zonewiki/internal/people":       "who the people are: the settings, users, groups, the spaces' files and member lists, which spaces write",
	"zonewiki/internal/place":        "what a place is and where it is kept: a space's folder, a private space's",
	"zonewiki/internal/refusal":      "an operation's refusal, its kind and its text of the catalog",
	"zonewiki/internal/said":         "the types of the catalog's texts (messages_spaces.go)",
	"zonewiki/internal/storage":      "the store's listing of a space's pages (Under), its keys and its refusals",
	"zonewiki/internal/settingsfile": "the settings file's and the spaces' files' format, read and edited",
	"zonewiki/internal/store":        "the wiki's store: the settings in effect and their reload, the state folder, the clock, a write landed",
	"zonewiki/internal/taskfiles":    "the task store's files and registries, which a space's lists move with it",
	"zonewiki/internal/tasklogic":    "the task logic: a list's name quoted in a refusal",
	"zonewiki/internal/taskmodel":    "a task's owner, a space's or a person's, whose lists a space's operation moves",
	"zonewiki/internal/tasksyntax":   "the task syntax: list names, sorted keys",
}

// spacesTestImports: what of Zonewiki spaces's tests (its _test.go files)
// may import besides spacesImports, each with why: only packages below
// the wiki that don't import spaces. Not search: spaces' tests call none
// of its methods.
var spacesTestImports = map[string]string{
	"zonewiki/internal/mdimport":          "an import's plan (Plan), as a test hands one converted before its space was closed to ImportOp",
	"zonewiki/internal/probetest":         "the probe of a place its asker can't see (design 6e-probe): its places, files and look at the store",
	"zonewiki/internal/layouttest":        "the layout's paths a test spells its files by (layouttest), built on place and taskfiles",
	"zonewiki/internal/shared/sharedtest": "the page writes' lock held for a test that calls a layer's write as a door would (HoldPages)",
	"zonewiki/internal/jsonobj":           "a task request's fields, as a test gives a task (makeprivatelists_test.go, privateshare_test.go)",
	"zonewiki/internal/modetest":          "whether a folder's mode holds against the test's process (FolderModeHolds), for the tests of what Zonewiki can't read",
	"zonewiki/internal/store/storetest":   "git turned on for a test's wiki made without it, its stores made repositories as a start with git makes them (GitOn), and which store the tests' wikis are kept in, set and asked (UseStore, OpenerInUse, KeptWhole), with the skips that go by it (OnDiskOnly, NotYet)",
}

// wikiImports: the packages of Zonewiki the wiki (go/internal/wiki)
// imports, each with why: leaf packages, which import nothing of Zonewiki
// or only other leaves, the renderer and the semantic index, which import
// only leaves, and Zonewiki's own files. Not package main (Go refuses that
// anyway), nor a package of the tools or the web: the wiki is what they
// call, and it says what it did or why it refused.
var wikiImports = map[string]string{
	"zonefiles":                      "Zonewiki's own files built into the binary: the browser code and the docs Help and zone_help show (files.go)",
	"zonewiki/internal/access":       "the access layer: places, who is in one, who may see and change what (Access there), which Shared embeds and Wiki holds as its field Access",
	"zonewiki/internal/asker":        "who asks, as every question of who may see or change something takes it",
	"zonewiki/internal/content":      "content: pages and tasks (Content there), which Wiki holds as its field Content",
	"zonewiki/internal/shared":       "what content's pages and tasks rest on (Shared, which Content embeds and Wiki holds as its field Shared): a request's asker (Req), a move's question (AskError)",
	"zonewiki/internal/pages":        "content's pages (Pages, which Content embeds and Wiki holds as its field Pages): the pages a start writes (PageWrite)",
	"zonewiki/internal/tasks":        "content's tasks (Tasks, which Content embeds and Wiki holds as its field Tasks): its hooks (Hooks, TaskWrite)",
	"zonewiki/internal/embeds":       "the kinds of embed in page text and their registry, a leaf content imports",
	"zonewiki/internal/search":       "search: the indexes, the ranking, semantic search (Search there), which Wiki holds as its field Search, beside the content it embeds",
	"zonewiki/internal/news":         "news: watching, mentions, what is told and mailed (News there), which Wiki holds as its field News, beside the content it embeds and its Search",
	"zonewiki/internal/spaces":       "spaces: spaces made, moved and given away, groups, sign-up, links, the settings' edits, the naming (Spaces there), which Wiki holds as its field Spaces, beside its News and Search and the content it embeds",
	"zonewiki/internal/atomicfile":   "a file written so that no reader sees half of it: the registries, the settings' companions, the caches",
	"zonewiki/internal/commitwords":  "the words of Zonewiki's commit subjects, which a write says and a history reads",
	"zonewiki/internal/gitrepo":      "git run in the wiki's repository, under a time limit (gitstore.go)",
	"zonewiki/internal/history":      "what Zonewiki makes of git's answers: commit marks and trailers, log entries, change facts, last change, version labels",
	"zonewiki/internal/jsonobj":      "JSON read a member at a time: task requests and task files",
	"zonewiki/internal/mdimport":     "a folder of markdown notes turned into pages and files, for Import pages (imports.go)",
	"zonewiki/internal/people":       "who the people are: the settings, users, groups, the spaces' files and member lists, which the access code asks (membership.go)",
	"zonewiki/internal/place":        "what a place is and where it is kept, which the access code asks of a place (place.go, membership.go)",
	"zonewiki/internal/refusal":      "an operation's refusal, its kind and its text of the catalog, which every operation that won't do what was asked returns",
	"zonewiki/internal/mdtext":       "markdown source text: frontmatter, code, headings and anchors, wikilinks, checkboxes, slugs",
	"zonewiki/internal/oplog":        "Zonewiki's log, the operator's, and a name as a terminal may be shown it",
	"zonewiki/internal/pagefiles":    "the pages as files: a page's file and path, page names, link targets, the walk of pages, upload names, a folder's listing",
	"zonewiki/internal/render":       "a page's text as HTML, its headings, sections and checkboxes as the parser finds them",
	"zonewiki/internal/said":         "the types of the catalog's texts, a text and a text with its values (messages.go names them)",
	"zonewiki/internal/semantic":     "the semantic index, which the wiki hands its pages and tasks (semantic.go) and asks by meaning",
	"zonewiki/internal/settingsfile": "the settings file's format, read strictly and edited a line at a time",
	"zonewiki/internal/storage":      "the storage interface, which the layers below read the pages through (storage plan B4)",
	"zonewiki/internal/store":        "the wiki's store: its commits, the settings in effect, the config, the mail spool, storage and usage (store.go there), which Wiki holds as its field Store",
	"zonewiki/internal/taskfiles":    "the task store: the task files, lists.json, their locks",
	"zonewiki/internal/taskmodel":    "a task, its owner and its series, as the store keeps them",
	"zonewiki/internal/tasksyntax":   "the task syntax: the embeds' parameters and settings, list names, addresses and references, the space list book",
	"zonewiki/internal/tasklogic":    "the task logic: a request's fields, order and positions, recurrence, an undo of tasks, a task's news for a reader",
	"zonewiki/internal/textsearch":   "BM25 over a place's docs, its index files, the words of a query",
	"zonewiki/internal/textmerge":    "the three-way merge content makes of a save and the page changed meanwhile (contentImports)",
	"zonewiki/internal/wikiarchive":  "a whole wiki as one file, for export and import",
}

// wikitestImports: what wikitest's own files may import: the wiki's
// (wikiImports), and the tests' probe of a place its asker can't see,
// which ProbeWiki puts in a test's wiki.
var wikitestImports = func() map[string]string {
	m := maps.Clone(wikiImports)
	m["zonewiki/internal/probetest"] = "the probe of a place its asker can't see (design 6e-probe), which ProbeWiki puts in a test's wiki"
	return m
}()

// wikiTestImports: what of Zonewiki the wiki's external tests (package
// wiki_test, in its folder) and wikitest (go/internal/wiki/wikitest, the
// tests' wiki and helpers) may import besides wikiImports, each with why.
// Nothing of package main's side either: a test's wiki is made below the
// layers that use it.
var wikiTestImports = map[string]string{
	"zonewiki/internal/store/storetest": "git turned on for a test's wiki made without it, each store a repository as a start with git makes it (storetest.GitOn)",
	"zonewiki/internal/layouttest":      "the layout's paths a test spells its files by (layouttest), built on place and taskfiles",
	"zonewiki/internal/wiki":            "the wiki itself, which they test (external tests) or make for a test (wikitest)",
	"zonewiki/internal/wiki/wikitest":   "a test's wiki and the helpers the tests of both packages share (external tests only)",
	"zonewiki/internal/probetest":       "the probe of a place its asker can't see (design 6e-probe): its places, files and look at the store",
	"zonewiki/internal/modetest":        "whether a folder's mode holds against the test's process (FolderModeHolds), for the tests of what Zonewiki can't read",
}

// mcpImports: the packages of Zonewiki the assistants' tools
// (go/internal/mcp) import, each with why: the wiki, whose operations the
// tools are made of, and leaf packages, which import nothing of Zonewiki or
// only other leaves, and the renderer and the semantic index. Not package
// main (Go refuses that anyway), nor the web, which imports them: the
// tools answer a JSON-RPC message, and the web brings it to them over HTTP.
var mcpImports = map[string]string{
	"zonewiki/internal/access":      "the access layer's types, constants and pure functions, which the wiki forwarded as wiki.X before it held its Access as a field: only those on accessForDoors, the rest on accessExports (TestOnlyTheWikiAsksTheAccessLayer, TestEveryAccessNameIsOnAList)",
	"zonewiki/internal/store":       "the store's types, constants and pure functions (Config, Throttle, Environ, LockFolder …), which the wiki forwarded as wiki.X before it held its Store as a field: only those on storeForDoors (TestOnlyTheWikiMakes/Store, TestEveryLayerNameIsOnAList/Store)",
	"zonewiki/internal/asker":       "who asks: the asker a tool is called for, which every question of the wiki takes",
	"zonewiki/internal/commitwords": "the words of a commit's subject, which a tool's write says (a task's, a replace)",
	"zonewiki/internal/history":     "a commit's trailers and mark, an undo's sentence, version labels and counted words, which a tool's write and answer say",
	"zonewiki/internal/jsonobj":     "JSON read a member at a time: a tool's arguments, a JSON-RPC message",
	"zonewiki/internal/mdtext":      "markdown source text: slugs, titles, headings, tags, wikilinks, code, lines",
	"zonewiki/internal/news":        "news' types, errors and the watched changes' address, which the wiki forwarded as wiki.X before it held its News as a field: only those on newsForDoors (TestOnlyTheWikiMakes/News)",
	"zonewiki/internal/oplog":       "Zonewiki's log, where a tool's failure the asker isn't told is written",
	"zonewiki/internal/pagefiles":   "a page's file read and its path kept inside the wiki, page names, link targets, upload names, which a tool's arguments spell",
	"zonewiki/internal/pages":       "a write's partial outcome and a page's refusals, which the wiki forwarded as wiki.X before it held its Pages as a field: only those on pagesForDoors (TestOnlyTheWikiMakes/Pages)",
	"zonewiki/internal/shared":      "the request (Req), a move's question and its yes, an upload's ticket, the docs and the public files, which the wiki forwarded as wiki.X before it held its Shared as a field: only those on sharedForDoors (TestOnlyTheWikiMakes/Shared)",
	"zonewiki/internal/place":       "a place's folders and the reserved names, which a tool's arguments and answers spell",
	"zonewiki/internal/refusal":     "an operation's refusal, which a tool tells apart from a failure and answers with its text",
	"zonewiki/internal/render":      "a page's headings and their anchors as the parser finds them, for a tool that reads a section",
	"zonewiki/internal/search":      "search's limits and a hit's doc, status and order, which the wiki forwarded as wiki.X before it held its Search as a field: only those on searchForDoors (TestOnlyTheWikiMakes/Search)",
	"zonewiki/internal/semantic":    "a semantic hit's score, as search_wiki shows it",
	"zonewiki/internal/taskmodel":   "an assignee as the task store keeps it",
	"zonewiki/internal/tasksyntax":  "the task syntax: list names, scopes and addresses, the links of the Tasks page, which a tool's arguments and answers spell",
	"zonewiki/internal/tasklogic":   "the task logic: a write's fields read (AsStr, IDList), a position in an order, a task's news in words",
	"zonewiki/internal/textsearch":  "a search query, its limit, and the titles close to one",
	"zonewiki/internal/wiki":        "the wiki, whose operations the tools call",
}

// mcpTestImports: what of Zonewiki the tools' tests may import besides
// mcpImports, each with why.
var mcpTestImports = map[string]string{
	"zonewiki/internal/layouttest":      "the layout's paths a test spells its files by (layouttest), built on place and taskfiles",
	"zonewiki/internal/people":          "a user's role, which a test gives the users of its wiki",
	"zonewiki/internal/probetest":       "the probe of a place its asker can't see (design 6e-probe): its places, askers and look at the store, which ProbeWiki's tests aim the tools at",
	"zonewiki/internal/spaces":          "a space's members as its file spells them (ParseSpaceEntries), which a test gives a space it makes; only spacesForDoors' names (TestOnlyTheWikiMakes/Spaces)",
	"zonewiki/internal/wiki/wikitest":   "a test's wiki and the helpers the tests of every package share",
	"zonewiki/internal/tasks":           "a task's repetition, which a test gives a task it writes, as the wiki forwarded it as wiki.X before it held its Tasks as a field: only those on tasksForDoors (TestOnlyTheWikiMakes/Tasks)",
	"zonewiki/internal/store/storetest": "git turned on for a test's wiki made without it, each store a repository as a start with git makes it (storetest.GitOn)",
}

// webImports: the packages of Zonewiki the web (go/internal/web) imports,
// each with why: the tools and the wiki, whose answers it serves, leaf
// packages, which import nothing of Zonewiki or only other leaves, and the
// renderer. Not package main (Go refuses that anyway): main makes the web's
// server and serves it.
var webImports = map[string]string{
	"zonewiki/internal/access":       "the access layer's types, constants and pure functions, which the wiki forwarded as wiki.X before it held its Access as a field: only those on accessForDoors, the rest on accessExports (TestOnlyTheWikiAsksTheAccessLayer, TestEveryAccessNameIsOnAList)",
	"zonewiki/internal/store":        "the store's types, constants and pure functions (Config, Throttle, Environ, LockFolder …), which the wiki forwarded as wiki.X before it held its Store as a field: only those on storeForDoors (TestOnlyTheWikiMakes/Store, TestEveryLayerNameIsOnAList/Store)",
	"zonewiki/internal/asker":        "who asks: the asker a request's session or token makes, which every question of the wiki takes",
	"zonewiki/internal/commitwords":  "the words of a task's commit subjects, which a handler's write says",
	"zonewiki/internal/embeds":       "the kinds of embed in page text and their registry (Kinds), which the web keeps a view of each of (embedviews.go)",
	"zonewiki/internal/shared":       "shared's PublicDir and DocsDir, the folders the start and help's command set, and the request (Req), a move's question and its yes, an upload's ticket, the docs and the public files, which the wiki forwarded as wiki.X before it held its Shared as a field: only those on sharedForDoors (TestOnlyTheWikiMakes/Shared)",
	"zonewiki/internal/history":      "a commit's message, trailers and mark, a client's name, version labels, which a handler's write and history page say",
	"zonewiki/internal/jsonobj":      "JSON read a member at a time: a request's body, the task API's requests",
	"zonewiki/internal/mcp":          "the assistants' tools, whose HTTP door, /mcp, the web is (mcpweb.go)",
	"zonewiki/internal/mdimport":     "a folder of markdown notes as Import pages plans it, for the form that shows the plan",
	"zonewiki/internal/mdtext":       "markdown source text: slugs, titles, headings, wikilinks, tags, code",
	"zonewiki/internal/news":         "news' types, errors and the watched changes' address, which the wiki forwarded as wiki.X before it held its News as a field: only those on newsForDoors (TestOnlyTheWikiMakes/News)",
	"zonewiki/internal/oplog":        "Zonewiki's log, the operator's: what a request's failure was, which the browser isn't told",
	"zonewiki/internal/pagefiles":    "a page's file read, page names, link targets, upload names and media types, a write's error, which a handler reads and answers",
	"zonewiki/internal/pages":        "an edit's save and merge, a note's date, a write's partial outcome, which the wiki forwarded as wiki.X before it held its Pages as a field: only those on pagesForDoors (TestOnlyTheWikiMakes/Pages)",
	"zonewiki/internal/people":       "the settings' rules, roles, name rules and hashes, which a handler's forms, sign-in and admin pages use",
	"zonewiki/internal/place":        "a place's folders, kinds and the reserved names, which a handler's paths and forms spell",
	"zonewiki/internal/refusal":      "an operation's refusal, which a handler answers with the status its kind says (refusalStatus)",
	"zonewiki/internal/render":       "a page's text as HTML (render.Env, which the server sets), its headings, sections and checkboxes",
	"zonewiki/internal/search":       "search's limits and a hit's doc and status, which the wiki forwarded as wiki.X before it held its Search as a field: only those on searchForDoors (TestOnlyTheWikiMakes/Search)",
	"zonewiki/internal/settingsfile": "the settings file as the admin page and the setup edit it, a line at a time",
	"zonewiki/internal/spaces":       "spaces' types, constants and pure functions of the settings, which the wiki forwarded as wiki.X before it held its Spaces as a field: only those on spacesForDoors (TestOnlyTheWikiMakes/Spaces)",
	"zonewiki/internal/taskfiles":    "the task store's errors, which an answer tells apart (ErrCorrupt)",
	"zonewiki/internal/storage":      "a landing's errors, which a task write's answer tells apart (ErrTakeBack, ErrNotCommitted), and a store's key, which the /git/ door asks to clone (StoreKey)",
	"zonewiki/internal/taskmodel":    "a task's owner, tags and assignee as the task store keeps them",
	"zonewiki/internal/tasksyntax":   "the task syntax: an embed's parameters and settings, list names, scopes and addresses, the links of the Tasks page",
	"zonewiki/internal/tasklogic":    "the task logic: a write's fields read and checked, a position in an order, a task's counts and news",
	"zonewiki/internal/textsearch":   "a search query's words, and a hit's excerpt with the words it matched",
	"zonewiki/internal/wiki":         "the wiki, whose operations the handlers call",
	"zonewiki/internal/tasks":        "a task as the API answers it, the assignee before, the error of a comment not one's own, which the wiki forwarded as wiki.X before it held its Tasks as a field: only those on tasksForDoors (TestOnlyTheWikiMakes/Tasks)",
}

// webTestImports: what of Zonewiki the web's tests may import besides
// webImports, each with why.
var webTestImports = map[string]string{
	"zonewiki/internal/probetest":         "the probe of a place its asker can't see (design 6e-probe): its places, users and Swap, for the doors' test",
	"zonewiki/internal/layouttest":        "the layout's paths a test spells its files by (layouttest), built on place and taskfiles",
	"zonewiki/internal/shared/sharedtest": "the page writes' lock held for a test that waits on a door while a write holds it (HoldPages)",
	"zonewiki/internal/store/storetest":   "git turned on for a test's wiki made without it, each store a repository as a start with git makes it (storetest.GitOn)",
	"zonefiles":                           "Zonewiki's own files built into the binary, which the web serves as the browser's files and the docs",
	"zonewiki/internal/web":               "the web itself, which the external tests (package web_test) test",
	"zonewiki/internal/wiki/wikitest":     "a test's wiki and the helpers the tests of every package share",
}

// mainImports: the packages of Zonewiki package main's files (go/, its
// tests aside) import, each with why: the web and the tools it starts, the
// wiki, whose operations its commands call, and leaf packages; the store
// only for what storeForDoors lists, as the web and the tools. Not the
// access layer, none of whose names main's code needs (its tests name
// some: the guard reads no test).
var mainImports = map[string]string{
	"zonefiles":                      "Zonewiki's own files built into the binary, which the start checks",
	"zonewiki/internal/atomicfile":   "a file written whole or not at all: a transfer's state files",
	"zonewiki/internal/adopt":        "zonewiki space adopt's checks of a folder by its files and its name, its journal and its lock, which hold no Store",
	"zonewiki/internal/shared":       "shared's PublicDir and DocsDir, the folders the flags set, and the watch file (Watched, SeenAt, PageMention) a transfer carries over, which the wiki forwarded as wiki.X before it held its Shared as a field: only those on sharedForDoors (TestOnlyTheWikiMakes/Shared)",
	"zonewiki/internal/gitrepo":      "git run on a wiki's folder, which a transfer reads and writes",
	"zonewiki/internal/commitwords":  "the words of the format's commits (its leftovers', each space's first), which it makes on a stopped wiki with no Store",
	"zonewiki/internal/history":      "a sha's pattern, counted words and git's settings of a wiki, which a transfer checks and sets",
	"zonewiki/internal/jsonobj":      "JSON read a member at a time: the eval's cases",
	"zonewiki/internal/mcp":          "the tools' pattern of a task id, which a transfer checks its state against",
	"zonewiki/internal/news":         "a note as a tell says it (TellNote), which the wiki forwarded as wiki.X before it held its News as a field: only those on newsForDoors (TestOnlyTheWikiMakes/News)",
	"zonewiki/internal/oplog":        "Zonewiki's log, where a command's failure is written",
	"zonewiki/internal/pagefiles":    "a page's file and its path inside the wiki, which a command reads and moves",
	"zonewiki/internal/pages":        "the links of a page's text written from the top (LinksFromTop), which zonewiki space adopt's report counts",
	"zonewiki/internal/people":       "the settings' rules, roles and names, which the start and the user commands use",
	"zonewiki/internal/place":        "a place's folders and the reserved names, which a command's arguments spell",
	"zonewiki/internal/refusal":      "an operation's refusal, which a command tells apart from a failure",
	"zonewiki/internal/reformat":     "the format's plan, its refusals and how far a folder's format got, which zonewiki format reads (format.go)",
	"zonewiki/internal/search":       "a search's doc, which the eval ranks, as the wiki forwarded it as wiki.X before it held its Search as a field: only those on searchForDoors (TestOnlyTheWikiMakes/Search)",
	"zonewiki/internal/semantic":     "the semantic index, which the eval makes and asks",
	"zonewiki/internal/settingsfile": "the settings file a command edits a line at a time",
	"zonewiki/internal/spaces":       "spaces' types, constants and pure functions of the settings, which the wiki forwarded as wiki.X before it held its Spaces as a field: only those on spacesForDoors (TestOnlyTheWikiMakes/Spaces)",
	"zonewiki/internal/sqlitestore":  "the SQLite store, linked into the build with the tag sqlitestore alone (sqlitestore.go; TestOnlyTheTaggedBuildHasTheDriver)",
	"zonewiki/internal/store":        "the store's types, constants and pure functions (Config, Throttle, Environ, LockFolder …), which the wiki forwarded as wiki.X before it held its Store as a field: only those on storeForDoors (TestOnlyTheWikiMakes/Store, TestEveryLayerNameIsOnAList/Store), and UseStore with its Opener (storeForMain), which main calls once at its start",
	"zonewiki/internal/storage":      "the storage interface: the caps and name rules of the SQLite store's opener (sqlitestore.go), which the wiki opens it with",
	"zonewiki/internal/tasksyntax":   "the task syntax: list names and scopes a command and the eval spell",
	"zonewiki/internal/web":          "the web, the server main makes and serves",
	"zonewiki/internal/wiki":         "the wiki, whose operations the start and the commands call",
	"zonewiki/internal/wikiarchive":  "a wiki's archive, which a transfer writes and reads",
	"zonewiki/internal/tasks":        "a task's look as a transfer keeps it (Look), which the wiki forwarded as wiki.X before it held its Tasks as a field: only those on tasksForDoors (TestOnlyTheWikiMakes/Tasks)",
}

// namedWikiXAbove: the names the files of the web, the tools (mcp) and
// main, their tests too, write as wiki.X (the package, not a local of that
// name). For the guards that hold what the wiki forwards to the layers
// above (the catalog's forwards) to what they read.
func namedWikiXAbove(t *testing.T) map[string]bool {
	t.Helper()
	fset := token.NewFileSet()
	mains, _ := filepath.Glob("*.go")
	web, _ := filepath.Glob("internal/web/*.go")
	mcp, _ := filepath.Glob("internal/mcp/*.go")
	if len(mains) == 0 || len(web) == 0 || len(mcp) == 0 {
		t.Fatal("no files in go/, internal/web or internal/mcp: the guard would pass whatever the wiki forwards")
	}
	used := map[string]bool{}
	for _, name := range slices.Concat(mains, web, mcp) {
		g, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		local := ""
		for _, im := range g.Imports {
			if path, _ := strconv.Unquote(im.Path.Value); path == "zonewiki/internal/wiki" {
				local = "wiki"
				if im.Name != nil {
					local = im.Name.Name
				}
			}
		}
		ast.Inspect(g, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && local != "" {
				if x, ok := sel.X.(*ast.Ident); ok && x.Name == local && x.Obj == nil { // the package, not a local of that name (go/parser resolves locals, not imports)
					used[sel.Sel.Name] = true
				}
			}
			return true
		})
	}
	if len(used) == 0 {
		t.Fatal("no file of the web, the tools or main names wiki.X: the guard would pass whatever the wiki forwards")
	}
	return used
}

// mainHTTPNames: the names of net/http package main may use: the client
// the health command asks a running Zonewiki with (healthClient), its
// transport, and the status of an answer. No server, handler, route,
// request or response writer: serving is the web's, which main starts
// (web.Server's ListenOn and HTTPServer, web.Serve).
var mainHTTPNames = []string{"Client", "StatusOK", "Transport"}

// TestOnlyTheWebServesHTTP: no package below the web imports net/http, its
// tests neither, but for the semantic index's model download (which
// its rule in layerImportRules holds); and package main's files but its
// tests name no more of net/http than mainHTTPNames. So a handler added to
// package main, which takes an http.ResponseWriter, fails, and so does a
// route or a server put together there.
func TestOnlyTheWebServesHTTP(t *testing.T) {
	below, _ := filepath.Glob("internal/*/*.go")
	deeper, _ := filepath.Glob("internal/*/*/*.go")
	mains, _ := filepath.Glob("*.go")
	if len(below) == 0 || len(mains) == 0 {
		t.Fatal("no files in go/ or go/internal/: the guard would pass whatever they import")
	}
	fset := token.NewFileSet()
	for _, name := range slices.Concat(below, deeper) {
		if strings.HasPrefix(name, "internal/web/") || strings.HasPrefix(name, "internal/semantic/") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range f.Imports {
			if path, _ := strconv.Unquote(im.Path.Value); path == "net/http" || strings.HasPrefix(path, "net/http/") {
				t.Errorf("%s imports %s: no package below the web serves HTTP or asks it. "+
					"What it needs of a request is handed to it; the web (go/internal/web) reads the request and writes the answer.", name, path)
			}
		}
	}
	for _, name := range mains {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		httpName := ""
		for _, im := range f.Imports {
			if path, _ := strconv.Unquote(im.Path.Value); path == "net/http" {
				httpName = "http"
				if im.Name != nil {
					httpName = im.Name.Name
				}
			} else if strings.HasPrefix(path, "net/http/") {
				t.Errorf("%s imports %s: package main is the flags, the start and the commands; serving HTTP is the web's (go/internal/web).", name, path)
			}
		}
		if httpName == "" {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok && id.Name == httpName && !slices.Contains(mainHTTPNames, sel.Sel.Name) {
					t.Errorf("%s names http.%s: package main asks a running Zonewiki as a client and no more "+
						"(mainHTTPNames: %s); a handler, a route or a server is the web's (go/internal/web), which main starts.",
						fset.Position(sel.Pos()), sel.Sel.Name, strings.Join(mainHTTPNames, ", "))
				}
			}
			return true
		})
	}
}
