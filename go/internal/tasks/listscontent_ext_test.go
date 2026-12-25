package tasks

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// A list's name: one word, as an embed can write it; one a list of its
// space has is taken, and free in every other space.
func TestCreateList(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	accesstest.Users(t, cn.Access, "alice", "bob", "vera")
	cn.Settings().Users["vera"].Role = people.RoleViewer
	ph := sharedtest.HoldPages(t, cn)
	if ref := mustList(t, ph, cn, "alice", " #Shop List ", false); ref != "shop-list" {
		t.Errorf("made %q", ref)
	}
	if ref := mustList(t, ph, cn, "alice", "gifts", true); ref != "private/gifts" || !cn.TaskLists(access.AsUser("alice"))["private/gifts"].Private() {
		t.Errorf("private list %q", ref)
	}
	if _, ok := cn.TaskLists(access.AsUser("bob"))["private/gifts"]; ok {
		t.Error("bob sees alice's list")
	}
	for _, bad := range []string{"", "  ", "a,b", "a|b", "a=b", "a[b", `a"b`, "a/b", "none", " #None ", "inbox", " #Inbox "} {
		if _, err := cn.CreateListOp(ph, access.AsUser("alice"), bad, false, false, "", ""); !listsContentRefusedWith(err, refusal.RefusedInvalid) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	// A name of a list of the same space, the main one or her own.
	for _, c := range []struct {
		name    string
		private bool
	}{{"Shop-List", false}, {"gifts", true}} {
		if _, err := cn.CreateListOp(ph, access.AsUser("alice"), c.name, c.private, false, "", ""); !listsContentRefusedWith(err, refusal.RefusedExists) {
			t.Errorf("%+v: %v", c, err)
		}
	}
	// In another space the name is free: her own shop-list, bob's gifts of
	// the main space beside her own.
	if ref := mustList(t, ph, cn, "alice", "shop-list", true); ref != "private/shop-list" {
		t.Errorf("made %q", ref)
	}
	mustList(t, ph, cn, "bob", "gifts", false)
	if got := tasksyntax.SortedKeys(cn.TaskLists(access.AsUser("alice"))); !slices.Equal(got, []string{"gifts", "private/gifts", "private/shop-list", "shop-list"}) {
		t.Errorf("alice's lists %v", got)
	}
	if _, err := cn.CreateListOp(ph, access.AsUser("vera"), "x", false, false, "", ""); !listsContentRefusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("a viewer made a list: %v", err)
	}
}

