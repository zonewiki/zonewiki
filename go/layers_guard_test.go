package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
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
//     parser finds them. TestRenderImportsOnlyLeaves keeps it from
//     importing more of Zonewiki than the leaf packages renderImports
//     names, or net/http.
//   - the semantic index (go/internal/semantic): a page's sections as
//     vectors of its model, kept fresh in the background, searched by
//     meaning. TestSemanticImportsOnlyLeaves keeps it from importing more
//     of Zonewiki than semanticImports names, and from net/http but for
//     the client that downloads its model.
//   - the storage interface (go/internal/storage) and its stores (the git
//     store, go/internal/gitstore): what the wiki holds, as a store keeps
//     it, below the wiki's store, which is to hold one.
//     TestStoragesImportOnlyLeaves keeps each from importing more of
//     Zonewiki than storageLayerImports names for it, and from net/http.
//   - the wiki's store (go/internal/store): the commits, the settings in
//     effect and their reloading, the config, the mail spool, the storage
//     and usage counts. TestStoreImportsOnlyLeaves keeps it from importing
//     more of Zonewiki than storeImports names (leaves), and from net/http.
//   - the access layer (go/internal/access): places, who is in one, who
//     may see and change what, users, groups, connections, the guides'
//     readings. TestAccessImportsOnlyThoseBelow keeps it from importing
//     more of Zonewiki than accessImports names (the store and leaves),
//     and from net/http.
//   - search (go/internal/search): the wiki's search on content: its
//     indexes per place, who sees a document, the ranking, semantic search.
//     TestSearchImportsOnlyThoseBelow keeps it from importing more of
//     Zonewiki than searchImports names (content, the access layer, the
//     store and leaves), and from net/http.
//   - news (go/internal/news): the wiki's news on content, beside search:
//     watching, mentions, what is told and mailed, the morning's mail.
//     TestNewsImportsOnlyThoseBelow keeps it from importing more of
//     Zonewiki than newsImports names (content, the access layer, the
//     store and leaves), and from net/http.
//   - spaces (go/internal/spaces): the wiki's spaces on content and news:
//     spaces made, moved and given away, groups, sign-up, links, the
//     settings' edits, the naming of a wiki. TestSpacesImportsOnlyThoseBelow
//     keeps it from importing more of Zonewiki than spacesImports names
//     (news, content, the access layer, the store and leaves; not search),
//     and from net/http.
//   - the wiki (go/internal/wiki): what runs at start (the upgrades,
//     imports, getting started), NewWiki, which makes a wiki of content,
//     search, news and spaces, the catalog's texts the doors and the start
//     say, and the names the doors read through it.
//     TestWikiImportsOnlyThoseBelow keeps it from importing
//     more of Zonewiki than wikiImports names (the leaf packages, the
//     store, the access layer, the renderer and the semantic index), and from net/http.
//   - the assistants' tools (go/internal/mcp): the MCP protocol, the tools
//     and their table. TestMCPImportsOnlyThoseBelow keeps them from
//     importing more of Zonewiki than mcpImports names (the wiki and leaf
//     packages), the web least of all, and from net/http: their HTTP door,
//     /mcp, is the web's.
//   - the web (go/internal/web): the routes and their handlers, the views
//     and templates, login, sessions, OAuth, the browser's files, the HTTP
//     door of the assistants (/mcp). TestWebImportsOnlyThoseBelow keeps it
//     from importing more of Zonewiki than webImports names (the tools, the
//     wiki and leaf packages).
//   - package main (go/): the flags, the start-up, the command-line
//     commands. TestMainImportsOnlyThoseBelow keeps its files (its tests
//     aside) from importing more than mainImports names: not the access
//     layer, and of the store only storeForDoors' names. Nothing can
//     import it.
//
// No package can import one above it: Go refuses a cycle, and package main
// can't be imported at all. What the guards add is that each package
// imports no more than its list says, each import with why, so that none
// comes to lean on one it shouldn't (the tools on the web, the renderer on
// the wiki).
//
// Inside the wiki, which is one package, Go refuses nothing: any file may
// use what any other declares. Its files are layers too (base, spaces,
// start, from the bottom), so that it can be taken apart into packages of
// their own; TestTheWikisLayersPointDown (wikilayers_guard_test.go) gives
// every file its layer and keeps a declaration from using what a higher
// layer declares.
//
// HTTP is the web's: no package below it serves HTTP, and package main
// neither (TestOnlyTheWebServesHTTP). An operation is handed what it needs
// of a request (who asks, the form's values) and says what it did or why
// it refused, a tool is handed who asks and its arguments, and the
// handler, in the web, reads the request and writes the response. The one
// client below the web is the semantic index's, which downloads its model;
// package main has one too, the health command's, and names no more of
// net/http.

// renderImports: the packages of Zonewiki the renderer (go/internal/render)
// imports, each with why: leaf packages, which import nothing of Zonewiki
// themselves. Not package main (Go refuses that anyway), nor a package of
// the wiki, the tools or the web: the renderer is handed what it needs of
// them (render.Env).
var renderImports = map[string]string{
	"zonewiki/internal/mdtext": "markdown source text, which the parser agrees with: math, headings and their anchors, wikilinks, checkboxes, frontmatter",
}

// TestRenderImportsOnlyLeaves: the renderer's files, its tests too, import
// of Zonewiki only what renderImports names, and nothing of net/http (it is
// below the web layer, as every layer is).
func TestRenderImportsOnlyLeaves(t *testing.T) {
	names, _ := filepath.Glob("internal/render/*.go")
	if len(names) == 0 {
		t.Fatal("no files in internal/render: the guard would pass whatever the renderer imports")
	}
	fset := token.NewFileSet()
	for _, name := range names {
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			if (path == "zonewiki" || strings.HasPrefix(path, "zonewiki/")) && renderImports[path] == "" {
				t.Errorf("%s imports %s: the renderer imports of Zonewiki only the leaf packages renderImports names (layers_guard_test.go). "+
					"What it needs of the wiki is handed to it in render.Env (a function the wiki sets, as LoadsFrom), "+
					"and a pure helper it needs lives in it or in a leaf package.", name, path)
			}
			if path == "net/http" || strings.HasPrefix(path, "net/http/") {
				t.Errorf("%s imports %s: below the web layer nothing names net/http, the renderer neither. "+
					"What it needs of a request (the host it came in on) is handed to it in render.Env.", name, path)
			}
		}
	}
	for path := range renderImports {
		if !strings.HasPrefix(path, "zonewiki/internal/") {
			t.Errorf("renderImports names %s, which is no package of go/internal/", path)
		}
	}
}

// placeImports: the packages of Zonewiki a place (go/internal/place)
// imports, each with why: leaves. What a place is reads no file and knows
// no asker or wiki, so neither os nor any package above it.
var placeImports = map[string]string{
	"zonewiki/internal/taskfiles": "the tasks' folder, which a task's files' folder is in",
	"zonewiki/internal/taskmodel": "a task's owner, whose place OwnerFolder and FolderOwner give",
}

// TestPlaceImportsOnlyLeaves: the files of package place, its tests too,
// import of Zonewiki only what placeImports names (its external tests
// place itself), and no package that
// reads or writes a file.
func TestPlaceImportsOnlyLeaves(t *testing.T) {
	names, _ := filepath.Glob("internal/place/*.go")
	if len(names) == 0 {
		t.Fatal("no files in internal/place: the guard would pass whatever a place imports")
	}
	fset := token.NewFileSet()
	for _, name := range names {
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			if (path == "zonewiki" || strings.HasPrefix(path, "zonewiki/")) && placeImports[path] == "" && path != "zonewiki/internal/place" ||
				!strings.HasSuffix(name, "_test.go") && slices.Contains([]string{"os", "io/fs", "net/http"}, path) {
				t.Errorf("%s imports %s: a place imports of Zonewiki only the leaves placeImports names (layers_guard_test.go), "+
					"and reads no file. What depends on the wiki's files, users or an asker is package wiki's (place.go, membership.go).", name, path)
			}
		}
	}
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

// TestPeopleImportsOnlyLeaves: the files of package people, its tests too,
// import of Zonewiki only what peopleImports names (and people itself), and
// nothing of net/http: who is in what is asked of the settings, never of a
// request.
func TestPeopleImportsOnlyLeaves(t *testing.T) {
	names, _ := filepath.Glob("internal/people/*.go")
	if len(names) == 0 {
		t.Fatal("no files in internal/people: the guard would pass whatever people imports")
	}
	fset := token.NewFileSet()
	for _, name := range names {
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			if (path == "zonewiki" || strings.HasPrefix(path, "zonewiki/")) && peopleImports[path] == "" && path != "zonewiki/internal/people" ||
				path == "net/http" || strings.HasPrefix(path, "net/http/") {
				t.Errorf("%s imports %s: package people imports of Zonewiki only the leaves peopleImports names (layers_guard_test.go), "+
					"and nothing of net/http. What needs the wiki, an asker's limits or a request is package wiki's (membership.go, access.go).", name, path)
			}
		}
	}
	for path := range peopleImports {
		if !strings.HasPrefix(path, "zonewiki/internal/") {
			t.Errorf("peopleImports names %s, which is no package of go/internal/", path)
		}
	}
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

