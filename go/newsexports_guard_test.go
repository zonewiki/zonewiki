package main

import (
	"go/ast"
	"go/types"
	"path"
	"slices"
	"strings"
	"testing"
)

// newsNotUsedAbove: the exported names of package news (go/internal/news)
// that no file outside it but a test uses, in contentNotUsedAbove's form,
// each with why it is exported all the same.
var newsNotUsedAbove = map[string]string{
	"News.Kicked":      forWikisNewsTests,
	"ShownMention.Ago": forTheNewsTemplates, "ShownMention.Folder": forTheNewsTemplates, "ShownMention.Href": forTheNewsTemplates,
	"ShownMention.Note": movedAsTheyAre, "ShownMention.Said": forTheNewsTemplates, "ShownMention.Title": forTheNewsTemplates,
	"ShownMention.Told": forTheNewsTemplates, "ShownWatched.Ago": forTheNewsTemplates, "ShownWatched.At": forTheNewsTemplates,
	"ShownWatched.By": forTheNewsTemplates, "ShownWatched.Changes": forTheNewsTemplates,
	"ShownWatched.DiffHref": forTheNewsTemplates, "ShownWatched.Folder": forTheNewsTemplates,
	"ShownWatched.Href": forTheNewsTemplates, "ShownWatched.Slug": forTheNewsTemplates,
	"ShownWatched.Title": forTheNewsTemplates, "TellGroup.Name": forTheNewsTemplates, "TellGroup.Who": forTheNewsTemplates,
	"WatchedItem.Folder": forTheNewsTemplates, "WatchedItem.Href": forTheNewsTemplates,
	"WatchedItem.Key": forTheNewsTemplates, "WatchedItem.Label": forTheNewsTemplates,
	"TellRefusedError.Error": throughAnInterface,
	"digestSent.At":          keptInAFile, "digestSent.Day": keptInAFile,
	"TellRefusedError.Names": movedAsTheyAre, "digest.DueToday": movedAsTheyAre, "digest.Mentions": movedAsTheyAre,
	"digest.OlderMentions": movedAsTheyAre, "digest.OlderPages": movedAsTheyAre, "digest.OlderUpdates": movedAsTheyAre,
	"digest.Overdue": movedAsTheyAre, "digest.Pages": movedAsTheyAre, "digest.Updates": movedAsTheyAre,
	"digestPage.By": movedAsTheyAre, "digestPage.Slug": movedAsTheyAre, "digestTask.ID": movedAsTheyAre,
	"digestTask.Says": movedAsTheyAre, "digestTask.Title": movedAsTheyAre,
}

// Why an export of newsNotUsedAbove stays one.
const (
	forWikisNewsTests   = "the wiki's tests use it (settingstaken_test, newsstruct_test): a change of the settings kicks the morning's mail, seen without running its loop"
	forTheNewsTemplates = "the web's templates read it by its name (updates.html, changes.html, partials/page.html), of a type the doors name as news.X"
	movedAsTheyAre      = "a field news's own files alone read (the morning's mail, a mention's note in it, the refusal's Error), exported as it was in package wiki and moved as it was: unexporting it is a change of its own"
)

// TestEveryNewsExportIsUsedAbove: TestEveryContentExportIsUsedAbove for
// package news: each name it exports is used by a file outside
// go/internal/news that go build takes (the wiki's start and spaces,
// web, mcp, main), or is on newsNotUsedAbove with why. The wiki counts as above: TellCommit,
// KickDigests, TaskWritten and Mails, which only the wiki calls, pass here;
// who may call them is TestNewsHooksAreTheWikisAlone's.
func TestEveryNewsExportIsUsedAbove(t *testing.T) {
	s, _ := readTypedSource(t)
	checkExportsUsedAbove(t, s, s.news, "News", "internal/news", "newsNotUsedAbove", newsNotUsedAbove)
}

// newsWikiOnly: News's methods that the wiki's own hooks and spaces call
// (the store's commit and settings hooks, content's task hook, a space's
// ask to join) and no door: a door calling one would tell again, or tell
// past a refusal, what the hook already told once (a commit's mentions, a
// task's mail), wake the morning's mail at will, or take its kick away;
// and StartDigests, which main calls once: a second loop would look for
// the morning's mail beside the first.
var newsWikiOnly = []string{"TellCommit", "KickDigests", "Kicked", "TaskWritten", "Mails", "StartDigests"}

