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
	"strconv"
	"strings"
	"testing"
)

// pagesForDoors: the names declared at package pages' top that the doors
// (web, mcp, main, wikitest, and every other package not below pages)
// may name as pages.X. They are the 15 names the wiki forwarded to them
// as wiki.X (contentnames.go's pages part, gone since Wiki holds its
// Pages as a named field). Pages' methods and fields aren't listed: a
// door reaches them on the wiki's own Pages (wk.Pages.X), as it reached
// them as wk.X before.
var pagesForDoors = []string{
	// Types a door is handed by the wiki's pages: an edit's save and its
	// merge, a page's new text, a deleted page shown.
	"DeletedPageShown", "EditorSave", "MergeOutcome", "PageNewText",
	// Limits a door keeps to: names alike in a folder, an undo's size.
	"MaxSameName", "UndoMost",
	// Pure functions of a text, a name or an error: a note's heading and
	// date, an edit's conflicts and links, a write done in part, a page
	// that isn't there, an upload moved meanwhile, a note pending.
	"AppendHeading", "ConflictBlocks", "IsNoPage", "MdLinkMisses", "NoteDate", "Partly",
	"PendingNote", "PendingPagesNote", "UploadedMeanwhile",
}

// pagesNotForDoors: the rest of package pages' exported top-level names,
// which only the wiki, pages' own code and tests, and the layers
// pagesForLayers names may name.
var pagesNotForDoors = []string{
	// The constructor and the type: a door that made a Pages of its own
	// (pages.New, or &pages.Pages{}) would have its own page caches and
	// edit bases beside the wiki's, which the wiki's writes don't keep
	// current. A door uses the wiki's, wk.Pages, without naming its type.
	"New", "Pages",
	// The writes a layer above hands pages (a page, pages in one commit),
	// an import's target and the line it adds to an index.
	"ImportInto", "ImportLine", "PageWrite", "PagesWrite", "WithLineAdded",
	// An undo's plan, batch and question, the changes' renames and what a
	// reader saw of them, the uncommitted pages, the links a move left.
	"LinksLeft", "Renames", "SplitSeen", "Uncommitted", "UndoAsk", "UndoBatch", "UndoPlan",
	// A move's uploads: its plan, a page's text with them taken along, the
	// references in a text, the staging folder's prefix.
	"StagingPrefix", "TakenText", "UploadPlan", "UploadRefs",
	// An error's detail for the log, the first of two errors.
	"ErrLogDetail", "ErrOrElse",
	// The bases an edit's merge keeps, their count and size.
	"BaseBytes", "BaseCount",
	// A deleted page as the list has it, a page as a listing has it.
	"DeletedPage", "PageListed",
	// The refusals' and questions' words, which content's and spaces'
	// operations say and their tests compare.
	"MsgFolderDeleteUnread", "MsgFolderMoveNotYours", "MsgFolderMoveUnread", "MsgPageChangedMeanwhile", "MsgPageNoHistory",
	"MsgTagRenameBadName", "MsgTagRenameMerges", "MsgTagRenameNewEmpty", "MsgTagRenameNoTag", "MsgTagRenameUnchanged",
	"MsgTagRenameWhich", "MsgTasksChangedMeanwhile", "MsgUndoAlreadyPages", "MsgUndoAlreadyPagesAndTasks", "MsgUndoChangedSince",
	"MsgUndoFileUnreadable", "MsgUndoHowMany", "MsgUndoMovedPage", "MsgUndoPageUncommitted", "MsgUndoTooOld", "SpacesLinksMessage",
}

// pagesForLayers: what a layer above pages, below the doors, may name of
// pages beside pagesForDoors, by its folder (tests included); each name
// is on pagesNotForDoors. Content makes the wiki's Pages (content.New),
// holds it and builds its undo, changes and tag renames on pages'; spaces
// writes and moves a space's pages through it; the wiki holds the same
// Pages as its field and writes the getting started pages.
var pagesForLayers = map[string][]string{
	"internal/content": {"New", "Pages", "LinksLeft", "PageWrite", "PagesWrite", "Renames", "SplitSeen", "Uncommitted",
		"UndoAsk", "UndoBatch", "UndoPlan", "UploadPlan", "MsgPageChangedMeanwhile", "MsgPageNoHistory", "MsgTagRenameBadName",
		"MsgTagRenameMerges", "MsgTagRenameNewEmpty", "MsgTagRenameNoTag", "MsgTagRenameUnchanged", "MsgTagRenameWhich",
		"MsgTasksChangedMeanwhile", "MsgUndoAlreadyPages", "MsgUndoAlreadyPagesAndTasks", "MsgUndoChangedSince",
		"MsgUndoFileUnreadable", "MsgUndoHowMany", "MsgUndoMovedPage", "MsgUndoPageUncommitted", "MsgUndoTooOld", "SpacesLinksMessage"},
	"internal/spaces": {"ErrLogDetail", "ErrOrElse", "LinksLeft", "PageWrite", "PagesWrite", "UploadPlan", "UploadRefs",
		"MsgFolderDeleteUnread", "MsgFolderMoveNotYours", "MsgFolderMoveUnread"},
	"internal/wiki": {"Pages", "PageWrite", "PagesWrite", "WithLineAdded", "ImportInto", "BaseBytes", "BaseCount"},
}

