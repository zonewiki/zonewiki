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

// sharedForDoors: the names declared at package shared's top that the
// doors (web, mcp, main, wikitest, and every other package not below
// shared) may name as shared.X. They are the 27 names the wiki forwarded
// to them as wiki.X (contentnames.go, gone since Wiki holds its Shared as
// a named field), and the two folders the start sets. Shared's methods and
// fields aren't listed: a door reaches them on the wiki's own Shared
// (wk.Shared.X), as it reached them as wk.X before.
var sharedForDoors = []string{
	// Types a door is handed or hands the wiki: the request (who asks, on
	// which client), a move's question, a page handed on, a doc of Help, a
	// mention, when a user saw a page, an upload's ticket and what was
	// seen of it, the watch file.
	"AskError", "Handed", "HelpDoc", "PageMention", "Req", "SeenAt", "UploadSeen", "UploadTicket", "Watched",
	// The page writes' lock held: a door takes it (wk.Shared.WithPagesLocked)
	// and hands the value to its handlers and tools (writesPages, the
	// tools' Write), which hand it on to what writes pages (tasks'
	// RestoreTasksOp, ImportTasksOp), a parameter of each.
	"PagesHeld",
	// The upload tickets' limits and prefix.
	"TicketLifetime", "TicketPrefix", "TicketsPerUser",
	// Pure functions: a question's yes and its digest, the docs and the
	// manual, the public files and their stamp, a folder's key and a
	// list's follow key, a file's time.
	"ConfirmValue", "ConfirmedDigest", "SplitConfirm", "DocsRoot", "HelpNameRE", "ManualPages", "ManualTopics", "ReadDoc",
	"FindPublic", "PublicFiles", "PublicStamp", "FolderKey", "InFolder", "ListFollowKey", "ModTime",
	// The folders the start and help's command set, and the browser code
	// built in, which the web's file tests swap (variables, which the wiki
	// never forwarded).
	"PublicDir", "DocsDir", "BuiltInPublic",
}

// sharedNotForDoors: the rest of package shared's exported top-level
// names, which only the layers sharedForLayers names (and shared's own
// code and tests) may name.
var sharedNotForDoors = []string{
	// The constructor and the type: a door that made a Shared of its own
	// (shared.New, or &shared.Shared{}) would have its own page writes'
	// lock (WithPagesLocked), upload tickets and watches beside the wiki's, so its
	// writes would race the wiki's under no common lock. A door uses the
	// wiki's, wk.Shared, without naming its type.
	"New", "Shared",
	// A landing's writes, files and places, as pages, tasks and content
	// land them: what goes before the writes, a file, one place's files,
	// what lands in one place, a list's pins apart.
	"FileLand", "FileWrites", "PinsApart", "PlaceFiles", "PlaceLanding", "TheirPlace",
	// The uploads and writes below the doors: a name with no file, two
	// files of the same bytes, a write refused for a cause not known.
	"ErrNoUpload", "PendingUnknown", "SameUploadBytes",
	// The watch file read, an ask to join a space kept in it, Updates'
	// mark read and its undo, a commit of one's own.
	"ReadWatched", "SpaceAsk", "MarkReadUndo", "OwnChange",
	// Words for a row of people, and the refusals' and questions' words
	// that pages, tasks, content and spaces say and their tests compare.
	"PeopleNamed", "MsgListsMadeInPart", "MsgListsNotSaved", "MsgMoveAskGain", "MsgMoveAskKept", "MsgMoveAskKeptMany",
	"MsgMoveAskSame", "MsgMovePages", "MsgNoList", "MsgPeopleCount", "MsgRenamePageUnreadable", "MsgRenamePagesUnlisted",
	// Zonewiki's public folder found beside a binary: shared's own tests.
	"PublicNear",
}