// A task goes into a list by naming it; a new one may start private, and a
// private list's task is in its user's files. One that names no list is in
// its maker's Inbox, private too; a shared task is always in a list.
func TestTaskInAList(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	accesstest.Users(t, cn.Access, "alice", "bob")
	storetest.GitOn(t, cn.Store) // a move between spaces kept apart needs their history
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	mustList(t, ph, cn, "alice", "gifts", true)
	milk := newTestTask(t, ph, cn, "alice", "Milk", false, "list", "Shop")
	cake := newTestTask(t, ph, cn, "alice", "Cake", false, "list", "private/gifts")
	loose := newTestTask(t, ph, cn, "alice", "Loose", false, "list", "", "tags", "shop") // a tag is a tag
	if milk.List != "shop" || milk.Owner != taskmodel.SharedOwner() || cake.List != "gifts" || cake.Owner != taskmodel.UserOwner("alice") || loose.List != "" || loose.Owner != taskmodel.UserOwner("alice") {
		t.Fatalf("milk %+v, cake %+v, loose %+v", milk, cake, loose)
	}
	if !strings.Contains(accesstest.File(t, cn.Access, cn.TaskFiles.PathIn(taskmodel.UserOwner("alice"), "gifts", "tasks.json")), "Cake") || strings.Contains(accesstest.File(t, cn.Access, cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "shop", "tasks.json")), "Cake") {
		t.Error("the private list's task isn't in her files")
	}
	set := func(id string, kv ...any) error {
		data := jsonobj.Obj{}
		for i := 0; i+1 < len(kv); i += 2 {
			data.Set(kv[i].(string), kv[i+1])
		}
		_, err := cn.UpdateTask(access.AsUser("alice"), id, data, "")
		return err
	}
	if err := set(milk.ID, "list", "nope"); err == nil {
		t.Error("a list that isn't there")
	}
	if err := set(milk.ID, "list", "private/gifts"); err == nil {
		t.Error("a shared task went into a private list")
	}
	if err := set(cake.ID, "list", "private/gifts", "title", "Cake!"); err != nil { // the list it is in: no change, no question
		t.Error(err)
	}
	asked := set(cake.ID, "list", "shop")
	if asked == nil {
		t.Error("a private task was shared without asking")
	}
	if err := set(cake.ID, "list", "shop", "confirm", sharedtest.ConfirmOf(t, asked, "shop")); err != nil {
		t.Fatal(err)
	}
	if got := openByID(cn, "bob")[cake.ID]; got == nil || got.List != "shop" || got.Owner != taskmodel.SharedOwner() {
		t.Errorf("shared into shop: %+v", got)
	}
	// A shared task doesn't leave its list for none: that is an Inbox, and
	// what others have seen stays shared.
	for _, none := range []any{"", "inbox", "none", nil} {
		if err := set(milk.ID, "list", none); err != tasksyntax.ErrSharedListed || openByID(cn, "bob")[milk.ID].List != "shop" {
			t.Errorf("a shared task out of its list (%v): %v", none, err)
		}
	}
	// A private one does: into her Inbox, still hers alone, no share needed;
	// and back into a private list.
	extra := newTestTask(t, ph, cn, "alice", "Extra", false, "list", "private/gifts")
	if err := set(extra.ID, "list", ""); err != nil {
		t.Errorf("a private task into the Inbox: %v", err)
	}
	if got := openByID(cn, "alice")[extra.ID]; got.List != "" || got.Owner != taskmodel.UserOwner("alice") || openByID(cn, "bob")[extra.ID] != nil {
		t.Errorf("in her Inbox: %+v", got)
	}
	if err := set(extra.ID, "list", "private/gifts"); err != nil || openByID(cn, "alice")[extra.ID].List != "gifts" {
		t.Errorf("from the Inbox into her private list: %v", err)
	}
	// The Inbox's task is shared by filing it into a shared list, asked
	// first as a move to another space is.
	asked = set(loose.ID, "list", "shop")
	if asked == nil {
		t.Error("an Inbox task was shared without asking")
	}
	if err := set(loose.ID, "list", "shop", "confirm", sharedtest.ConfirmOf(t, asked, "shop")); err != nil {
		t.Fatal(err)
	}
	if got := openByID(cn, "bob")[loose.ID]; got == nil || got.List != "shop" || got.Owner != taskmodel.SharedOwner() {
		t.Errorf("filed into shop: %+v", got)
	}
	// Bob has no list "gifts": hers is not his to name.
	data := jsonobj.Obj{}
	data.Set("title", "Sneaky")
	data.Set("list", "private/gifts")
	if _, err := cn.CreateTask(access.AsUser("bob"), data, "c"); err == nil {
		t.Error("bob made a task in alice's list")
	}
}

// A private list made shared takes its tasks with it; never the other way.
func TestShareList(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	accesstest.Users(t, cn.Access, "alice", "bob")
	storetest.GitOn(t, cn.Store) // a move between spaces kept apart needs their history
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "gifts", true)
	mustList(t, ph, cn, "alice", "shop", false)
	cake := newTestTask(t, ph, cn, "alice", "Cake", false, "list", "private/gifts")
	if _, err := cn.ShareListOp(ph, access.AsUser("alice"), "shop", "", "", ""); !listsContentRefusedWith(err, refusal.RefusedUnchanged) {
		t.Errorf("a shared list shared: %v", err)
	}
	if _, err := cn.ShareListOp(ph, access.AsUser("bob"), "private/gifts", "", "", ""); !listsContentRefusedWith(err, refusal.RefusedNotFound) {
		t.Errorf("bob shared alice's list: %v", err)
	}
	_, asked := cn.ShareListOp(ph, access.AsUser("alice"), "private/gifts", "", "", "")
	if _, err := cn.ShareListOp(ph, access.AsUser("alice"), "private/gifts", "", sharedtest.AskDigest(t, asked), ""); err != nil {
		t.Fatal(err)
	}
	if l, ok := cn.TaskLists(access.AsUser("bob"))["gifts"]; !ok || l.Private() {
		t.Errorf("bob's view of it: %+v", l)
	}
	if got := openByID(cn, "bob")[cake.ID]; got == nil || got.List != "gifts" || got.Owner != taskmodel.SharedOwner() {
		t.Errorf("its task: %+v", got)
	}
	// A name a list of the main space has already: hers stays hers.
	mustList(t, ph, cn, "alice", "wishes", true)
	mustList(t, ph, cn, "bob", "wishes", false)
	if _, err := cn.ShareListOp(ph, access.AsUser("alice"), "private/wishes", "", "", ""); !listsContentRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("shared onto a shared list's name: %v", err)
	}
}

