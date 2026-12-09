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
// its own layer or below. Today the package is one tangle, and the uses
// that point up are listed (wikiUpward): the list only gets shorter, so the
// tangle can be taken apart and doesn't grow meanwhile.

// wikiLayers: the layers of go/internal/wiki, bottom first.
//
//   - base: the catalog of refusals, the other packages' names under the
//     wiki's (the *alias.go files, storenames.go: the store's,
//     accessnames.go: the access layer's). The store itself (the wiki's
//     settings, clock, storage, git, mail, the files Zonewiki keeps) is
//     package store (go/internal/store), below the wiki, and so is the
//     access layer (places, who is in one, who may see and change what,
//     users and groups: package access, go/internal/access, on the store);
//     neither can import the wiki, so neither names Wiki.
//   - tasks: tasks and lists.
//   - pages: pages and their writes, uploads, notes, links, guides,
//     history, the manual.
//   - search: the indexes, the ranking, semantic search.
//   - news: watching, mentions, what is told and mailed.
//   - spaces: spaces made, moved and given away, sign-up, the settings'
//     edits.
//   - start: what runs at start: the upgrades, imports, getting started;
//     NewWiki, which makes a wiki of every layer's parts.
var wikiLayers = []string{"base", "tasks", "pages", "search", "news", "spaces", "start"}