// sharedForLayers: what a layer above shared, below the doors, may name
// of shared beside sharedForDoors, by its folder, in its code and tests;
// each name is on sharedNotForDoors. Content makes the wiki's Shared
// (content.New), reads the watch file and lands files; pages and tasks
// are built on it (they embed the type) and land their writes through it;
// spaces says the moves' questions and keeps the asks to join; news puts
// back Updates' mark read; the wiki holds the Shared as its field.
var sharedForLayers = map[string][]string{
	"internal/content": {"New", "Shared", "FileLand", "FileWrites", "MsgRenamePageUnreadable", "MsgRenamePagesUnlisted", "ReadWatched"},
	"internal/news":    {"MarkReadUndo", "OwnChange"},
	"internal/pages":   {"Shared", "ErrNoUpload", "FileLand", "FileWrites", "PendingUnknown", "SameUploadBytes", "TheirPlace"},
	"internal/spaces": {"MsgMoveAskGain", "MsgMoveAskKept", "MsgMoveAskKeptMany", "MsgMoveAskSame", "MsgMovePages",
		"MsgPeopleCount", "PeopleNamed", "SpaceAsk"},
	"internal/tasks": {"Shared", "FileLand", "FileWrites", "MsgListsNotSaved", "MsgNoList", "MsgRenamePageUnreadable",
		"MsgRenamePagesUnlisted", "PendingUnknown", "PinsApart", "PlaceFiles", "PlaceLanding", "SameUploadBytes"},
	"internal/wiki": {"Shared", "MsgNoList"},
}

// sharedForLayerTests: what a layer's tests may name of shared beside
// sharedForLayers, by its folder: pages' and tasks' tests make a Shared of
// their own test store (shared.New), as content.New does, and tasks'
// compare a message.
var sharedForLayerTests = map[string][]string{
	"internal/pages": {"New"},
	"internal/tasks": {"New", "MsgListsMadeInPart"},
}