// TestOnlyTheWikiMakesPages: no package of go/ but pages itself
// (go/internal/pages), tests included, names a name declared at package
// pages' top that pagesForDoors doesn't list, or, in a layer
// pagesForLayers names, that layer's list. The packages pages imports,
// itself or through others (found from its imports, not a list), can't
// import it back, but their external tests (package x_test) could: there
// no test file may import pages at all. Every other package, the wiki and
// content included, is type-checked with its tests (those of the tag
// faultpoints too, which both have) and a use is matched
// by the object it names, so a name of a door's own spelled the same
// doesn't count. What it doesn't see: a forwarder the wiki might declare
// again (var X = pages.New), which the doors would name as wiki.X;
// TestEveryPagesNameIsOnAList holds the lists themselves.
func TestOnlyTheWikiMakesPages(t *testing.T) {
	readTypedSource(t)
	shared := typedSource.im
	im := &internalImporter{t: t, pkgs: maps.Clone(shared.pkgs), std: shared.std,
		s: &source{fset: shared.s.fset, files: map[string]*ast.File{}, info: &types.Info{}}}
	pg := im.pkgs["zonewiki/internal/pages"]
	if pg == nil {
		t.Fatal("package pages wasn't read: the guard would pass whatever the source says")
	}
	allowed, forLayer := map[types.Object]bool{}, map[string]map[types.Object]bool{}
	for _, name := range pagesForDoors {
		allowed[pg.Scope().Lookup(name)] = true
	}
	for dir, names := range pagesForLayers {
		forLayer[dir] = map[types.Object]bool{}
		for _, name := range names {
			forLayer[dir][pg.Scope().Lookup(name)] = true
		}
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
	down(pg)
	found, uses := map[string][]string{}, 0
	var checked []string
	for _, dir := range goFolders(t) {
		if dir == "internal/pages" {
			continue
		}
		if dir == "internal/wiki" { // its tests import wikitest, which imports it: read apart (layerNamedInTheWiki)
			checked, uses = append(checked, dir), uses+layerNamedInTheWiki(t, pg, found, func(o types.Object) bool { return allowed[o] || forLayer[dir][o] })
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
					t.Fatalf("%s: %v: the guard can't tell whether it imports pages", file, err)
				}
				for _, imp := range f.Imports {
					if imp.Path.Value == `"zonewiki/internal/pages"` {
						t.Errorf("%s imports package pages, which its package lies below: test it from pages' tests, or from content's.", file)
					}
				}
			}
			checked = append(checked, dir)
			continue
		}
		info := checkLayerFolderWithTests(t, im, dir, "faultpoints") // content's and the wiki's fault points' tests too
		checked, uses = append(checked, dir), uses+len(info.Uses)
		for id, obj := range info.Uses {
			if f, ok := obj.(*types.Func); ok {
				obj = f.Origin()
			}
			if obj.Pkg() != pg || obj.Parent() != pg.Scope() || !obj.Exported() || allowed[obj] || forLayer[dir][obj] {
				continue
			}
			at := im.s.fset.Position(id.Pos())
			found[obj.Name()] = append(found[obj.Name()], fmt.Sprintf("%s:%d", at.Filename, at.Line))
		}
	}
	for _, dir := range []string{".", "internal/web", "internal/mcp", "internal/wiki", "internal/wiki/wikitest", "internal/content",
		"internal/spaces", "internal/news", "internal/search", "internal/shared", "internal/store"} {
		if !slices.Contains(checked, dir) {
			t.Fatalf("%s wasn't checked: the guard would pass whatever it says", dir)
		}
	}
	if uses == 0 {
		t.Fatal("no name was found used in the packages checked: the guard would pass whatever the source says")
	}
	for _, name := range slices.Sorted(maps.Keys(found)) {
		slices.Sort(found[name])
		t.Errorf("pages.%s is named outside pages (%s): only content makes the Pages and the wiki holds it, and a door names "+
			"of package pages only what pagesForDoors lists (pagesdoors_guard_test.go). Use the wiki's (wk.Pages), "+
			"or, if a door needs the name and it can't stand beside the wiki's caches, put it on pagesForDoors with why.",
			name, strings.Join(found[name], ", "))
	}
}

