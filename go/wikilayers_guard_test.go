package main

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/tasksyntax"
)

// The layers inside go/internal/wiki, which layers_guard_test.go's header
// tells about. Bottom first (wikiLayers); each file of the package is in
// one (wikiLayerOf), and a declaration should use only what is declared in
// its own layer or below. The uses that pointed up were listed
// (wikiUpward) and taken out one by one; none is left, and the list only
// gets shorter, so none comes back.

// wikiLayers: the layers of go/internal/wiki, bottom first.
//
//   - base: the catalog of refusals but spaces' texts, the other
//     packages' names under the wiki's (the *alias.go files,
//     storenames.go: the store's, accessnames.go: the access layer's). The store itself (the wiki's
//     settings, clock, storage, git, mail, the files Zonewiki keeps) is
//     package store (go/internal/store), below the wiki, and so is the
//     access layer (places, who is in one, who may see and change what,
//     users and groups: package access, go/internal/access, on the store);
//     neither can import the wiki, so neither names Wiki. Below it too is
//     content (pages and tasks: package content, go/internal/content, on
//     the access layer, which Wiki embeds; contentnames.go forwards its
//     names), which imports what layers_guard_test.go's contentImports says,
//     and search (the indexes, the ranking, semantic search: package search,
//     go/internal/search, on content, which Wiki embeds beside it;
//     searchnames.go forwards its names), which imports what searchImports
//     says, and news (watching, mentions, what is told and mailed: package
//     news, go/internal/news, on content, which Wiki embeds beside it and
//     search; newsnames.go forwards its names), which imports what
//     newsImports says.
//   - spaces: spaces made, moved and given away, sign-up, the settings'
//     edits, the naming of a wiki (its first users taken on), and their
//     texts (messages_spaces.go).
//   - start: what runs at start: the upgrades, imports, getting started;
//     NewWiki, which makes a wiki of every layer's parts.
var wikiLayers = []string{"base", "spaces", "start"}

// wikiLayerOf: every file of go/internal/wiki but its tests, by its name,
// with its layer. The files go build leaves out here (wikiNotBuilt) are
// listed too, though only those it takes are read.
var wikiLayerOf = map[string]string{
	// base
	"doc.go":             "base",
	"jsonalias.go":       "base",
	"messages.go":        "base",
	"messages_lists.go":  "base",
	"messages_notes.go":  "base",
	"messages_pages.go":  "base",
	"messages_people.go": "base",
	"messages_tasks.go":  "base",
	"refusalalias.go":    "base",
	"storenames.go":      "base",
	"tasksyntaxalias.go": "base",
	"tasklogicalias.go":  "base",
	"historyalias.go":    "base",
	"pagefilesalias.go":  "base",
	"placealias.go":      "base",
	"peoplealias.go":     "base",
	"accessnames.go":     "base",
	"contentnames.go":    "base",
	"searchnames.go":     "base",
	"newsnames.go":       "base",
	// spaces
	"forgot.go":          "spaces",
	"groupops.go":        "spaces",
	"links.go":           "spaces",
	"messages_spaces.go": "spaces",
	"naming.go":          "spaces",
	"settingsedit.go":    "spaces",
	"signup.go":          "spaces",
	"spaceask.go":        "spaces",
	"spaceentries.go":    "spaces",
	"spacefolders.go":    "spaces",
	"spacemoves.go":      "spaces",
	"spaceops.go":        "spaces",
	"spacesstruct.go":    "spaces",
	"spacetransfer.go":   "spaces",
	"spaceview.go":       "spaces",
	// start
	"gettingstarted.go": "start",
	"imports.go":        "start",
	"startup.go":        "start",
	"wiki.go":           "start",
}

// wikiNotBuilt: the files of go/internal/wiki go build leaves out on Linux,
// where the guards run, so that the guard doesn't read them: each would be
// another system's stand-in for a file beside it and hold no more than it.
// A file of logic only another system builds would pass unread, so any
// other file left out fails. None today: the stand-ins are the store's
// (storeNotBuilt).
var wikiNotBuilt = []string{}

