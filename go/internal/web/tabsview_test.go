package web

import (
	"encoding/json"
	"html"
	"regexp"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// tabsViewButtons: the tab buttons of a task app's HTML, each as
// "name|filter|own" ("name|open" for Open), in order.
func tabsViewButtons(h string) []string {
	var out []string
	for _, m := range regexp.MustCompile(`<button type="button" role="tab" ([^>]*)>([^<]*)</button>`).FindAllStringSubmatch(h, -1) {
		name := html.UnescapeString(m[2])
		if strings.Contains(m[1], `data-view="open"`) {
			out = append(out, name+"|open")
			continue
		}
		f := regexp.MustCompile(`data-tab-filter="([^"]*)"`).FindStringSubmatch(m[1])
		own := ""
		if strings.Contains(m[1], `data-tab-own="1"`) {
			own = "|own"
		}
		out = append(out, name+"|"+html.UnescapeString(f[1])+own)
	}
	return out
}

// tabsViewAttr: the value of the attribute name in h, and whether it is there.
func tabsViewAttr(h, name string) (string, bool) {
	m := regexp.MustCompile(` ` + name + `="([^"]*)"`).FindStringSubmatch(h)
	if m == nil {
		return "", false
	}
	return html.UnescapeString(m[1]), true
}

// tabsViewSave: set s of who's tabs saved as tabs ("name=filter", the
// first one Open's name when s isn't one's own).
func tabsViewSave(t *testing.T, wk *wiki.Wiki, who asker.Asker, s tasksyntax.TabSet, tabs ...string) {
	t.Helper()
	var set []tasksyntax.TaskTab
	for i, tab := range tabs {
		name, filter, _ := strings.Cut(tab, "=")
		set = append(set, tasksyntax.TaskTab{Name: name, Filter: filter, Open: i == 0 && s != tasksyntax.OwnAllTabs})
	}
	owner := wk.Tasks.InboxOwner(who)
	if s == tasksyntax.SharedAllTabs {
		owner = taskmodel.SharedOwner()
	}
	was := tasksyntax.TabsIn(wk.Access.TaskFiles.ReadLists(owner), s, "")
	if err := wk.Tasks.SetTabs(who, s, was, set); err != nil {
		t.Fatal(err)
	}
}

// My tasks shows the user's saved set, the filter tabs counted from 0,
// with the set's text and whose it is for the settings' save; an embed of
// a list shows the default, with no set to save.
func TestMyTasksShowsItsSavedTabs(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	alice := access.AsUser("alice")
	tabsViewSave(t, wk, alice, tasksyntax.MineTabs, "Backlog", "Now=by:today", "Next 2 days=by:+1 #work")
	sv := web(wk)
	h := sv.buildTasksEmbed(&shared.Req{User: alice}, wk.Tasks.MineParams(alice), 0, false, "", "", "")
	if got := tabsViewButtons(h); strings.Join(got, ",") != "Backlog|open,Now|by:today,Next 2 days|by:+1 #work" {
		t.Errorf("tabs: %q", got)
	}
	if !strings.Contains(h, `data-tab="1"`) || strings.Contains(h, `data-tab="2"`) {
		t.Errorf("the filter tabs aren't counted from 0:\n%s", h)
	}
	if whose, _ := tabsViewAttr(h, "data-tabs-whose"); whose != "mine" {
		t.Errorf("whose: %q", whose)
	}
	if raw, _ := tabsViewAttr(h, "data-tabs-mine"); raw != string(tasksyntax.EncodeTabs(wk.Tasks.TabsOf(alice, tasksyntax.MineTabs), 4)) || !strings.Contains(raw, `"Next 2 days"`) {
		t.Errorf("mine's text: %q", raw)
	}
	list := tasksyntax.ParseTasksParams("list=x")
	h = sv.buildTasksEmbed(&shared.Req{User: alice}, list, 0, false, "", "", "")
	if got := tabsViewButtons(h); strings.Join(got, ",") != "Open|open" {
		t.Errorf("a list's tabs: %q", got)
	}
	for _, a := range []string{"data-tabs-whose", "data-tabs-mine", "data-tabs-shared", "data-tabs-own"} {
		if _, ok := tabsViewAttr(h, a); ok {
			t.Errorf("a list has %s", a)
		}
	}
}

// All tasks shows everyone's tabs, then the user's own, one of theirs
// taking the place of everyone's of its name; who doesn't see the main
// space (a connection not given it, a visitor) gets none of everyone's,
// not even a name, and the default in their place.
func TestAllTasksMergesEveryonesTabsWithOnesOwn(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	wk.Store.Settings().Users["bob"].Role = people.RoleAdmin
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	tabsViewSave(t, wk, bob, tasksyntax.SharedAllTabs, "Everything", "Due soon=due:<+3", "Team secret=#hush")
	tabsViewSave(t, wk, alice, tasksyntax.OwnAllTabs, "Mine first=@me", "due soon=due:today")
	sv := web(wk)
	all := func(who asker.Asker) string {
		return sv.buildTasksEmbed(&shared.Req{User: who}, sv.wk.Tasks.AllParams(who), 0, false, "", "", "")
	}
	h := all(alice)
	if got := tabsViewButtons(h); strings.Join(got, ",") != "Everything|open,due soon|due:today|own,Team secret|#hush,Mine first|@me|own" {
		t.Errorf("alice's All tasks: %q", got)
	}
	// Her due soon stands in everyone's place (Over), Mine first after them.
	if over := regexp.MustCompile(`data-tab-over="1"[^>]*>([^<]*)<`).FindAllStringSubmatch(h, -1); len(over) != 1 || over[0][1] != "due soon" {
		t.Errorf("alice's tabs in everyone's place: %q", over)
	}
	whose, _ := tabsViewAttr(h, "data-tabs-whose")
	shared, hasShared := tabsViewAttr(h, "data-tabs-shared")
	own, _ := tabsViewAttr(h, "data-tabs-own")
	if whose != "own" || !hasShared || !strings.Contains(shared, "Team secret") || !strings.Contains(own, "Mine first") {
		t.Errorf("alice: whose %q, shared %q, own %q", whose, shared, own)
	}
	h = all(bob)
	if whose, _ := tabsViewAttr(h, "data-tabs-whose"); whose != "own shared" {
		t.Errorf("bob, who sets All tasks: whose %q", whose)
	}
	if own, _ := tabsViewAttr(h, "data-tabs-own"); own != "[]" {
		t.Errorf("bob's own, none: %q", own)
	}
	narrowed := asker.Asker{Name: "alice", OnlySpaces: true}
	for _, c := range []struct {
		who  asker.Asker
		want string
	}{
		{narrowed, "Open|open,Mine first|@me|own,due soon|due:today|own"},
		{asker.User(store.Visitor), "Open|open"},
	} {
		who, want := c.who, c.want
		h := all(who)
		if got := tabsViewButtons(h); strings.Join(got, ",") != want {
			t.Errorf("%+v: %q", who, got)
		}
		for _, secret := range []string{"Team secret", "#hush", "Everything", "data-tabs-shared"} {
			if strings.Contains(h, secret) {
				t.Errorf("%+v sees %q", who, secret)
			}
		}
	}
	if whose, _ := tabsViewAttr(all(narrowed), "data-tabs-whose"); whose != "own" {
		t.Errorf("narrowed: whose %q", whose)
	}
	if _, ok := tabsViewAttr(all(asker.User(store.Visitor)), "data-tabs-own"); ok {
		t.Error("a visitor has own tabs")
	}
}

// data-tabs-whose offers a set exactly where its save would pass
// (TabsRefused): not to a read-only connection, nor My tasks' to one with
// no own registry, who is shown the default and no set to save.
func TestTabsWhoseIsWhatASavePasses(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	wk.Store.Settings().Users["bob"].Role = people.RoleAdmin
	sv := web(wk)
	render := func(who asker.Asker, params wiki.TasksParams) string {
		return sv.buildTasksEmbed(&shared.Req{User: who}, params, 0, false, "", "", "")
	}
	for _, c := range []struct {
		who       asker.Asker
		mine, all string
	}{
		{access.AsUser("alice"), "mine", "own"},
		{asker.Asker{Name: "alice", ReadOnly: true}, "", ""},
		{asker.Asker{Name: "alice", NoPrivate: true}, "", ""},
		{asker.Asker{Name: "alice", OnlySpaces: true}, "mine", "own"},
		{access.AsUser("bob"), "mine", "own shared"},
		{asker.Asker{Name: "bob", ReadOnly: true}, "", ""},
		{asker.User(store.Visitor), "", ""},
	} {
		mine, all := render(c.who, wk.Tasks.MineParams(c.who)), render(c.who, sv.wk.Tasks.AllParams(c.who))
		gotMine, _ := tabsViewAttr(mine, "data-tabs-whose")
		gotAll, _ := tabsViewAttr(all, "data-tabs-whose")
		if gotMine != c.mine || gotAll != c.all {
			t.Errorf("%+v: My tasks %q, All tasks %q", c.who, gotMine, gotAll)
		}
		if _, ok := tabsViewAttr(mine, "data-tabs-mine"); ok != (wk.Access.PrivateFolder(c.who) != "" && !c.who.NoPrivate) {
			t.Errorf("%+v: data-tabs-mine %v", c.who, ok)
		}
	}
}

// A [[tasks: list=mine]] box on a page draws the viewer's own My tasks tabs,
// as /tasks?list=mine does, and offers them to save as that page does: each
// viewer theirs, never the page's writer's nor another viewer's; one with
// no saved set the default (from My tasks' old labels where he has them), and one with no own registry the default with
// nothing to save. view= naming a tab of the drawn set opens on it.
func TestMineTabsEmbedDrawsEachViewersOwn(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob", "carol", "dave")
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	tabsViewSave(t, wk, alice, tasksyntax.MineTabs, "Backlog", "Now=by:today")
	tabsViewSave(t, wk, bob, tasksyntax.MineTabs, "Inbox zero", "Calls=#call", "Soon=by:+2")
	// dave has no saved set, only My tasks' old labels, which nothing reads:
	// his default is Open alone.
	dave := access.AsUser("dave")
	reg := wk.Access.TaskFiles.ReadLists(wk.Tasks.InboxOwner(dave))
	reg.Mine = map[string]string{"labels": "Heap,Daily", "limit": "5"}
	if _, err := storetest.PendingListsLanded(wk.Access.TaskFiles, wk.Tasks.InboxOwner(dave), reg); err != nil {
		t.Fatal(err)
	}
	sv := web(wk)
	for _, c := range []struct {
		who         asker.Asker
		tabs, whose string
	}{
		{alice, "Backlog|open,Now|by:today", "mine"},
		{bob, "Inbox zero|open,Calls|#call,Soon|by:+2", "mine"},
		{access.AsUser("carol"), "Open|open", "mine"},
		{dave, "Open|open", "mine"},
		{asker.Asker{Name: "bob", NoPrivate: true}, "Open|open", ""},
	} {
		_, embeds := sv.processTasksEmbeds(&shared.Req{User: c.who}, "[[tasks: list=mine view=Soon]]", "index", true)
		h := embeds[0].html
		if got := strings.Join(tabsViewButtons(h), ","); got != c.tabs {
			t.Errorf("%+v: tabs %q", c.who, got)
		}
		if whose, _ := tabsViewAttr(h, "data-tabs-whose"); whose != c.whose {
			t.Errorf("%+v: whose %q", c.who, whose)
		}
		if mine, ok := tabsViewAttr(h, "data-tabs-mine"); ok != (c.whose != "") || ok && mine != string(tasksyntax.EncodeTabs(wk.Tasks.TabsOf(c.who, tasksyntax.MineTabs), 4)) {
			t.Errorf("%+v: data-tabs-mine %v %q", c.who, ok, mine)
		}
		if view, _ := tabsViewAttr(h, "data-init-view"); (view == "Soon") != (c.who.Name == "bob" && c.whose != "") {
			t.Errorf("%+v: view=Soon opens on %q", c.who, view)
		}
	}
}

// The Inbox draws the user's inbox_tabs, Open alone until one is saved,
// on /tasks?list=inbox and in a list=inbox embed alike, saved as
// data-tabs-whose "inbox" says; an embed of All tasks on a page draws All
// tasks' stored sets (everyone's, then one's own), not the default.
func TestTabsViewInboxAndAllTasksEmbed(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	wk.Store.Settings().Users["bob"].Role = people.RoleAdmin
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	sv := web(wk)
	rq := &shared.Req{User: alice}
	inbox := sv.wk.Tasks.InboxParams(alice)
	if got := tabsViewButtons(sv.buildTasksEmbed(rq, inbox, 0, false, "", "", "")); strings.Join(got, ",") != "Open|open" {
		t.Errorf("the Inbox unsaved: %q", got)
	}
	tabsViewSave(t, wk, alice, tasksyntax.InboxTabs, "Captured", "Soon=by:+7")
	h := sv.buildTasksEmbed(rq, sv.wk.Tasks.InboxParams(alice), 0, false, "", "", "")
	_, embeds := sv.processTasksEmbeds(rq, "[[tasks: list=inbox]]", "index", true)
	for where, h := range map[string]string{"/tasks?list=inbox": h, "a list=inbox embed": embeds[0].html} {
		if got := tabsViewButtons(h); strings.Join(got, ",") != "Captured|open,Soon|by:+7" {
			t.Errorf("%s: tabs %q", where, got)
		}
		if whose, _ := tabsViewAttr(h, "data-tabs-whose"); whose != "inbox" {
			t.Errorf("%s: whose %q", where, whose)
		}
	}
	if v := sv.tabsOf(rq, sv.wk.Tasks.InboxParams(alice), wiki.ListInfo{}, false); v.Inbox != string(tasksyntax.EncodeTabs(wk.Tasks.TabsOf(alice, tasksyntax.InboxTabs), 4)) || v.Mine != "" {
		t.Errorf("the Inbox's set to save: %+v", v)
	}
	if got := tabsViewButtons(sv.buildTasksEmbed(&shared.Req{User: bob}, sv.wk.Tasks.InboxParams(bob), 0, false, "", "", "")); strings.Join(got, ",") != "Open|open" {
		t.Errorf("bob sees alice's Inbox tabs: %q", got)
	}
	tabsViewSave(t, wk, bob, tasksyntax.SharedAllTabs, "Everything", "Team=#team")
	tabsViewSave(t, wk, alice, tasksyntax.OwnAllTabs, "Mine=@me")
	_, embeds = sv.processTasksEmbeds(rq, "[[tasks: tag=work]]", "index", true)
	if got := tabsViewButtons(embeds[0].html); strings.Join(got, ",") != "Everything|open,Team|#team,Mine|@me|own" {
		t.Errorf("an embed of All tasks: %q", got)
	}
}

// listTabsViewSet gives the list name of owner the shared set shared (its
// entry's "tabs", as JSON text) and the settings set, when not nil.
func listTabsViewSet(t *testing.T, wk *wiki.Wiki, owner taskmodel.Owner, name, shared string, set map[string]string) {
	t.Helper()
	reg := wk.Access.TaskFiles.ReadLists(owner)
	l := reg.Find(name)
	if l == nil {
		t.Fatalf("no list %s", name)
	}
	if l.Extra == nil {
		l.Extra = map[string]json.RawMessage{}
	}
	if shared != "" {
		l.Extra["tabs"] = json.RawMessage(shared)
	}
	for k, v := range set {
		l.Settings[k] = v
	}
	if _, err := storetest.PendingListsLanded(wk.Access.TaskFiles, owner, reg); err != nil {
		t.Fatal(err)
	}
}

// listTabsViewOwn gives user their own tabs of the list ref ("name=filter").
func listTabsViewOwn(t *testing.T, wk *wiki.Wiki, user, ref string, tabs ...string) {
	t.Helper()
	var set []tasksyntax.TaskTab
	for _, tab := range tabs {
		name, filter, _ := strings.Cut(tab, "=")
		set = append(set, tasksyntax.TaskTab{Name: name, Filter: filter})
	}
	owner := taskmodel.UserOwner(user)
	reg := wk.Access.TaskFiles.ReadLists(owner)
	if err := tasksyntax.SetOwnListTabs(reg, ref, set); err != nil {
		t.Fatal(err)
	}
	if _, err := storetest.PendingListsLanded(wk.Access.TaskFiles, owner, reg); err != nil {
		t.Fatal(err)
	}
}

// listTabsViewSetup: a wiki where bob (admin) manages the shared list team,
// which alice, carol (a viewer) and bob see, with its shared set, alice's
// and bob's own tabs of it; and alice's private list journal with a set.
func listTabsViewSetup(t *testing.T) (*wiki.Wiki, *Server) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob", "carol")
	wk.Store.Settings().Users["bob"].Role = people.RoleAdmin
	wk.Store.Settings().Users["carol"].Role = people.RoleViewer
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		wikitest.TeamList(ph, t, wk, "bob")
		wikitest.MustList(ph, t, wk, "alice", "journal", true)
	})
	listTabsViewSet(t, wk, taskmodel.SharedOwner(), "team", `[{"name": "Open", "open": "1"}, {"name": "Due soon", "filter": "due:<+3"}, {"name": "Team secret", "filter": "#hush"}]`, nil)
	listTabsViewSet(t, wk, taskmodel.UserOwner("alice"), "journal", `[{"name": "Open", "open": "1"}, {"name": "Diary", "filter": "#diary"}]`, nil)
	listTabsViewOwn(t, wk, "alice", "team", "Mine first=@me", "due soon=#alicedue")
	listTabsViewOwn(t, wk, "bob", "team", "Bob only=#bobsecret")
	return wk, web(wk)
}