// layerNamedInTheWiki: TestOnlyTheWikiMakesPages (and
// TestOnlyTheWikiMakesShared) for the wiki (go/internal/wiki), whose tests
// can't be type-checked beside the packages read once (they import
// wikitest, which imports the wiki): its code by the objects
// readTypedSource found, its tests by each selector X on their import of
// the layer's package pg (pages.X, shared.X; which may not be a dot
// import: its names would be bare). Each name of pg that ok doesn't
// allow goes into found with its place; it answers how many uses it read.
func layerNamedInTheWiki(t *testing.T, pg *types.Package, found map[string][]string, ok func(types.Object) bool) int {
	t.Helper()
	s, _ := readTypedSource(t)
	uses := 0
	for id, obj := range s.info.Uses {
		at := s.fset.Position(id.Pos())
		if filepath.ToSlash(filepath.Dir(at.Filename)) != "internal/wiki" {
			continue
		}
		if uses++; obj.Pkg() == pg && obj.Parent() == pg.Scope() && obj.Exported() && !ok(obj) {
			found[obj.Name()] = append(found[obj.Name()], fmt.Sprintf("%s:%d", at.Filename, at.Line))
		}
	}
	tests, err := filepath.Glob("internal/wiki/*_test.go")
	if err != nil || len(tests) == 0 {
		t.Fatalf("the wiki's tests weren't found (%v): the guard would pass whatever they say", err)
	}
	fset := token.NewFileSet()
	for _, file := range tests {
		f, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatalf("%s: %v: the guard can't tell what it names of %s", file, err, pg.Name())
		}
		name := ""
		for _, imp := range f.Imports {
			if imp.Path.Value != strconv.Quote(pg.Path()) {
				continue
			}
			if name = pg.Name(); imp.Name != nil && imp.Name.Name == "." {
				t.Errorf("%s imports package %s with a dot, so the guard can't tell its names from the wiki's: import it by a name.", file, name)
			} else if imp.Name != nil {
				name = imp.Name.Name
			}
		}
		if name == "" {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, isSel := n.(*ast.SelectorExpr)
			if !isSel {
				return true
			}
			if x, isID := sel.X.(*ast.Ident); !isID || x.Name != name {
				return true
			}
			if uses++; ast.IsExported(sel.Sel.Name) && !ok(pg.Scope().Lookup(sel.Sel.Name)) {
				found[sel.Sel.Name] = append(found[sel.Sel.Name], fmt.Sprintf("%s:%d", file, fset.Position(sel.Pos()).Line))
			}
			return true
		})
	}
	return uses
}

// TestEveryPagesNameIsOnAList: each exported name at package pages' top
// is on pagesForDoors or on pagesNotForDoors, not on both, each name of
// the two is still declared there, and pagesForLayers lists only names of
// pagesNotForDoors. Without it a name exported later would be open to the
// doors, or a renamed one would drop out of the guard unseen.
func TestEveryPagesNameIsOnAList(t *testing.T) {
	readTypedSource(t)
	pg := typedSource.im.pkgs["zonewiki/internal/pages"]
	if pg == nil {
		t.Fatal("package pages wasn't read: the guard would pass whatever the source says")
	}
	listed := map[string]string{}
	for list, names := range map[string][]string{"pagesForDoors": pagesForDoors, "pagesNotForDoors": pagesNotForDoors} {
		for _, name := range names {
			if other, ok := listed[name]; ok {
				t.Errorf("%s is on %s and on %s: it is on one list once.", name, other, list)
			}
			if obj := pg.Scope().Lookup(name); obj == nil || !obj.Exported() {
				t.Errorf("%s lists %s, which package pages doesn't declare (exported): take it out, or name what it is now.", list, name)
			}
			listed[name] = list
		}
	}
	for _, dir := range slices.Sorted(maps.Keys(pagesForLayers)) {
		for _, name := range pagesForLayers[dir] {
			if listed[name] != "pagesNotForDoors" {
				t.Errorf("pagesForLayers[%q] lists %s, which isn't on pagesNotForDoors: list it there too, or take it out.", dir, name)
			}
		}
	}
	for _, name := range pg.Scope().Names() {
		if _, ok := listed[name]; ast.IsExported(name) && !ok {
			t.Errorf("package pages exports %s, which is on neither pagesForDoors nor pagesNotForDoors: put it on "+
				"pagesNotForDoors (only the wiki and content may name it), or, if a door needs it, on pagesForDoors with why.", name)
		}
	}
}