// storeNotBuilt: the same for go/internal/store, whose files the guards
// read as they read the wiki's: each is another system's stand-in for a
// file beside it (ctime_linux.go, filelock_unix.go, ownfolder_unix.go) and
// holds no more than it.
var storeNotBuilt = []string{"ctime_other.go", "filelock_other.go", "ownfolder_other.go"}

// accessNotBuilt: the same for go/internal/access, whose files the guards
// read as they read the wiki's. None today.
var accessNotBuilt = []string{}

// wikiUpward: the uses that point up (none today), each "lower -> higher: name": a
// declaration in a file of the lower layer uses name, declared in a file of
// the higher. A method is named with its type (Wiki.CanSee, Place.Shared), a
// field as its struct (PageFile for p.Slug).
// The list only gets shorter.
var wikiUpward = []string{}

// TestTheWikisLayersPointDown: every file of go/internal/wiki is in
// wikiLayerOf, and what its declarations use of the package (functions,
// methods, types, variables, constants, and fields, each counted as the
// declaration it is a field of: its struct) is declared in its own layer
// or below, or listed in wikiUpward; no more and no fewer than listed.
// The type Wiki and its fields count as wikiTypeLayer's, though wiki.go is
// start's: every layer from search up may name them, base may not (content
// and the access layer, packages below the wiki, can't: they have their
// own types, Content, which Wiki embeds, and Access, which Content embeds).
func TestTheWikisLayersPointDown(t *testing.T) {
	rank := map[string]int{}
	for i, layer := range wikiLayers {
		rank[layer] = i
	}
	if rank[wikiTypeLayer] <= rank["base"] {
		t.Fatalf("wikiTypeLayer %q isn't a layer above base: a base file could name Wiki unseen.", wikiTypeLayer)
	}
	s, _ := readTypedSource(t)
	wikiLayersCoverTheFiles(t, s, rank)
	fields := wikiFields(s)
	found := map[string][]string{} // "lower -> higher: name": the declarations that use it, "file.go name"
	for path, f := range s.files {
		file, ok := wikiLayerKey(path)
		if !ok {
			continue
		}
		for _, d := range f.Decls {
			if g, ok := d.(*ast.GenDecl); ok && len(g.Specs) > 0 {
				if _, isImport := g.Specs[0].(*ast.ImportSpec); isImport {
					continue
				}
			}
			for _, decl := range declared(d) {
				ast.Inspect(decl.node, func(n ast.Node) bool {
					id, ok := n.(*ast.Ident)
					if !ok {
						return true
					}
					name, layer := wikiObjectLayer(s, fields, s.info.Uses[id])
					if name != "" && rank[layer] > rank[wikiLayerOf[file]] {
						key := wikiLayerOf[file] + " -> " + layer + ": " + name
						if where := file + " " + decl.name; !slices.Contains(found[key], where) {
							found[key] = append(found[key], where)
						}
					}
					return true
				})
			}
		}
	}
	if os.Getenv("ZONE_GUARD_LIST") != "" {
		t.Log("\n" + listed(found, func(key string) string { return fmt.Sprintf("%q,", key) }))
	}
	today := map[string]bool{}
	for _, key := range wikiUpward {
		if today[key] {
			t.Errorf("%s is listed twice in wikiUpward", key)
		}
		today[key] = true
	}
	for _, key := range tasksyntax.SortedKeys(found) {
		if !today[key] {
			slices.Sort(found[key])
			t.Errorf("%s: used by %s, a use that points up, and not among today's.\n"+
				"A layer of go/internal/wiki uses only what is declared in its own or a lower one (wikiLayers). "+
				"Cut the use rather than list it: move what is used down, or what uses it up, or hand it in from above "+
				"(a parameter, a hook handed to store.New at start). wikiUpward only gets shorter.",
				key, strings.Join(found[key], ", "))
		}
	}
	for _, key := range wikiUpward {
		if found[key] == nil {
			t.Errorf("%s: listed in wikiUpward, and no declaration uses it any more. The list only gets shorter: take the entry out.", key)
		}
	}
}