// listTabsViewOf: the task app of the list ref as rq's user's list page
// draws it (embed false), or a list= embed on a page; the defaults' params
// where they don't see it.
func listTabsViewOf(sv *Server, rq *shared.Req, ref string, embed bool) string {
	params := tasksyntax.ParseTasksParams("list=" + ref)
	if l, ok := tasksyntax.ResolveList(ref, sv.wk.Tasks.TaskListsFor(rq)); ok {
		params = l.Params
		if embed {
			on := tasksyntax.ParseTasksParams("list=" + ref + " tag=x")
			on.Src = &wiki.EmbedSrc{Index: 0, Raw: "list=" + ref + " tag=x"}
			params = listEmbedParams(l, on)
		}
	}
	return sv.buildTasksEmbed(rq, params, 0, false, "", "", "")
}

// A list's page and a list= embed draw its shared set, then the viewer's
// own tabs of it marked as All tasks marks them; data-tabs-list names it,
// data-tabs-whose says what the saves allow (own: who may write their own
// registry; shared: who manages it). One user's own tabs reach no one else.
func TestAListDrawsItsTabsThenOnesOwn(t *testing.T) {
	_, sv := listTabsViewSetup(t)
	for _, c := range []struct {
		who          asker.Asker
		tabs, whose  string
		own, secrets string
	}{
		{access.AsUser("alice"), "Open|open,due soon|#alicedue|own,Team secret|#hush,Mine first|@me|own", "own", "Mine first", "Bob only,#bobsecret"},
		{access.AsUser("bob"), "Open|open,Due soon|due:<+3,Team secret|#hush,Bob only|#bobsecret|own", "own shared", "Bob only", "Mine first,@me,#alicedue"},
		{access.AsUser("carol"), "Open|open,Due soon|due:<+3,Team secret|#hush", "", "", "Mine first,Bob only,#bobsecret,@me"},
		{asker.Asker{Name: "alice", ReadOnly: true}, "Open|open,due soon|#alicedue|own,Team secret|#hush,Mine first|@me|own", "", "Mine first", "Bob only"},
		// Not given her private place: none of her own tabs.
		{asker.Asker{Name: "alice", NoPrivate: true}, "Open|open,Due soon|due:<+3,Team secret|#hush", "", "", "Mine first,Bob only,data-tabs-own"},
		{asker.Asker{Name: "bob", NoPrivate: true}, "Open|open,Due soon|due:<+3,Team secret|#hush", "shared", "", "Mine first,Bob only,data-tabs-own"},
	} {
		for _, embed := range []bool{false, true} {
			h := listTabsViewOf(sv, &shared.Req{User: c.who}, "team", embed)
			if got := strings.Join(tabsViewButtons(h), ","); got != c.tabs {
				t.Errorf("%+v (embed %v): %q", c.who, embed, got)
			}
			// alice's own "due soon" stands in place of the shared "Due soon": marked over it.
			over, wantOver := regexp.MustCompile(`data-tab-over="1"[^>]*>([^<]*)<`).FindAllStringSubmatch(h, -1), strings.Contains(c.tabs, "due soon|")
			if wantOver != (len(over) == 1) || len(over) > 1 || wantOver && over[0][1] != "due soon" {
				t.Errorf("%+v (embed %v): over %q", c.who, embed, over)
			}
			list, _ := tabsViewAttr(h, "data-tabs-list")
			whose, _ := tabsViewAttr(h, "data-tabs-whose")
			own, _ := tabsViewAttr(h, "data-tabs-own")
			shared, _ := tabsViewAttr(h, "data-tabs-shared")
			if list != "team" || whose != c.whose || !strings.Contains(own, c.own) || !strings.Contains(shared, `"Due soon"`) {
				t.Errorf("%+v (embed %v): list %q, whose %q, own %q, shared %q", c.who, embed, list, whose, own, shared)
			}
			for _, s := range strings.Split(c.secrets, ",") {
				if strings.Contains(h, s) {
					t.Errorf("%+v (embed %v) is shown %q", c.who, embed, s)
				}
			}
		}
	}
}