// The filter, case by case: the cases the browser's filter runs through too
// (TasksCore.parseFilter and matchesFilter, tests/test_tasks_core.py). anna
// asks, in a wiki with anna and bob; a task's list is its address, as the
// API gives it, home the space a plain name is read in (none: the main
// space), and today the wiki's day the date words are read on.
func TestFilterCases(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	accesstest.Users(t, cn.Access, "anna", "bob")
	now := clock(t, cn, time.Now())
	raw, err := os.ReadFile("../../testdata/filter_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Q, Home, Today string
		Task                 struct {
			Title, Description, List, Assignee, Importance string
			CreatedBy                                      string `json:"created_by"`
			StartDate                                      string `json:"start_date"`
			DueDate                                        string `json:"due_date"`
			Tags, Followers                                []string
			Private                                        bool
		}
		Want bool
	}
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) < 40 {
		t.Fatalf("the cases: %v (%d)", err, len(cases))
	}
	for _, c := range cases {
		owner := func(space string) access.Owner {
			switch space {
			case "", "main":
				return taskmodel.SharedOwner()
			case "private":
				return taskmodel.UserOwner("anna")
			}
			return taskmodel.SpaceOwner(space)
		}
		list := tasksyntax.ParseListAddress(c.Task.List)
		task := &access.Task{Title: c.Task.Title, Description: c.Task.Description, List: list.Name, Owner: owner(list.Space), Assignee: c.Task.Assignee,
			Importance: c.Task.Importance, CreatedBy: c.Task.CreatedBy, Tags: c.Task.Tags, Followers: c.Task.Followers,
			StartDate: c.Task.StartDate, DueDate: c.Task.DueDate}
		if day, ok := cn.ParseDay(c.Today); ok {
			*now = day.Add(12 * time.Hour)
		}
		if c.Task.Private {
			task.Owner = taskmodel.UserOwner("anna")
		}
		if got := cn.ParseTaskFilter(c.Q, owner(c.Home)).Matches(cn, task, access.AsUser("anna"), access.AsUser("anna")); got != c.Want {
			t.Errorf("%s (%q): %v, want %v", c.Name, c.Q, got, c.Want)
		}
		// A case of date words alone is search_tasks' too (DateWords),
		// where a day that names none is refused before any task is read.
		if f, rest, bad := cn.DateWords(c.Q, cn.Today()); strings.TrimSpace(rest) == "" && bad == "" {
			if got := f.Matches(cn, task, access.AsUser("anna"), access.AsUser("anna")); got != c.Want {
				t.Errorf("%s (%q), as search_tasks' date words: %v, want %v", c.Name, c.Q, got, c.Want)
			}
		}
	}
}