// wikiLayersCoverTheFiles: wikiLayerOf names every file of go/internal/wiki
// but its tests, each with a layer of wikiLayers, and no file that is gone;
// on Linux, the files the source s leaves out (go build's choice) are
// wikiNotBuilt's, those of go/internal/store storeNotBuilt's and those of
// go/internal/access accessNotBuilt's.
func wikiLayersCoverTheFiles(t *testing.T, s *source, rank map[string]int) {
	t.Helper()
	names, _ := filepath.Glob("internal/wiki/*.go")
	if len(names) == 0 {
		t.Fatal("no Go files in internal/wiki: the guard would read nothing there")
	}
	there := map[string]bool{}
	for _, name := range names {
		if file := filepath.Base(name); !strings.HasSuffix(file, "_test.go") {
			there[file] = true
			if _, ok := wikiLayerOf[file]; !ok {
				t.Errorf("%s: a file without a layer. Add it to wikiLayerOf, in the layer of what it holds (wikiLayers says what each holds).", name)
			}
			read := s.files[filepath.ToSlash(name)] != nil
			if build.Default.GOOS == "linux" && read == slices.Contains(wikiNotBuilt, file) {
				t.Errorf("internal/wiki/%s: go build takes it here: %v, and wikiNotBuilt says the opposite. "+
					"A file only another system builds isn't read by the guards: keep in it no more than a stand-in "+
					"for a file Linux builds, and list it in wikiNotBuilt; a file that is built again comes out of the list.", file, read)
			}
		}
	}
	storeNames, _ := filepath.Glob("internal/store/*.go")
	if len(storeNames) == 0 {
		t.Fatal("no Go files in internal/store: the guard would read nothing there")
	}
	for _, name := range storeNames {
		if file := filepath.Base(name); !strings.HasSuffix(file, "_test.go") {
			read := s.files["internal/store/"+file] != nil
			if build.Default.GOOS == "linux" && read == slices.Contains(storeNotBuilt, file) {
				t.Errorf("internal/store/%s: go build takes it here: %v, and storeNotBuilt says the opposite. "+
					"A file only another system builds isn't read by the guards: keep in it no more than a stand-in "+
					"for a file Linux builds, and list it in storeNotBuilt; a file that is built again comes out of the list.", file, read)
			}
		}
	}
	accessNames, _ := filepath.Glob("internal/access/*.go")
	if len(accessNames) == 0 {
		t.Fatal("no Go files in internal/access: the guard would read nothing there")
	}
	for _, name := range accessNames {
		if file := filepath.Base(name); !strings.HasSuffix(file, "_test.go") {
			read := s.files["internal/access/"+file] != nil
			if build.Default.GOOS == "linux" && read == slices.Contains(accessNotBuilt, file) {
				t.Errorf("internal/access/%s: go build takes it here: %v, and accessNotBuilt says the opposite. "+
					"A file only another system builds isn't read by the guards: keep in it no more than a stand-in "+
					"for a file Linux builds, and list it in accessNotBuilt; a file that is built again comes out of the list.", file, read)
			}
		}
	}
	for _, file := range tasksyntax.SortedKeys(wikiLayerOf) {
		if _, ok := rank[wikiLayerOf[file]]; !ok {
			t.Errorf("%s: its layer %q isn't one of wikiLayers.", file, wikiLayerOf[file])
		}
		if !there[file] {
			t.Errorf("%s: listed in wikiLayerOf, and the file is gone: take the entry out.", file)
		}
	}
}

// wikiLayerKey: the key of wikiLayerOf of the file at path: its name for a
// file of go/internal/wiki; false for any other.
func wikiLayerKey(path string) (string, bool) {
	dir, file := filepath.Split(filepath.ToSlash(path))
	return file, dir == "internal/wiki/"
}