// A private list's tabs are the list's alone (a new tab asks no Just me /
// Everyone there): data-tabs-whose holds shared, never own, and own tabs of
// it stored before (from before it was made private) aren't drawn, on
// /tasks or in an embed. That ListTabs leaves them out and SetOwnListTabs
// refuses is internal/tasks' (TestOwnListTabsOfAPrivateList).
func TestAPrivateListsTabsAreTheListsAlone(t *testing.T) {
	wk, sv := listTabsViewSetup(t)
	listTabsViewOwn(t, wk, "alice", "private/journal", "Stale=#stale")
	alice := access.AsUser("alice")
	for _, embed := range []bool{false, true} {
		h := listTabsViewOf(sv, &shared.Req{User: alice}, "private/journal", embed)
		whose, _ := tabsViewAttr(h, "data-tabs-whose")
		if _, own := tabsViewAttr(h, "data-tabs-own"); whose != "shared" || own || strings.Contains(h, "Stale") {
			t.Errorf("alice's private list (embed %v): whose %q, own tabs drawn %v", embed, whose, own || strings.Contains(h, "Stale"))
		}
	}
}

// A list's tabs reach only who sees it: another user's private list, a
// visitor, a list sharing mode hides (noshare) draw the defaults, no name
// or filter of its sets and no data-tabs-list; a registry of one's own that
// can't be read draws none of one's own tabs, and never another's.
func TestAListsTabsReachOnlyItsSeers(t *testing.T) {
	wk, sv := listTabsViewSetup(t)
	for _, c := range []struct {
		name string
		rq   *shared.Req
		ref  string
	}{
		{"bob, alice's private list", &shared.Req{User: access.AsUser("bob")}, "private/journal"},
		{"bob, alice's private list by her name", &shared.Req{User: access.AsUser("bob")}, "alice/journal"},
		{"a visitor", &shared.Req{User: asker.User(store.Visitor)}, "team"},
	} {
		h := listTabsViewOf(sv, c.rq, c.ref, false)
		for _, s := range []string{"Diary", "#diary", "Team secret", "#hush", "Mine first", "Bob only", "data-tabs-list", "data-tabs-whose"} {
			if strings.Contains(h, s) {
				t.Errorf("%s: shown %q", c.name, s)
			}
		}
	}
	if h := listTabsViewOf(sv, &shared.Req{User: access.AsUser("alice")}, "private/journal", false); !strings.Contains(h, "Diary") {
		t.Error("alice doesn't see her own list's tabs")
	}
	listTabsViewSet(t, wk, taskmodel.SharedOwner(), "team", "", map[string]string{"noshare": "1"})
	for _, embed := range []bool{false, true} {
		h := listTabsViewOf(sv, &shared.Req{User: access.AsUser("alice"), Sharing: true}, "team", embed)
		if got := strings.Join(tabsViewButtons(h), ","); got != "Open|open" {
			t.Errorf("sharing mode, a noshare list (embed %v): %q", embed, got)
		}
		for _, s := range []string{"Team secret", "#hush", "Mine first", "data-tabs-list", "data-tabs-whose", "data-tabs-shared", "data-tabs-own"} {
			if strings.Contains(h, s) {
				t.Errorf("sharing mode (embed %v): shown %q", embed, s)
			}
		}
	}
	suiteByHand(t, wk, wk.Access.TaskFiles.ListsPath(taskmodel.UserOwner("alice")), "{not json")
	h := listTabsViewOf(sv, &shared.Req{User: access.AsUser("alice")}, "team", false)
	if got := strings.Join(tabsViewButtons(h), ","); got != "Open|open,Due soon|due:<+3,Team secret|#hush" {
		t.Errorf("alice, her registry unreadable: %q", got)
	}
}