// TestRefusalImportsOnlyLeaves: the files of package refusal, its tests
// too, import of Zonewiki only what refusalImports names (and refusal
// itself), and nothing of net/http: a door turns a refusal into its own
// answer (refusalStatus, callMCPTool); its files but the tests are those
// refusalPackage lists.
func TestRefusalImportsOnlyLeaves(t *testing.T) {
	names, _ := filepath.Glob("internal/refusal/*.go")
	if len(names) == 0 {
		t.Fatal("no files in internal/refusal: the guard would pass whatever refusal imports")
	}
	if onDisk := packageFilesOnDisk("internal/refusal"); !slices.Equal(onDisk, refusalPackage) {
		t.Errorf("package refusal's files are %q, and refusalPackage lists %q: list a new file there only if it is a refusal's, "+
			"its catalog or its doc", onDisk, refusalPackage)
	}
	fset := token.NewFileSet()
	for _, name := range names {
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			if (path == "zonewiki" || strings.HasPrefix(path, "zonewiki/")) && refusalImports[path] == "" && path != "zonewiki/internal/refusal" ||
				path == "net/http" || strings.HasPrefix(path, "net/http/") {
				t.Errorf("%s imports %s: package refusal imports of Zonewiki only the leaves refusalImports names (layers_guard_test.go), "+
					"and nothing of net/http. What a door answers for a refusal is the door's (refusalStatus and callMCPTool, in the web).", name, path)
			}
		}
	}
	for path := range refusalImports {
		if !strings.HasPrefix(path, "zonewiki/internal/") {
			t.Errorf("refusalImports names %s, which is no package of go/internal/", path)
		}
	}
}

// textmergeImports: the packages of Zonewiki the three-way merge
// (go/internal/textmerge) imports, each with why: a leaf. It merges the
// texts it is handed; whose they are and what is saved is content's.
var textmergeImports = map[string]string{
	"zonewiki/internal/textdiff": "each side's edit script against the base (Changes), and what git takes for binary (Binary)",
}

// TestTextmergeImportsOnlyLeaves: the files of package textmerge, its
// tests too, import of Zonewiki only what textmergeImports names, and
// nothing of net/http.
func TestTextmergeImportsOnlyLeaves(t *testing.T) {
	names, _ := filepath.Glob("internal/textmerge/*.go")
	if len(names) == 0 {
		t.Fatal("no files in internal/textmerge: the guard would pass whatever textmerge imports")
	}
	fset := token.NewFileSet()
	for _, name := range names {
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			if (path == "zonewiki" || strings.HasPrefix(path, "zonewiki/")) && textmergeImports[path] == "" ||
				path == "net/http" || strings.HasPrefix(path, "net/http/") {
				t.Errorf("%s imports %s: package textmerge imports of Zonewiki only the leaves textmergeImports names (layers_guard_test.go), "+
					"and nothing of net/http: it merges the texts it is handed.", name, path)
			}
		}
	}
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
	"internal/pagefiles/uploads.go", "internal/pagefiles/writes.go"}

// TestPagefilesImportsOnlyLeaves: the files of package pagefiles, its tests
// too, import of Zonewiki only what pagefilesImports names (and pagefiles
// itself), and nothing of net/http: who may reach a file is the wiki's, a
// request the doors'; its files but the tests are those pagefilesPackage
// lists.
func TestPagefilesImportsOnlyLeaves(t *testing.T) {
	names, _ := filepath.Glob("internal/pagefiles/*.go")
	if len(names) == 0 {
		t.Fatal("no files in internal/pagefiles: the guard would pass whatever pagefiles imports")
	}
	if onDisk := packageFilesOnDisk("internal/pagefiles"); !slices.Equal(onDisk, pagefilesPackage) {
		t.Errorf("package pagefiles's files are %q, and pagefilesPackage lists %q: list a new file there only if it is "+
			"files, paths or names, no operation", onDisk, pagefilesPackage)
	}
	fset := token.NewFileSet()
	for _, name := range names {
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			if (path == "zonewiki" || path == "zonefiles" || strings.HasPrefix(path, "zonewiki/")) && pagefilesImports[path] == "" && path != "zonewiki/internal/pagefiles" ||
				path == "net/http" || strings.HasPrefix(path, "net/http/") {
				t.Errorf("%s imports %s: package pagefiles imports of Zonewiki only the leaves pagefilesImports names (layers_guard_test.go), "+
					"and nothing of net/http. Who may reach a file, and what is asked of the wiki, is package wiki's.", name, path)
			}
		}
	}
	for path := range pagefilesImports {
		if !strings.HasPrefix(path, "zonewiki/internal/") {
			t.Errorf("pagefilesImports names %s, which is no package of go/internal/", path)
		}
	}
}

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

// TestTasksyntaxImportsOnlyLeaves: the files of package tasksyntax, its
// tests too, import of Zonewiki only what tasksyntaxImports names (and
// tasksyntax itself), and nothing of net/http: what is read, written or
// asked of a request is the wiki's and the doors'; its files but the tests
// are those tasksyntaxPackage lists.
func TestTasksyntaxImportsOnlyLeaves(t *testing.T) {
	names, _ := filepath.Glob("internal/tasksyntax/*.go")
	if len(names) == 0 {
		t.Fatal("no files in internal/tasksyntax: the guard would pass whatever tasksyntax imports")
	}
	if onDisk := packageFilesOnDisk("internal/tasksyntax"); !slices.Equal(onDisk, tasksyntaxPackage) {
		t.Errorf("package tasksyntax's files are %q, and tasksyntaxPackage lists %q: list a new file there only if it is "+
			"syntax, names or their catalog, no operation", onDisk, tasksyntaxPackage)
	}
	fset := token.NewFileSet()
	for _, name := range names {
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			if (path == "zonewiki" || path == "zonefiles" || strings.HasPrefix(path, "zonewiki/")) && tasksyntaxImports[path] == "" && path != "zonewiki/internal/tasksyntax" ||
				path == "net/http" || strings.HasPrefix(path, "net/http/") {
				t.Errorf("%s imports %s: package tasksyntax imports of Zonewiki only the leaves tasksyntaxImports names (layers_guard_test.go), "+
					"and nothing of net/http. What reads or writes the wiki's files or asks the wiki is package wiki's.", name, path)
			}
		}
	}
	for path := range tasksyntaxImports {
		if !strings.HasPrefix(path, "zonewiki/internal/") {
			t.Errorf("tasksyntaxImports names %s, which is no package of go/internal/", path)
		}
	}
}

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

// TestTasklogicImportsOnlyLeaves: the files of package tasklogic, its tests
// too, import of Zonewiki only what tasklogicImports names (and tasklogic
// itself), and nothing of net/http, os or io/ioutil (it reads no file);
// its files but the tests are those tasklogicPackage lists.
func TestTasklogicImportsOnlyLeaves(t *testing.T) {
	names, _ := filepath.Glob("internal/tasklogic/*.go")
	if len(names) == 0 {
		t.Fatal("no files in internal/tasklogic: the guard would pass whatever tasklogic imports")
	}
	if onDisk := packageFilesOnDisk("internal/tasklogic"); !slices.Equal(onDisk, tasklogicPackage) {
		t.Errorf("package tasklogic's files are %q, and tasklogicPackage lists %q: list a new file there only if it is "+
			"pure task logic or its catalog, no operation", onDisk, tasklogicPackage)
	}
	fset := token.NewFileSet()
	for _, name := range names {
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			if (path == "zonewiki" || path == "zonefiles" || strings.HasPrefix(path, "zonewiki/")) && tasklogicImports[path] == "" && path != "zonewiki/internal/tasklogic" ||
				path == "net/http" || strings.HasPrefix(path, "net/http/") || path == "os" || path == "io/ioutil" {
				t.Errorf("%s imports %s: package tasklogic imports of Zonewiki only the leaves tasklogicImports names (layers_guard_test.go), "+
					"and nothing of net/http, os or io/ioutil: it reads no file. What reads or writes the wiki's files or asks the wiki is package wiki's.", name, path)
			}
		}
	}
	for path := range tasklogicImports {
		if !strings.HasPrefix(path, "zonewiki/internal/") {
			t.Errorf("tasklogicImports names %s, which is no package of go/internal/", path)
		}
	}
}

