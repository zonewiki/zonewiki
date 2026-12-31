package web

import (
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// My tasks on a wiki: what is the user's: their own tasks (the Inbox, their
// private lists) and the shared ones assigned to them. A list left out
// (home=off) is out of it; pins change nothing. Its counts are the Tasks
// links'.
func TestMyTasks(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob", "vera")
	wk.Store.Settings().Users["vera"].Role = people.RoleViewer
	day := tasksyntax.IsoDay(wk.Tasks.Today())
	all := func(u string) []string {
		in, out := wk.Tasks.MineFilter(access.AsUser(u), wk.Tasks.TaskLists(access.AsUser(u))), []string{}
		for _, task := range wk.Access.TaskFiles.Open(access.AsUser(u)) {
			if in(task) {
				out = append(out, task.Title)
			}
		}
		slices.Sort(out)
		return out
	}
	off := func(u, ref, v string) {
		t.Helper()
		if err := wk.Tasks.SetListSettingsOp(access.AsUser(u), ref, map[string]string{"home": v}); err != nil {
			t.Fatal(err)
		}
	}
	// A shared task is in My tasks of whom it is assigned to, wherever it
	// is (in a list left out too), and in nobody else's; one given to no
	// one is its list's. One's own tasks are, but those of a list left out.
	var capture *access.Task
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		wikitest.MustList(ph, t, wk, "alice", "work", false)
		wikitest.MustList(ph, t, wk, "alice", "shop", false)
		wikitest.MustList(ph, t, wk, "alice", "diary", true)
		wikitest.MustList(ph, t, wk, "alice", "someday", true)
		wikitest.NewTask(ph, t, wk, "alice", "Report", false, "list", "work")
		wikitest.NewTask(ph, t, wk, "alice", "Milk", false, "list", "shop", "due_date", day)
		wikitest.NewTask(ph, t, wk, "alice", "Bob's report", false, "list", "work", "assignee", "bob")
		wikitest.NewTask(ph, t, wk, "alice", "Alice's milk", false, "list", "shop", "assignee", "alice", "due_date", day)
		capture = wikitest.NewTask(ph, t, wk, "alice", "Capture", false, "list", "", "due_date", day)
		wikitest.NewTask(ph, t, wk, "alice", "Entry", false, "list", "private/diary")
		wikitest.NewTask(ph, t, wk, "alice", "Maybe", false, "list", "private/someday", "due_date", day)
	})
	if capture.Owner != taskmodel.UserOwner("alice") || capture.List != "" {
		t.Fatalf("a capture: %+v", capture)
	}
	if got := all("alice"); !slices.Equal(got, []string{"Alice's milk", "Capture", "Entry", "Maybe"}) {
		t.Errorf("alice: %v", got)
	}
	if c := web(wk).taskCounts(&shared.Req{User: access.AsUser("alice")}); c.Count != 3 {
		t.Errorf("the Tasks links count %+v, want her three due tasks", c)
	}
	// But a list that is left out.
	off("alice", "private/someday", "off")
	if got := all("alice"); !slices.Equal(got, []string{"Alice's milk", "Capture", "Entry"}) {
		t.Errorf("alice, someday left out: %v", got)
	}
	if c := web(wk).taskCounts(&shared.Req{User: access.AsUser("alice")}); c.Count != 2 {
		t.Errorf("the Tasks links count %+v, want the two due tasks not left out", c)
	}
	if err := wk.Tasks.SetListSettingsOp(access.AsUser("alice"), "shop", map[string]string{"home": "maybe"}); !wikitest.RefusedWith(err, refusal.RefusedInvalid) {
		t.Errorf("home=maybe: %v", err)
	}
	off("alice", "shop", "off")
	if got := all("alice"); !slices.Equal(got, []string{"Alice's milk", "Capture", "Entry"}) {
		t.Errorf("alice, shop left out: %v", got)
	}
	if got := all("bob"); !slices.Equal(got, []string{"Bob's report"}) {
		t.Errorf("bob: %v", got)
	}
	// Pins change nothing.
	for _, pin := range []string{"1", "0"} {
		for _, ref := range []string{"private/diary", "private/someday", "shop"} {
			if err := wk.Tasks.PinListOp(access.AsUser("alice"), ref, pin); err != nil {
				t.Fatal(err)
			}
		}
		if got := all("alice"); !slices.Equal(got, []string{"Alice's milk", "Capture", "Entry"}) {
			t.Errorf("alice, pin=%s: %v", pin, got)
		}
	}
	// A viewer, to whom no task is assigned, has no My tasks: its scope is
	// every task she sees, a list's left out too.
	vera := access.AsUser("vera")
	sees, open := wk.Tasks.ScopeFilter(vera, tasksyntax.MineScope, wk.Tasks.TaskLists(vera)), wk.Access.TaskFiles.Open(vera)
	if len(open) == 0 || slices.ContainsFunc(open, func(t *access.Task) bool { return !sees(t) }) {
		t.Errorf("vera's My tasks scope isn't every task she sees: %d", len(open))
	}
	// One with no private folder has no My tasks of their own to set.
	if err := wk.Tasks.SetMineParams(asker.Asker{}, "", map[string]string{"view": "open"}); err == nil || err.Error() != wiki.MsgTaskNoInbox.With().String() {
		t.Errorf("a nameless asker's My tasks settings: %v", err)
	}
	// The scope by its name, as the routes and the counts ask for it.
	lists := wk.Tasks.TaskLists(access.AsUser("alice"))
	if paramsScope(wk.Tasks.MineParams(access.AsUser("alice")), lists, true) != tasksyntax.MineScope || paramsScope(mineScopeParams, lists, true) != tasksyntax.MineScope {
		t.Error("list=mine isn't the scope of My tasks")
	}
	in := wk.Tasks.ScopeFilter(access.AsUser("bob"), tasksyntax.MineScope, wk.Tasks.TaskLists(access.AsUser("bob")))
	if in(&access.Task{List: "work", Owner: taskmodel.SharedOwner()}) || !in(&access.Task{List: "work", Assignee: "bob", Owner: taskmodel.SharedOwner()}) || in(&access.Task{List: "work", Assignee: "alice", Owner: taskmodel.SharedOwner()}) {
		t.Error("ScopeFilter(MineScope)")
	}
}