// The Inbox on /tasks?list=inbox is marked as the Inbox for its settings
// dialog and its tabs (data-settings-inbox, data-tabs-inbox), never as My
// tasks: without the marker the browser would save its settings as All
// tasks', everyone's.
func TestTabsViewInboxMarkers(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	wk.Store.Settings().Users["alice"].Role = people.RoleAdmin
	alice := access.AsUser("alice")
	tabsViewSave(t, wk, alice, tasksyntax.InboxTabs, "Captured", "Soon=by:+7")
	sv := web(wk)
	h := sv.buildTasksEmbed(&shared.Req{User: alice}, sv.wk.Tasks.InboxParams(alice), 0, false, "", "", "")
	if v, ok := tabsViewAttr(h, "data-settings-inbox"); !ok || v != "1" {
		t.Errorf("no data-settings-inbox: %q %v", v, ok)
	}
	if v, _ := tabsViewAttr(h, "data-tabs-inbox"); v != string(tasksyntax.EncodeTabs(wk.Tasks.TabsOf(alice, tasksyntax.InboxTabs), 4)) {
		t.Errorf("data-tabs-inbox %q", v)
	}
	for _, a := range []string{"data-settings-mine", "data-settings-embed", "data-settings-list", "data-tabs-mine", "data-tabs-shared"} {
		if _, ok := tabsViewAttr(h, a); ok {
			t.Errorf("the Inbox has %s", a)
		}
	}
	mine := sv.buildTasksEmbed(&shared.Req{User: alice}, wk.Tasks.MineParams(alice), 0, false, "", "", "")
	if _, ok := tabsViewAttr(mine, "data-settings-inbox"); ok {
		t.Error("My tasks has data-settings-inbox")
	}
}