// TestOnlyTheWikiMakesShared: no package of go/ but shared itself
// (go/internal/shared), tests included, names a name declared at package
// shared's top that sharedForDoors doesn't list, or, in a layer
// sharedForLayers names, that layer's list (its tests also
// sharedForLayerTests'). shared.New is on no list of a door's: only
// content makes the Shared. The packages shared imports, itself or through
// others (found from its imports, not a list), can't import it back, but
// their external tests (package x_test) could: there no test file may
// import shared at all. Every other package, the wiki and content
// included, is type-checked with its tests (those of the tag faultpoints
// too) and a use is matched by the object it names, so a name of a door's
// own spelled the same doesn't count; the wiki's tests are read by syntax
// (layerNamedInTheWiki). What it doesn't see: a forwarder the wiki might
// declare again (var X = shared.New), which the doors would name as
// wiki.X; TestEverySharedNameIsOnAList holds the lists themselves.
func TestOnlyTheWikiMakesShared(t *testing.T) {
	readTypedSource(t)
	typed := typedSource.im
	im := &internalImporter{t: t, pkgs: maps.Clone(typed.pkgs), std: typed.std,
		s: &source{fset: typed.s.fset, files: map[string]*ast.File{}, info: &types.Info{}}}
	sh := im.pkgs["zonewiki/internal/shared"]
	if sh == nil {
		t.Fatal("package shared wasn't read: the guard would pass whatever the source says")
	}
	lookup := func(names []string) map[types.Object]bool {
		objs := map[types.Object]bool{}
		for _, name := range names {
			objs[sh.Scope().Lookup(name)] = true
		}
		return objs
	}
	allowed := lookup(sharedForDoors)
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
	down(sh)
	found, uses := map[string][]string{}, 0
	var checked []string
	for _, dir := range goFolders(t) {
		if dir == "internal/shared" {
			continue
		}
		forLayer, forTests := lookup(sharedForLayers[dir]), lookup(sharedForLayerTests[dir])
		if dir == "internal/wiki" { // its tests import wikitest, which imports it: read apart
			checked, uses = append(checked, dir), uses+layerNamedInTheWiki(t, sh, found, func(o types.Object) bool { return allowed[o] || forLayer[o] })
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
					t.Fatalf("%s: %v: the guard can't tell whether it imports shared", file, err)
				}
				for _, imp := range f.Imports {
					if imp.Path.Value == `"zonewiki/internal/shared"` {
						t.Errorf("%s imports package shared, which its package lies below: test it from shared's tests.", file)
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
			if obj.Pkg() != sh || obj.Parent() != sh.Scope() || !obj.Exported() || allowed[obj] || forLayer[obj] {
				continue
			}
			at := im.s.fset.Position(id.Pos())
			if forTests[obj] && strings.HasSuffix(at.Filename, "_test.go") {
				continue
			}
			found[obj.Name()] = append(found[obj.Name()], fmt.Sprintf("%s:%d", at.Filename, at.Line))
		}
	}
	for _, dir := range []string{".", "internal/web", "internal/mcp", "internal/wiki", "internal/wiki/wikitest", "internal/content",
		"internal/pages", "internal/tasks", "internal/spaces", "internal/news", "internal/search", "internal/store", "internal/access"} {
		if !slices.Contains(checked, dir) {
			t.Fatalf("%s wasn't checked: the guard would pass whatever it says", dir)
		}
	}
	if uses == 0 {
		t.Fatal("no name was found used in the packages checked: the guard would pass whatever the source says")
	}
	for _, name := range slices.Sorted(maps.Keys(found)) {
		slices.Sort(found[name])
		t.Errorf("shared.%s is named outside shared (%s): only content makes the Shared and the wiki holds it, and a door names "+
			"of package shared only what sharedForDoors lists (shareddoors_guard_test.go). Use the wiki's (wk.Shared), "+
			"or, if a door needs the name and it can't stand beside the wiki's locks and tickets, put it on sharedForDoors with why.",
			name, strings.Join(found[name], ", "))
	}
}

// TestEverySharedNameIsOnAList: each exported name at package shared's top
// is on sharedForDoors or on sharedNotForDoors, on one only, each name of
// the two is still declared there, and sharedForLayers and
// sharedForLayerTests list only names of sharedNotForDoors. Without it a
// name exported later would be open to the doors, or a renamed one would
// drop out of the guard unseen.
func TestEverySharedNameIsOnAList(t *testing.T) {
	readTypedSource(t)
	sh := typedSource.im.pkgs["zonewiki/internal/shared"]
	if sh == nil {
		t.Fatal("package shared wasn't read: the guard would pass whatever the source says")
	}
	listed := map[string]string{}
	lists := map[string][]string{"sharedForDoors": sharedForDoors, "sharedNotForDoors": sharedNotForDoors}
	for _, list := range slices.Sorted(maps.Keys(lists)) {
		for _, name := range lists[list] {
			if other, ok := listed[name]; ok {
				t.Errorf("%s is on %s and on %s: it is on one list once.", name, other, list)
			}
			if obj := sh.Scope().Lookup(name); obj == nil || !obj.Exported() {
				t.Errorf("%s lists %s, which package shared doesn't declare (exported): take it out, or name what it is now.", list, name)
			}
			listed[name] = list
		}
	}
	extra := map[string][]string{}
	for dir, names := range sharedForLayers {
		extra["sharedForLayers["+dir+"]"] = names
	}
	for dir, names := range sharedForLayerTests {
		extra["sharedForLayerTests["+dir+"]"] = names
	}
	for _, list := range slices.Sorted(maps.Keys(extra)) {
		for _, name := range extra[list] {
			if listed[name] != "sharedNotForDoors" {
				t.Errorf("%s lists %s, which isn't on sharedNotForDoors: list it there too, or take it out.", list, name)
			}
		}
	}
	for _, name := range sh.Scope().Names() {
		if _, ok := listed[name]; ast.IsExported(name) && !ok {
			t.Errorf("package shared exports %s, which is on neither sharedForDoors nor sharedNotForDoors: put it on "+
				"sharedNotForDoors (only the layers sharedForLayers names may name it), or, if a door needs it, on sharedForDoors with why.", name)
		}
	}
}