// historyImports: the packages of Zonewiki the history's pure part
// (go/internal/history: commit marks and trailers, change facts, log
// records and entries, last change, version labels) imports, each with why:
// leaves. It asks no wiki and sees for no reader: what a reader may see of a
// commit is the wiki's, which hands it the paths.
var historyImports = map[string]string{
	"zonewiki/internal/atomicfile":  "the temporary files' glob, which git is told to leave out (ExcludeState)",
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

// TestHistoryImportsOnlyLeaves: the files of package history, its tests
// too, import of Zonewiki only what historyImports names (and history
// itself), and nothing of net/http; its files but the tests are those
// historyPackage lists.
func TestHistoryImportsOnlyLeaves(t *testing.T) {
	names, _ := filepath.Glob("internal/history/*.go")
	if len(names) == 0 {
		t.Fatal("no files in internal/history: the guard would pass whatever history imports")
	}
	if onDisk := packageFilesOnDisk("internal/history"); !slices.Equal(onDisk, historyPackage) {
		t.Errorf("package history's files are %q, and historyPackage lists %q: list a new file there only if it is "+
			"what Zonewiki makes of git's answers, no operation", onDisk, historyPackage)
	}
	fset := token.NewFileSet()
	for _, name := range names {
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			if (path == "zonewiki" || path == "zonefiles" || strings.HasPrefix(path, "zonewiki/")) && historyImports[path] == "" && path != "zonewiki/internal/history" ||
				path == "net/http" || strings.HasPrefix(path, "net/http/") {
				t.Errorf("%s imports %s: package history imports of Zonewiki only the leaves historyImports names (layers_guard_test.go), "+
					"and nothing of net/http. What asks the wiki or sees for a reader is package wiki's.", name, path)
			}
		}
	}
	for path := range historyImports {
		if !strings.HasPrefix(path, "zonewiki/internal/") {
			t.Errorf("historyImports names %s, which is no package of go/internal/", path)
		}
	}
}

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
var semanticHTTPNames = []string{"Client", "ProxyFromEnvironment", "StatusOK", "Transport"}

// TestSemanticImportsOnlyLeaves: the semantic index's files, its tests
// too, import of Zonewiki only what semanticImports names, and of net/http
// only what semanticHTTP gives the file; its files but the tests name no
// more of net/http than semanticHTTPNames.
func TestSemanticImportsOnlyLeaves(t *testing.T) {
	names, _ := filepath.Glob("internal/semantic/*.go")
	if len(names) == 0 {
		t.Fatal("no files in internal/semantic: the guard would pass whatever the semantic index imports")
	}
	fset := token.NewFileSet()
	for _, name := range names {
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		httpName := ""
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			if (path == "zonewiki" || strings.HasPrefix(path, "zonewiki/")) && semanticImports[path] == "" {
				t.Errorf("%s imports %s: the semantic index imports of Zonewiki only the packages semanticImports names (layers_guard_test.go). "+
					"What it needs of the wiki is handed to it in semantic.Source (a function the wiki sets, as Files or MinScore), "+
					"and a pure helper it needs lives in it or in a leaf package.", name, path)
			}
			if path == "net/http" || strings.HasPrefix(path, "net/http/") {
				if !slices.Contains(semanticHTTP[filepath.Base(name)], path) {
					t.Errorf("%s imports %s: below the web layer nothing names net/http, the semantic index neither, "+
						"but for the client that downloads the model's files (downloadModel, embed_model.go) and the test that serves them.", name, path)
				}
				if path == "net/http" {
					httpName = "http"
					if im.Name != nil {
						httpName = im.Name.Name
					}
				}
			}
		}
		if httpName == "" || strings.HasSuffix(name, "_test.go") {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok && id.Name == httpName && !slices.Contains(semanticHTTPNames, sel.Sel.Name) {
					t.Errorf("%s names http.%s: the semantic index is an HTTP client for its model's files and no more "+
						"(semanticHTTPNames: %s); serving, a handler or reading a request is the web layer's.",
						fset.Position(sel.Pos()), sel.Sel.Name, strings.Join(semanticHTTPNames, ", "))
				}
			}
			return true
		})
	}
	for path := range semanticImports {
		if !strings.HasPrefix(path, "zonewiki/internal/") {
			t.Errorf("semanticImports names %s, which is no package of go/internal/", path)
		}
	}
}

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
	"zonewiki/internal/tasksyntax":   "whether a changed file is a task file, which the usage counts tell apart (usageCommit)",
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
	"internal/sqlitestore": {
		"zonewiki/internal/storage":   "the interface it is a store of",
		"zonewiki/internal/pagefiles": "the pure half of the pages' files: line ends (Newlines), as the git store's",
		"zonewiki/internal/textdiff":  "the history's diffs and line counts, as git's diff makes them (Diff, LogAsk.Lines)",
	},
}

// storageLayerTestImports: what the tests of storageLayerImports' folders
// may import besides, each with why.
var storageLayerTestImports = map[string]map[string]string{
	"internal/gitstore": {"zonewiki/internal/storage/storagetest": "the contract every store's tests run"},
	"internal/sqlitestore": {
		"zonewiki/internal/storage/storagetest": "the contract every store's tests run",
		"zonewiki/internal/gitstore":            "a tree loaded into the store read back as the git store reads it, and the two measured on one tree (BenchmarkStores)",
		"zonewiki/internal/modetest":            "whether a folder's mode holds against the test's process (FolderModeHolds), for the tests of what Zonewiki can't read",
	},
}

// TestStoragesImportOnlyLeaves: the files of the storage interface and its
// stores, their tests too, import of Zonewiki only what
// storageLayerImports names for their folder (and the package itself; the
// tests also storageLayerTestImports'), and nothing of net/http.
func TestStoragesImportOnlyLeaves(t *testing.T) {
	fset := token.NewFileSet()
	for dir, allowed := range storageLayerImports {
		names, _ := filepath.Glob(filepath.Join(dir, "*.go"))
		if len(names) == 0 {
			t.Fatalf("no files in %s: the guard would pass whatever it imports", dir)
		}
		for _, name := range names {
			f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, im := range f.Imports {
				path, _ := strconv.Unquote(im.Path.Value)
				ok := allowed[path] != "" || path == "zonewiki/"+dir ||
					strings.HasSuffix(name, "_test.go") && storageLayerTestImports[dir][path] != ""
				if (path == "zonewiki" || path == "zonefiles" || strings.HasPrefix(path, "zonewiki/")) && !ok ||
					path == "net/http" || strings.HasPrefix(path, "net/http/") {
					t.Errorf("%s imports %s: %s imports of Zonewiki only what storageLayerImports names for it (layers_guard_test.go), "+
						"and nothing of net/http. A store answers what is there; who sees it is decided above the store.", name, path, dir)
				}
			}
		}
	}
}

// storageOptionalPieces: the optional pieces of a store (storage's
// caps.go and grep.go), each reached by its XOf in package storage.
var storageOptionalPieces = map[string]bool{"Merger": true, "Grepper": true, "Remote": true, "Upkeep": true}

// TestOptionalStorePiecesAreAskedInStorage: no file under go/ outside
// go/internal/storage asks a store for an optional piece by a type
// assertion or a type switch (x.(storage.Grepper), case storage.Remote):
// it asks storage's MergerOf, GrepperOf, RemoteOf or UpkeepOf, so a store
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
	"zonewiki/internal/modetest": "whether a folder's mode holds against the test's process (FolderModeHolds), for the tests of what Zonewiki can't read",
}

// testOnlyLeaves: the packages made for tests alone that the tests of a
// layer below the wiki may import though the wiki doesn't (it imports no
// test's helper), each with why: they import nothing of Zonewiki.
var testOnlyLeaves = map[string]string{
	"zonewiki/internal/modetest": "a test's probe of a file's mode; imports nothing of Zonewiki",
}