// My tasks has settings of its own, the user's: not a list's, and not what
// a new task gets.
func TestMyTasksSettings(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		wikitest.MustList(ph, t, wk, "alice", "work", false)
	})
	if p := wk.Tasks.MineParams(access.AsUser("alice")); p.Src == nil || p.Src.Raw != "view=Today" || p.Get("list") != "mine" {
		t.Fatalf("unset: %v %+v", p.M, p.Src)
	}
	if err := wk.Tasks.SetMineParams(access.AsUser("alice"), "view=Today", map[string]string{"view": "open", "group": "none"}); err != nil {
		t.Fatal(err)
	}
	p := wk.Tasks.MineParams(access.AsUser("alice"))
	if p.Get("view") != "open" || p.Get("group") != "none" || paramsScope(p, nil, true) != tasksyntax.MineScope {
		t.Errorf("alice's: %v", p.M)
	}
	if q := wk.Tasks.MineParams(access.AsUser("bob")); q.Get("view") != "Today" || q.Has("group") {
		t.Errorf("bob has alice's settings: %v", q.M)
	}
	if !strings.Contains(suiteStoreText(t, wk, wk.Access.TaskFiles.ListsPath(taskmodel.UserOwner("alice"))), `"mine": {"view": "open", "group": "none"}`) {
		t.Errorf("her registry:\n%s", suiteStoreText(t, wk, wk.Access.TaskFiles.ListsPath(taskmodel.UserOwner("alice"))))
	}
	if err := wk.Tasks.SetMineParams(access.AsUser("alice"), "", map[string]string{"group": "day"}); err != tasksyntax.ErrEmbedChanged {
		t.Errorf("a save from an old dialog: %v", err)
	}
	if err := wk.Tasks.SetMineParams(access.AsUser("alice"), p.Src.Raw, map[string]string{"group": ""}); err != nil {
		t.Fatal(err)
	}
	if p := wk.Tasks.MineParams(access.AsUser("alice")); p.Has("group") || p.Get("view") != "open" {
		t.Errorf("after taking the group out: %v", p.M)
	}
	// The tabs' names and limits are the tabs' (SetTabs).
	for _, bad := range []map[string]string{{"new": "x"}, {"keep": "1"}, {"tag": "x"}, {"view": "plan"}, {"limit": "5"}, {"labels": "A,B"}} {
		if err := wk.Tasks.SetMineParams(access.AsUser("alice"), wk.Tasks.MineParams(access.AsUser("alice")).Src.Raw, bad); !wikitest.RefusedWith(err, refusal.RefusedInvalid) {
			t.Errorf("%v: %v", bad, err)
		}
	}
}