// wikiObjectLayer: a package-level object of go/internal/wiki, a method
// of a type declared there or a field of one, by its name (a method with its
// type's: Place.Shared; a field by its struct's, as fields says), and the
// layer of the file it is declared in. Anything else (a local, a package
// imported, another package's object) is "".
func wikiObjectLayer(s *source, fields map[types.Object]string, obj types.Object) (name, layer string) {
	if obj == nil || obj.Pkg() != s.wiki {
		return "", ""
	}
	name = obj.Name()
	if v, ok := obj.(*types.Var); ok && v.IsField() {
		if name = fields[v.Origin()]; name == "" {
			return "", "" // a field of a struct declared outside the package's files (none) or inside a function's
		}
	} else if fn, ok := obj.(*types.Func); ok && fn.Signature().Recv() != nil {
		recv := fn.Signature().Recv().Type()
		if p, ok := recv.(*types.Pointer); ok {
			recv = p.Elem()
		}
		named, ok := recv.(*types.Named)
		if !ok {
			return "", "" // a method of an interface written out, which only its own declaration names
		}
		name = named.Obj().Name() + "." + name
	} else if obj.Parent() != obj.Pkg().Scope() {
		return "", ""
	}
	file, ok := wikiLayerKey(s.fset.Position(obj.Pos()).Filename)
	if !ok {
		return "", ""
	}
	if name == "Wiki" {
		return name, wikiTypeLayer
	}
	return name, wikiLayerOf[file]
}

// wikiTypeLayer: the layer the type Wiki and its fields count as (a
// method of it as its file's): the lowest above base. A wiki holds the
// parts of every layer, so each layer above base reaches its own through it
// (news's through the embedded News: wk.Tellables(…), search's through the
// embedded Search: wk.Retrieve(…), content's through the embedded Content:
// wk.WatchStore); base names neither Wiki nor a field of it, and news,
// search, content, the store and the access layer, below the wiki
// (packages news, search, content, store and access), can't: what the
// store does for the layers above, it hands them through its hooks,
// content through its Hooks; access is asked by them, and search and news
// by them.
const wikiTypeLayer = "spaces"

// wikiFields: every field declared in a top-level declaration of a file of
// go/internal/wiki, with the name of that declaration (its struct's, or the
// variable's or function's whose struct written out holds it), so that a
// use of a field counts as one of its struct, in the struct's layer.
func wikiFields(s *source) map[types.Object]string {
	fields := map[types.Object]string{}
	for path, f := range s.files {
		if _, ok := wikiLayerKey(path); !ok {
			continue
		}
		for _, d := range f.Decls {
			for _, decl := range declared(d) {
				ast.Inspect(decl.node, func(n ast.Node) bool {
					if id, ok := n.(*ast.Ident); ok {
						if v, ok := s.info.Defs[id].(*types.Var); ok && v.IsField() {
							fields[v] = decl.name
						}
					}
					return true
				})
			}
		}
	}
	return fields
}