// A list's settings are its registry's: what List settings… may set, each
// checked as an embed's would be; its tabs' names and limits are its
// tabs', no setting. A new list's set of tabs is stored with it, Open
// alone.
func TestListSettings(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	accesstest.Users(t, cn.Access, "alice")
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	if err := cn.SetListSettingsOp(alice, "shop", map[string]string{"group": "day", "keep": "yes", "new": "food", "noshare": "1"}); err != nil {
		t.Fatal(err)
	}
	l := cn.TaskLists(alice)["shop"]
	if l.Params.Get("group") != "day" || l.Params.Get("keep") != "1" || l.Params.Get("new") != "food" || !l.NoShare {
		t.Errorf("settings %v noshare %v", l.Params.M, l.NoShare)
	}
	for _, sharing := range []bool{false, true} {
		rq := &shared.Req{User: alice, Sharing: sharing}
		if _, named := cn.NamedListsFor(rq)["shop"]; named == sharing {
			t.Errorf("sharing %v: a list not for sharing is named: %v", sharing, named)
		}
		if _, there := cn.TaskListsFor(rq)["shop"]; !there {
			t.Errorf("sharing %v: naming the lists took shop off the request's own", sharing)
		}
	}
	if err := cn.SetListSettingsOp(alice, "shop", map[string]string{"group": "", "noshare": ""}); err != nil {
		t.Fatal(err)
	}
	if l := cn.TaskLists(alice)["shop"]; l.Params.Has("group") || l.NoShare || l.Params.Get("keep") != "1" {
		t.Errorf("after taking two out: %v", l.Params.M)
	}
	for _, bad := range []map[string]string{{"limit": "8"}, {"labels": "Catalogue,Shopping"}, {"group": "week"}, {"view": "plan"}, {"tag": "x"}, {"list": "other"}, {"pin": "1"}} {
		if err := cn.SetListSettingsOp(alice, "shop", bad); !listsContentRefusedWith(err, refusal.RefusedInvalid) {
			t.Errorf("%v: %v", bad, err)
		}
	}
	if err := cn.SetListSettingsOp(alice, "nope", map[string]string{"keep": "1"}); !listsContentRefusedWith(err, refusal.RefusedNotFound) {
		t.Errorf("a list that isn't there: %v", err)
	}
	if !strings.Contains(accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, layouttest.Tasks(layouttest.Main), "lists.json")), "{\"name\": \"shop\", \"keep\": \"1\", \"new\": \"food\", \"owners\": [\"alice\"], \"tabs\": [\n      {\"name\": \"Open\", \"open\": \"1\"}\n    ]}") {
		t.Errorf("the registry:\n%s", accesstest.File(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.SharedOwner())))
	}
}

// A snapshot (an import's) puts a task back where it was, and never makes a
// private task shared: one whose list is gone, or isn't as private as the
// task was, is in its user's Inbox, a shared one's too (diverted: it didn't
// ask for that).
func TestPlaceSnapshot(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	snap := func(list string, private bool) jsonobj.Obj {
		o := jsonobj.Obj{}
		o.Set("list", list)
		o.Set("private", private)
		return o
	}
	type place struct {
		list     string
		private  bool
		wantList string
		wantBy   access.Owner
		diverted bool
	}
	check := func(user string, cases []place) {
		t.Helper()
		lists := cn.TaskLists(access.AsUser(user))
		for _, c := range cases {
			task := &access.Task{Assignee: "bob"}
			diverted, err := cn.placeSnapshot(access.AsUser(user), task, snap(c.list, c.private), lists)
			if err != nil {
				t.Errorf("%q %+v: %v", user, c, err)
				continue
			}
			if task.List != c.wantList || task.Owner != c.wantBy || diverted != c.diverted || (task.Owner != taskmodel.SharedOwner()) != (task.Assignee == "") {
				t.Errorf("%q %+v: list %q owner %q diverted %v assignee %q", user, c, task.List, task.Owner, diverted, task.Assignee)
			}
		}
	}
	accesstest.Users(t, cn.Access, "alice", "bob")
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	mustList(t, ph, cn, "alice", "gifts", true)
	check("alice", []place{
		{"shop", false, "shop", taskmodel.SharedOwner(), false},
		{"gifts", true, "gifts", taskmodel.UserOwner("alice"), false},
		{"gifts", false, "", taskmodel.UserOwner("alice"), true},     // a shared task with her private list's name
		{"shop", true, "", taskmodel.UserOwner("alice"), true},       // a private one whose list is shared: her Inbox
		{"long-gone", true, "", taskmodel.UserOwner("alice"), true},  // its list is gone
		{"", true, "", taskmodel.UserOwner("alice"), false},          // it was in her Inbox
		{"long-gone", false, "", taskmodel.UserOwner("alice"), true}, // a shared one's too
		{"", false, "", taskmodel.UserOwner("alice"), true},          // a shared one that names none
	})
	// A nameless asker has no Inbox: a shared task of theirs goes in the list
	// it names or is refused, as a private one is, never made a shared one
	// (snapshotPrivate).
	check("", []place{{"shop", false, "shop", taskmodel.SharedOwner(), false}})
	for _, who := range []string{"", store.Visitor} {
		lists := cn.TaskLists(access.AsUser(who))
		for _, list := range []string{"gifts", "", "shop"} {
			task := &access.Task{Assignee: "bob"}
			if _, err := cn.placeSnapshot(access.AsUser(who), task, snap(list, true), lists); err == nil {
				t.Errorf("%q's private snapshot in %q: placed in %q of %q", who, list, task.List, task.Owner)
			}
		}
		task := &access.Task{}
		if _, err := cn.placeSnapshot(access.AsUser(who), task, snap("long-gone", false), lists); err == nil {
			t.Errorf("%q's shared snapshot of no list: placed in %q of %q", who, task.List, task.Owner)
		}
		// Nor imported into a shared list, where one with an Inbox has it go there.
		shop := lists["shop"]
		task = &access.Task{}
		if _, err := cn.placeImported(access.AsUser(who), task, snap("", true), importTarget{list: &shop, lists: lists}); err == nil {
			t.Errorf("%q's private task imported into shop: placed in %q of %q", who, task.List, task.Owner)
		}
	}
	// No list is made for a user's private tasks any more.
	if _, ok := cn.TaskLists(access.AsUser("alice"))["private"]; ok {
		t.Error("a list private was made")
	}
}