// list=none names the Inbox too: its embed draws the reader's Inbox tabs,
// and a view of it off a page takes the Inbox's settings.
func TestTabsViewInboxNone(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	alice := access.AsUser("alice")
	tabsViewSave(t, wk, alice, tasksyntax.InboxTabs, "Captured", "Soon=by:+7")
	sv := web(wk)
	rq := &shared.Req{User: alice}
	_, embeds := sv.processTasksEmbeds(rq, "[[tasks: list=none]]", "index", true)
	if got := tabsViewButtons(embeds[0].html); strings.Join(got, ",") != "Captured|open,Soon|by:+7" {
		t.Errorf("list=none: tabs %q", got)
	}
	none := tasksyntax.ParseTasksParams("list=none")
	none.Src = &wiki.EmbedSrc{Index: -1, Raw: "list=none"}
	if v := sv.tabsOf(rq, none, wiki.ListInfo{}, false); v.Whose != "inbox" || v.Inbox == "" {
		t.Errorf("list=none: tabsOf %+v", v)
	}
	if at := sv.embedSettingsFor(alice, none, "", wiki.ListInfo{}, false); at == nil || !at.Inbox {
		t.Errorf("list=none settings: %+v", at)
	}
}

// All tasks' settings dialog is marked as All tasks' (data-settings-all),
// and nothing else is: the browser saves to All tasks on that marker alone,
// never for want of another.
func TestSettingsAllMarksAllTasksAlone(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	wk.Store.Settings().Users["alice"].Role = people.RoleAdmin
	alice := access.AsUser("alice")
	sv := web(wk)
	rq := &shared.Req{User: alice}
	if v, ok := tabsViewAttr(sv.buildTasksEmbed(rq, sv.wk.Tasks.AllParams(alice), 0, false, "", "", ""), "data-settings-all"); !ok || v != "1" {
		t.Errorf("All tasks: data-settings-all %q %v", v, ok)
	}
	for name, params := range map[string]wiki.TasksParams{"My tasks": wk.Tasks.MineParams(alice), "the Inbox": sv.wk.Tasks.InboxParams(alice)} {
		if _, ok := tabsViewAttr(sv.buildTasksEmbed(rq, params, 0, false, "", "", ""), "data-settings-all"); ok {
			t.Errorf("%s has data-settings-all", name)
		}
	}
	_, embeds := sv.processTasksEmbeds(rq, "[[tasks: tag=work]]", "index", true)
	if _, ok := tabsViewAttr(embeds[0].html, "data-settings-all"); ok {
		t.Error("an embed of All tasks on a page has data-settings-all")
	}
}