// testOnlyHelpers: the packages made for tests alone that import of
// Zonewiki only shared, which the tests of the layers above shared may
// import though the wiki doesn't, each with why.
var testOnlyHelpers = map[string]string{
	"zonewiki/internal/shared/sharedtest": "the page writes' lock held for a test that calls a layer's write as a door would (HoldPages)",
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
// but that its own files import shared, nothing else of Zonewiki.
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
			if testOnlyHelpers[path] != "" && !strings.HasSuffix(p, "_test.go") && path != self {
				t.Errorf("%s imports %s, which testOnlyHelpers names (layers_guard_test.go): only a test's file may", p, path)
			}
			if testOnlyHelpers[self] != "" && !strings.HasSuffix(p, "_test.go") && path != self && path != "zonewiki/internal/shared" &&
				(path == "zonewiki" || path == "zonefiles" || strings.HasPrefix(path, "zonewiki/")) {
				t.Errorf("%s imports %s: a package testOnlyHelpers names (layers_guard_test.go) imports of Zonewiki only shared", p, path)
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

// TestStoreImportsOnlyLeaves: the files of package store, its tests too,
// import of Zonewiki only what storeImports names (and the store itself;
// its tests also what storeTestImports names), and nothing of net/http:
// the wiki, the tools and the web are above it.
func TestStoreImportsOnlyLeaves(t *testing.T) {
	names, _ := filepath.Glob("internal/store/*.go")
	if len(names) == 0 {
		t.Fatal("no files in internal/store: the guard would pass whatever the store imports")
	}
	fset := token.NewFileSet()
	for _, name := range names {
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			allowed := storeImports[path] != "" || path == "zonewiki/internal/store" ||
				strings.HasSuffix(name, "_test.go") && storeTestImports[path] != "" ||
				sqliteTaggedTestMayImport(t, "internal/store", name, path) // the store's tests on SQLite (store.OpenerInUse())
			if (path == "zonewiki" || path == "zonefiles" || strings.HasPrefix(path, "zonewiki/")) && !allowed ||
				path == "net/http" || strings.HasPrefix(path, "net/http/") {
				t.Errorf("%s imports %s: the store imports of Zonewiki only the leaves storeImports names, its tests also those "+
					"storeTestImports names (layers_guard_test.go), and nothing of net/http. "+
					"What a commit or a change of the settings does above it, it hears through its hooks.", name, path)
			}
		}
	}
	for path := range storeImports {
		if !strings.HasPrefix(path, "zonewiki/internal/") {
			t.Errorf("storeImports names %s, which is no package of go/internal/", path)
		}
	}
	for path := range storeTestImports {
		if !strings.HasPrefix(path, "zonewiki/internal/") || !belowTheWikiForTests(path) || path == "zonewiki/internal/store" ||
			importsReach(t, path, "zonewiki/internal/store") {
			t.Errorf("storeTestImports names %s, which the wiki doesn't import itself, or which imports the store: "+
				"the store's tests import only what is below the wiki and below the store", path)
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

// layerImports: what the files of the folder dir (from go/) import, its
// tests aside. No file there fails the test: a check of what a package
// imports would pass reading nothing.
func layerImports(t *testing.T, dir string) map[string]bool {
	t.Helper()
	names, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	fset, out := token.NewFileSet(), map[string]bool{}
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			out[path] = true
		}
	}
	if len(out) == 0 {
		t.Fatalf("no imports in %s: the guard would pass whatever it imports", dir)
	}
	return out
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
	"zonewiki/internal/refusal":      "a refusal and its kind, which a write refused gets (ErrReadOnly, WriteRefused)",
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
	"zonewiki/internal/modetest": "whether a folder's mode holds against the test's process (FolderModeHolds), for the tests of what Zonewiki can't read",
}

// TestAccessImportsOnlyThoseBelow: the files of package access, its tests
// too, import of Zonewiki only what accessImports names (and access itself;
// its tests also what accessTestImports names), and nothing of net/http:
// the wiki, the tools and the web are above it.
func TestAccessImportsOnlyThoseBelow(t *testing.T) {
	names, _ := filepath.Glob("internal/access/*.go")
	if len(names) == 0 {
		t.Fatal("no files in internal/access: the guard would pass whatever access imports")
	}
	fset := token.NewFileSet()
	for _, name := range names {
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			allowed := accessImports[path] != "" || path == "zonewiki/internal/access" ||
				strings.HasSuffix(name, "_test.go") && accessTestImports[path] != "" ||
				sqliteTaggedTestMayImport(t, "internal/access", name, path) // access's tests on SQLite (store.OpenerInUse())
			if (path == "zonewiki" || path == "zonefiles" || strings.HasPrefix(path, "zonewiki/")) && !allowed ||
				path == "net/http" || strings.HasPrefix(path, "net/http/") {
				t.Errorf("%s imports %s: the access layer imports of Zonewiki only the store and the leaves accessImports names, "+
					"its tests also those accessTestImports names (layers_guard_test.go), and nothing of net/http. "+
					"What a write does above it, the wiki does after asking it.", name, path)
			}
		}
	}
	for path := range accessImports {
		if !strings.HasPrefix(path, "zonewiki/internal/") || wikiImports[path] == "" {
			t.Errorf("accessImports names %s, which the wiki doesn't import itself: access imports only what is below the wiki", path)
		}
	}
	for path := range accessTestImports {
		if !strings.HasPrefix(path, "zonewiki/internal/") || !belowTheWikiForTests(path) || path == "zonewiki/internal/access" ||
			importsReach(t, path, "zonewiki/internal/access") {
			t.Errorf("accessTestImports names %s, which the wiki doesn't import itself, or which imports access: "+
				"access's tests import only what is below the wiki and below access", path)
		}
	}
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
	"zonewiki/internal/settingsfile": "a settings file written or parsed as a test's wiki has it (configContent, zoneSettings), as content's tests do",
}

// TestSharedImportsOnlyThoseBelow: the files of package shared import of
// Zonewiki only what sharedImports names (and shared itself; its tests
// also what sharedTestImports names), and nothing of net/http: content,
// pages and tasks are above it, the wiki, the tools and the web above
// them.
func TestSharedImportsOnlyThoseBelow(t *testing.T) {
	names, _ := filepath.Glob("internal/shared/*.go")
	if len(names) == 0 {
		t.Fatal("no files in internal/shared: the guard would pass whatever shared imports")
	}
	fset := token.NewFileSet()
	for _, name := range names {
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			allowed := sharedImports[path] != "" || path == "zonewiki/internal/shared" ||
				strings.HasSuffix(name, "_test.go") && sharedTestImports[path] != "" ||
				sqliteTaggedTestMayImport(t, "internal/shared", name, path) // shared's tests on SQLite (store.OpenerInUse())
			if (path == "zonewiki" || path == "zonefiles" || strings.HasPrefix(path, "zonewiki/")) && !allowed ||
				path == "net/http" || strings.HasPrefix(path, "net/http/") {
				t.Errorf("%s imports %s: shared imports of Zonewiki only the access layer, the store and the leaves "+
					"sharedImports names, its tests also those sharedTestImports names (layers_guard_test.go), "+
					"and nothing of net/http: content, pages and tasks rest on it.", name, path)
			}
		}
	}
	for path := range sharedImports {
		if wikiImports[path] == "" || contentImports[path] == "" && path != "zonefiles" ||
			path == "zonewiki/internal/shared" || path == "zonewiki/internal/content" ||
			path == "zonewiki/internal/pages" || path == "zonewiki/internal/tasks" {
			t.Errorf("sharedImports names %s, which the wiki or content doesn't import itself, or which is above shared: "+
				"shared imports only what is below content, and neither pages nor tasks", path)
		}
	}
	for path := range sharedTestImports {
		if !strings.HasPrefix(path, "zonewiki/internal/") || !belowTheWikiForTests(path) || path == "zonewiki/internal/shared" ||
			importsReach(t, path, "zonewiki/internal/shared") {
			t.Errorf("sharedTestImports names %s, which the wiki doesn't import itself, or which imports shared: "+
				"shared's tests import only what is below the wiki and below shared", path)
		}
	}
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
	"zonewiki/internal/settingsfile":      "a settings file written or parsed as a test's wiki has it (configContent, zoneSettings), as content's tests do",
	"zonewiki/internal/shared/sharedtest": "the page writes' lock held for a test that calls a layer's write as a door would (HoldPages)",
}

// TestTasksImportsOnlyThoseBelow: the files of package tasks import of
// Zonewiki only what tasksImports names (and tasks itself; its tests also
// what tasksTestImports names), and nothing of net/http: content is above
// the tasks, the pages beside them, the wiki, the tools and the web above
// both. Each of tasksImports is one content imports too, and none reaches
// tasks (embeds, the registry the pages reach the tasks' kinds through,
// stays a leaf).
func TestTasksImportsOnlyThoseBelow(t *testing.T) {
	names, _ := filepath.Glob("internal/tasks/*.go")
	if len(names) == 0 {
		t.Fatal("no files in internal/tasks: the guard would pass whatever tasks imports")
	}
	fset := token.NewFileSet()
	for _, name := range names {
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			allowed := tasksImports[path] != "" || path == "zonewiki/internal/tasks" ||
				strings.HasSuffix(name, "_test.go") && tasksTestImports[path] != "" ||
				sqliteTaggedTestMayImport(t, "internal/tasks", name, path) // the tasks' tests on SQLite (store.OpenerInUse())
			if (path == "zonewiki" || path == "zonefiles" || strings.HasPrefix(path, "zonewiki/")) && !allowed ||
				path == "net/http" || strings.HasPrefix(path, "net/http/") {
				t.Errorf("%s imports %s: tasks imports of Zonewiki only shared, the access layer, the store and the leaves "+
					"tasksImports names, its tests also those tasksTestImports names (layers_guard_test.go), "+
					"and nothing of net/http: content is above the tasks, the pages beside them.", name, path)
			}
		}
	}
	for path := range tasksImports {
		if contentImports[path] == "" || path == "zonewiki/internal/tasks" || path == "zonewiki/internal/content" ||
			path == "zonewiki/internal/pages" || importsReach(t, path, "zonewiki/internal/tasks") {
			t.Errorf("tasksImports names %s, which content doesn't import itself, or which is above the tasks or beside them: "+
				"tasks imports only what is below content, and not pages", path)
		}
	}
	for path := range tasksTestImports {
		if !strings.HasPrefix(path, "zonewiki/internal/") || !belowTheWikiForTests(path) || path == "zonewiki/internal/tasks" ||
			importsReach(t, path, "zonewiki/internal/tasks") {
			t.Errorf("tasksTestImports names %s, which the wiki doesn't import itself, or which imports tasks: "+
				"the tasks' tests import only what is below the wiki and below tasks", path)
		}
	}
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
	"zonewiki/internal/textmerge":   "the three-way merge of a save and the page changed meanwhile, where git isn't there (MergeText)",
}

