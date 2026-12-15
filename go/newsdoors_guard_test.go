package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"maps"
	"slices"
	"strings"
	"testing"
)

// newsForDoors: the names declared at package news' top that the doors
// (web, mcp, main, wikitest, search, and every other package not below
// news but the wiki) may name as news.X. They are the 9 names the wiki
// forwarded to them as wiki.X (newsnames.go, gone since Wiki holds its News
// as a named field), each used by a door: the types a door is handed or
// shows, the errors a door tells apart, the watched changes' address and
// a note told as a transfer writes it. News' methods and fields aren't
// listed: a door reaches them on the wiki's own News (wk.News.X), as it
// reached them as wk.X before.
var newsForDoors = []string{
	// Types a door is handed by the wiki's news, or shows.
	"ShownMention", "ShownWatched", "TellGroup", "TellRefusedError", "WatchedItem",
	// Errors a door tells apart, the watched changes' address.
	"ErrTellNobodyElse", "ErrTellNoneNamed", "WatchedHref",
	// A note as a tell says it (transferstate.go).
	"TellNote",
}

// newsNotForDoors: the rest of package news' exported top-level names,
// which only the wiki (and news' own code and tests, and spaces as
// newsForSpaces says) may name.
var newsNotForDoors = []string{
	// The constructor and the type: a door that made a News of its own
	// (news.New, or &news.News{}) would have a morning mail's state and a
	// kick of its own beside the wiki's, so it could send the morning mail
	// again. A door uses the wiki's, wk.News, without naming its type.
	"New", "News",
	// A mail's last line, which news' mails and spaces' ask's mail end with.
	"MailFooter",
}

// newsForSpaces: what package spaces, which is above news and handed the
// wiki's News in spaces.New, may name of news beside newsForDoors: the
// type of that News, and the mail footer its ask's mail ends with. Its
// tests may name news.New too: their wiki (spaceshelpers_test.go) is made
// as NewWiki makes the wiki's.
var newsForSpaces = []string{"News", "MailFooter"}

// TestOnlyTheWikiMakesNews: no package of go/ but the wiki
// (go/internal/wiki), news itself (go/internal/news) and the layers below
// news (which news imports, so they can't import it), tests included, names
// a name declared at package news' top that newsForDoors doesn't list;
// package spaces newsForSpaces' names too, and news.New in its tests. Each
// package is type-checked with its tests and a use is matched by the
// object it names, so a name of a door's own spelled the same doesn't
// count. What it doesn't see: a forwarder the wiki might declare again
// (var X = news.New), which the doors would name as wiki.X;
// TestEveryNewsNameIsOnAList holds the lists themselves.
func TestOnlyTheWikiMakesNews(t *testing.T) {
	readTypedSource(t)
	shared := typedSource.im
	im := &internalImporter{t: t, pkgs: maps.Clone(shared.pkgs), std: shared.std,
		s: &source{fset: shared.s.fset, files: map[string]*ast.File{}, info: &types.Info{}}}
	nws := im.pkgs["zonewiki/internal/news"]
	if nws == nil {
		t.Fatal("package news wasn't read: the guard would pass whatever the source says")
	}
	allowed, forSpaces := map[types.Object]bool{}, map[types.Object]bool{}
	for _, name := range newsForDoors {
		allowed[nws.Scope().Lookup(name)] = true
	}
	for _, name := range newsForSpaces {
		forSpaces[nws.Scope().Lookup(name)] = true
	}
	newsNew := nws.Scope().Lookup("New")
	found, uses := map[string][]string{}, 0
	var checked []string
	for _, dir := range goFolders(t) {
		if dir == "internal/wiki" || dir == "internal/news" || dir == "internal/content" || dir == "internal/shared" || dir == "internal/pages" ||
			dir == "internal/tasks" || dir == "internal/access" || dir == "internal/store" { // below news: not search, not spaces
			continue
		}
		info := checkLayerFolderWithTests(t, im, dir)
		checked, uses = append(checked, dir), uses+len(info.Uses)
		for id, obj := range info.Uses {
			if f, ok := obj.(*types.Func); ok {
				obj = f.Origin()
			}
			if obj.Pkg() != nws || obj.Parent() != nws.Scope() || !obj.Exported() || allowed[obj] {
				continue
			}
			at := im.s.fset.Position(id.Pos())
			if dir == "internal/spaces" && (forSpaces[obj] || obj == newsNew && strings.HasSuffix(at.Filename, "_test.go")) {
				continue
			}
			found[obj.Name()] = append(found[obj.Name()], fmt.Sprintf("%s:%d", at.Filename, at.Line))
		}
	}
	for _, dir := range []string{".", "internal/web", "internal/mcp", "internal/wiki/wikitest", "internal/search", "internal/spaces"} {
		if !slices.Contains(checked, dir) {
			t.Fatalf("%s wasn't checked: the guard would pass whatever it says", dir)
		}
	}
	if uses == 0 {
		t.Fatal("no name was found used in the packages checked: the guard would pass whatever the source says")
	}
	for _, name := range slices.Sorted(maps.Keys(found)) {
		slices.Sort(found[name])
		t.Errorf("news.%s is named outside the wiki (%s): only the wiki makes and holds the News, and a door names "+
			"of package news only what newsForDoors lists (newsdoors_guard_test.go). Use the wiki's (wk.News), "+
			"or, if a door needs the name and it can't mail or tell a second time, put it on newsForDoors with why.",
			name, strings.Join(found[name], ", "))
	}
}

// TestEveryNewsNameIsOnAList: each exported name at package news' top is
// on newsForDoors or on newsNotForDoors, not on both, each name of the two
// is still declared there, and newsForSpaces lists only names of
// newsNotForDoors. Without it a name exported later would be open to the
// doors, or a renamed one would drop out of the guard unseen.
func TestEveryNewsNameIsOnAList(t *testing.T) {
	readTypedSource(t)
	nws := typedSource.im.pkgs["zonewiki/internal/news"]
	if nws == nil {
		t.Fatal("package news wasn't read: the guard would pass whatever the source says")
	}
	listed := map[string]string{}
	for list, names := range map[string][]string{"newsForDoors": newsForDoors, "newsNotForDoors": newsNotForDoors} {
		for _, name := range names {
			if other, ok := listed[name]; ok {
				t.Errorf("%s is on %s and on %s: it is on one list once.", name, other, list)
			}
			if obj := nws.Scope().Lookup(name); obj == nil || !obj.Exported() {
				t.Errorf("%s lists %s, which package news doesn't declare (exported): take it out, or name what it is now.", list, name)
			}
			listed[name] = list
		}
	}
	for _, name := range newsForSpaces {
		if listed[name] != "newsNotForDoors" {
			t.Errorf("newsForSpaces lists %s, which isn't on newsNotForDoors: list it there too, or take it out.", name)
		}
	}
	for _, name := range nws.Scope().Names() {
		if _, ok := listed[name]; ast.IsExported(name) && !ok {
			t.Errorf("package news exports %s, which is on neither newsForDoors nor newsNotForDoors: put it on "+
				"newsNotForDoors (only the wiki may name it), or, if a door needs it, on newsForDoors with why.", name)
		}
	}
}