// My tasks' and the Inbox's settings dialog is drawn only where its save
// passes (OwnRegistryRefused): never to a connection not given the
// private folder nor to a read-only one, whose save would be refused. The
// asker is an admin with My tasks, so a view taken for All tasks' would
// draw a dialog: nil is the own views' check, not All tasks'.
func TestSettingsOwnViewsNeedAPrivateFolder(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	wk.Store.Settings().Users["alice"].Role = people.RoleAdmin
	sv := web(wk)
	inbox := tasksyntax.ParseTasksParams("list=inbox")
	inbox.Src = &wiki.EmbedSrc{Index: -1, Raw: "list=inbox"}
	mine := tasksyntax.ParseTasksParams("list=mine")
	mine.Src = &wiki.EmbedSrc{Index: -1, Raw: "list=mine"}
	for name, params := range map[string]wiki.TasksParams{"the Inbox": inbox, "My tasks": mine} {
		if at := sv.embedSettingsFor(access.AsUser("alice"), params, "", wiki.ListInfo{}, false); at == nil || !at.Inbox && !at.Mine {
			t.Errorf("%s: no dialog of its own for alice: %+v", name, at)
		}
		for _, who := range []asker.Asker{{Name: "alice", NoPrivate: true}, {Name: "alice", ReadOnly: true}} {
			if !wk.Tasks.HasMine(who) && name == "My tasks" {
				t.Errorf("%+v has no My tasks: the check isn't reached", who)
			}
			if at := sv.embedSettingsFor(who, params, "", wiki.ListInfo{}, false); at != nil {
				t.Errorf("%s: a dialog for %+v, whose save is refused: %+v", name, who, at)
			}
		}
	}
}