// wikiLayerOf: every file of go/internal/wiki but its tests, by its name,
// and of go/internal/content (pages and tasks, which Wiki embeds), by its
// path, with its layer (wikiLayerKey). The files go build leaves out here (wikiNotBuilt) are
// listed too, though only those it takes are read.
var wikiLayerOf = map[string]string{
	// base
	"doc.go":                             "base",
	"jsonalias.go":                       "base",
	"messages.go":                        "base",
	"messages_lists.go":                  "base",
	"messages_notes.go":                  "base",
	"messages_pages.go":                  "base",
	"messages_people.go":                 "base",
	"messages_spaces.go":                 "base",
	"messages_tasks.go":                  "base",
	"refusalalias.go":                    "base",
	"storenames.go":                      "base",
	"tasksyntaxalias.go":                 "base",
	"tasklogicalias.go":                  "base",
	"historyalias.go":                    "base",
	"pagefilesalias.go":                  "base",
	"placealias.go":                      "base",
	"peoplealias.go":                     "base",
	"accessnames.go":                     "base",
	"contentnames.go":                    "pages",
	"internal/content/messages.go":       "base",
	"internal/content/messages_lists.go": "base",
	"internal/content/messages_notes.go": "base",
	"internal/content/messages_pages.go": "base",
	"internal/content/messages_tasks.go": "base",
	// tasks
	"internal/content/listfollow.go":    "tasks",
	"internal/content/listrename.go":    "tasks",
	"internal/content/movequestions.go": "tasks",
	"internal/content/taskaddress.go":   "tasks",
	"internal/content/taskalias.go":     "tasks",
	"internal/content/taskby.go":        "tasks",
	"internal/content/taskfilesmend.go": "tasks",
	"internal/content/tasklists.go":     "tasks",
	"internal/content/tasklogic.go":     "tasks",
	"internal/content/taskrecords.go":   "tasks",
	"internal/content/tasks.go":         "tasks",
	"internal/content/taskseen.go":      "tasks",
	"internal/content/tasksetup.go":     "tasks",
	"internal/content/tasksyntax.go":    "tasks",
	"internal/content/watchfile.go":     "tasks",
	// pages
	"internal/content/changes.go":       "pages",
	"internal/content/contentstruct.go": "pages",
	"internal/content/deletedpages.go":  "pages",
	"internal/content/files.go":         "pages",
	"internal/content/folders.go":       "pages",
	"internal/content/grep.go":          "pages",
	"internal/content/lastchange.go":    "pages",
	"internal/content/manual.go":        "pages",
	"internal/content/merge.go":         "pages",
	"internal/content/moveuploads.go":   "pages",
	"internal/content/pageops.go":       "pages",
	"internal/content/pagemoves.go":     "pages",
	"internal/content/pages.go":         "pages",
	"internal/content/quicknotes.go":    "pages",
	"internal/content/repointlinks.go":  "pages",
	"internal/content/uploads.go":       "pages",
	"internal/content/uploadtickets.go": "pages",
	// search
	"retrieval.go":   "search",
	"searchdocs.go":  "search",
	"searchindex.go": "search",
	"searchrank.go":  "search",
	"semantic.go":    "search",
	// news
	"digest.go":   "news",
	"mentions.go": "news",
	"notify.go":   "news",
	"tell.go":     "news",
	"watch.go":    "news",
	// spaces
	"forgot.go":        "spaces",
	"groupops.go":      "spaces",
	"links.go":         "spaces",
	"settingsedit.go":  "spaces",
	"signup.go":        "spaces",
	"spaceask.go":      "spaces",
	"spaceentries.go":  "spaces",
	"spacefolders.go":  "spaces",
	"spacemoves.go":    "spaces",
	"spaceops.go":      "spaces",
	"spacetransfer.go": "spaces",
	"spaceview.go":     "spaces",
	// start
	"gettingstarted.go":     "start",
	"imports.go":            "start",
	"startup.go":            "start",
	"upgrade_listnames.go":  "start",
	"upgrade_spacefiles.go": "start",
	"upgrade_spaces.go":     "start",
	"upgrade_steps.go":      "start",
	"wiki.go":               "start",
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

// wikiUpward: today's uses that point up, each "lower -> higher: name": a
// declaration in a file of the lower layer uses name, declared in a file of
// the higher. A method is named with its type (Wiki.CanSee, Place.Shared), a
// field as its struct (PageFile for p.Slug).
// The list only gets shorter.
var wikiUpward = []string{
	"spaces -> start: Wiki.usersCame",
	"spaces -> start: errUsersAtStart",
	"tasks -> pages: Content.CommitAuthorOf",
	"tasks -> pages: Content.commitApart",
	"tasks -> pages: Content.followsInto",
	"tasks -> pages: Content.KeepPendingPages",
	"tasks -> pages: Content.PagesToRewrite",
	"tasks -> pages: Content.repointedApart",
	"tasks -> pages: Content.WriteFiles",
	"tasks -> pages: FileWrites",
	"tasks -> pages: placeFiles",
}

// TestTheWikisLayersPointDown: every file of go/internal/wiki is in
// wikiLayerOf, and what its declarations use of the package (functions,
// methods, types, variables, constants, and fields, each counted as the
// declaration it is a field of: its struct) is declared in its own layer
// or below, or listed in wikiUpward; no more and no fewer than listed.
// The types Wiki and Content and their fields count as wikiTypeLayer's,
// though wiki.go is start's and contentstruct.go pages': every layer from
// tasks up may name them, base may not (the access layer, package access
// below the wiki, can't: it has its own type, Access, which Content embeds).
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
	contentNames, _ := filepath.Glob("internal/content/*.go")
	if len(contentNames) == 0 {
		t.Fatal("no Go files in internal/content: the guard would read nothing there")
	}
	there := map[string]bool{}
	for _, name := range append(names, contentNames...) {
		if file := filepath.Base(name); !strings.HasSuffix(file, "_test.go") {
			key, _ := wikiLayerKey(filepath.ToSlash(name))
			there[key] = true
			if _, ok := wikiLayerOf[key]; !ok {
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
// file of go/internal/wiki, its path for one of go/internal/content; false
// for any other.
func wikiLayerKey(path string) (string, bool) {
	dir, file := filepath.Split(filepath.ToSlash(path))
	switch dir {
	case "internal/wiki/":
		return file, true
	case "internal/content/":
		return dir + file, true
	}
	return "", false
}

// wikiObjectLayer: a package-level object of go/internal/wiki, a method
// of a type declared there or a field of one, by its name (a method with its
// type's: Place.Shared; a field by its struct's, as fields says), and the
// layer of the file it is declared in. Anything else (a local, a package
// imported, another package's object) is "".
func wikiObjectLayer(s *source, fields map[types.Object]string, obj types.Object) (name, layer string) {
	if obj == nil || obj.Pkg() != s.wiki && obj.Pkg() != s.content {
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
	if name == "Wiki" || name == "Content" {
		return name, wikiTypeLayer
	}
	return name, wikiLayerOf[file]
}

// wikiTypeLayer: the layer the types Wiki and Content and their fields
// count as (a method of either as its file's): the lowest above base. A
// wiki holds the parts of every layer, so each layer above base reaches its
// own through it (wk.watchStore, a field of the embedded Content, and
// access's through Content's embedded *access.Access: wk.TaskFiles); base
// names neither Wiki nor Content nor a field of them, and the store and the
// access layer, below the wiki (packages store and access, which Content
// embeds), can't: what the store does for the layers above, it hands them
// through its hooks; access is asked by them. Content's struct holds what
// the pages keep too (BaseList, UploadTicket), so its file is pages'.
const wikiTypeLayer = "tasks"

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