// "inbox" names the Inbox where a list is named (a view's scope): the tasks
// in no list; "none" named them before and still does. In a wiki that has a
// list called so, from before the name was kept, it is that list.
func TestInboxScope(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		wikitest.MustList(ph, t, wk, "", "shop", false)
	})
	lists := wk.Tasks.TaskLists(asker.Asker{})
	filed, loose := &access.Task{ID: "1", Title: "Filed", List: "shop", Owner: taskmodel.SharedOwner()}, &access.Task{ID: "2", Title: "Loose", Owner: taskmodel.SharedOwner()}
	if !tasksyntax.IsInbox(" Inbox ", lists) || !tasksyntax.IsInbox(" None ", lists) || tasksyntax.IsInbox("shop", lists) || tasksyntax.IsInbox("", lists) {
		t.Error("IsInbox")
	}
	for _, ref := range []string{"inbox", "none"} {
		if !tasksyntax.InScope(loose, ref, lists, taskmodel.SharedOwner()) || tasksyntax.InScope(filed, ref, lists, taskmodel.SharedOwner()) {
			t.Errorf("InScope(%s)", ref)
		}
	}
	if !tasksyntax.InScope(filed, "shop", lists, taskmodel.SharedOwner()) || tasksyntax.InScope(loose, "shop", lists, taskmodel.SharedOwner()) {
		t.Error("InScope")
	}
	if c := web(wk).countTasks(asker.Asker{}, []*access.Task{filed, loose, {ID: "3", Title: "Due", DueDate: tasksyntax.IsoDay(wk.Tasks.Today()), Owner: taskmodel.SharedOwner()}}, lists, wk.Tasks.InboxParams(asker.Asker{})); c.Count != 1 || c.Focus != 1 {
		t.Errorf("the Inbox's counts %+v", c)
	}
	for _, name := range []string{"none", "inbox"} {
		suiteByHand(t, wk, wk.Access.TaskFiles.ListsPath(taskmodel.SharedOwner()), `{"version": 2, "lists": [{"name": "`+name+`"}, {"name": "shop"}]}`)
		lists = wk.Tasks.TaskLists(asker.Asker{})
		own := &access.Task{ID: "4", Title: "In the list", List: name, Owner: taskmodel.SharedOwner()}
		if tasksyntax.IsInbox(name, lists) || !tasksyntax.InScope(own, name, lists, taskmodel.SharedOwner()) || tasksyntax.InScope(loose, name, lists, taskmodel.SharedOwner()) {
			t.Errorf("a list called %s is that list", name)
		}
	}
}

// My tasks in a wiki without lists is every task, at /tasks: the link
// keeps the rest of what it asks (the tab, the grouping, the filter), as
// the manual's planning link /tasks?list=mine&view=open&group=none&search=by:tomorrow.
// The same while sharing.
func TestMyTasksWithoutListsKeepsTheQuery(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	for _, cookie := range []string{"", sharingCookie + "=1"} {
		for target, want := range map[string]string{
			"/tasks?list=mine&view=open&group=none&search=by%3Atomorrow": "/tasks?group=none&search=by%3Atomorrow&view=open",
			"/tasks?list=mine": "/tasks",
		} {
			r, w := withUser(httptest.NewRequest("GET", target, nil), "alice"), httptest.NewRecorder()
			r.Header.Set("Cookie", cookie)
			web(wk).tasksPage(w, r)
			if loc := w.Header().Get("Location"); w.Code != 302 || loc != want {
				t.Errorf("%s (%s): %d %q, want %q", target, cookie, w.Code, loc, want)
			}
		}
	}
}