// The Inbox: a task that names no list. It is its maker's alone, kept in
// their files, with no list made for it. A task there has no assignee. One
// with no private folder has no Inbox, and no shared one stands in for it.
func TestInbox(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	accesstest.Users(t, cn.Access, "alice", "bob", "vera")
	storetest.GitOn(t, cn.Store) // a move between spaces kept apart needs their history
	// A shared task in no list, from a file by hand: a stray until the
	// next start, which puts it in #general.
	loose := &access.Task{ID: "loose", Title: "Loose", CreatedAt: "2026-01-01T10:00:00"}
	storeTasksByHand(t, cn, cn.TaskFiles.OpenPath(taskmodel.SharedOwner()), loose)
	shared := accesstest.File(t, cn.Access, cn.TaskFiles.OpenPath(taskmodel.SharedOwner()))
	for _, list := range []any{"-", "", "inbox"} {
		data := jsonobj.Obj{}
		data.Set("title", "Nobody's")
		if list != "-" {
			data.Set("list", list)
		}
		if _, err := cn.CreateTask(access.Asker{}, data, "Create task"); err == nil || err.Error() != MsgTaskNoInbox.With().String() {
			t.Errorf("a nameless asker's task in no list (%v): %v", list, err)
		}
	}
	if accesstest.File(t, cn.Access, cn.TaskFiles.OpenPath(taskmodel.SharedOwner())) != shared {
		t.Error("a nameless asker's task was written to the shared tasks")
	}
	cn.Settings().Users["vera"].Role = people.RoleViewer
	if cn.InboxOwner(access.AsUser("alice")) != taskmodel.UserOwner("alice") || cn.InboxOwner(access.AsUser(store.Visitor)) != taskmodel.SharedOwner() {
		t.Error("InboxOwner")
	}
	make := func(user string, kv ...any) (*access.Task, error) {
		data := jsonobj.Obj{}
		for i := 0; i+1 < len(kv); i += 2 {
			data.Set(kv[i].(string), kv[i+1])
		}
		return cn.CreateTask(access.AsUser(user), data, "Create task")
	}
	// No list, an empty one, null, "inbox" and "none": her Inbox.
	for i, list := range []any{"-", "", nil, "inbox", " Inbox ", "none"} {
		kv := []any{"title", "Capture " + string(rune('a'+i))}
		if list != "-" {
			kv = append(kv, "list", list)
		}
		task, err := make("alice", kv...)
		if err != nil || task.List != "" || task.Owner != taskmodel.UserOwner("alice") {
			t.Errorf("list %v: %+v, %v", list, task, err)
			continue
		}
		if _, sees := openByID(cn, "bob")[task.ID]; sees {
			t.Errorf("list %v: bob sees alice's capture", list)
		}
		if !cn.MineFilter(access.AsUser("alice"), cn.TaskLists(access.AsUser("alice")))(task) {
			t.Errorf("list %v: her capture isn't in her My tasks", list)
		}
	}
	if !strings.Contains(accesstest.File(t, cn.Access, cn.TaskFiles.OpenPath(taskmodel.UserOwner("alice"))), "Capture a") || strings.Contains(accesstest.File(t, cn.Access, cn.TaskFiles.OpenPath(taskmodel.SharedOwner())), "Capture") {
		t.Error("her captures aren't in her files alone")
	}
	// No list is made for them, and nothing is pinned.
	if len(cn.TaskLists(access.AsUser("alice"))) != 0 || len(cn.PinnedLists(access.AsUser("alice"), cn.TaskLists(access.AsUser("alice")))) != 0 || accesstest.File(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice"))) != "" {
		t.Errorf("her lists %v", tasksyntax.SortedKeys(cn.TaskLists(access.AsUser("alice"))))
	}
	// An Inbox task is nobody else's, when made or later; its user's own
	// name is what it is already, and none is kept.
	if _, err := make("alice", "title", "For bob", "assignee", "bob"); !listsContentRefusedWith(err, refusal.RefusedInvalid) || !strings.Contains(err.Error(), "shared list") {
		t.Errorf("an Inbox task for bob: %v", err)
	}
	for _, who := range []string{"alice", "me"} {
		if own, err := make("alice", "title", "For "+who, "assignee", who); err != nil || !own.Private() || own.Assignee != "" {
			t.Errorf("an Inbox task for %s: %+v, %v", who, own, err)
		}
	}
	capture, _ := make("alice", "title", "Mine")
	set := jsonobj.Obj{}
	set.Set("assignee", "bob")
	if _, err := cn.UpdateTask(access.AsUser("alice"), capture.ID, set, ""); !listsContentRefusedWith(err, refusal.RefusedInvalid) {
		t.Errorf("an Inbox task assigned: %v", err)
	}
	// Filed into a shared list with share, it can be, in the same write.
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "team", false)
	set.Set("list", "team")
	_, asked := cn.UpdateTask(access.AsUser("alice"), capture.ID, set, "")
	if asked == nil {
		t.Error("filed without asking")
	}
	set.Set("confirm", sharedtest.ConfirmOf(t, asked, "team"))
	if _, err := cn.UpdateTask(access.AsUser("alice"), capture.ID, set, ""); err != nil {
		t.Fatal(err)
	}
	if got := openByID(cn, "bob")[capture.ID]; got == nil || got.List != "team" || got.Owner != taskmodel.SharedOwner() || got.Assignee != "bob" {
		t.Errorf("filed: %+v", got)
	}
	// A viewer makes no task, so has no Inbox to fill.
	if _, err := make("vera", "title", "Hers"); !listsContentRefusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("a viewer's task: %v", err)
	}
	// The stray is shared and in no list until the next start.
	if got := openByID(cn, "bob")[loose.ID]; got == nil || got.Owner != taskmodel.SharedOwner() || got.List != "" {
		t.Errorf("the task from before: %+v", got)
	}
	// An Inbox is its user's own tasks in no list: not a stray shared
	// one, nor another user's.
	for _, who := range []string{"alice", "bob"} {
		inbox := cn.ScopeFilter(access.AsUser(who), "inbox", cn.TaskLists(access.AsUser(who)))
		if inbox(loose) {
			t.Errorf("the stray shared task is in %s's Inbox", who)
		}
		if mine := newTestTask(t, ph, cn, "alice", "Inbox of alice "+who, false, "list", ""); inbox(mine) != (who == "alice") {
			t.Errorf("alice's capture in %s's Inbox: %v", who, inbox(mine))
		}
		// One in no list in a private space of hers (a file by hand) is
		// hers alone too.
		if kept := (&access.Task{ID: "kept", Owner: taskmodel.PrivateSpaceOwner("alice", "journal")}); inbox(kept) != (who == "alice") {
			t.Errorf("alice's private space's task in %s's Inbox: %v", who, inbox(kept))
		}
	}
	if err := cn.FileInGeneral(); err != nil {
		t.Fatal(err)
	}
	if got := openByID(cn, "bob")[loose.ID]; got == nil || got.Owner != taskmodel.SharedOwner() || got.List != tasksyntax.GeneralListName {
		t.Errorf("the task from before, after a start: %+v", got)
	}
}

