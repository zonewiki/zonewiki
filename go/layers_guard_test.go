package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/wiki"
)

// Package main's files are in layers, each file in one, and a declaration
// names only what its own layer and the layers below it declare, never one
// above: a tool doesn't build a page's view, a handler doesn't run a
// command. So what a layer holds can be read, tested and changed without
// the layers above it, as if each were a package that imports only those
// below. Under them all are four layers of once, packages now, which every
// layer may use and Go keeps from naming anything of package main (a
// program's package can't be imported):
//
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
//   - the wiki (go/internal/wiki): the operations: pages, tasks, lists,
//     notes, places and access, history, undo, refusals and their catalog,
//     settings, users, mail, the files Zonewiki keeps beside the pages, and
//     the wiki's own search: its indexes per place, who sees a document,
//     the ranking. What holds it below the layers is Go itself (it can't
//     import package main) and TestWikiImportsOnlyThoseBelow, which keeps
//     it from importing more of Zonewiki than wikiImports names (the leaf
//     packages, the renderer and the semantic index), and from net/http.
//   - the assistants' tools (go/internal/mcp): the MCP protocol, the tools
//     and their table. TestMCPImportsOnlyThoseBelow keeps it from importing
//     more of Zonewiki than mcpImports names (the wiki and leaf packages),
//     and from net/http: the tools' HTTP door, /mcp, is the web layer's.
//
// The layers of package main, from the bottom, over the tools:
//
//   - web: the routes and their handlers, the views and templates, login,
//     sessions, OAuth, the browser's files, the HTTP door of the
//     assistants (/mcp). It names everything but the main layer.
//   - main: the flags, the start-up, the command-line commands. It names
//     every layer.
//
// HTTP is the web layer's: below it nothing names net/http. An operation is
// handed what it needs of a request (who asks, the form's values), and
// says what it did or why it refused; the handler, in a web file, reads
// the request and writes the response.
//
// TestEveryFileHasALayer holds the table, layerFiles, to the files there
// are; TestNoLayerNamesOneAbove fails for any name that points up and any
// name of net/http below the web layer, with no exceptions, and says each
// where it is. A name is told with go/types (readTypedSource): an identifier
// in a declaration of a file F that denotes a function, method, type,
// variable, constant or field declared in a file G of the package, G's
// layer above F's, is one reference; a method or field counts in the file
// that declares it (Tools.wk in mcp.go, a field of server in server.go).
// One declaration naming one thing several times is one reference. Not
// seen: what is reached without being named (a method called through an
// interface, a value of a type above handed through).
//
// TestTheTypesAgreeWithTheLayers holds the types to the table: a method is
// declared in the layer of its type, as Go will want it in its type's
// package; what the web layer has of the wiki it has through its own type,
// server, so Go refuses a call from a command to a handler before any guard
// runs.

// layerFiles: the layers from the bottom, each with its files. Every file of
// the package but its tests is in one, also those of another system.
var layerFiles = []layerOfFiles{
	{"web", []string{
		"admin.go",
		"assistant.go",
		"changesweb.go",
		"email.go",
		"gettingstartedweb.go",
		"groupsweb.go",
		"help.go",
		"history.go",
		"importsweb.go",
		"linksweb.go",
		"login.go",
		"mcpfilesweb.go",
		"mcpweb.go",
		"oauth.go",
		"oauthlog.go",
		"pageopsweb.go",
		"pagesweb.go",
		"password.go",
		"privateweb.go",
		"render.go",
		"retrievalweb.go",
		"routes.go",
		"security.go",
		"server.go",
		"setup.go",
		"signout.go",
		"signupweb.go",
		"stalls.go",
		"static.go",
		"tasksapi.go",
		"tasksembed.go",
		"tellweb.go",
		"updates.go",
		"uploadsweb.go",
		"usageweb.go",
		"views.go",
		"watchweb.go",
	}},
	{"main", []string{
		"commands.go",
		"eval.go",
		"main.go",
		"transfer.go",
		"transferstate.go",
	}},
}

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