// pagesTestImports: what the pages' tests (their _test.go files) may
// import besides pagesImports, each with why: only packages below the wiki
// that don't import pages.
var pagesTestImports = map[string]string{
	"zonewiki/internal/shared/sharedtest": "the page writes' lock held for a test that calls a layer's write as a door would (HoldPages)",
	"zonewiki/internal/settingsfile":      "a settings file written or parsed as a test's wiki has it (configContent, zoneSettings), as content's tests do",
	"zonewiki/internal/taskmodel":         "a user's task-file folder a move's landing finds in its way (movelanding_test.go), named as the task store names it",
}

// TestPagesImportsOnlyThoseBelow: the files of package pages import of
// Zonewiki only what pagesImports names (and pages itself; its tests also
// what pagesTestImports names), and nothing of net/http: content is above
// the pages, the tasks beside them, the wiki, the tools and the web above
// both. Each of pagesImports is one content imports too, and none reaches
// pages; none is the tasks or the task syntax.
func TestPagesImportsOnlyThoseBelow(t *testing.T) {
	names, _ := filepath.Glob("internal/pages/*.go")
	if len(names) == 0 {
		t.Fatal("no files in internal/pages: the guard would pass whatever pages imports")
	}
	fset := token.NewFileSet()
	for _, name := range names {
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			allowed := pagesImports[path] != "" || path == "zonewiki/internal/pages" ||
				strings.HasSuffix(name, "_test.go") && pagesTestImports[path] != "" ||
				sqliteTaggedTestMayImport(t, "internal/pages", name, path) // the pages' tests on SQLite (store.OpenerInUse())
			if (path == "zonewiki" || path == "zonefiles" || strings.HasPrefix(path, "zonewiki/")) && !allowed ||
				path == "net/http" || strings.HasPrefix(path, "net/http/") {
				t.Errorf("%s imports %s: pages imports of Zonewiki only shared, the access layer, the store and the leaves "+
					"pagesImports names, its tests also those pagesTestImports names (layers_guard_test.go), "+
					"and nothing of net/http: content is above the pages, the tasks beside them.", name, path)
			}
		}
	}
	for path := range pagesImports {
		if contentImports[path] == "" || path == "zonewiki/internal/pages" || path == "zonewiki/internal/content" ||
			path == "zonewiki/internal/tasks" || path == "zonewiki/internal/tasksyntax" || importsReach(t, path, "zonewiki/internal/pages") {
			t.Errorf("pagesImports names %s, which content doesn't import itself, or which is above the pages or beside them: "+
				"pages imports only what is below content, and neither the tasks nor the task syntax", path)
		}
	}
	for path := range pagesTestImports {
		if !strings.HasPrefix(path, "zonewiki/internal/") || !belowTheWikiForTests(path) || path == "zonewiki/internal/pages" ||
			importsReach(t, path, "zonewiki/internal/pages") {
			t.Errorf("pagesTestImports names %s, which the wiki doesn't import itself, or which imports pages: "+
				"the pages' tests import only what is below the wiki and below pages", path)
		}
	}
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
	"zonewiki/internal/textmerge":   "the three-way merge of a save and the page changed meanwhile, where git isn't there (MergeText)",
}

// contentTestImports: what of Zonewiki content's tests (its _test.go
// files) may import besides contentImports, each with why: only packages
// below the wiki that don't import content.
var contentTestImports = map[string]string{
	"zonewiki/internal/shared/sharedtest": "the page writes' lock held for a test that calls a layer's write as a door would (HoldPages)",
	"zonewiki/internal/settingsfile":      "a settings file written or parsed as a test's wiki has it (configContent, zoneSettings)",
	"zonewiki/internal/modetest":          "whether a folder's mode holds against the test's process (FolderModeHolds), for the tests of what Zonewiki can't read",
}

// TestContentImportsOnlyThoseBelow: the files of package content import of
// Zonewiki only what contentImports names (and content itself; its tests
// also what contentTestImports names), and nothing of net/http: the wiki,
// the tools and the web are above it.
func TestContentImportsOnlyThoseBelow(t *testing.T) {
	names, _ := filepath.Glob("internal/content/*.go")
	if len(names) == 0 {
		t.Fatal("no files in internal/content: the guard would pass whatever content imports")
	}
	fset := token.NewFileSet()
	for _, name := range names {
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			allowed := contentImports[path] != "" || path == "zonewiki/internal/content" ||
				strings.HasSuffix(name, "_test.go") && contentTestImports[path] != "" ||
				sqliteTaggedTestMayImport(t, "internal/content", name, path) // content's tests on SQLite (store.OpenerInUse())
			if (path == "zonewiki" || path == "zonefiles" || strings.HasPrefix(path, "zonewiki/")) && !allowed ||
				path == "net/http" || strings.HasPrefix(path, "net/http/") {
				t.Errorf("%s imports %s: content imports of Zonewiki only the access layer, the store and the leaves "+
					"contentImports names, its tests also those contentTestImports names (layers_guard_test.go), "+
					"and nothing of net/http.", name, path)
			}
		}
	}
	for path := range contentImports {
		if wikiImports[path] == "" || path == "zonewiki/internal/content" {
			t.Errorf("contentImports names %s, which the wiki doesn't import itself: content imports only what is below the wiki", path)
		}
	}
	for path := range contentTestImports {
		if !strings.HasPrefix(path, "zonewiki/internal/") || !belowTheWikiForTests(path) || path == "zonewiki/internal/content" ||
			importsReach(t, path, "zonewiki/internal/content") {
			t.Errorf("contentTestImports names %s, which the wiki doesn't import itself, or which imports content: "+
				"content's tests import only what is below the wiki and below content", path)
		}
	}
}

// searchImports: the packages of Zonewiki search (go/internal/search: the
// indexes, the ranking, semantic search, which Wiki holds as its field Search)
// imports, each with why: content, the access layer, the store and leaves,
// what the wiki imports itself. Not the wiki (Go refuses that anyway: the
// wiki imports search), nor the tools or the web.
var searchImports = map[string]string{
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
	"zonewiki/internal/commitwords": "the words of a task's commit, as a test makes its tasks (searchNewTask)",
	"zonewiki/internal/people":      "a test's settings with users (searchindex_test.go, testSearch)",
}

// TestSearchImportsOnlyThoseBelow: the files of package search import of
// Zonewiki only what searchImports names (and search itself; its tests
// also what searchTestImports names), and nothing of net/http: the wiki,
// the tools and the web are above it.
func TestSearchImportsOnlyThoseBelow(t *testing.T) {
	names, _ := filepath.Glob("internal/search/*.go")
	if len(names) == 0 {
		t.Fatal("no files in internal/search: the guard would pass whatever search imports")
	}
	fset := token.NewFileSet()
	for _, name := range names {
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			allowed := searchImports[path] != "" || path == "zonewiki/internal/search" ||
				strings.HasSuffix(name, "_test.go") && searchTestImports[path] != "" ||
				sqliteTaggedTestMayImport(t, "internal/search", name, path) // its tests on the SQLite store, under its tag
			if (path == "zonewiki" || path == "zonefiles" || strings.HasPrefix(path, "zonewiki/")) && !allowed ||
				path == "net/http" || strings.HasPrefix(path, "net/http/") {
				t.Errorf("%s imports %s: search imports of Zonewiki only content, the access layer, the store and the leaves "+
					"searchImports names, its tests also those searchTestImports names (layers_guard_test.go), "+
					"and nothing of net/http.", name, path)
			}
		}
	}
	for path := range searchImports {
		if wikiImports[path] == "" || path == "zonewiki/internal/search" {
			t.Errorf("searchImports names %s, which the wiki doesn't import itself: search imports only what is below the wiki", path)
		}
	}
	for path := range searchTestImports {
		if !strings.HasPrefix(path, "zonewiki/internal/") || wikiImports[path] == "" || path == "zonewiki/internal/search" ||
			importsReach(t, path, "zonewiki/internal/search") {
			t.Errorf("searchTestImports names %s, which the wiki doesn't import itself, or which imports search: "+
				"search's tests import only what is below the wiki and below search", path)
		}
	}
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
	"zonewiki/internal/jsonobj":      "a task request's fields, as a test gives a task (digest_test.go)",
	"zonewiki/internal/settingsfile": "a test's settings file written (newshelpers_test.go)",
	"zonewiki/internal/storage":      "a page's text landed through the store, whichever keeps the wiki (newsCommitText)",
}