// All tasks with no set of everyone's saved: the owner's page draws the
// default (Open alone) as everyone's set, so a first tab for Everyone is
// added after Open and saved against it (never "Open once").
func TestAllTasksFirstSharedTabStartsFromTheDefault(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	wk.Store.Settings().Users["alice"].Role = people.RoleAdmin
	alice := access.AsUser("alice")
	if raw := wk.Access.TaskFiles.ReadLists(taskmodel.SharedOwner()).Raw("all_tabs"); raw != nil {
		t.Fatalf("all_tabs stored: %s", raw)
	}
	sv := web(wk)
	h := sv.buildTasksEmbed(&shared.Req{User: alice}, sv.wk.Tasks.AllParams(alice), 0, false, "", "", "")
	drawn, _ := tabsViewAttr(h, "data-tabs-shared")
	was := tasksyntax.DefaultTabs()
	if drawn != string(tasksyntax.EncodeTabs(was, 4)) {
		t.Fatalf("data-tabs-shared %q", drawn)
	}
	if whose, _ := tabsViewAttr(h, "data-tabs-whose"); !strings.Contains(whose, "shared") {
		t.Fatalf("whose %q", whose)
	}
	if err := wk.Tasks.SetTabs(alice, tasksyntax.SharedAllTabs, was, append(was, tasksyntax.TaskTab{Name: "Today", Filter: "by:today"})); err != nil {
		t.Fatal(err)
	}
}