// wikiImports: the packages of Zonewiki the wiki (go/internal/wiki)
// imports, each with why: leaf packages, which import nothing of Zonewiki
// or only other leaves, the renderer and the semantic index, which import
// only leaves, and Zonewiki's own files. Not package main (Go refuses that
// anyway), nor a package of the tools or the web: the wiki is what they
// call, and it says what it did or why it refused.
var wikiImports = map[string]string{
	"zonefiles":                      "Zonewiki's own files built into the binary: the browser code and the docs Help and zone_help show (files.go)",
	"zonewiki/internal/asker":        "who asks, as every question of who may see or change something takes it",
	"zonewiki/internal/atomicfile":   "a file written so that no reader sees half of it: the registries, the settings' companions, the caches",
	"zonewiki/internal/gitrepo":      "git run in the wiki's repository, under a time limit (gitstore.go)",
	"zonewiki/internal/jsonobj":      "JSON read a member at a time: task requests and task files",
	"zonewiki/internal/mdimport":     "a folder of markdown notes turned into pages and files, for Import pages (imports.go)",
	"zonewiki/internal/mdtext":       "markdown source text: frontmatter, code, headings and anchors, wikilinks, checkboxes, slugs",
	"zonewiki/internal/render":       "a page's text as HTML, its headings, sections and checkboxes as the parser finds them",
	"zonewiki/internal/semantic":     "the semantic index, which the wiki hands its pages and tasks (semantic.go) and asks by meaning",
	"zonewiki/internal/settingsfile": "the settings file's format, read strictly and edited a line at a time",
	"zonewiki/internal/taskfiles":    "the task store: the task files, lists.json, their locks",
	"zonewiki/internal/taskmodel":    "a task, its owner and its series, as the store keeps them",
	"zonewiki/internal/textsearch":   "BM25 over a place's docs, its index files, the words of a query",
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
		ofTests := f.Name.Name == "wiki_test" || f.Name.Name == "wikitest"
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			allowed := wikiImports[path] != "" ||
				ofTests && wikiTestImports[path] != "" && !(f.Name.Name == "wikitest" && path == "zonewiki/internal/wiki/wikitest")
			if (path == "zonewiki" || path == "zonefiles" || strings.HasPrefix(path, "zonewiki/")) && !allowed {
				t.Errorf("%s imports %s: the wiki imports of Zonewiki only the packages below it that wikiImports names, "+
					"its external tests and wikitest also the wiki and wikitest (wikiTestImports, layers_guard_test.go). "+
					"What a tool or a handler does with an operation's answer stays in package main; "+
					"a pure helper the wiki needs lives in it or in a leaf package.", name, path)
			}
			if path == "net/http" || strings.HasPrefix(path, "net/http/") {
				t.Errorf("%s imports %s: below the web layer nothing names net/http, the wiki neither. "+
					"An operation is handed what it needs of a request (who asks, the form's values) and says what it did or why it refused; "+
					"the handler, in a web file of package main, reads the request and writes the answer.", name, path)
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
// main (Go refuses that anyway), nor the web: the tools answer a JSON-RPC
// message, and the web brings it to them over HTTP.
var mcpImports = map[string]string{
	"zonewiki/internal/jsonobj":    "JSON read a member at a time: a tool's arguments, a JSON-RPC message",
	"zonewiki/internal/mdtext":     "markdown source text: slugs, titles, headings, tags, wikilinks, code, lines",
	"zonewiki/internal/render":     "a page's headings and their anchors as the parser finds them, for a tool that reads a section",
	"zonewiki/internal/semantic":   "a semantic hit's score, as search_wiki shows it",
	"zonewiki/internal/taskmodel":  "an assignee as the task store keeps it",
	"zonewiki/internal/textsearch": "a search query, its limit, and the titles close to one",
	"zonewiki/internal/wiki":       "the wiki, whose operations the tools call",
}

// mcpTestImports: what of Zonewiki the tools' tests may import besides
// mcpImports, each with why.
var mcpTestImports = map[string]string{
	"zonewiki/internal/wiki/wikitest": "a test's wiki and the helpers the tests of every package share",
}

// TestMCPImportsOnlyThoseBelow: the tools' files, their tests too, import
// of Zonewiki only what mcpImports names, their tests also what
// mcpTestImports names, and nothing of net/http: the tools answer a
// message, and the web layer reads it from a request and writes the answer.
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
			allowed := mcpImports[path] != "" || ofTests && mcpTestImports[path] != ""
			if (path == "zonewiki" || path == "zonefiles" || strings.HasPrefix(path, "zonewiki/")) && !allowed {
				t.Errorf("%s imports %s: the tools import of Zonewiki only the packages below them that mcpImports names, "+
					"their tests also those of mcpTestImports (layers_guard_test.go). "+
					"What the web does with a tool's answer stays in package main; a pure helper the tools need lives in them, "+
					"in the wiki or in a leaf package.", name, path)
			}
			if path == "net/http" || strings.HasPrefix(path, "net/http/") {
				t.Errorf("%s imports %s: below the web layer nothing names net/http, the tools neither. "+
					"A tool is handed who asks and its arguments and answers with text; "+
					"the HTTP door, /mcp, in a web file of package main, reads the request and writes the answer.", name, path)
			}
		}
	}
	for path := range mcpImports {
		if !strings.HasPrefix(path, "zonewiki/internal/") {
			t.Errorf("mcpImports names %s, which is no package of go/internal/", path)
		}
	}
}