// TestNewsImportsOnlyThoseBelow: the files of package news import of
// Zonewiki only what newsImports names (and news itself; its tests also
// what newsTestImports names), and nothing of net/http: the wiki, the
// tools and the web are above it.
func TestNewsImportsOnlyThoseBelow(t *testing.T) {
	names, _ := filepath.Glob("internal/news/*.go")
	if len(names) == 0 {
		t.Fatal("no files in internal/news: the guard would pass whatever news imports")
	}
	fset := token.NewFileSet()
	for _, name := range names {
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			allowed := newsImports[path] != "" || path == "zonewiki/internal/news" ||
				strings.HasSuffix(name, "_test.go") && newsTestImports[path] != "" ||
				sqliteTaggedTestMayImport(t, "internal/news", name, path) // its tests on the SQLite store, under its tag
			if (path == "zonewiki" || path == "zonefiles" || strings.HasPrefix(path, "zonewiki/")) && !allowed ||
				path == "net/http" || strings.HasPrefix(path, "net/http/") {
				t.Errorf("%s imports %s: news imports of Zonewiki only content, the access layer, the store and the leaves "+
					"newsImports names, its tests also those newsTestImports names (layers_guard_test.go), "+
					"and nothing of net/http.", name, path)
			}
		}
	}
	for path := range newsImports {
		if wikiImports[path] == "" || path == "zonewiki/internal/news" || path == "zonewiki/internal/search" {
			t.Errorf("newsImports names %s, which the wiki doesn't import itself, or search: news imports only what is below the wiki, beside search", path)
		}
	}
	for path := range newsTestImports {
		if !strings.HasPrefix(path, "zonewiki/internal/") || wikiImports[path] == "" || path == "zonewiki/internal/news" ||
			importsReach(t, path, "zonewiki/internal/news") {
			t.Errorf("newsTestImports names %s, which the wiki doesn't import itself, or which imports news: "+
				"news's tests import only what is below the wiki and below news", path)
		}
	}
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
	"zonewiki/internal/tasks":        "content's tasks, which Content embeds: the refusal of a list changed meanwhile (MsgListsChanged)",
	"zonewiki/internal/history":      "what Zonewiki makes of git's answers: whether a folder or a name has a history",
	"zonewiki/internal/news":         "news: whether an owner gets an ask's mail (Mails), the mail's footer",
	"zonewiki/internal/oplog":        "Zonewiki's log, where what a naming or a sweep couldn't do is told",
	"zonewiki/internal/pagefiles":    "the pages as files: a space's folder and its pages, moved or deleted",
	"zonewiki/internal/people":       "who the people are: the settings, users, groups, the spaces' files and member lists, which spaces write",
	"zonewiki/internal/place":        "what a place is and where it is kept: a space's folder, a private space's",
	"zonewiki/internal/refusal":      "an operation's refusal, its kind and its text of the catalog",
	"zonewiki/internal/said":         "the types of the catalog's texts (messages_spaces.go)",
	"zonewiki/internal/storage":      "the store's listing of a folder's pages (Under), whose skipped entry a move that needs the whole folder refuses (folderMoves)",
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
	"zonewiki/internal/shared/sharedtest": "the page writes' lock held for a test that calls a layer's write as a door would (HoldPages)",
	"zonewiki/internal/jsonobj":           "a task request's fields, as a test gives a task (makeprivatelists_test.go, privateshare_test.go)",
	"zonewiki/internal/modetest":          "whether a folder's mode holds against the test's process (FolderModeHolds), for the tests of what Zonewiki can't read",
}

// TestSpacesImportsOnlyThoseBelow: the files of package spaces import of
// Zonewiki only what spacesImports names (and spaces itself; its tests
// also what spacesTestImports names), and nothing of net/http: the wiki,
// the tools and the web are above it.
func TestSpacesImportsOnlyThoseBelow(t *testing.T) {
	names, _ := filepath.Glob("internal/spaces/*.go")
	if len(names) == 0 {
		t.Fatal("no files in internal/spaces: the guard would pass whatever spaces imports")
	}
	fset := token.NewFileSet()
	for _, name := range names {
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			allowed := spacesImports[path] != "" || path == "zonewiki/internal/spaces" ||
				strings.HasSuffix(name, "_test.go") && spacesTestImports[path] != "" ||
				sqliteTaggedTestMayImport(t, "internal/spaces", name, path) // spaces' tests on SQLite (store.OpenerInUse())
			if (path == "zonewiki" || path == "zonefiles" || strings.HasPrefix(path, "zonewiki/")) && !allowed ||
				path == "net/http" || strings.HasPrefix(path, "net/http/") {
				t.Errorf("%s imports %s: spaces imports of Zonewiki only news, content, the access layer, the store and "+
					"the leaves spacesImports names, its tests also those spacesTestImports names (layers_guard_test.go), "+
					"and nothing of net/http.", name, path)
			}
		}
	}
	for path := range spacesImports {
		if wikiImports[path] == "" || path == "zonewiki/internal/spaces" || path == "zonewiki/internal/search" {
			t.Errorf("spacesImports names %s, which the wiki doesn't import itself, or search: spaces imports only what is below the wiki, and not search", path)
		}
	}
	for path := range spacesTestImports {
		if !strings.HasPrefix(path, "zonewiki/internal/") || !belowTheWikiForTests(path) || path == "zonewiki/internal/spaces" ||
			path == "zonewiki/internal/search" || importsReach(t, path, "zonewiki/internal/spaces") {
			t.Errorf("spacesTestImports names %s, which the wiki doesn't import itself, which is search, or which imports spaces: "+
				"spaces' tests import only what is below the wiki and below spaces", path)
		}
	}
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
	"zonewiki/internal/textmerge":    "the three-way merge content makes of a save and the page changed meanwhile without git (contentImports)",
	"zonewiki/internal/wikiarchive":  "a whole wiki as one file, for export and import",
}

// wikiTestImports: what of Zonewiki the wiki's external tests (package
// wiki_test, in its folder) and wikitest (go/internal/wiki/wikitest, the
// tests' wiki and helpers) may import besides wikiImports, each with why.
// Nothing of package main's side either: a test's wiki is made below the
// layers that use it.
var wikiTestImports = map[string]string{
	"zonewiki/internal/wiki":          "the wiki itself, which they test (external tests) or make for a test (wikitest)",
	"zonewiki/internal/wiki/wikitest": "a test's wiki and the helpers the tests of both packages share (external tests only)",
	"zonewiki/internal/modetest":      "whether a folder's mode holds against the test's process (FolderModeHolds), for the tests of what Zonewiki can't read",
}

// TestWikiImportsOnlyThoseBelow: the wiki's files, its tests too, import of
// Zonewiki only what wikiImports names, and nothing of net/http: it is below
// the web layer, which reads requests and writes answers for it. Its
// external tests and wikitest may import the wiki and wikitest as well
// (wikiTestImports), wikitest not itself.
func TestWikiImportsOnlyThoseBelow(t *testing.T) {
	names, _ := filepath.Glob("internal/wiki/*.go")
	helpers, _ := filepath.Glob("internal/wiki/wikitest/*.go")
	if len(names) == 0 || len(helpers) == 0 {
		t.Fatal("no files in internal/wiki or internal/wiki/wikitest: the guard would pass whatever they import")
	}
	fset := token.NewFileSet()
	for _, name := range append(names, helpers...) {
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		// An internal test (package wiki) may import them too: the wiki and
		// wikitest it can't (a cycle), which leaves modetest.
		ofTests := f.Name.Name == "wiki_test" || f.Name.Name == "wikitest" || strings.HasSuffix(name, "_test.go")
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			allowed := wikiImports[path] != "" ||
				ofTests && wikiTestImports[path] != "" && !(f.Name.Name == "wikitest" && path == "zonewiki/internal/wiki/wikitest")
			if (path == "zonewiki" || path == "zonefiles" || strings.HasPrefix(path, "zonewiki/")) && !allowed {
				t.Errorf("%s imports %s: the wiki imports of Zonewiki only the packages below it that wikiImports names, "+
					"its external tests and wikitest also the wiki and wikitest (wikiTestImports, layers_guard_test.go). "+
					"What a tool or a handler does with an operation's answer stays in the tools or the web; "+
					"a pure helper the wiki needs lives in it or in a leaf package.", name, path)
			}
			if path == "net/http" || strings.HasPrefix(path, "net/http/") {
				t.Errorf("%s imports %s: below the web layer nothing names net/http, the wiki neither. "+
					"An operation is handed what it needs of a request (who asks, the form's values) and says what it did or why it refused; "+
					"the handler, in the web (go/internal/web), reads the request and writes the answer.", name, path)
			}
		}
	}
	for path := range wikiImports {
		if path != "zonefiles" && !strings.HasPrefix(path, "zonewiki/internal/") {
			t.Errorf("wikiImports names %s, which is no package of go/internal/", path)
		}
	}
}