// A view's scope by its params: list=mine My tasks, list=all and no list=
// every task, updates=1 Updates; mine=1 is read nowhere: every task; a
// list called mine or all from before the names were kept is that list.
func TestParamsScopeOfTheSource(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{"list=mine": tasksyntax.MineScope, "list=Mine view=Today": tasksyntax.MineScope, "list=all": "", "": "",
		"mine=1": "", "mine=1 list=shop": "shop", "updates=1": tasksyntax.UpdatesScope, "list=inbox": "inbox"} {
		if got := paramsScope(tasksyntax.ParseTasksParams(raw), nil, true); got != want {
			t.Errorf("paramsScope(%q) = %q, want %q", raw, got, want)
		}
	}
	old := map[string]wiki.ListInfo{"mine": {Ref: "mine", Name: "mine"}, "all": {Ref: "all", Name: "all"}}
	if paramsScope(tasksyntax.ParseTasksParams("list=mine"), old, true) != "mine" || paramsScope(tasksyntax.ParseTasksParams("list=all"), old, true) != "all" {
		t.Error("a list called mine or all is that list")
	}
}

// /tasks?mine=1, the address of before (bookmarks, mails sent), redirects
// to /tasks?list=mine with the rest of its query; a list= it names stays,
// an empty one is none.
func TestTasksMineAddressOfBeforeRedirects(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	for _, c := range []struct{ in, want string }{
		{"/tasks?mine=1", "/tasks?list=mine"},
		{"/tasks?mine=1&view=open&group=none&search=by%3Atomorrow", "/tasks?group=none&list=mine&search=by%3Atomorrow&view=open"},
		{"/tasks?mine=1&new=1", "/tasks?list=mine&new=1"},
		{"/tasks?mine=1&list=shop", "/tasks?list=shop"},
		{"/tasks?list=&mine=1&view=open", "/tasks?list=mine&view=open"},
	} {
		if w := team15aGet(t, wk, "alice", c.in); w.Code != 302 || w.Header().Get("Location") != c.want {
			t.Errorf("%s: %d %q, want %q", c.in, w.Code, w.Header().Get("Location"), c.want)
		}
	}
}

// /tasks?list=mine is My tasks, /tasks?list=all All tasks, as /tasks is.
func TestTasksPageOfTheSources(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		wikitest.MustList(ph, t, wk, "alice", "work", false)
	})
	for target, heading := range map[string]string{"/tasks?list=mine": ">My tasks<", "/tasks?list=all": ">All tasks<", "/tasks": ">All tasks<"} {
		if w := team15aGet(t, wk, "alice", target); w.Code != 200 || !strings.Contains(w.Body.String(), heading) {
			t.Errorf("%s: %d, no %s", target, w.Code, heading)
		}
	}
}

// What /tasks?list= shows is chosen before anything is rendered
// (listTasksCase): a list by its ref, named as the list has it, with the
// pages that embed it as its Backlinks; the Inbox for inbox; and a name no
// list has is missing, current in no place of the switcher, the page
// titled by the name it gave.
func TestTasksPageCaseOfAList(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/plan": "# Plan\n\n[[tasks: list=team]]\n"})
	var ref string
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		ref = wikitest.TeamList(ph, t, wk, "")
	})
	rq := web(wk).newReq(httptest.NewRequest("GET", "/tasks", nil))
	c := web(wk).listTasksCase(rq, ref)
	if c.list == nil || c.list.Name != "team" || c.place != "list:"+c.list.Ref || c.title != "List: team" || c.missing != "" {
		t.Errorf("a list: list %v place %q title %q missing %q", c.list, c.place, c.title, c.missing)
	}
	if len(c.sections) != 1 || c.sections[0].ID != "backlinks" || c.chip == "" {
		t.Errorf("a list's backlinks: %v", c.sections)
	}
	if c := web(wk).listTasksCase(rq, tasksyntax.InboxRef); c.list != nil || c.place != tasksyntax.InboxRef || c.title != "Inbox" || c.crumbs[1].Label != "Inbox" {
		t.Errorf("the Inbox: %+v", c)
	} else if v := web(wk).tasksPageViewOf(rq, nil, c); !v.Inbox || v.Mine {
		t.Errorf("the Inbox's page: Inbox %v, Mine %v", v.Inbox, v.Mine)
	}
	c = web(wk).listTasksCase(rq, "nosuch")
	if c.missing != "nosuch" || c.list != nil || c.place != "" || c.title != "List: nosuch" || c.key != "/tasks?list=nosuch" || c.crumbs[1].Label != "nosuch" {
		t.Errorf("a list that isn't there: %+v", c)
	}
	if v := web(wk).tasksPageViewOf(rq, nil, c); v.Inbox || v.Mine {
		t.Errorf("the page of a list that isn't there: Inbox %v, Mine %v", v.Inbox, v.Mine)
	}
}