// layerOfFiles: a layer by its name, and its files.
type layerOfFiles struct {
	layer string
	files []string
}

// layerCount: a file's references that point up a layer, and its names of
// net/http below the web layer.
type layerCount struct{ up, http int }

// TestEveryFileHasALayer: every file of the package but its tests is in
// layerFiles once, and every file there is one of the package's.
func TestEveryFileHasALayer(t *testing.T) {
	names, _ := filepath.Glob("*.go")
	there := map[string]bool{}
	for _, name := range names {
		if !strings.HasSuffix(name, "_test.go") {
			there[name] = true
		}
	}
	seen := map[string]string{}
	for _, l := range layerFiles {
		for _, name := range l.files {
			if was, twice := seen[name]; twice {
				t.Errorf("%s is in layerFiles twice, in %s and in %s: a file is in one layer.", name, was, l.layer)
			}
			seen[name] = l.layer
			if !there[name] {
				t.Errorf("%s is in layerFiles (%s) and isn't a file of the package: take it out of the table.", name, l.layer)
			}
		}
	}
	for _, name := range wiki.SortedKeys(there) {
		if seen[name] == "" {
			t.Errorf("%s has no layer: put it in layerFiles (layers_guard_test.go), in the layer of what it holds. "+
				"Its declarations name only what is declared in its layer and those below it, and below the web layer nothing of net/http; "+
				"what holds two layers' code is two files.", name)
		}
	}
}

// TestTheTypesAgreeWithTheLayers: every method is declared in a file of the
// layer of its type, the layer of the file that declares the type. Go wants
// a method in its type's package, so this is what the layers need to become
// packages; and with each layer's functions on its own type, Go itself
// refuses what the table forbids most often. The web layer's functions that
// reach the wiki are methods of *server (server.go), and the main layer, the
// top, keeps nothing of its own and has no type: its functions take
// wk *wiki.Wiki first. The methods of the wiki and of the tools are their
// packages', as Go wants. No exceptions.
func TestTheTypesAgreeWithTheLayers(t *testing.T) {
	s, _ := readTypedSource(t)
	layer := fileLayers()
	count := map[string]int{}
	for _, name := range wiki.SortedKeys(packageFiles(s)) {
		mine, ok := layer[name]
		if !ok {
			continue // a test's file, or one TestEveryFileHasALayer reports
		}
		for _, d := range s.files[name].Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || len(fn.Recv.List) != 1 {
				continue
			}
			at := s.fset.Position(fn.Pos())
			typ := receiver(fn.Recv.List[0].Type)
			count[typ]++
			tn, ok := s.pkg.Scope().Lookup(typ).(*types.TypeName)
			if !ok {
				t.Errorf("%s:%d: the receiver of %s, %s, is no type of the package that the guard can find", name, at.Line, fn.Name.Name, typ)
				continue
			}
			from := s.fset.Position(tn.Pos()).Filename
			its, ok := layer[from]
			if !ok || its.name == mine.name {
				continue
			}
			var how string
			switch {
			case typ == "server":
				how = "The server is the web layer's: a function of the main layer that reaches the wiki takes wk *wiki.Wiki first, " +
					"and one that serves a route goes in a web file."
			default:
				how = fmt.Sprintf("If it names nothing of the %s layer, move it, whole, to a file of the %s layer (%s, or where it fits); "+
					"if it does, it is the %s layer's: a function that takes the %s first, or in the web layer "+
					"a method of *server.", mine.name, its.name, from, mine.name, typ)
			}
			t.Errorf("%s:%d: %s is a method of %s, which %s declares in the %s layer, in a file of the %s layer. "+
				"A method is declared in the layer of its type, as Go wants it in its type's package. %s",
				name, at.Line, fn.Name.Name, typ, from, its.name, mine.name, how)
		}
	}
	for _, typ := range []string{"server"} {
		if count[typ] == 0 {
			t.Fatalf("no method of %s found: the guard would pass whatever the source says", typ)
		}
	}
}