// mcpImports: the packages of Zonewiki the assistants' tools
// (go/internal/mcp) import, each with why: the wiki, whose operations the
// tools are made of, and leaf packages, which import nothing of Zonewiki or
// only other leaves, and the renderer and the semantic index. Not package
// main (Go refuses that anyway), nor the web, which imports them: the
// tools answer a JSON-RPC message, and the web brings it to them over HTTP.
var mcpImports = map[string]string{
	"zonewiki/internal/access":      "the access layer's types, constants and pure functions, which the wiki forwarded as wiki.X before it held its Access as a field: only those on accessForDoors, the rest on accessExports (TestOnlyTheWikiAsksTheAccessLayer, TestEveryAccessNameIsOnAList)",
	"zonewiki/internal/store":       "the store's types, constants and pure functions (Config, Throttle, Environ, LockFolder …), which the wiki forwarded as wiki.X before it held its Store as a field: only those on storeForDoors (TestOnlyTheWikiMakesTheStore, TestEveryStoreNameIsOnAList)",
	"zonewiki/internal/asker":       "who asks: the asker a tool is called for, which every question of the wiki takes",
	"zonewiki/internal/commitwords": "the words of a commit's subject, which a tool's write says (a task's, a replace)",
	"zonewiki/internal/history":     "a commit's trailers and mark, an undo's sentence, version labels and counted words, which a tool's write and answer say",
	"zonewiki/internal/jsonobj":     "JSON read a member at a time: a tool's arguments, a JSON-RPC message",
	"zonewiki/internal/mdtext":      "markdown source text: slugs, titles, headings, tags, wikilinks, code, lines",
	"zonewiki/internal/news":        "news' types, errors and the watched changes' address, which the wiki forwarded as wiki.X before it held its News as a field: only those on newsForDoors (TestOnlyTheWikiMakesNews)",
	"zonewiki/internal/oplog":       "Zonewiki's log, where a tool's failure the asker isn't told is written",
	"zonewiki/internal/pagefiles":   "a page's file read and its path kept inside the wiki, page names, link targets, upload names, which a tool's arguments spell",
	"zonewiki/internal/pages":       "a write's partial outcome and a page's refusals, which the wiki forwarded as wiki.X before it held its Pages as a field: only those on pagesForDoors (TestOnlyTheWikiMakesPages)",
	"zonewiki/internal/shared":      "the request (Req), a move's question and its yes, an upload's ticket, the docs and the public files, which the wiki forwarded as wiki.X before it held its Shared as a field: only those on sharedForDoors (TestOnlyTheWikiMakesShared)",
	"zonewiki/internal/place":       "a place's folders and the reserved names, which a tool's arguments and answers spell",
	"zonewiki/internal/refusal":     "an operation's refusal, which a tool tells apart from a failure and answers with its text",
	"zonewiki/internal/render":      "a page's headings and their anchors as the parser finds them, for a tool that reads a section",
	"zonewiki/internal/search":      "search's limits and a hit's doc, status and order, which the wiki forwarded as wiki.X before it held its Search as a field: only those on searchForDoors (TestOnlyTheWikiMakesSearch)",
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
	"zonewiki/internal/people":        "a user's role, which a test gives the users of its wiki",
	"zonewiki/internal/spaces":        "a space's members as its file spells them (ParseSpaceEntries), which a test gives a space it makes; only spacesForDoors' names (TestOnlyTheWikiMakesSpaces)",
	"zonewiki/internal/wiki/wikitest": "a test's wiki and the helpers the tests of every package share",
	"zonewiki/internal/tasks":         "a task's repetition, which a test gives a task it writes, as the wiki forwarded it as wiki.X before it held its Tasks as a field: only those on tasksForDoors (TestOnlyTheWikiMakesTasks)",
}

// TestMCPImportsOnlyThoseBelow: the tools' files, their tests too, import
// of Zonewiki only what mcpImports names, their tests also what
// mcpTestImports names, and nothing of net/http: the tools answer a
// message, and the web reads it from a request and writes the answer.
func TestMCPImportsOnlyThoseBelow(t *testing.T) {
	names, _ := filepath.Glob("internal/mcp/*.go")
	if len(names) == 0 {
		t.Fatal("no files in internal/mcp: the guard would pass whatever the tools import")
	}
	fset := token.NewFileSet()
	for _, name := range names {
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		ofTests := strings.HasSuffix(name, "_test.go")
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			allowed := mcpImports[path] != "" || ofTests && mcpTestImports[path] != "" ||
				sqliteTaggedTestMayImport(t, "internal/mcp", name, path) // the tools' tests on the SQLite store, under its tag
			if (path == "zonewiki" || path == "zonefiles" || strings.HasPrefix(path, "zonewiki/")) && !allowed {
				t.Errorf("%s imports %s: the tools import of Zonewiki only the packages below them that mcpImports names, "+
					"their tests also those of mcpTestImports (layers_guard_test.go). "+
					"What the web does with a tool's answer stays in the web; a pure helper the tools need lives in them, "+
					"in the wiki or in a leaf package.", name, path)
			}
			if path == "net/http" || strings.HasPrefix(path, "net/http/") {
				t.Errorf("%s imports %s: below the web layer nothing names net/http, the tools neither. "+
					"A tool is handed who asks and its arguments and answers with text; "+
					"the HTTP door, /mcp, in the web (go/internal/web/mcpweb.go), reads the request and writes the answer.", name, path)
			}
		}
	}
	for path := range mcpImports {
		if !strings.HasPrefix(path, "zonewiki/internal/") {
			t.Errorf("mcpImports names %s, which is no package of go/internal/", path)
		}
	}
}

// webImports: the packages of Zonewiki the web (go/internal/web) imports,
// each with why: the tools and the wiki, whose answers it serves, leaf
// packages, which import nothing of Zonewiki or only other leaves, and the
// renderer. Not package main (Go refuses that anyway): main makes the web's
// server and serves it.
var webImports = map[string]string{
	"zonewiki/internal/access":       "the access layer's types, constants and pure functions, which the wiki forwarded as wiki.X before it held its Access as a field: only those on accessForDoors, the rest on accessExports (TestOnlyTheWikiAsksTheAccessLayer, TestEveryAccessNameIsOnAList)",
	"zonewiki/internal/store":        "the store's types, constants and pure functions (Config, Throttle, Environ, LockFolder …), which the wiki forwarded as wiki.X before it held its Store as a field: only those on storeForDoors (TestOnlyTheWikiMakesTheStore, TestEveryStoreNameIsOnAList)",
	"zonewiki/internal/asker":        "who asks: the asker a request's session or token makes, which every question of the wiki takes",
	"zonewiki/internal/commitwords":  "the words of a task's commit subjects, which a handler's write says",
	"zonewiki/internal/embeds":       "the kinds of embed in page text and their registry (Kinds), which the web keeps a view of each of (embedviews.go)",
	"zonewiki/internal/shared":       "shared's PublicDir and DocsDir, the folders the start and help's command set, and the request (Req), a move's question and its yes, an upload's ticket, the docs and the public files, which the wiki forwarded as wiki.X before it held its Shared as a field: only those on sharedForDoors (TestOnlyTheWikiMakesShared)",
	"zonewiki/internal/history":      "a commit's message, trailers and mark, a client's name, version labels, which a handler's write and history page say",
	"zonewiki/internal/jsonobj":      "JSON read a member at a time: a request's body, the task API's requests",
	"zonewiki/internal/mcp":          "the assistants' tools, whose HTTP door, /mcp, the web is (mcpweb.go)",
	"zonewiki/internal/mdimport":     "a folder of markdown notes as Import pages plans it, for the form that shows the plan",
	"zonewiki/internal/mdtext":       "markdown source text: slugs, titles, headings, wikilinks, tags, code",
	"zonewiki/internal/news":         "news' types, errors and the watched changes' address, which the wiki forwarded as wiki.X before it held its News as a field: only those on newsForDoors (TestOnlyTheWikiMakesNews)",
	"zonewiki/internal/oplog":        "Zonewiki's log, the operator's: what a request's failure was, which the browser isn't told",
	"zonewiki/internal/pagefiles":    "a page's file read, page names, link targets, upload names and media types, a write's error, which a handler reads and answers",
	"zonewiki/internal/pages":        "an edit's save and merge, a note's date, a write's partial outcome, which the wiki forwarded as wiki.X before it held its Pages as a field: only those on pagesForDoors (TestOnlyTheWikiMakesPages)",
	"zonewiki/internal/people":       "the settings' rules, roles, name rules and hashes, which a handler's forms, sign-in and admin pages use",
	"zonewiki/internal/place":        "a place's folders, kinds and the reserved names, which a handler's paths and forms spell",
	"zonewiki/internal/refusal":      "an operation's refusal, which a handler answers with the status its kind says (refusalStatus)",
	"zonewiki/internal/render":       "a page's text as HTML (render.Env, which the server sets), its headings, sections and checkboxes",
	"zonewiki/internal/search":       "search's limits and a hit's doc and status, which the wiki forwarded as wiki.X before it held its Search as a field: only those on searchForDoors (TestOnlyTheWikiMakesSearch)",
	"zonewiki/internal/settingsfile": "the settings file as the admin page and the setup edit it, a line at a time",
	"zonewiki/internal/spaces":       "spaces' types, constants and pure functions of the settings, which the wiki forwarded as wiki.X before it held its Spaces as a field: only those on spacesForDoors (TestOnlyTheWikiMakesSpaces)",
	"zonewiki/internal/taskfiles":    "the task store's errors, which an answer tells apart (ErrCorrupt)",
	"zonewiki/internal/storage":      "a landing's errors, which a task write's answer tells apart (ErrTakeBack, ErrNotCommitted)",
	"zonewiki/internal/taskmodel":    "a task's owner, tags and assignee as the task store keeps them",
	"zonewiki/internal/tasksyntax":   "the task syntax: an embed's parameters and settings, list names, scopes and addresses, the links of the Tasks page",
	"zonewiki/internal/tasklogic":    "the task logic: a write's fields read and checked, a position in an order, a task's counts and news",
	"zonewiki/internal/textsearch":   "a search query's words, and a hit's excerpt with the words it matched",
	"zonewiki/internal/wiki":         "the wiki, whose operations the handlers call",
	"zonewiki/internal/tasks":        "a task as the API answers it, the assignee before, the error of a comment not one's own, which the wiki forwarded as wiki.X before it held its Tasks as a field: only those on tasksForDoors (TestOnlyTheWikiMakesTasks)",
}