// newsHookRoutes: the other ways to news's hooks, by the package and type
// that declare them, each held wherever it is used outside its home
// folder (home "": everywhere): content's hooks (Tasks.Hooks, and its
// TaskWritten, which writes a task's mails with whatever author it is
// handed), and start's own hook functions, which NewWiki hands to the
// store and to content (a method of start's that calls one would be a door
// to it).
var newsHookRoutes = []struct{ pkg, typ, name, home string }{
	{"tasks", "Tasks", "Hooks", "internal/tasks"}, {"tasks", "Hooks", "TaskWritten", "internal/tasks"},
	{"wiki", "Wiki", "committed", ""}, {"wiki", "Wiki", "settingsTaken", ""}, {"wiki", "Wiki", "taskWritten", ""},
}

// TestNewsHooksAreTheWikisAlone: newsWikiOnly's methods are called outside
// package news, and newsHookRoutes are used outside their homes, only where
// they are today, function by function (a call through Wiki's embedding, a
// method value or expression, a field read or set, or a method of an
// interface of one of newsWikiOnly's names, which Wiki may stand behind).
// Not seen: a test file (the guards read none, so any test may call all of
// them), and a call by reflection (MethodByName with the name).
func TestNewsHooksAreTheWikisAlone(t *testing.T) {
	s, _ := readTypedSource(t)
	today := map[string]int{
		"internal/wiki/startup.go committed":     1, // TellCommit: the store's commit hook
		"internal/wiki/startup.go settingsTaken": 1, // KickDigests: the store's settings hook
		"internal/wiki/startup.go taskWritten":   1, // TaskWritten: content's task hook, start's forwarder
		"internal/spaces/spaceask.go AskToJoin":  1, // Mails: whether an owner gets the ask's mail
		"internal/wiki/wiki.go NewWiki":          2, // committed, settingsTaken handed to store.New
		"internal/wiki/wiki.go NewWikiIn":        2, // committed, settingsTaken handed to store.NewIn
		"internal/wiki/wiki.go assemble":         1, // taskWritten handed to content.New
		"internal/content/contentstruct.go New":  1, // Hooks.TaskWritten: only whether the hook handed in is nil, to refuse it (tasks' home is internal/tasks since V2)
		"main.go main":                           1, // StartDigests: the morning's mail's loop, started once
	}
	holdTo(t, nil, s.outside(nil, s.callsNewsWikiOnly()), today,
		"one of news's hooks ("+strings.Join(newsWikiOnly, ", ")+") or a way to them (Tasks.Hooks, Hooks.TaskWritten; start's committed, settingsTaken, taskWritten), which only the wiki's start and spaces, and main, reach",
		"Leave it to the hook that calls it (start's committed, settingsTaken, taskWritten, bound in NewWiki; spaces' AskToJoin; main, which starts the morning's mail once); a door asks news what it shows (WatchNewsFor, MentionsFor …), and tells through TellPage.")
}

// callsNewsWikiOnly: n reaches one of newsWikiOnly outside package news,
// or one of newsHookRoutes outside its home.
func (s *source) callsNewsWikiOnly() func(ast.Node) bool {
	if s.news == nil || s.news.Scope().Lookup("News") == nil {
		s.t.Fatal("package news or its type News wasn't read: the guard would find none of newsWikiOnly's uses")
	}
	objs := map[types.Object]string{}
	for _, name := range newsWikiOnly {
		obj, _, _ := types.LookupFieldOrMethod(types.NewPointer(s.news.Scope().Lookup("News").Type()), true, s.news, name)
		if obj == nil {
			s.t.Fatalf("newsWikiOnly names News.%s, which isn't there: the guard would find none of its uses. Name what it is now.", name)
		}
		objs[obj] = "internal/news"
	}
	for _, r := range newsHookRoutes {
		pkg := map[string]*types.Package{"tasks": s.tasks, "wiki": s.wiki}[r.pkg]
		var obj types.Object
		if pkg != nil && pkg.Scope().Lookup(r.typ) != nil {
			obj, _, _ = types.LookupFieldOrMethod(types.NewPointer(pkg.Scope().Lookup(r.typ).Type()), true, pkg, r.name)
		}
		if obj == nil {
			s.t.Fatalf("newsHookRoutes names %s.%s.%s, which isn't there: the guard would find none of its uses. Name what it is now.", r.pkg, r.typ, r.name)
		}
		objs[obj] = r.home
	}
	return func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok || s.info.Selections[sel] == nil {
			return false
		}
		obj, dir := s.info.Selections[sel].Obj(), path.Dir(s.fset.Position(n.Pos()).Filename)
		if home, ok := objs[obj]; ok {
			return dir != home
		}
		fn, ok := obj.(*types.Func)
		return ok && dir != "internal/news" && slices.Contains(newsWikiOnly, fn.Name()) && types.IsInterface(fn.Type().(*types.Signature).Recv().Type())
	}
}