// A start reads every task file to file tasks and set up the lists once;
// from then on, while git says the task files are as Zonewiki left them, a
// start reads the open tasks' files and this month's closed ones, not the
// archives. A file changed by hand, a mark from before the wiki had users,
// or no mark, and it reads them again.
func TestAStartReadsTheArchivesWhenItMust(t *testing.T) {
	storetest.OnDiskOnly(t, "commits by git commit, read with git log and status")
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := testTasks(t, nil)
	TaskMarkDelay = 10 * time.Millisecond
	t.Cleanup(func() { TaskMarkDelay = 3 * time.Second })
	accesstest.Users(t, cn.Access, "alice", "bob")
	storetest.GitOn(t, cn.Store)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	done := newTestTask(t, ph, cn, "alice", "Milk", false, "list", "shop")
	newTestTask(t, ph, cn, "alice", "Eggs", false, "list", "shop")
	closeIt := jsonobj.Obj{}
	closeIt.Set("completed", true)
	if _, err := cn.UpdateTask(access.AsUser("alice"), done.ID, closeIt, ""); err != nil {
		t.Fatal(err)
	}
	// Closed years ago: an archive.
	closedFile := cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "shop", "closed.json")
	tasks := cn.TaskFiles.ReadLenient(closedFile)
	tasks[0].ClosedAt = "2001-05-01T10:00:00"
	if err := taskfiles.Write(closedFile, tasks, false); err != nil {
		t.Fatal(err)
	}
	archive := cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "shop", "closed-2001-05.json")
	start := func() (parsed int64, readArchive bool) {
		cn.TaskFiles.ForgetParsed()
		before := taskfiles.Parsed()
		cn.SetUpTasks()
		return taskfiles.Parsed() - before, cn.TaskFiles.KeepsParsed(archive)
	}
	if tasksAllChecked(cn) {
		t.Fatal("checked before any start")
	}
	start() // files the old task under its month, and leaves the mark
	if !pagefiles.Exists(archive) || !tasksAllChecked(cn) {
		t.Fatalf("after the first start: archive %v, checked %v", pagefiles.Exists(archive), tasksAllChecked(cn))
	}
	if n, read := start(); read {
		t.Errorf("a start with nothing to do read the archive (%d files parsed)", n)
	}
	// A task file changed by hand: read again, and written in Zonewiki's format.
	raw, _ := os.ReadFile(archive)
	if err := os.WriteFile(archive, append([]byte(" "), raw...), 0o666); err != nil {
		t.Fatal(err)
	}
	if tasksAllChecked(cn) {
		t.Error("checked with a task file changed by hand")
	}
	if _, read := start(); !read || !tasksAllChecked(cn) {
		t.Errorf("after a hand edit: read %v, checked %v", read, tasksAllChecked(cn))
	}
	// A task file committed by hand (or pulled): no commit of Zonewiki's.
	raw, _ = os.ReadFile(archive)
	if err := os.WriteFile(archive, append([]byte("\n"), raw...), 0o666); err != nil {
		t.Fatal(err)
	}
	if r := storeGitMain(t, cn, "commit", "-qam", "By hand"); r.Code != 0 || tasksAllChecked(cn) {
		t.Errorf("checked with a task file committed by hand (%d %s)", r.Code, r.Stderr)
	}
	start()
	// Zonewiki's own commit of a task file: the mark follows it.
	title := jsonobj.Obj{}
	title.Set("title", "Eggs, a dozen")
	for _, x := range cn.TaskFiles.Open(access.AsUser("alice")) {
		if x.Title == "Eggs" {
			if _, err := cn.UpdateTask(access.AsUser("alice"), x.ID, title, ""); err != nil {
				t.Fatal(err)
			}
		}
	}
	for i := 0; i < 200 && !tasksAllChecked(cn); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if !tasksAllChecked(cn) {
		mark, _ := os.ReadFile(cn.TasksCheckedPath())
		t.Errorf("not checked after Zonewiki's own commit of a task file: mark %q, head %q, status %q, log %q", mark,
			accesstest.Head(t, cn.Access), storeGitMain(t, cn, "status", "--porcelain", "--untracked-files=all").Stdout,
			storeGitMain(t, cn, "log", "--format=%h %s", "-4").Stdout)
	}
	// The mark's commit gone (a history rewritten): git can't say what came
	// after it, so the files are read, not taken for Zonewiki's own.
	if mark, err := os.ReadFile(cn.TasksCheckedPath()); err == nil {
		sha := strings.TrimPrefix(regexp.MustCompile(`head=[0-9a-f]{7,64}`).FindString(string(mark)), "head=")
		if sha == "" {
			t.Fatalf("no commit in the mark %q", mark)
		}
		gone := strings.Repeat("e", len(sha))
		if err := os.WriteFile(cn.TasksCheckedPath(), []byte(strings.Replace(string(mark), sha, gone, 1)), 0o666); err != nil {
			t.Fatal(err)
		}
		if tasksAllChecked(cn) {
			t.Error("checked though the mark's commit is no longer there")
		}
		if err := os.WriteFile(cn.TasksCheckedPath(), mark, 0o666); err != nil {
			t.Fatal(err)
		}
	}
	// A mark left before the wiki had users (it says users=false): its
	// shared tasks may be in no list, so the files are read again.
	if mark, err := os.ReadFile(cn.TasksCheckedPath()); err != nil || !strings.HasPrefix(string(mark), "2 users=true head=") {
		t.Errorf("the mark %q (%v)", mark, err)
	} else {
		if err := os.WriteFile(cn.TasksCheckedPath(), []byte(strings.Replace(string(mark), "users=true", "users=false", 1)), 0o666); err != nil {
			t.Fatal(err)
		}
		if tasksAllChecked(cn) {
			t.Error("checked with a mark from before the wiki had users")
		}
		if _, read := start(); !read || !tasksAllChecked(cn) {
			t.Errorf("after a mark from before users: read %v, checked %v", read, tasksAllChecked(cn))
		}
	}
	// Without git nothing says that the files didn't change.
	cn.Cfg.Caps.History = false
	if tasksAllChecked(cn) {
		t.Error("checked without git")
	}
}