// TestNoLayerNamesOneAbove: no file names anything of a layer above its
// own, nor of net/http below the web layer. Each file that does fails
// once for each of the two, with every reference it makes.
func TestNoLayerNamesOneAbove(t *testing.T) {
	s, _ := readTypedSource(t)
	refs := layerRefs(s)
	found := map[string]layerCount{}
	for _, r := range refs {
		c := found[r.file]
		if r.http {
			c.http++
		} else {
			c.up++
		}
		found[r.file] = c
	}
	layer := fileLayers()
	for _, name := range wiki.SortedKeys(found) {
		has, at := found[name], layer[name]
		if has.up > 0 {
			t.Errorf("%s (%s layer): %s to a layer above:\n%s\n"+
				"A file of the %s layer names only what is declared in %s. Put the declaration that names it in a file of a layer that may name it, "+
				"or move what it names down to a file of the %s layer or one below.",
				name, at.name, howMany(has.up, "reference", "references"), refLines(refs, name, false), at.name, at.may, at.name)
		}
		if has.http > 0 {
			t.Errorf("%s (%s layer): %s of net/http:\n%s\n"+
				"Below the web layer nothing names net/http: an operation is handed what it needs of a request (who asks, the form's values), "+
				"and the handler, in a web file, reads the request and writes the response. Put the declaration that needs it in a web file.",
				name, at.name, howMany(has.http, "name", "names"), refLines(refs, name, true))
		}
	}
}

// howMany: n and the word for one or for several (0 references).
func howMany(n int, one, several string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprint(n, " ", several)
}

// layerRef: a name in a declaration of a file that points up a layer, or
// names net/http below the web layer.
type layerRef struct {
	file, decl string // where it is named: the file, and the declaration as the other guards name it (declared)
	name, from string // what is named, and the file that declares it ("" for net/http)
	http       bool
}

func (r layerRef) String() string {
	if r.http {
		return fmt.Sprintf("%s %s -> %s", r.file, r.decl, r.name)
	}
	return fmt.Sprintf("%s %s -> %s (%s)", r.file, r.decl, r.name, r.from)
}

// fileLayer: a file's layer, its place from the bottom, and what it may
// name, in words.
type fileLayer struct {
	name, may string
	at        int
}

// refLines: what file names of a layer above (http: of net/http) among
// refs, a line each, for a message.
func refLines(refs []layerRef, file string, http bool) string {
	var lines []string
	for _, r := range refs {
		if r.file == file && r.http == http {
			lines = append(lines, "\t"+r.String())
		}
	}
	return strings.Join(lines, "\n")
}

// fileLayers: each file of layerFiles with its layer.
func fileLayers() map[string]fileLayer {
	out := map[string]fileLayer{}
	var below []string
	for i, l := range layerFiles {
		may := "its own layer"
		switch len(below) {
		case 0:
		case 1:
			may += " and the " + below[0] + " layer"
		default:
			may += " and the " + strings.Join(below[:len(below)-1], ", ") + " and " + below[len(below)-1] + " layers"
		}
		for _, name := range l.files {
			out[name] = fileLayer{l.layer, may, i}
		}
		below = append([]string{l.layer}, below...)
	}
	return out
}