// New list…'s For private:<space> names a private space as CreateListOp
// takes it (private, its name), kept as it is through a refusal's way
// back to the dialog; "private:" alone names none. The button under an
// embed of a private space's list that isn't there posts that For.
func TestANewListsForNamesAPrivateSpace(t *testing.T) {
	t.Parallel()
	for v, want := range map[string]struct {
		private bool
		group   string
		known   bool
	}{
		"private:journal": {true, "journal", true}, " private:Journal ": {true, "Journal", true},
		"private:": {false, tasksyntax.NoSpace("private:"), false}, "private": {true, "", true},
	} {
		if private, group, known := newListPlace(v); private != want.private || group != want.group || known != want.known {
			t.Errorf("newListPlace(%q): %v %q %v", v, private, group, known)
		}
	}
	if got := forValue("private:Journal"); got != "private:journal" {
		t.Errorf("forValue: %q", got)
	}
	var b strings.Builder
	data := map[string]any{"Create": true, "Ref": "private/journal/todo", "Name": "todo", "Private": true, "Group": "journal"}
	if err := templates.ExecuteTemplate(&b, "tasks_no_list", data); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), `<input type="hidden" name="for" value="private:journal">`) || strings.Contains(b.String(), `name="private"`) {
		t.Errorf("the button posts: %s", b.String())
	}
}

// A private space's list on the Tasks page: its pin reads "Journal / todo"
// with the lock (TaskPlace's Private), New list… offers the space to its
// user alone ("🔒 Journal: only you", private:journal), and comes back
// from a refusal there with the refusal of that space's lists: the name
// taken in the journal, never a check against the personal space's.
func TestAPrivateSpacesListOnTheTasksPage(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	alice := access.AsUser("alice")
	var ref string
	var err error
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Spaces.MakePrivateSpaceOp(ph, alice, "journal", "Journal"); err != nil {
			t.Fatal(err)
		}
		ref, err = wk.Tasks.CreateListOp(ph, alice, "todo", true, true, "journal", "", nil)
	})
	if err != nil || ref != "private/journal/todo" {
		t.Fatalf("made %q: %v", ref, err)
	}
	sv := web(wk)
	rq := sv.newReq(withUser(httptest.NewRequest("GET", "/tasks", nil), "alice"))
	i := slices.IndexFunc(sv.taskPlaces(rq), func(p TaskPlace) bool { return p.Key == "list:"+ref })
	if i < 0 {
		t.Fatalf("no pin of %s in %+v", ref, sv.taskPlaces(rq))
	}
	if p := sv.taskPlaces(rq)[i]; p.Label != "Journal / todo" || !p.Private || !p.Pinned || p.Group != "" {
		t.Errorf("its pin: %+v", p)
	}
	want := listPlace{"private:journal", "🔒 Journal: only you"}
	if places := sv.newListPlaces(alice); !slices.Contains(places, want) {
		t.Errorf("alice's For: %+v", places)
	}
	for _, who := range []asker.Asker{access.AsUser("bob"), {Name: "alice", NoPrivate: true}} {
		if places := sv.newListPlaces(who); slices.ContainsFunc(places, func(p listPlace) bool { return strings.HasPrefix(p.For, privateFor) }) {
			t.Errorf("%+v is offered %+v", who, places)
		}
	}
	if l := wk.Tasks.TaskLists(alice)[ref]; listFor(l) != "private:journal" || homeFor("private/journal") != "private:journal" {
		t.Errorf("the For of its list and of its pages: %q %q", listFor(l), homeFor("private/journal"))
	}
	v := &tasksPageView{Users: true, NewListName: "Todo", NewListPlaces: sv.newListPlaces(alice)}
	sv.newListDialog(rq, url.Values{"newlist_for": {"private:journal"}, "newlist_name": {"Todo"}}, v, nil)
	if v.NewListFor != "private:journal" || v.NewListError != "There is a list #todo already" {
		t.Errorf("back from a refusal: For %q, %q", v.NewListFor, v.NewListError)
	}
}
