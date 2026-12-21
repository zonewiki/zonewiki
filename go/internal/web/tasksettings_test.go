package web

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// Where a task app's settings dialog writes is asked of what it writes:
// the page's embed of who may write the page, All tasks' of who owns the
// main space (bob, an admin: admins:owns), a list's own settings of who may manage the list; with
// none of them, there is no dialog.
func TestWhereAnEmbedsSettingsGo(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		wikitest.MustList(ph, t, wk, "alice", "gifts", true)
	})
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	embed := func(raw string, index int) wiki.TasksParams {
		p := tasksyntax.ParseTasksParams(raw)
		p.Src = &wiki.EmbedSrc{Index: index, Raw: raw}
		return p
	}
	onPage := embed("view=open", 0)
	if at := web(wk).embedSettingsFor(alice, onPage, "main/notes", wiki.ListInfo{}, false); at == nil || !at.Embed || at.Page != "main/notes" || at.Index != 0 || at.Raw != "view=open" || at.List != "" {
		t.Errorf("an embed on a page she may write: %+v", at)
	}
	if at := web(wk).embedSettingsFor(alice, onPage, layouttest.Own("bob", "notes"), wiki.ListInfo{}, false); at != nil {
		t.Errorf("an embed on a page she may not write: %+v", at)
	}
	all := embed("view=open", -1)
	wk.Store.Settings().Users["bob"].Role = people.RoleAdmin
	if at := web(wk).embedSettingsFor(alice, all, "", wiki.ListInfo{}, false); at != nil {
		t.Errorf("All tasks for who writes in the main space and doesn't own it: %+v", at)
	}
	if at := web(wk).embedSettingsFor(bob, all, "", wiki.ListInfo{}, false); at == nil || at.Embed || at.Mine || at.Raw != "view=open" || at.Index != -1 {
		t.Errorf("All tasks: %+v", at)
	}
	if at := web(wk).embedSettingsFor(asker.Asker{Name: "bob", ReadOnly: true}, all, "", wiki.ListInfo{}, false); at != nil {
		t.Errorf("All tasks for a connection that only reads: %+v", at)
	}
	gifts, ok := tasksyntax.ResolveList("private/gifts", wk.Tasks.TaskLists(alice))
	if !ok {
		t.Fatal("no list gifts")
	}
	at := web(wk).embedSettingsFor(alice, embed("list=gifts", 0), layouttest.Own("bob", "notes"), gifts, true)
	if at == nil || at.Embed || at.Index != -1 || at.List != gifts.Ref || !at.Home {
		t.Errorf("her own list, on a page she may not write: %+v", at)
	}
	if at := web(wk).embedSettingsFor(bob, embed("list=gifts", 0), layouttest.Own("alice", "notes"), gifts, true); at != nil {
		t.Errorf("her list for bob: %+v", at)
	}
}
