package tasks

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// tabsStoreSet: a full set of tabs: Open, then a first tab named first.
func tabsStoreSet(first string) []tasksyntax.TaskTab {
	return []tasksyntax.TaskTab{{Name: "Open", Open: true}, {Name: first, Filter: "by:+2 #work", Group: "day", Sort: "due", Limit: "8"}}
}

// tabsStoreOld: owner's registry, written by who, with the view settings
// of before tabs (labels, limit) and a view= for My tasks and All tasks.
func tabsStoreOld(t *testing.T, cn *Tasks, who string, owner access.Owner) {
	t.Helper()
	old := func() map[string]string { return map[string]string{"view": "open", "labels": "Backlog", "limit": "5"} }
	if err := cn.changeRegistry(access.AsUser(who), owner, "Old settings", func(reg *taskfiles.Registry) error {
		reg.Mine, reg.All = old(), old()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// tabsStoreNow: set s as owner's registry has it, as a page shows it.
func tabsStoreNow(cn *Tasks, owner access.Owner, s tasksyntax.TabSet) []tasksyntax.TaskTab {
	reg := cn.TaskFiles.ReadLists(owner)
	if s == tasksyntax.MineTabs {
		fillMine(reg)
	}
	return tasksyntax.TabsIn(reg, s, "")
}

// mineFirstTabs: My tasks' tabs until its user saves any.
var mineFirstTabs = []tasksyntax.TaskTab{{Name: "Open", Open: true}, {Name: "Today", Filter: "by:today"}}

// My tasks has Open and Today and opens on Today until its user saves any,
// and nothing is written for it; a viewer, who has no My tasks, gets no such
// view. What the registry says of its tabs stands, one an older Zonewiki
// wrote too, and one that can't be read shows Open alone and is not saved.
func TestMyTasksFirstTabs(t *testing.T) {
	t.Parallel()
	both := `"mine_tabs": [{"name": "Open", "open": "1"}, {"name": "Today", "filter": "by:today"}]`
	alone := tasksyntax.DefaultTabs()
	for text, want := range map[string]struct {
		tabs []tasksyntax.TaskTab
		view string
	}{
		"":                                  {mineFirstTabs, "Today"},
		`{"lists": [], "pinned": ["todo"]}`: {mineFirstTabs, "Today"},
		`{"lists": [], "mine": {"view": "Today"}, ` + both + `}`:      {mineFirstTabs, "Today"},
		`{"lists": [], ` + both + `}`:                                 {mineFirstTabs, ""},
		`{"lists": [], "mine_tabs": [{"name": "Open", "open": "1"}]}`: {alone, ""},
		`{"lists": [], "mine_tabs": []}`:                              {alone, ""},
		`{"lists": [], "mine_tabs": null}`:                            {alone, ""},
		`{"lists": [`:                                                 {alone, ""},
	} {
		cn, _ := configContent(t, storetest.EntriesUser("alice", "")+storetest.EntriesUser("vera", "role = viewer\n"))
		alice, file := access.AsUser("alice"), cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice"))
		if text != "" {
			accesstest.ByHandAt(t, cn.Access, file, text)
		}
		if tabs, view := cn.TabsOf(alice, tasksyntax.MineTabs), cn.MineParams(alice).Get("view"); !slices.Equal(tabs, want.tabs) || view != want.view {
			t.Errorf("%s: %+v, opens on %q", text, tabs, view)
		}
		if view := cn.MineParams(access.AsUser("vera")).Get("view"); view != "" {
			t.Errorf("the viewer's opens on %q", view)
		}
		if text == "" && accesstest.Has(cn.Access, file) {
			t.Error("a look wrote her registry")
		}
		if err := cn.SetTabs(alice, tasksyntax.MineTabs, want.tabs, tabsStoreSet("Next")); (err != nil) != (text == `{"lists": [`) {
			t.Errorf("%s: a save: %v", text, err)
		}
	}
}

// What a user takes out of My tasks stays out: Today deleted, and Today no
// longer the tab it opens on, each saved from the first tabs; a tab added
// to them leaves it opening on Today.
func TestMyTasksFirstTabsTakenOutStayOut(t *testing.T) {
	t.Parallel()
	cn := narrowedMain(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	if err := cn.SetTabs(alice, tasksyntax.MineTabs, mineFirstTabs, tasksyntax.DefaultTabs()); err != nil {
		t.Fatal(err)
	}
	if got := cn.TabsOf(alice, tasksyntax.MineTabs); !slices.Equal(got, tasksyntax.DefaultTabs()) {
		t.Errorf("Today deleted: %+v", got)
	}
	if err := cn.SetMineParams(bob, cn.MineParams(bob).Src.Raw, map[string]string{"view": ""}); err != nil {
		t.Fatal(err)
	}
	if tabs, view := cn.TabsOf(bob, tasksyntax.MineTabs), cn.MineParams(bob).Get("view"); !slices.Equal(tabs, mineFirstTabs) || view != "" {
		t.Errorf("Opens on taken out: %+v, opens on %q", tabs, view)
	}
	if err := cn.SetTabs(access.AsUser("carol"), tasksyntax.MineTabs, mineFirstTabs, append(slices.Clone(mineFirstTabs), tasksyntax.TaskTab{Name: "Soon", Filter: "by:+2"})); err != nil {
		t.Fatal(err)
	}
	if view := cn.MineParams(access.AsUser("carol")).Get("view"); view != "Today" {
		t.Errorf("a tab added: opens on %q", view)
	}
}

// My tasks' tabs are the user's own, in their registry, one tab per line:
// written from the set the page showed (the default, Open and Today, whatever
// old labels and limit "mine" holds, which a save leaves as they are),
// refused when it changed since; another user's write reaches only their
// own registry.
func TestMyTabsAreTheirOwn(t *testing.T) {
	t.Parallel()
	cn := narrowedMain(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	tabsStoreOld(t, cn, "alice", taskmodel.UserOwner("alice"))
	def := tabsStoreNow(cn, taskmodel.UserOwner("alice"), tasksyntax.MineTabs)
	if !slices.Equal(def, mineFirstTabs) {
		t.Fatalf("the default: %+v", def)
	}
	if err := cn.SetTabs(alice, tasksyntax.MineTabs, def, tabsStoreSet(" Next ")); err != nil {
		t.Fatal(err)
	}
	text := accesstest.File(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice")))
	if !strings.Contains(text, "\"mine_tabs\": [\n    {\"name\": \"Open\", \"open\": \"1\"},\n    {\"name\": \"Next\", \"filter\": \"by:+2 #work\", \"group\": \"day\", \"sort\": \"due\", \"limit\": \"8\"}\n  ]") ||
		strings.Count(text, `"labels": "Backlog", "limit": "5"`) != 2 {
		t.Errorf("her registry:\n%s", text)
	}
	if err := cn.SetTabs(alice, tasksyntax.MineTabs, def, tabsStoreSet("Other")); !listsContentRefusedWith(err, refusal.RefusedConflict) ||
		err.Error() != msgTabsChangedText() || accesstest.File(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice"))) != text {
		t.Errorf("a save from a page before: %v", err)
	}
	if err := cn.SetTabs(alice, tasksyntax.MineTabs, tabsStoreSet("Next"), tabsStoreSet("Open")); !listsContentRefusedWith(err, refusal.RefusedInvalid) {
		t.Errorf("two tabs of one name: %v", err)
	}
	if err := cn.SetTabs(bob, tasksyntax.MineTabs, tabsStoreNow(cn, taskmodel.UserOwner("bob"), tasksyntax.MineTabs), tabsStoreSet("Bob's")); err != nil {
		t.Fatal(err)
	}
	if accesstest.File(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice"))) != text || tabsStoreNow(cn, taskmodel.UserOwner("bob"), tasksyntax.MineTabs)[1].Name != "Bob's" {
		t.Errorf("bob's tabs reached hers, or not his:\n%s", accesstest.File(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.UserOwner("bob"))))
	}
}

// msgTabsChangedText: what a tab set changed since says.
func msgTabsChangedText() string {
	return tasksyntax.ErrTabsChanged.Error()
}

// Everyone's tabs of All tasks are in the shared registry, the main
// space's owners' to change (dana): a member is refused (alice), one
// outside it finds none (bob, vera), and the file stays as it was. A save
// leaves old labels and limit in "all" as they are; Open alone is a set.
func TestEveryonesTabsAreTheMainSpaceOwners(t *testing.T) {
	t.Parallel()
	cn := narrowedMain(t)
	shared := cn.TaskFiles.ListsPath(taskmodel.SharedOwner())
	tabsStoreOld(t, cn, "dana", taskmodel.SharedOwner())
	def := tabsStoreNow(cn, taskmodel.SharedOwner(), tasksyntax.SharedAllTabs)
	for who, kind := range map[string]refusal.Refusal{"alice": refusal.RefusedReadOnly, "bob": refusal.RefusedNotFound, "vera": refusal.RefusedNotFound} {
		before := accesstest.File(t, cn.Access, shared)
		err := cn.SetTabs(access.AsUser(who), tasksyntax.SharedAllTabs, def, tabsStoreSet(who))
		if !listsContentRefusedWith(err, kind) || accesstest.File(t, cn.Access, shared) != before {
			t.Errorf("%s: %v", who, err)
		}
	}
	if err := cn.SetTabs(access.AsUser("dana"), tasksyntax.SharedAllTabs, def, tabsStoreSet("Team")); err != nil {
		t.Fatal(err)
	}
	if got := tabsStoreNow(cn, taskmodel.SharedOwner(), tasksyntax.SharedAllTabs); got[1].Name != "Team" {
		t.Errorf("everyone's: %+v", got)
	}
	if text := accesstest.File(t, cn.Access, shared); strings.Count(text, `"labels": "Backlog", "limit": "5"`) != 2 {
		t.Errorf("the shared registry:\n%s", text)
	}
	alone := []tasksyntax.TaskTab{{Name: "Open", Open: true, Limit: "9"}}
	if err := cn.SetTabs(access.AsUser("dana"), tasksyntax.SharedAllTabs, tabsStoreSet("Team"), alone); err != nil {
		t.Errorf("the last filter tab deleted: %v", err)
	}
	if got := tabsStoreNow(cn, taskmodel.SharedOwner(), tasksyntax.SharedAllTabs); !slices.Equal(got, alone) ||
		!strings.Contains(accesstest.File(t, cn.Access, shared), "\"all_tabs\": [\n    {\"name\": \"Open\", \"open\": \"1\", \"limit\": \"9\"}\n  ]") {
		t.Errorf("Open alone, read back: %+v\n%s", got, accesstest.File(t, cn.Access, shared))
	}
}

// One's own tabs of All tasks are in their registry, filter tabs alone:
// written beside everyone's, which stay, with the settings of her views;
// [] takes them out.
func TestOwnTabsOfAllTasks(t *testing.T) {
	t.Parallel()
	cn := narrowedMain(t)
	alice := access.AsUser("alice")
	tabsStoreOld(t, cn, "alice", taskmodel.UserOwner("alice"))
	shared := accesstest.File(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.SharedOwner()))
	own := tabsStoreSet("Mine")[1:]
	if err := cn.SetTabs(alice, tasksyntax.OwnAllTabs, nil, tabsStoreSet("Mine")); !listsContentRefusedWith(err, refusal.RefusedInvalid) {
		t.Errorf("with Open: %v", err)
	}
	if err := cn.SetTabs(alice, tasksyntax.OwnAllTabs, []tasksyntax.TaskTab{}, own); err != nil {
		t.Fatal(err)
	}
	if got := tabsStoreNow(cn, taskmodel.UserOwner("alice"), tasksyntax.OwnAllTabs); !slices.Equal(got, own) ||
		accesstest.File(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.SharedOwner())) != shared ||
		strings.Count(accesstest.File(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice"))), `"labels": "Backlog", "limit": "5"`) != 2 {
		t.Errorf("hers: %+v", got)
	}
	if err := cn.SetTabs(alice, tasksyntax.OwnAllTabs, nil, nil); !listsContentRefusedWith(err, refusal.RefusedConflict) {
		t.Errorf("from a page before: %v", err)
	}
	if err := cn.SetTabs(alice, tasksyntax.OwnAllTabs, own, []tasksyntax.TaskTab{}); err != nil {
		t.Fatal(err)
	}
	if text := accesstest.File(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice"))); strings.Contains(text, "all_tabs") {
		t.Errorf("taken out:\n%s", text)
	}
}

// Taking out one's own tabs of All tasks where there are none writes
// nothing: no registry is made for it, and no commit.
func TestNoOwnTabsTakenOutWritesNothing(t *testing.T) {
	t.Parallel()
	cn := narrowedMain(t)
	path := cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice"))
	if accesstest.File(t, cn.Access, path) != "" {
		t.Fatal("alice has a registry already")
	}
	if err := cn.SetTabs(access.AsUser("alice"), tasksyntax.OwnAllTabs, []tasksyntax.TaskTab{}, []tasksyntax.TaskTab{}); err != nil || accesstest.File(t, cn.Access, path) != "" {
		t.Errorf("none taken out: %v\n%s", err, accesstest.File(t, cn.Access, path))
	}
}

// My tasks' and one's own tabs are in one's own registry: one who has no
// private folder (the nameless asker, Zonewiki itself), or a connection
// not given it, is refused before any registry is named, so nothing goes
// to the shared one, though dana owns it; a viewer and a read-only
// connection change nothing.
func TestTabsWithoutOwnRegistryRefused(t *testing.T) {
	t.Parallel()
	cn := narrowedMain(t)
	shared, danas := cn.TaskFiles.ListsPath(taskmodel.SharedOwner()), cn.TaskFiles.ListsPath(taskmodel.UserOwner("dana"))
	before, danaBefore := accesstest.File(t, cn.Access, shared), accesstest.File(t, cn.Access, danas)
	for _, s := range []tasksyntax.TabSet{tasksyntax.MineTabs, tasksyntax.InboxTabs, tasksyntax.OwnAllTabs} {
		set := tabsStoreSet("x")
		if s == tasksyntax.OwnAllTabs {
			set = set[1:]
		}
		for _, c := range []struct {
			who  access.Asker
			kind refusal.Refusal
			said string
		}{
			{access.Asker{}, refusal.RefusedInvalid, MsgTaskNoInbox.With().String()},
			{access.Asker{Name: "dana", NoPrivate: true}, refusal.RefusedInvalid, access.MsgNoPrivate.With().String()},
			{access.AsUser("vera"), refusal.RefusedReadOnly, ""},
			{access.Asker{Name: "alice", ReadOnly: true}, refusal.RefusedReadOnly, ""},
		} {
			err := cn.SetTabs(c.who, s, tabsStoreNow(cn, taskmodel.SharedOwner(), s), set)
			if !listsContentRefusedWith(err, c.kind) || c.said != "" && err.Error() != c.said {
				t.Errorf("%v %+v: %v", s, c.who, err)
			}
		}
	}
	if accesstest.File(t, cn.Access, shared) != before || accesstest.File(t, cn.Access, danas) != danaBefore || accesstest.File(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.UserOwner("vera")))+accesstest.File(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice"))) != "" {
		t.Errorf("written:\n%s", accesstest.File(t, cn.Access, shared))
	}
}

// A registry that can't be read refuses the write, and stays as it is:
// never read as "no tabs", the default written over it.
func TestTabsOfACorruptRegistryRefused(t *testing.T) {
	t.Parallel()
	cn := narrowedMain(t)
	for owner, s := range map[access.Owner]tasksyntax.TabSet{taskmodel.UserOwner("alice"): tasksyntax.MineTabs, taskmodel.SharedOwner(): tasksyntax.SharedAllTabs} {
		path := cn.TaskFiles.ListsPath(owner)
		def := tabsStoreNow(cn, owner, s)
		accesstest.ByHandAt(t, cn.Access, path, `{"lists": [`)
		who := map[access.Owner]string{taskmodel.UserOwner("alice"): "alice", taskmodel.SharedOwner(): "dana"}[owner]
		if err := cn.SetTabs(access.AsUser(who), s, def, tabsStoreSet("x")); err == nil || accesstest.File(t, cn.Access, path) != `{"lists": [` {
			t.Errorf("%s: %v\n%s", owner, err, accesstest.File(t, cn.Access, path))
		}
	}
}

// tabsOfShared: the shared registry written by hand: everyone's tabs of
// All tasks, and My tasks' tabs that are no one's there (a hand edit).
func tabsOfShared(t *testing.T, cn *Tasks) {
	t.Helper()
	path := cn.TaskFiles.ListsPath(taskmodel.SharedOwner())
	text := `{"lists": [], "all_tabs": [{"name": "Everything", "open": "1"}, {"name": "Team secret", "filter": "#hush"}],
"mine_tabs": [{"name": "Open", "open": "1"}, {"name": "Stray", "filter": "#stray"}]}`
	accesstest.ByHandAt(t, cn.Access, path, text)
}

// Which tabs of All tasks each one gets: a member of the main space
// everyone's and their own; one outside it, a connection not given it and
// a visitor none of everyone's (nil: the view shows its default), though
// the shared registry has them; one with no own registry no own tabs.
func TestTabsOfEveryonesOnlyToTheMainSpace(t *testing.T) {
	t.Parallel()
	cn := narrowedMain(t)
	tabsOfShared(t, cn)
	alice := access.AsUser("alice")
	own := tabsStoreSet("Mine")[1:]
	if err := cn.SetTabs(alice, tasksyntax.OwnAllTabs, []tasksyntax.TaskTab{}, own); err != nil {
		t.Fatal(err)
	}
	if shared := cn.TabsOf(alice, tasksyntax.SharedAllTabs); !cn.SeesShared(alice) || len(shared) != 2 || shared[1].Name != "Team secret" {
		t.Errorf("alice, a member: %v %+v", cn.SeesShared(alice), shared)
	}
	if got := cn.TabsOf(alice, tasksyntax.OwnAllTabs); !slices.Equal(got, own) {
		t.Errorf("alice's own: %+v", got)
	}
	for _, who := range []access.Asker{access.AsUser("bob"), {Name: "alice", OnlySpaces: true}, access.AsUser(store.Visitor)} {
		if got := cn.TabsOf(who, tasksyntax.SharedAllTabs); cn.SeesShared(who) || got != nil {
			t.Errorf("%+v: %v %+v", who, cn.SeesShared(who), got)
		}
	}
	for _, who := range []access.Asker{{}, {Name: "alice", NoPrivate: true}, access.AsUser(store.Visitor)} {
		if got := cn.TabsOf(who, tasksyntax.OwnAllTabs); got != nil {
			t.Errorf("%+v, no own registry: %+v", who, got)
		}
	}
}

// My tasks' tabs are one's own registry's: one with no private folder (the
// nameless asker, a visitor) or not given it has none, nil, and never
// those a hand edit put in the shared registry.
func TestMyTabsOfNoPrivateFolderNone(t *testing.T) {
	t.Parallel()
	cn := narrowedMain(t)
	tabsOfShared(t, cn)
	for _, who := range []access.Asker{{}, access.AsUser(store.Visitor), {Name: "alice", NoPrivate: true}} {
		if got := cn.TabsOf(who, tasksyntax.MineTabs); got != nil {
			t.Errorf("%+v: %+v", who, got)
		}
	}
	if got := cn.TabsOf(access.AsUser("alice"), tasksyntax.MineTabs); !slices.Equal(got, mineFirstTabs) {
		t.Errorf("alice's, the default: %+v", got)
	}
}

// The Inbox's settings are one's own registry's: one with no private
// folder (the nameless asker, a visitor) or not given it gets none, never
// those a hand edit put in the shared registry's inbox.
func TestInboxParamsOfNoPrivateFolderNone(t *testing.T) {
	t.Parallel()
	cn := narrowedMain(t)
	accesstest.ByHandAt(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.SharedOwner()), `{"lists": [], "inbox": {"view": "Stray", "group": "none"}}`)
	for _, who := range []access.Asker{{}, access.AsUser(store.Visitor), {Name: "alice", NoPrivate: true}} {
		if p := cn.InboxParams(who); p.Has("view") || p.Has("group") || p.Get("list") != tasksyntax.InboxRef {
			t.Errorf("%+v: %v", who, p.M)
		}
	}
}

// My tasks' settings saved after tabs keep old labels and limit, which
// nothing reads, as keys Zonewiki doesn't know; a save from settings that
// changed since is refused and writes nothing.
func TestMySettingsKeepTheOldTabNames(t *testing.T) {
	t.Parallel()
	cn := narrowedMain(t)
	alice := access.AsUser("alice")
	tabsStoreOld(t, cn, "alice", taskmodel.UserOwner("alice"))
	was := cn.MineParams(alice).Src.Raw
	if err := cn.SetMineParams(alice, was, map[string]string{"view": "today"}); err != nil {
		t.Fatal(err)
	}
	text := accesstest.File(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice")))
	if !strings.Contains(text, `"labels": "Backlog"`) || !strings.Contains(text, `"limit": "5"`) || !strings.Contains(text, `"view": "today"`) {
		t.Errorf("her registry:\n%s", text)
	}
	if err := cn.SetMineParams(alice, was, map[string]string{"view": "open"}); !errors.Is(err, tasksyntax.ErrEmbedChanged) {
		t.Errorf("a stale save: %v", err)
	}
	if accesstest.File(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice"))) != text {
		t.Error("a stale save wrote")
	}
}

// The Inbox's tabs and settings are the user's own, in their registry
// (inbox_tabs, inbox), written as My tasks' are: Open alone until a set is
// saved, Open alone with a limit a set; a save from a page before is
// refused; bob's save reaches his registry alone, and one with no own
// registry, a viewer and a read-only connection change no one's settings
// (the tabs: TestTabsWithoutOwnRegistryRefused). My tasks' stay as they
// were.
func TestInboxTabsAndSettingsAreTheirOwn(t *testing.T) {
	t.Parallel()
	cn := narrowedMain(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	if got := cn.TabsOf(alice, tasksyntax.InboxTabs); !slices.Equal(got, tasksyntax.DefaultTabs()) {
		t.Fatalf("the default: %+v", got)
	}
	alone := []tasksyntax.TaskTab{{Name: "Captured", Open: true, Limit: "20"}}
	if err := cn.SetTabs(alice, tasksyntax.InboxTabs, tasksyntax.DefaultTabs(), alone); err != nil {
		t.Fatal(err)
	}
	text := accesstest.File(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice")))
	if !strings.Contains(text, "\"inbox_tabs\": [\n    {\"name\": \"Captured\", \"open\": \"1\", \"limit\": \"20\"}\n  ]") || strings.Contains(text, "mine_tabs") ||
		!slices.Equal(cn.TabsOf(alice, tasksyntax.InboxTabs), alone) || !slices.Equal(cn.TabsOf(alice, tasksyntax.MineTabs), mineFirstTabs) {
		t.Errorf("her registry:\n%s", text)
	}
	if err := cn.SetTabs(alice, tasksyntax.InboxTabs, tasksyntax.DefaultTabs(), tabsStoreSet("Soon")); !listsContentRefusedWith(err, refusal.RefusedConflict) {
		t.Errorf("a save from a page before: %v", err)
	}
	if err := cn.SetTabs(bob, tasksyntax.InboxTabs, tasksyntax.DefaultTabs(), tabsStoreSet("Bob's")); err != nil {
		t.Fatal(err)
	}
	was := cn.InboxParams(alice).Src.Raw
	if err := cn.SetInboxParams(alice, was, map[string]string{"view": "Captured", "group": "none"}); err != nil {
		t.Fatal(err)
	}
	text = accesstest.File(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice")))
	if p := cn.InboxParams(alice); p.Get("view") != "Captured" || p.Get("group") != "none" || p.Get("list") != tasksyntax.InboxRef ||
		!strings.Contains(text, `"inbox": {"view": "Captured", "group": "none"}`) || strings.Contains(text, "Bob's") || cn.MineParams(alice).Get("view") != "Today" {
		t.Errorf("her Inbox's settings %v:\n%s", p.M, text)
	}
	if err := cn.SetInboxParams(alice, was, map[string]string{"view": "open"}); !errors.Is(err, tasksyntax.ErrEmbedChanged) {
		t.Errorf("a stale save: %v", err)
	}
	for _, bad := range []map[string]string{{"limit": "5"}, {"labels": "In"}, {"tag": "x"}} {
		if err := cn.SetInboxParams(alice, cn.InboxParams(alice).Src.Raw, bad); !listsContentRefusedWith(err, refusal.RefusedInvalid) {
			t.Errorf("%v: %v", bad, err)
		}
	}
	for _, who := range []access.Asker{{}, {Name: "alice", NoPrivate: true}, access.AsUser("vera"), {Name: "alice", ReadOnly: true}} {
		if err := cn.SetInboxParams(who, "", map[string]string{"view": "open"}); err == nil {
			t.Errorf("%+v: saved", who)
		}
	}
	if accesstest.File(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice"))) != text || strings.Contains(accesstest.File(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.SharedOwner())), "inbox") {
		t.Errorf("a refused save wrote")
	}
}