// DateWords takes the filter's date words out of a query, read on the
// wiki's today, and leaves the rest in order: a word inside a "phrase"
// and one after a - stay, and the first word that names no day is said.
func TestDateWordsLeaveTheRestOfTheQuery(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	clock(t, cn, time.Date(2026, 12, 10, 12, 0, 0, 0, cn.Zone())) // a Thursday
	f, rest, bad := cn.DateWords(`budget BY:fri "meet due:x then" -start:y due:<=+2 notes`, cn.Today())
	if got := strings.Join(strings.Fields(rest), " "); got != `budget "meet due:x then" -start:y notes` || bad != "" {
		t.Errorf("rest %q, bad %q", got, bad)
	}
	for due, want := range map[string]bool{"2026-12-11": true, "2026-12-12": false} {
		if got := f.Matches(cn, &access.Task{Title: "t", DueDate: due}, access.AsUser(""), access.AsUser("")); got != want {
			t.Errorf("due %s: %v", due, got)
		}
	}
	// A quote that opens no phrase, as the search reads one (ParseQuery):
	// the date word in its reach is still one.
	for q, want := range map[string]string{`"budget by:today`: `"budget`, `x"a by:today b"`: `x"a b"`} {
		if _, rest, _ := cn.DateWords(q, cn.Today()); strings.Join(strings.Fields(rest), " ") != want {
			t.Errorf("%s: rest %q, want %q", q, rest, want)
		}
	}
	for q, want := range map[string]string{"due:xyz by:nope": "due:xyz", "a by:": "by:", "due:none by:today": ""} {
		if _, _, bad := cn.DateWords(q, cn.Today()); bad != want {
			t.Errorf("%s: bad %q, want %q", q, bad, want)
		}
	}
}