// webTestImports: what of Zonewiki the web's tests may import besides
// webImports, each with why.
var webTestImports = map[string]string{
	"zonewiki/internal/shared/sharedtest": "the page writes' lock held for a test that waits on a door while a write holds it (HoldPages)",
	"zonefiles":                           "Zonewiki's own files built into the binary, which the web serves as the browser's files and the docs",
	"zonewiki/internal/web":               "the web itself, which the external tests (package web_test) test",
	"zonewiki/internal/wiki/wikitest":     "a test's wiki and the helpers the tests of every package share",
}

// TestWebImportsOnlyThoseBelow: the web's files, its tests too, import of
// Zonewiki only what webImports names, its tests also what webTestImports
// names (the internal ones not the web itself).
func TestWebImportsOnlyThoseBelow(t *testing.T) {
	names, _ := filepath.Glob("internal/web/*.go")
	if len(names) == 0 {
		t.Fatal("no files in internal/web: the guard would pass whatever the web imports")
	}
	fset := token.NewFileSet()
	for _, name := range names {
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		ofTests := strings.HasSuffix(name, "_test.go")
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			allowed := webImports[path] != "" || ofTests && webTestImports[path] != "" && !(f.Name.Name == "web" && path == "zonewiki/internal/web") ||
				sqliteTaggedTestMayImport(t, "internal/web", name, path) // the web's tests on SQLite (store.OpenerInUse())
			if (path == "zonewiki" || path == "zonefiles" || strings.HasPrefix(path, "zonewiki/")) && !allowed {
				t.Errorf("%s imports %s: the web imports of Zonewiki only the packages below it that webImports names, "+
					"its tests also those of webTestImports (layers_guard_test.go). "+
					"What the start or a command does stays in package main; a pure helper the web needs lives in it, "+
					"in the wiki or in a leaf package.", name, path)
			}
		}
	}
	for path := range webImports {
		if !strings.HasPrefix(path, "zonewiki/internal/") {
			t.Errorf("webImports names %s, which is no package of go/internal/", path)
		}
	}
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
	"zonewiki/internal/shared":       "shared's PublicDir and DocsDir, the folders the flags set, and the watch file (Watched, SeenAt, PageMention) a transfer carries over, which the wiki forwarded as wiki.X before it held its Shared as a field: only those on sharedForDoors (TestOnlyTheWikiMakesShared)",
	"zonewiki/internal/gitrepo":      "git run on a wiki's folder, which a transfer reads and writes",
	"zonewiki/internal/history":      "a sha's pattern, counted words and git's settings of a wiki, which a transfer checks and sets",
	"zonewiki/internal/jsonobj":      "JSON read a member at a time: the eval's cases",
	"zonewiki/internal/mcp":          "the tools' pattern of a task id, which a transfer checks its state against",
	"zonewiki/internal/news":         "a note as a tell says it (TellNote), which the wiki forwarded as wiki.X before it held its News as a field: only those on newsForDoors (TestOnlyTheWikiMakesNews)",
	"zonewiki/internal/oplog":        "Zonewiki's log, where a command's failure is written",
	"zonewiki/internal/pagefiles":    "a page's file and its path inside the wiki, which a command reads and moves",
	"zonewiki/internal/people":       "the settings' rules, roles and names, which the start and the user commands use",
	"zonewiki/internal/place":        "a place's folders and the reserved names, which a command's arguments spell",
	"zonewiki/internal/refusal":      "an operation's refusal, which a command tells apart from a failure",
	"zonewiki/internal/search":       "a search's doc, which the eval ranks, as the wiki forwarded it as wiki.X before it held its Search as a field: only those on searchForDoors (TestOnlyTheWikiMakesSearch)",
	"zonewiki/internal/semantic":     "the semantic index, which the eval makes and asks",
	"zonewiki/internal/settingsfile": "the settings file a command edits a line at a time",
	"zonewiki/internal/spaces":       "spaces' types, constants and pure functions of the settings, which the wiki forwarded as wiki.X before it held its Spaces as a field: only those on spacesForDoors (TestOnlyTheWikiMakesSpaces)",
	"zonewiki/internal/sqlitestore":  "the SQLite store, linked into the build with the tag sqlitestore alone (sqlitestore.go; TestOnlyTheTaggedBuildHasTheDriver)",
	"zonewiki/internal/store":        "the store's types, constants and pure functions (Config, Throttle, Environ, LockFolder …), which the wiki forwarded as wiki.X before it held its Store as a field: only those on storeForDoors (TestOnlyTheWikiMakesTheStore, TestEveryStoreNameIsOnAList), and UseStore with its Opener (storeForMain), which main calls once at its start",
	"zonewiki/internal/storage":      "the storage interface: the caps and name rules of the SQLite store's opener (sqlitestore.go), which the wiki opens it with",
	"zonewiki/internal/tasksyntax":   "the task syntax: list names and scopes a command and the eval spell",
	"zonewiki/internal/web":          "the web, the server main makes and serves",
	"zonewiki/internal/wiki":         "the wiki, whose operations the start and the commands call",
	"zonewiki/internal/wikiarchive":  "a wiki's archive, which a transfer writes and reads",
	"zonewiki/internal/tasks":        "a task's look as a transfer keeps it (Look), which the wiki forwarded as wiki.X before it held its Tasks as a field: only those on tasksForDoors (TestOnlyTheWikiMakesTasks)",
}

// TestMainImportsOnlyThoseBelow: package main's files import of Zonewiki
// only what mainImports names. Its tests are left out: they are the
// guards, which read every package, and the tests of its commands.
func TestMainImportsOnlyThoseBelow(t *testing.T) {
	names, _ := filepath.Glob("*.go")
	fset, read := token.NewFileSet(), 0
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		read++
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			if (path == "zonewiki" || path == "zonefiles" || strings.HasPrefix(path, "zonewiki/")) && mainImports[path] == "" {
				t.Errorf("%s imports %s: package main imports of Zonewiki only the packages that mainImports names "+
					"(layers_guard_test.go), never the access layer, and of the store only storeForDoors' names "+
					"(storedoors_guard_test.go): or ask the wiki's operation.", name, path)
			}
		}
	}
	if read == 0 {
		t.Fatal("no files of package main: the guard would pass whatever main imports")
	}
	for path := range mainImports {
		if path != "zonefiles" && !strings.HasPrefix(path, "zonewiki/internal/") {
			t.Errorf("mainImports names %s, which is no package of go/internal/", path)
		}
	}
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
// TestSemanticImportsOnlyLeaves holds); and package main's files but its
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
