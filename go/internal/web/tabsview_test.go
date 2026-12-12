package web

import (
	"html"
	"regexp"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/people"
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
	owner := wk.MineOwner(who)
	if s == tasksyntax.SharedAllTabs {
		owner = taskmodel.SharedOwner
	}
	was := tasksyntax.TabsIn(wk.TaskFiles.ReadLists(owner), s, "")
	if err := wk.SetTabs(who, s, was, set); err != nil {
		t.Fatal(err)
	}
}

// My tasks shows the user's saved set, the filter tabs counted from 0,
// with the set's text and whose it is for the settings' save; an embed of
// a list shows the default, with no set to save.
func TestMyTasksShowsItsSavedTabs(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	alice := wiki.AsUser("alice")
	tabsViewSave(t, wk, alice, tasksyntax.MineTabs, "Backlog", "Now=by:today", "Next 2 days=by:+1 #work")
	sv := web(wk)
	h := sv.buildTasksEmbed(&wiki.Req{User: alice}, wk.MineParams(alice), 0, false, "", "", "")
	if got := tabsViewButtons(h); strings.Join(got, ",") != "Backlog|open,Now|by:today,Next 2 days|by:+1 #work" {
		t.Errorf("tabs: %q", got)
	}
	if !strings.Contains(h, `data-tab="1"`) || strings.Contains(h, `data-tab="2"`) {
		t.Errorf("the filter tabs aren't counted from 0:\n%s", h)
	}
	if whose, _ := tabsViewAttr(h, "data-tabs-whose"); whose != "mine" {
		t.Errorf("whose: %q", whose)
	}
	if raw, _ := tabsViewAttr(h, "data-tabs-mine"); raw != string(tasksyntax.EncodeTabs(wk.TabsOf(alice, tasksyntax.MineTabs), 4)) || !strings.Contains(raw, `"Next 2 days"`) {
		t.Errorf("mine's text: %q", raw)
	}
	list := tasksyntax.ParseTasksParams("list=x labels=All,Soon")
	h = sv.buildTasksEmbed(&wiki.Req{User: alice}, list, 0, false, "", "", "")
	if got := tabsViewButtons(h); strings.Join(got, ",") != "All|open,Soon|by:today" {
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
	wk.Settings().Users["bob"].Role = people.RoleAdmin
	alice, bob := wiki.AsUser("alice"), wiki.AsUser("bob")
	tabsViewSave(t, wk, bob, tasksyntax.SharedAllTabs, "Everything", "Due soon=due:<+3", "Team secret=#hush")
	tabsViewSave(t, wk, alice, tasksyntax.OwnAllTabs, "Mine first=@me", "due soon=due:today")
	sv := web(wk)
	all := func(who asker.Asker) string {
		return sv.buildTasksEmbed(&wiki.Req{User: who}, sv.allTasksParams(who), 0, false, "", "", "")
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
		{narrowed, "Open|open,Today|by:today,Mine first|@me|own,due soon|due:today|own"},
		{asker.User(wiki.Visitor), "Open|open,Today|by:today"},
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
	if _, ok := tabsViewAttr(all(asker.User(wiki.Visitor)), "data-tabs-own"); ok {
		t.Error("a visitor has own tabs")
	}
}

// data-tabs-whose offers a set exactly where its save would pass
// (TabsRefused): not to a read-only connection, nor My tasks' to one with
// no own registry, who is shown the default and no set to save.
func TestTabsWhoseIsWhatASavePasses(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	wk.Settings().Users["bob"].Role = people.RoleAdmin
	sv := web(wk)
	render := func(who asker.Asker, params wiki.TasksParams) string {
		return sv.buildTasksEmbed(&wiki.Req{User: who}, params, 0, false, "", "", "")
	}
	for _, c := range []struct {
		who       asker.Asker
		mine, all string
	}{
		{wiki.AsUser("alice"), "mine", "own"},
		{asker.Asker{Name: "alice", ReadOnly: true}, "", ""},
		{asker.Asker{Name: "alice", NoPrivate: true}, "", ""},
		{asker.Asker{Name: "alice", OnlySpaces: true}, "mine", "own"},
		{wiki.AsUser("bob"), "mine", "own shared"},
		{asker.Asker{Name: "bob", ReadOnly: true}, "", ""},
		{asker.User(wiki.Visitor), "", ""},
	} {
		mine, all := render(c.who, wk.MineParams(c.who)), render(c.who, sv.allTasksParams(c.who))
		gotMine, _ := tabsViewAttr(mine, "data-tabs-whose")
		gotAll, _ := tabsViewAttr(all, "data-tabs-whose")
		if gotMine != c.mine || gotAll != c.all {
			t.Errorf("%+v: My tasks %q, All tasks %q", c.who, gotMine, gotAll)
		}
		if _, ok := tabsViewAttr(mine, "data-tabs-mine"); ok != (wk.PrivateFolder(c.who) != "" && !c.who.NoPrivate) {
			t.Errorf("%+v: data-tabs-mine %v", c.who, ok)
		}
	}
}

// A saved set of tabs leaves the old labels and limit of My tasks and All
// tasks where they were: the Inbox, an embed of no list and a mine=1
// embed, which have no tabs of their own, still take their default tabs
// from them.
func TestTabsViewKeepsTheLegacyLabelsAndLimit(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	wk.Settings().Users["bob"].Role = people.RoleAdmin
	alice, bob := wiki.AsUser("alice"), wiki.AsUser("bob")
	for _, owner := range []taskmodel.Owner{taskmodel.SharedOwner, wk.MineOwner(alice)} {
		reg := wk.TaskFiles.ReadLists(owner)
		reg.All, reg.Mine = map[string]string{"labels": "Backlog,Now", "limit": "5"}, map[string]string{"labels": "Backlog,Now", "limit": "5"}
		if _, err := wk.TaskFiles.WriteListsOf(owner, reg); err != nil {
			t.Fatal(err)
		}
	}
	tabsViewSave(t, wk, bob, tasksyntax.SharedAllTabs, "Everything", "Team=#team")
	tabsViewSave(t, wk, alice, tasksyntax.MineTabs, "Everything", "Soon=by:+2")
	sv := web(wk)
	want := []tasksyntax.TaskTab{{Name: "Backlog", Open: true}, {Name: "Now", Filter: "by:today", Limit: "5"}}
	embed := tasksyntax.ParseTasksParams("tag=work")
	for name, p := range map[string]wiki.TasksParams{
		"the Inbox":           sv.inboxParams(alice),
		"an embed of no list": onPage(sv.allTasksParams(alice), embed),
		"a mine=1 embed":      onPage(wk.MineParams(alice), tasksyntax.ParseTasksParams("mine=1 tag=work")),
	} {
		if got := tasksyntax.DefaultTabs(p); !slices.Equal(got, want) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