// TestSearchShadowsNothingOfContent: no name of Search's own (its fields,
// its methods, and Search itself) is a field or method of content.Content,
// of the store's or of the access layer's, which Content embeds. Wiki
// embeds Search beside Content, so Search's names sit one level deeper than
// Content's own but above the store's and access's: a Search method named
// like one of theirs (CanSee, Finds, Settings) would take its place for
// every wk.X and sr.X without a word from the compiler, and a door would
// ask search's where it asked access's.
func TestSearchShadowsNothingOfContent(t *testing.T) {
	s, _ := readTypedSource(t)
	search, _ := s.search.Scope().Lookup("Search").(*types.TypeName)
	content, _ := s.content.Scope().Lookup("Content").(*types.TypeName)
	if search == nil || content == nil {
		t.Fatal("search.Search or content.Content isn't there: the guard would pass whatever they declare.")
	}
	in := types.NewPointer(content.Type())
	if obj, _, _ := types.LookupFieldOrMethod(in, true, s.wiki, "CanSee"); obj == nil {
		t.Fatal("content.Content's promoted CanSee isn't found: the guard would find no shadow.")
	}
	names := searchOwnNames(search.Type().(*types.Named))
	if len(names) < 50 {
		t.Fatalf("Search has %d names of its own, fewer than its 10 fields and 45 methods: the guard reads the wrong type.", len(names))
	}
	for _, name := range names {
		if obj, index, _ := types.LookupFieldOrMethod(in, true, s.wiki, name); obj != nil || index != nil {
			t.Errorf("Search.%s: content.Content has a field or method of that name (%v), so one shadows the other for the wiki's callers. Rename Search's.", name, obj)
		}
	}
}

// TestNewsShadowsNothingBelow: no name of News's own (its fields, its
// methods, and News itself) is a field or method of content.Content, of the
// store's or the access layer's, which Content embeds, or of search.Search;
// and from Wiki each of them selects News's own. Wiki embeds News beside
// Content and Search, so News's names sit one level deeper than Content's
// own but above the store's and access's: a News method named like one of
// theirs (CanSee, Settings) would take its place for every wk.X and nw.X
// without a word from the compiler; one named like Search's would make
// wk.X ambiguous; and a method of Wiki's own (a spaces' or start's) named
// like News's would take every door's wk.Tellables or wk.WatchKey from news
// unseen.
func TestNewsShadowsNothingBelow(t *testing.T) {
	s, _ := readTypedSource(t)
	news, _ := s.news.Scope().Lookup("News").(*types.TypeName)
	wiki, _ := s.wiki.Scope().Lookup("Wiki").(*types.TypeName)
	search, _ := s.search.Scope().Lookup("Search").(*types.TypeName)
	content, _ := s.content.Scope().Lookup("Content").(*types.TypeName)
	if news == nil || wiki == nil || search == nil || content == nil {
		t.Fatal("news.News, wiki.Wiki, search.Search or content.Content isn't there: the guard would pass whatever they declare.")
	}
	below := map[string]types.Type{"content.Content": types.NewPointer(content.Type()), "search.Search": types.NewPointer(search.Type())}
	if obj, _, _ := types.LookupFieldOrMethod(below["content.Content"], true, s.news, "CanSee"); obj == nil {
		t.Fatal("content.Content's promoted CanSee isn't found: the guard would find no shadow.")
	}
	names := searchOwnNames(news.Type().(*types.Named))
	if len(names) < 50 {
		t.Fatalf("News has %d names of its own, fewer than its 5 fields and 45 methods: the guard reads the wrong type.", len(names))
	}
	ofNews, ofWiki := types.NewPointer(news.Type()), types.NewPointer(wiki.Type())
	for _, name := range names {
		for what, in := range below {
			if obj, index, _ := types.LookupFieldOrMethod(in, true, s.news, name); obj != nil || index != nil {
				t.Errorf("News.%s: %s has a field or method of that name (%v), so one shadows the other for the wiki's callers. Rename News's.", name, what, obj)
			}
		}
		own, _, _ := types.LookupFieldOrMethod(ofNews, true, s.news, name)
		got, _, _ := types.LookupFieldOrMethod(ofWiki, true, s.news, name)
		if name == news.Name() {
			if v, ok := got.(*types.Var); !ok || !v.Embedded() || !types.Identical(v.Type(), ofNews) {
				t.Errorf("Wiki.News is %v, not the embedded *News: the wiki's callers wouldn't reach news's names.", got)
			}
		} else if own == nil || got != own {
			t.Errorf("News.%s: Wiki's %s is %v, not News's own (%v): a method or field of the wiki's, or one two embeds share, takes its place for every wk.%s. Rename one.", name, name, got, own, name)
		}
	}
}