// layerRefs: every name in the package's files that points up a layer or
// names net/http below the web layer, each (declaration, thing named) once,
// sorted.
func layerRefs(s *source) []layerRef {
	layer := fileLayers()
	web := slices.IndexFunc(layerFiles, func(l layerOfFiles) bool { return l.layer == "web" })
	owners := fieldOwners(s)
	var refs []layerRef
	for name, f := range packageFiles(s) {
		mine, ok := layer[name]
		if !ok {
			continue // TestEveryFileHasALayer says so
		}
		seen := map[string]bool{} // "declaration name": one reference each, also where two declarations share a name (init)
		for _, d := range f.Decls {
			for _, decl := range declared(d) {
				ast.Inspect(decl.node, func(n ast.Node) bool {
					id, ok := n.(*ast.Ident)
					if !ok {
						return true
					}
					obj := s.info.Uses[id]
					if obj == nil || obj.Pkg() == nil {
						return true
					}
					r := layerRef{file: name, decl: decl.name, name: objName(obj, owners)}
					if obj.Pkg() != s.pkg {
						path := obj.Pkg().Path()
						r.http = mine.at < web && (path == "net/http" || strings.HasPrefix(path, "net/http/"))
					} else if from := s.fset.Position(obj.Pos()).Filename; layer[from].at > mine.at {
						r.from = from
					}
					if (r.http || r.from != "") && !seen[r.String()] {
						seen[r.String()] = true
						refs = append(refs, r)
					}
					return true
				})
			}
		}
	}
	slices.SortFunc(refs, func(a, b layerRef) int { return strings.Compare(a.String(), b.String()) })
	return refs
}

// fieldOwners: the named struct types of the package and of net/http by
// their fields, so that a field is named with its type (server.wk,
// http.Request.URL).
func fieldOwners(s *source) map[*types.Var]string {
	owners := map[*types.Var]string{}
	scopes := []*types.Scope{s.pkg.Scope()}
	for _, p := range s.pkg.Imports() {
		if p.Path() == "net/http" {
			scopes = append(scopes, p.Scope())
		}
	}
	var walk func(owner string, st *types.Struct)
	walk = func(owner string, st *types.Struct) {
		for i := range st.NumFields() {
			field := st.Field(i)
			owners[field] = owner
			t := field.Type()
			if p, ok := t.(*types.Pointer); ok {
				t = p.Elem()
			}
			if inner, ok := t.(*types.Struct); ok { // a struct written in place: initializeResult.Capabilities.Tools
				walk(owner+"."+field.Name(), inner)
			}
		}
	}
	for _, scope := range scopes {
		for _, name := range scope.Names() {
			if tn, ok := scope.Lookup(name).(*types.TypeName); ok {
				if st, ok := tn.Type().Underlying().(*types.Struct); ok {
					walk(name, st)
				}
			}
		}
	}
	return owners
}

// objName: how a reference names what it names: a function, type, variable
// or constant by its name, a method or field with its type's (server.page,
// server.wk), what is another package's with its name in front (wiki.Logf,
// wiki.Wiki.Now), net/http's as "http.".
func objName(obj types.Object, owners map[*types.Var]string) string {
	name := obj.Name()
	switch x := obj.(type) {
	case *types.Func:
		if recv := x.Type().(*types.Signature).Recv(); recv != nil {
			t := recv.Type()
			if p, ok := t.(*types.Pointer); ok {
				t = p.Elem()
			}
			if named, ok := types.Unalias(t).(*types.Named); ok {
				name = named.Obj().Name() + "." + name
			}
		}
	case *types.Var:
		if owner := owners[x.Origin()]; x.IsField() && owner != "" {
			name = owner + "." + name
		}
	}
	if obj.Pkg().Path() != "main" {
		name = obj.Pkg().Name() + "." + name
	}
	return name
}
