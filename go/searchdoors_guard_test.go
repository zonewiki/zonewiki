package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// searchForDoors: the names declared at package search's top that the doors
// (web, mcp, main, wikitest, and every other package but the wiki and
// search itself) may name as search.X. They are the 11 names the wiki
// forwarded to them as wiki.X (searchnames.go, gone since Wiki holds its
// Search as a named field): the docs and indexes a door or its test reads,
// the limits a search answer keeps to, and pure functions of a result.
// Search's methods and fields aren't listed: a door reaches them on the
// wiki's own Search (wk.Search.X), as it reached them as wk.X before.
var searchForDoors = []string{
	// Types a door is handed by the wiki's search, or its tests read.
	"DocIndex", "IndexCache", "SearchDoc",
	// The limits of a search's answer, which the web and the tools keep to.
	"NotesFilterLimit", "SearchLimit", "SearchMaxLimit", "SearchPageLimit",
	// Pure functions of a result or a doc (the eval, the tools, the web).
	"BySimilarity", "DocMeta", "SeesNoTask", "TaskStatus",
}

// searchForTestWikis: names of package search that wikitest alone may name
// besides searchForDoors': RestartSearch empties the caches of a test's
// wiki's Search as a start finds them, and SharedDocs and SharedIn name the
// shared place's docs among an index's places. Values of a cache or a key,
// no limit or lock.
var searchForTestWikis = []string{"DocPlace", "PageCache", "PlaceDocs", "TextCache"}

// searchNotForDoors: the rest of package search's exported top-level names,
// which only the wiki (and search's own code and tests) may name.
var searchNotForDoors = []string{
	// The constructor and the type: a door that made a Search of its own
	// (search.New, or &search.Search{}) would have its own caches and
	// semantic index beside the wiki's, which the wiki's writes don't keep
	// current. A door uses the wiki's, wk.Search, without naming its type.
	"New", "Search",
	// Exported for search's own tests (package search_test): no door
	// names them.
	"DocFile", "DocKey", "DocSet", "MaxChanges", "MetaVersion", "PerPage", "QueryLogMax", "SectionAnchorOf",
}