// In sharing mode the browser is told of a list set to Hide when sharing
// that it may not be named, and only there; a name no list has (or whose
// registry couldn't be read, which looks the same) isn't said either.
func TestAHiddenListIsNotNamedInSharingMode(t *testing.T) {
	wk, sv := listTabsViewSetup(t)
	alice := access.AsUser("alice")
	on := func(sharing bool) bool {
		t.Helper()
		h := listTabsViewOf(sv, &shared.Req{User: alice, Sharing: sharing}, "team", true)
		if list, _ := tabsViewAttr(h, "data-init-list"); list != "team" {
			t.Fatalf("sharing %v: shows the list %q", sharing, list)
		}
		var lists []map[string]any
		raw, _ := tabsViewAttr(h, "data-lists")
		if err := json.Unmarshal([]byte(raw), &lists); err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(lists, func(l map[string]any) bool { return l["ref"] == "team" })
		if i < 0 {
			t.Fatalf("sharing %v: the list isn't among %s", sharing, raw)
		}
		return lists[i]["hidden"] == true
	}
	if on(false) || on(true) {
		t.Error("a list for sharing is hidden")
	}
	listTabsViewSet(t, wk, taskmodel.SharedOwner(), "team", "", map[string]string{"noshare": "1"})
	if on(false) || !on(true) {
		t.Errorf("hidden outside sharing mode: %v, in it: %v", on(false), on(true))
	}
	for _, sharing := range []bool{false, true} {
		h := sv.noListHTML(&shared.Req{User: alice, Sharing: sharing}, "layoffs", "", 0)
		if strings.Contains(h, "layoffs") == sharing || !strings.Contains(h, "There is no") {
			t.Errorf("sharing %v: %s", sharing, h)
		}
	}
}

// A filter tab says its filter on hover, Open and a tab without words
// nothing; in sharing mode none does, as the words may name a list that
// hides when sharing.
func TestAFilterTabSaysItsFilterOnHover(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	alice := access.AsUser("alice")
	tabsViewSave(t, wk, alice, tasksyntax.MineTabs, "Backlog", "Soon=due:<+3 list:layoffs", "Everything=")
	sv := web(wk)
	for _, sharing := range []bool{false, true} {
		h := sv.buildTasksEmbed(&shared.Req{User: alice, Sharing: sharing}, wk.Tasks.MineParams(alice), 0, false, "", "", "")
		var got []string
		for _, b := range regexp.MustCompile(`<button type="button" role="tab" [^>]*>`).FindAllString(h, -1) {
			title, _ := tabsViewAttr(b, "title")
			got = append(got, title)
		}
		want := []string{"", "Filter: due:<+3 list:layoffs", ""}
		if sharing {
			want[1] = ""
		}
		if !slices.Equal(got, want) {
			t.Errorf("sharing %v: tooltips %q, want %q", sharing, got, want)
		}
	}
}