// TestSpacesShadowsNothingBelow: no name of Spaces' own (its fields, its
// methods, and Spaces itself) is a field or method of content.Content, of
// the store's or the access layer's, which Content embeds, of
// search.Search or of news.News; and from Wiki each of them selects Spaces'
// own. Wiki embeds Spaces beside Content, Search and News, so Spaces' names
// sit one level deeper than Content's own but above the store's and
// access's: a Spaces method named like one of theirs (CanSee, Settings)
// would take its place for every wk.X and sps.X without a word from the
// compiler; one named like Search's or News's would make wk.X ambiguous;
// and a method of Wiki's own (start's) named like Spaces' would take every
// door's wk.ChangeSettings or wk.MakeLink from spaces unseen.
func TestSpacesShadowsNothingBelow(t *testing.T) {
	s, _ := readTypedSource(t)
	spaces, _ := s.wiki.Scope().Lookup("Spaces").(*types.TypeName)
	wiki, _ := s.wiki.Scope().Lookup("Wiki").(*types.TypeName)
	news, _ := s.news.Scope().Lookup("News").(*types.TypeName)
	search, _ := s.search.Scope().Lookup("Search").(*types.TypeName)
	content, _ := s.content.Scope().Lookup("Content").(*types.TypeName)
	if spaces == nil || wiki == nil || news == nil || search == nil || content == nil {
		t.Fatal("wiki.Spaces, wiki.Wiki, news.News, search.Search or content.Content isn't there: the guard would pass whatever they declare.")
	}
	below := map[string]types.Type{"content.Content": types.NewPointer(content.Type()), "search.Search": types.NewPointer(search.Type()), "news.News": types.NewPointer(news.Type())}
	if obj, _, _ := types.LookupFieldOrMethod(below["content.Content"], true, s.wiki, "CanSee"); obj == nil {
		t.Fatal("content.Content's promoted CanSee isn't found: the guard would find no shadow.")
	}
	names := searchOwnNames(spaces.Type().(*types.Named))
	if len(names) < 160 {
		t.Fatalf("Spaces has %d names of its own, fewer than its 8 fields and 159 methods: the guard reads the wrong type.", len(names))
	}
	ofSpaces, ofWiki := types.NewPointer(spaces.Type()), types.NewPointer(wiki.Type())
	for _, name := range names {
		for what, in := range below {
			if obj, index, _ := types.LookupFieldOrMethod(in, true, s.wiki, name); obj != nil || index != nil {
				t.Errorf("Spaces.%s: %s has a field or method of that name (%v), so one shadows the other for the wiki's callers. Rename Spaces'.", name, what, obj)
			}
		}
		own, _, _ := types.LookupFieldOrMethod(ofSpaces, true, s.wiki, name)
		got, _, _ := types.LookupFieldOrMethod(ofWiki, true, s.wiki, name)
		if name == spaces.Name() {
			if v, ok := got.(*types.Var); !ok || !v.Embedded() || !types.Identical(v.Type(), ofSpaces) {
				t.Errorf("Wiki.Spaces is %v, not the embedded *Spaces: the wiki's callers wouldn't reach spaces' names.", got)
			}
		} else if own == nil || got != own {
			t.Errorf("Spaces.%s: Wiki's %s is %v, not Spaces' own (%v): a method or field of the wiki's, or one two embeds share, takes its place for every wk.%s. Rename one.", name, name, got, own, name)
		}
	}
}

// searchOwnNames: the names Search (or News, or Spaces) declares itself: its own, its
// fields' but the embedded Content's, and its methods'.
func searchOwnNames(named *types.Named) []string {
	names := []string{named.Obj().Name()}
	st := named.Underlying().(*types.Struct)
	for i := range st.NumFields() {
		if f := st.Field(i); !f.Embedded() {
			names = append(names, f.Name())
		}
	}
	for i := range named.NumMethods() {
		names = append(names, named.Method(i).Name())
	}
	return names
}