// TestOnlyTheWikiMakesSearch: no package of go/ but the wiki
// (go/internal/wiki) and search itself (go/internal/search), tests
// included, names a name declared at package search's top that
// searchForDoors doesn't list (or, in wikitest, searchForTestWikis). The
// packages search imports, itself or through others (found from its
// imports, not a list), can't import it back, but their external tests
// (package x_test) could, and not every one of them has an import guard:
// there no test file may import search at all. Every other package is
// type-checked with its tests and a use is matched by the object it names, so a name of a door's own spelled the same doesn't
// count. What it doesn't see: a forwarder the wiki might declare again
// (var X = search.New), which the doors would name as wiki.X;
// TestEverySearchNameIsOnAList holds the lists themselves.
func TestOnlyTheWikiMakesSearch(t *testing.T) {
	readTypedSource(t)
	shared := typedSource.im
	im := &internalImporter{t: t, pkgs: maps.Clone(shared.pkgs), std: shared.std,
		s: &source{fset: shared.s.fset, files: map[string]*ast.File{}, info: &types.Info{}}}
	sr := im.pkgs["zonewiki/internal/search"]
	if sr == nil {
		t.Fatal("package search wasn't read: the guard would pass whatever the source says")
	}
	allowed, forTestWikis := map[types.Object]bool{}, map[types.Object]bool{}
	for _, name := range searchForDoors {
		allowed[sr.Scope().Lookup(name)] = true
	}
	for _, name := range searchForTestWikis {
		forTestWikis[sr.Scope().Lookup(name)] = true
	}
	below := map[string]bool{}
	var down func(p *types.Package)
	down = func(p *types.Package) {
		for _, q := range p.Imports() {
			if !below[q.Path()] {
				below[q.Path()] = true
				down(q)
			}
		}
	}
	down(sr)
	found, uses := map[string][]string{}, 0
	var checked []string
	for _, dir := range goFolders(t) {
		if dir == "internal/wiki" || dir == "internal/search" {
			continue
		}
		if below["zonewiki/"+dir] {
			tests, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
			if err != nil {
				t.Fatal(err)
			}
			for _, file := range tests {
				f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
				if err != nil {
					t.Fatalf("%s: %v: the guard can't tell whether it imports search", file, err)
				}
				for _, imp := range f.Imports {
					if imp.Path.Value == `"zonewiki/internal/search"` {
						t.Errorf("%s imports package search, which its package lies below: test it from search's tests, or from the wiki's.", file)
					}
				}
			}
			checked = append(checked, dir)
			continue
		}
		info := checkLayerFolderWithTests(t, im, dir)
		checked, uses = append(checked, dir), uses+len(info.Uses)
		for id, obj := range info.Uses {
			if f, ok := obj.(*types.Func); ok {
				obj = f.Origin()
			}
			if obj.Pkg() != sr || obj.Parent() != sr.Scope() || !obj.Exported() || allowed[obj] ||
				dir == "internal/wiki/wikitest" && forTestWikis[obj] {
				continue
			}
			at := im.s.fset.Position(id.Pos())
			found[obj.Name()] = append(found[obj.Name()], fmt.Sprintf("%s:%d", at.Filename, at.Line))
		}
	}
	for _, dir := range []string{".", "internal/web", "internal/mcp", "internal/wiki/wikitest", "internal/spaces", "internal/news", "internal/textsearch", "internal/content"} {
		if !slices.Contains(checked, dir) {
			t.Fatalf("%s wasn't checked: the guard would pass whatever it says", dir)
		}
	}
	if uses == 0 {
		t.Fatal("no name was found used in the packages checked: the guard would pass whatever the source says")
	}
	for _, name := range slices.Sorted(maps.Keys(found)) {
		slices.Sort(found[name])
		t.Errorf("search.%s is named outside the wiki (%s): only the wiki makes and holds the Search, and a door names "+
			"of package search only what searchForDoors lists (searchdoors_guard_test.go). Use the wiki's (wk.Search), "+
			"or, if a door needs the name and it can't stand beside the wiki's caches, put it on searchForDoors with why.",
			name, strings.Join(found[name], ", "))
	}
}

// TestEverySearchNameIsOnAList: each exported name at package search's top
// is on searchForDoors, searchForTestWikis or searchNotForDoors, on one
// only, and each name of the three is still declared there. Without it a
// name exported later would be open to the doors, or a renamed one would
// drop out of the guard unseen.
func TestEverySearchNameIsOnAList(t *testing.T) {
	readTypedSource(t)
	sr := typedSource.im.pkgs["zonewiki/internal/search"]
	if sr == nil {
		t.Fatal("package search wasn't read: the guard would pass whatever the source says")
	}
	listed := map[string]string{}
	lists := map[string][]string{"searchForDoors": searchForDoors, "searchForTestWikis": searchForTestWikis, "searchNotForDoors": searchNotForDoors}
	for _, list := range slices.Sorted(maps.Keys(lists)) {
		for _, name := range lists[list] {
			if other, ok := listed[name]; ok {
				t.Errorf("%s is on %s and on %s: it is on one list once.", name, other, list)
			}
			if obj := sr.Scope().Lookup(name); obj == nil || !obj.Exported() {
				t.Errorf("%s lists %s, which package search doesn't declare (exported): take it out, or name what it is now.", list, name)
			}
			listed[name] = list
		}
	}
	for _, name := range sr.Scope().Names() {
		if _, ok := listed[name]; ast.IsExported(name) && !ok {
			t.Errorf("package search exports %s, which is on no list of searchdoors_guard_test.go: put it on "+
				"searchNotForDoors (only the wiki may name it), or, if a door needs it, on searchForDoors with why.", name)
		}
	}
}
