package wiki_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/content"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// A list's name: one word, as an embed can write it; one a list of its
// space has is taken, and free in every other space.
func TestCreateList(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob", "vera")
	wk.Settings().Users["vera"].Role = people.RoleViewer
	if ref := wikitest.MustList(t, wk, "alice", " #Shop List ", false); ref != "shop-list" {
		t.Errorf("made %q", ref)
	}
	if ref := wikitest.MustList(t, wk, "alice", "gifts", true); ref != "private/gifts" || !wk.TaskLists(access.AsUser("alice"))["private/gifts"].Private() {
		t.Errorf("private list %q", ref)
	}
	if _, ok := wk.TaskLists(access.AsUser("bob"))["private/gifts"]; ok {
		t.Error("bob sees alice's list")
	}
	for _, bad := range []string{"", "  ", "a,b", "a|b", "a=b", "a[b", `a"b`, "a/b", "none", " #None ", "inbox", " #Inbox "} {
		if _, err := wk.CreateListOp(access.AsUser("alice"), bad, false, false, "", ""); !wikitest.RefusedWith(err, refusal.RefusedInvalid) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	// A name of a list of the same space, the main one or her own.
	for _, c := range []struct {
		name    string
		private bool
	}{{"Shop-List", false}, {"gifts", true}} {
		if _, err := wk.CreateListOp(access.AsUser("alice"), c.name, c.private, false, "", ""); !wikitest.RefusedWith(err, refusal.RefusedExists) {
			t.Errorf("%+v: %v", c, err)
		}
	}
	// In another space the name is free: her own shop-list, bob's gifts of
	// the main space beside her own.
	if ref := wikitest.MustList(t, wk, "alice", "shop-list", true); ref != "private/shop-list" {
		t.Errorf("made %q", ref)
	}
	wikitest.MustList(t, wk, "bob", "gifts", false)
	if got := tasksyntax.SortedKeys(wk.TaskLists(access.AsUser("alice"))); !slices.Equal(got, []string{"gifts", "private/gifts", "private/shop-list", "shop-list"}) {
		t.Errorf("alice's lists %v", got)
	}
	if _, err := wk.CreateListOp(access.AsUser("vera"), "x", false, false, "", ""); !wikitest.RefusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("a viewer made a list: %v", err)
	}
}

// A task goes into a list by naming it; a new one may start private, and a
// private list's task is in its user's files. One that names no list is in
// its maker's Inbox, private too; a shared task is always in a list.
func TestTaskInAList(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	wikitest.MustList(t, wk, "alice", "shop", false)
	wikitest.MustList(t, wk, "alice", "gifts", true)
	milk := wikitest.NewTask(t, wk, "alice", "Milk", false, "list", "Shop")
	cake := wikitest.NewTask(t, wk, "alice", "Cake", false, "list", "private/gifts")
	loose := wikitest.NewTask(t, wk, "alice", "Loose", false, "list", "", "tags", "shop") // a tag is a tag
	if milk.List != "shop" || milk.Owner != "" || cake.List != "gifts" || cake.Owner != "alice" || loose.List != "" || loose.Owner != "alice" {
		t.Fatalf("milk %+v, cake %+v, loose %+v", milk, cake, loose)
	}
	if !strings.Contains(wikitest.FileText(t, wk.TaskFiles.PathIn("alice", "gifts", "tasks.json")), "Cake") || strings.Contains(wikitest.FileText(t, wk.TaskFiles.PathIn("", "shop", "tasks.json")), "Cake") {
		t.Error("the private list's task isn't in her files")
	}
	set := func(id string, kv ...any) error {
		data := wiki.JSONObj{}
		for i := 0; i+1 < len(kv); i += 2 {
			data.Set(kv[i].(string), kv[i+1])
		}
		_, err := wk.UpdateTask(access.AsUser("alice"), id, data, "")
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
	if err := set(cake.ID, "list", "shop", "confirm", wikitest.ConfirmOf(t, asked, "shop")); err != nil {
		t.Fatal(err)
	}
	if got := wikitest.OpenByID(wk, "bob")[cake.ID]; got == nil || got.List != "shop" || got.Owner != "" {
		t.Errorf("shared into shop: %+v", got)
	}
	// A shared task doesn't leave its list for none: that is an Inbox, and
	// what others have seen stays shared.
	for _, none := range []any{"", "inbox", "none", nil} {
		if err := set(milk.ID, "list", none); err != tasksyntax.ErrSharedListed || wikitest.OpenByID(wk, "bob")[milk.ID].List != "shop" {
			t.Errorf("a shared task out of its list (%v): %v", none, err)
		}
	}
	// A private one does: into her Inbox, still hers alone, no share needed;
	// and back into a private list.
	extra := wikitest.NewTask(t, wk, "alice", "Extra", false, "list", "private/gifts")
	if err := set(extra.ID, "list", ""); err != nil {
		t.Errorf("a private task into the Inbox: %v", err)
	}
	if got := wikitest.OpenByID(wk, "alice")[extra.ID]; got.List != "" || got.Owner != "alice" || wikitest.OpenByID(wk, "bob")[extra.ID] != nil {
		t.Errorf("in her Inbox: %+v", got)
	}
	if err := set(extra.ID, "list", "private/gifts"); err != nil || wikitest.OpenByID(wk, "alice")[extra.ID].List != "gifts" {
		t.Errorf("from the Inbox into her private list: %v", err)
	}
	// The Inbox's task is shared by filing it into a shared list, asked
	// first as a move to another space is.
	asked = set(loose.ID, "list", "shop")
	if asked == nil {
		t.Error("an Inbox task was shared without asking")
	}
	if err := set(loose.ID, "list", "shop", "confirm", wikitest.ConfirmOf(t, asked, "shop")); err != nil {
		t.Fatal(err)
	}
	if got := wikitest.OpenByID(wk, "bob")[loose.ID]; got == nil || got.List != "shop" || got.Owner != "" {
		t.Errorf("filed into shop: %+v", got)
	}
	// Bob has no list "gifts": hers is not his to name.
	data := wiki.JSONObj{}
	data.Set("title", "Sneaky")
	data.Set("list", "private/gifts")
	if _, err := wk.CreateTask(access.AsUser("bob"), data, "c"); err == nil {
		t.Error("bob made a task in alice's list")
	}
}

// A private list made shared takes its tasks with it; never the other way.
func TestShareList(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	wikitest.MustList(t, wk, "alice", "gifts", true)
	wikitest.MustList(t, wk, "alice", "shop", false)
	cake := wikitest.NewTask(t, wk, "alice", "Cake", false, "list", "private/gifts")
	if _, err := wk.ShareListOp(access.AsUser("alice"), "shop", "", "", ""); !wikitest.RefusedWith(err, refusal.RefusedUnchanged) {
		t.Errorf("a shared list shared: %v", err)
	}
	if _, err := wk.ShareListOp(access.AsUser("bob"), "private/gifts", "", "", ""); !wikitest.RefusedWith(err, refusal.RefusedNotFound) {
		t.Errorf("bob shared alice's list: %v", err)
	}
	_, asked := wk.ShareListOp(access.AsUser("alice"), "private/gifts", "", "", "")
	if _, err := wk.ShareListOp(access.AsUser("alice"), "private/gifts", "", wikitest.AskDigest(t, asked), ""); err != nil {
		t.Fatal(err)
	}
	if l, ok := wk.TaskLists(access.AsUser("bob"))["gifts"]; !ok || l.Private() {
		t.Errorf("bob's view of it: %+v", l)
	}
	if got := wikitest.OpenByID(wk, "bob")[cake.ID]; got == nil || got.List != "gifts" || got.Owner != "" {
		t.Errorf("its task: %+v", got)
	}
	// A name a list of the main space has already: hers stays hers.
	wikitest.MustList(t, wk, "alice", "wishes", true)
	wikitest.MustList(t, wk, "bob", "wishes", false)
	if _, err := wk.ShareListOp(access.AsUser("alice"), "private/wishes", "", "", ""); !wikitest.RefusedWith(err, refusal.RefusedExists) {
		t.Errorf("shared onto a shared list's name: %v", err)
	}
}

// My tasks' rule, case by case: the cases the browser's rule runs through
// too (TasksCore.inMine, tests/test_tasks_core.py).
func TestInMineCases(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../testdata/mine_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name string
		Task struct {
			List, Assignee string
			Private        bool
		}
		Out, Assigns, Want bool
	}
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("the cases: %v", err)
	}
	// anna asks.
	for _, c := range cases {
		task := &access.Task{List: c.Task.List, Assignee: c.Task.Assignee}
		if c.Task.Private {
			task.Owner = "anna"
		}
		if got := tasksyntax.InMine(task, c.Out, access.AsUser("anna"), c.Assigns); got != c.Want {
			t.Errorf("%s: %v, want %v", c.Name, got, c.Want)
		}
	}
}

// The manual order over several spaces, case by case: the cases the
// browser's rule runs through too (TasksCore.openOrder,
// tests/test_tasks_core.py). anna asks.
func TestOpenOrderCases(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../testdata/order_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name   string
		Spaces []string
		Tasks  []struct {
			ID        string
			SortOrder *float64 `json:"sort_order"`
			CreatedAt string   `json:"created_at"`
			Private   bool
			Space     string
			List      string // private/<space>/<name>: one of anna's private spaces'
		}
		Want []string
	}
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("the cases: %v", err)
	}
	for _, c := range cases {
		var tasks []*access.Task
		for _, x := range c.Tasks {
			task := &access.Task{ID: x.ID, SortOrder: x.SortOrder, CreatedAt: x.CreatedAt, Owner: taskmodel.SharedOwner}
			parts := strings.Split(x.List, "/")
			switch {
			case x.Private && len(parts) == 3:
				task.Owner = taskmodel.PrivateSpaceOwner("anna", parts[1])
			case x.Private:
				task.Owner = taskmodel.UserOwner("anna")
			case x.Space != "":
				task.Owner = taskmodel.SpaceOwner(x.Space)
			}
			tasks = append(tasks, task)
		}
		slices.SortStableFunc(tasks, tasksyntax.OpenOrder(c.Spaces))
		var got []string
		for _, task := range tasks {
			got = append(got, task.ID)
		}
		if !slices.Equal(got, c.Want) {
			t.Errorf("%s: %v, want %v", c.Name, got, c.Want)
		}
	}
}

// What is for today and what is overdue, case by case: the cases the
// browser's rule runs through too (TasksCore.isFocus, isOverdue).
func TestFocusCases(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../testdata/focus_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Today string
		Task        struct {
			StartDate string `json:"start_date"`
			DueDate   string `json:"due_date"`
		}
		Focus, Overdue bool
	}
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) < 10 {
		t.Fatalf("the cases: %v (%d)", err, len(cases))
	}
	for _, c := range cases {
		task := &access.Task{StartDate: c.Task.StartDate, DueDate: c.Task.DueDate}
		if f, o := tasklogic.TaskFocus(task, c.Today), tasklogic.TaskOverdue(task, c.Today); f != c.Focus || o != c.Overdue {
			t.Errorf("%s: focus %v overdue %v, want %v %v", c.Name, f, o, c.Focus, c.Overdue)
		}
	}
}

// The filter, case by case: the cases the browser's filter runs through too
// (TasksCore.parseFilter and matchesFilter, tests/test_tasks_core.py). anna
// asks, in a wiki with anna and bob; a task's list is its address, as the
// API gives it, and home the space a plain name is read in (none: the main
// space).
func TestFilterCases(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "anna", "bob")
	raw, err := os.ReadFile("../../testdata/filter_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Q, Home string
		Task          struct {
			Title, Description, List, Assignee, Importance string
			CreatedBy                                      string `json:"created_by"`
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
				return taskmodel.SharedOwner
			case "private":
				return taskmodel.UserOwner("anna")
			}
			return taskmodel.SpaceOwner(space)
		}
		list := tasksyntax.ParseListAddress(c.Task.List)
		task := &access.Task{Title: c.Task.Title, Description: c.Task.Description, List: list.Name, Owner: owner(list.Space), Assignee: c.Task.Assignee,
			Importance: c.Task.Importance, CreatedBy: c.Task.CreatedBy, Tags: c.Task.Tags, Followers: c.Task.Followers}
		if c.Task.Private {
			task.Owner = "anna"
		}
		if got := wk.ParseTaskFilter(c.Q, owner(c.Home)).Matches(wk.Content, task, access.AsUser("anna")); got != c.Want {
			t.Errorf("%s (%q): %v, want %v", c.Name, c.Q, got, c.Want)
		}
	}
}

// A list's settings are its registry's: what List settings… may set, each
// checked as an embed's would be.
func TestListSettings(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	alice := access.AsUser("alice")
	wikitest.MustList(t, wk, "alice", "shop", false)
	if err := wk.SetListSettingsOp(alice, "shop", map[string]string{"limit": "8", "keep": "yes", "labels": "Catalogue,Shopping", "noshare": "1"}); err != nil {
		t.Fatal(err)
	}
	l := wk.TaskLists(alice)["shop"]
	if l.Params.Get("limit") != "8" || l.Params.Get("keep") != "1" || l.Params.Get("labels") != "Catalogue,Shopping" || !l.NoShare {
		t.Errorf("settings %v noshare %v", l.Params.M, l.NoShare)
	}
	if err := wk.SetListSettingsOp(alice, "shop", map[string]string{"limit": "", "noshare": ""}); err != nil {
		t.Fatal(err)
	}
	if l := wk.TaskLists(alice)["shop"]; l.Params.Has("limit") || l.NoShare || l.Params.Get("keep") != "1" {
		t.Errorf("after taking two out: %v", l.Params.M)
	}
	for _, bad := range []map[string]string{{"limit": "0"}, {"view": "week"}, {"tag": "x"}, {"list": "other"}, {"pin": "1"}} {
		if err := wk.SetListSettingsOp(alice, "shop", bad); !wikitest.RefusedWith(err, refusal.RefusedInvalid) {
			t.Errorf("%v: %v", bad, err)
		}
	}
	if err := wk.SetListSettingsOp(alice, "nope", map[string]string{"limit": "3"}); !wikitest.RefusedWith(err, refusal.RefusedNotFound) {
		t.Errorf("a list that isn't there: %v", err)
	}
	if !strings.Contains(wikitest.FileText(t, filepath.Join(wk.Cfg.Data, "_tasks", "lists.json")), `{"name": "shop", "keep": "1", "labels": "Catalogue,Shopping", "owners": ["alice"]}`) {
		t.Errorf("the registry:\n%s", wikitest.FileText(t, wk.TaskFiles.ListsPath("")))
	}
}

// A snapshot (an undo's, an import's) puts a task back where it was, and
// never makes a shared task private nor a private one shared: a private
// task whose list is gone is in its user's Inbox, a shared one's in
// #general.
func TestPlaceSnapshot(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	snap := func(list string, private bool) wiki.JSONObj {
		o := wiki.JSONObj{}
		o.Set("list", list)
		o.Set("private", private)
		return o
	}
	type place struct {
		list     string
		private  bool
		wantList string
		wantBy   access.Owner
		general  bool
	}
	check := func(user string, cases []place) {
		t.Helper()
		lists := wk.TaskLists(access.AsUser(user))
		for _, c := range cases {
			task := &access.Task{Assignee: "bob"}
			general := wk.PlaceSnapshot(access.AsUser(user), task, snap(c.list, c.private), lists)
			if task.List != c.wantList || task.Owner != c.wantBy || general != c.general || (task.Owner != "") != (task.Assignee == "") {
				t.Errorf("%q %+v: list %q owner %q general %v assignee %q", user, c, task.List, task.Owner, general, task.Assignee)
			}
		}
	}
	wikitest.WithUsers(t, wk, "alice", "bob")
	wikitest.MustList(t, wk, "alice", "shop", false)
	wikitest.MustList(t, wk, "alice", "gifts", true)
	check("alice", []place{
		{"shop", false, "shop", "", false},
		{"gifts", true, "gifts", "alice", false},
		{"gifts", false, tasksyntax.GeneralListName, "", true},     // a shared task with her private list's name: #general
		{"shop", true, "", "alice", false},                         // a private one whose list is shared: her Inbox
		{"long-gone", true, "", "alice", false},                    // its list is gone
		{"", true, "", "alice", false},                             // it was in her Inbox
		{"long-gone", false, tasksyntax.GeneralListName, "", true}, // a shared one's too
		{"", false, tasksyntax.GeneralListName, "", true},          // a shared task is always in a list
	})
	// A nameless asker has no Inbox: a private task of theirs is a shared
	// one, in a list as every shared task is.
	check("", []place{
		{"gifts", true, tasksyntax.GeneralListName, "", true},
		{"", true, tasksyntax.GeneralListName, "", true},
		{"long-gone", false, tasksyntax.GeneralListName, "", true},
	})
	// No list is made for a user's private tasks any more.
	if _, ok := wk.TaskLists(access.AsUser("alice"))["private"]; ok {
		t.Error("a list private was made")
	}
}

// The Inbox: a task that names no list. It is its maker's alone, kept in
// their files, with no list made for it. A task there has no assignee. One
// with no private folder has no Inbox, and no shared one stands in for it.
func TestInbox(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob", "vera")
	// A shared task in no list, from a file by hand: a stray until the
	// next start, which puts it in #general.
	loose := &access.Task{ID: "loose", Title: "Loose", CreatedAt: "2026-01-01T10:00:00"}
	if err := os.MkdirAll(wk.TaskFiles.Dir(""), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := taskfiles.Write(wk.TaskFiles.OpenPath(""), []*access.Task{loose}, false); err != nil {
		t.Fatal(err)
	}
	shared := wikitest.FileText(t, wk.TaskFiles.OpenPath(""))
	for _, list := range []any{"-", "", "inbox"} {
		data := wiki.JSONObj{}
		data.Set("title", "Nobody's")
		if list != "-" {
			data.Set("list", list)
		}
		if _, err := wk.CreateTask(access.Asker{}, data, "Create task"); err == nil || err.Error() != wiki.MsgTaskNoInbox.With().String() {
			t.Errorf("a nameless asker's task in no list (%v): %v", list, err)
		}
	}
	if wikitest.FileText(t, wk.TaskFiles.OpenPath("")) != shared {
		t.Error("a nameless asker's task was written to the shared tasks")
	}
	wk.Settings().Users["vera"].Role = people.RoleViewer
	if wk.InboxOwner(access.AsUser("alice")) != "alice" || wk.InboxOwner(access.AsUser(store.Visitor)) != "" {
		t.Error("InboxOwner")
	}
	make := func(user string, kv ...any) (*access.Task, error) {
		data := wiki.JSONObj{}
		for i := 0; i+1 < len(kv); i += 2 {
			data.Set(kv[i].(string), kv[i+1])
		}
		return wk.CreateTask(access.AsUser(user), data, "Create task")
	}
	// No list, an empty one, null, "inbox" and "none": her Inbox.
	for i, list := range []any{"-", "", nil, "inbox", " Inbox ", "none"} {
		kv := []any{"title", "Capture " + string(rune('a'+i))}
		if list != "-" {
			kv = append(kv, "list", list)
		}
		task, err := make("alice", kv...)
		if err != nil || task.List != "" || task.Owner != "alice" {
			t.Errorf("list %v: %+v, %v", list, task, err)
			continue
		}
		if _, sees := wikitest.OpenByID(wk, "bob")[task.ID]; sees {
			t.Errorf("list %v: bob sees alice's capture", list)
		}
		if !wk.MineFilter(access.AsUser("alice"), wk.TaskLists(access.AsUser("alice")))(task) {
			t.Errorf("list %v: her capture isn't in her My tasks", list)
		}
	}
	if !strings.Contains(wikitest.FileText(t, wk.TaskFiles.OpenPath("alice")), "Capture a") || strings.Contains(wikitest.FileText(t, wk.TaskFiles.OpenPath("")), "Capture") {
		t.Error("her captures aren't in her files alone")
	}
	// No list is made for them, and nothing is pinned.
	if len(wk.TaskLists(access.AsUser("alice"))) != 0 || len(wk.PinnedLists(access.AsUser("alice"), wk.TaskLists(access.AsUser("alice")))) != 0 || wikitest.FileText(t, wk.TaskFiles.ListsPath("alice")) != "" {
		t.Errorf("her lists %v", tasksyntax.SortedKeys(wk.TaskLists(access.AsUser("alice"))))
	}
	// An Inbox task is nobody else's, when made or later; its user's own
	// name is what it is already, and none is kept.
	if _, err := make("alice", "title", "For bob", "assignee", "bob"); !wikitest.RefusedWith(err, refusal.RefusedInvalid) || !strings.Contains(err.Error(), "shared list") {
		t.Errorf("an Inbox task for bob: %v", err)
	}
	for _, who := range []string{"alice", "me"} {
		if own, err := make("alice", "title", "For "+who, "assignee", who); err != nil || !own.Private() || own.Assignee != "" {
			t.Errorf("an Inbox task for %s: %+v, %v", who, own, err)
		}
	}
	capture, _ := make("alice", "title", "Mine")
	set := wiki.JSONObj{}
	set.Set("assignee", "bob")
	if _, err := wk.UpdateTask(access.AsUser("alice"), capture.ID, set, ""); !wikitest.RefusedWith(err, refusal.RefusedInvalid) {
		t.Errorf("an Inbox task assigned: %v", err)
	}
	// Filed into a shared list with share, it can be, in the same write.
	wikitest.MustList(t, wk, "alice", "team", false)
	set.Set("list", "team")
	_, asked := wk.UpdateTask(access.AsUser("alice"), capture.ID, set, "")
	if asked == nil {
		t.Error("filed without asking")
	}
	set.Set("confirm", wikitest.ConfirmOf(t, asked, "team"))
	if _, err := wk.UpdateTask(access.AsUser("alice"), capture.ID, set, ""); err != nil {
		t.Fatal(err)
	}
	if got := wikitest.OpenByID(wk, "bob")[capture.ID]; got == nil || got.List != "team" || got.Owner != "" || got.Assignee != "bob" {
		t.Errorf("filed: %+v", got)
	}
	// A viewer makes no task, so has no Inbox to fill.
	if _, err := make("vera", "title", "Hers"); !wikitest.RefusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("a viewer's task: %v", err)
	}
	// The stray is shared and in no list until the next start.
	if got := wikitest.OpenByID(wk, "bob")[loose.ID]; got == nil || got.Owner != "" || got.List != "" {
		t.Errorf("the task from before: %+v", got)
	}
	// An Inbox is its user's own tasks in no list: not a stray shared
	// one, nor another user's.
	for _, who := range []string{"alice", "bob"} {
		inbox := wk.ScopeFilter(access.AsUser(who), "inbox", wk.TaskLists(access.AsUser(who)))
		if inbox(loose) {
			t.Errorf("the stray shared task is in %s's Inbox", who)
		}
		if mine := wikitest.NewTask(t, wk, "alice", "Inbox of alice "+who, false, "list", ""); inbox(mine) != (who == "alice") {
			t.Errorf("alice's capture in %s's Inbox: %v", who, inbox(mine))
		}
		// One in no list in a private space of hers (a file by hand) is
		// hers alone too.
		if kept := (&access.Task{ID: "kept", Owner: taskmodel.PrivateSpaceOwner("alice", "journal")}); inbox(kept) != (who == "alice") {
			t.Errorf("alice's private space's task in %s's Inbox: %v", who, inbox(kept))
		}
	}
	if err := wk.FileInGeneral(); err != nil {
		t.Fatal(err)
	}
	if got := wikitest.OpenByID(wk, "bob")[loose.ID]; got == nil || got.Owner != "" || got.List != tasksyntax.GeneralListName {
		t.Errorf("the task from before, after a start: %+v", got)
	}
}

// A start reads every task file to file tasks and set up the lists once;
// from then on, while git says the task files are as Zonewiki left them, a
// start reads the open tasks' files and this month's closed ones, not the
// archives. A file changed by hand, a mark from before the wiki had users,
// or no mark, and it reads them again.
func TestAStartReadsTheArchivesWhenItMust(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	content.TaskMarkDelay = 10 * time.Millisecond
	t.Cleanup(func() { content.TaskMarkDelay = 3 * time.Second })
	wikitest.WithUsers(t, wk, "alice", "bob")
	wikitest.MustList(t, wk, "alice", "shop", false)
	done := wikitest.NewTask(t, wk, "alice", "Milk", false, "list", "shop")
	wikitest.NewTask(t, wk, "alice", "Eggs", false, "list", "shop")
	closeIt := wiki.JSONObj{}
	closeIt.Set("completed", true)
	if _, err := wk.UpdateTask(access.AsUser("alice"), done.ID, closeIt, ""); err != nil {
		t.Fatal(err)
	}
	// Closed years ago: an archive.
	closedFile := wk.TaskFiles.PathIn("", "shop", "closed.json")
	tasks := taskfiles.ReadLenient(closedFile)
	tasks[0].ClosedAt = "2001-05-01T10:00:00"
	if err := taskfiles.Write(closedFile, tasks, false); err != nil {
		t.Fatal(err)
	}
	archive := wk.TaskFiles.PathIn("", "shop", "closed-2001-05.json")
	start := func() (parsed int64, readArchive bool) {
		taskfiles.ForgetParsed()
		before := taskfiles.Parsed()
		wk.SetUpTasks()
		return taskfiles.Parsed() - before, taskfiles.KeepsParsed(archive)
	}
	if wk.TasksChecked() {
		t.Fatal("checked before any start")
	}
	start() // files the old task under its month, and leaves the mark
	if !pagefiles.Exists(archive) || !wk.TasksChecked() {
		t.Fatalf("after the first start: archive %v, checked %v", pagefiles.Exists(archive), wk.TasksChecked())
	}
	if n, read := start(); read {
		t.Errorf("a start with nothing to do read the archive (%d files parsed)", n)
	}
	// A task file changed by hand: read again, and written in Zonewiki's format.
	raw, _ := os.ReadFile(archive)
	if err := os.WriteFile(archive, append([]byte(" "), raw...), 0o666); err != nil {
		t.Fatal(err)
	}
	if wk.TasksChecked() {
		t.Error("checked with a task file changed by hand")
	}
	if _, read := start(); !read || !wk.TasksChecked() {
		t.Errorf("after a hand edit: read %v, checked %v", read, wk.TasksChecked())
	}
	// A task file committed by hand (or pulled): no commit of Zonewiki's.
	raw, _ = os.ReadFile(archive)
	if err := os.WriteFile(archive, append([]byte("\n"), raw...), 0o666); err != nil {
		t.Fatal(err)
	}
	if r := wk.RunGit("commit", "-qam", "By hand"); r.Code != 0 || wk.TasksChecked() {
		t.Errorf("checked with a task file committed by hand (%d %s)", r.Code, r.Stderr)
	}
	start()
	// Zonewiki's own commit of a task file: the mark follows it.
	title := wiki.JSONObj{}
	title.Set("title", "Eggs, a dozen")
	for _, x := range wk.TaskFiles.Open(access.AsUser("alice")) {
		if x.Title == "Eggs" {
			if _, err := wk.UpdateTask(access.AsUser("alice"), x.ID, title, ""); err != nil {
				t.Fatal(err)
			}
		}
	}
	for i := 0; i < 200 && !wk.TasksChecked(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if !wk.TasksChecked() {
		mark, _ := os.ReadFile(wk.TasksCheckedPath())
		t.Errorf("not checked after Zonewiki's own commit of a task file: mark %q, head %q, status %q, log %q", mark,
			wk.RunGit("rev-parse", "HEAD").Stdout, wk.RunGit("status", "--porcelain", "--untracked-files=all").Stdout,
			wk.RunGit("log", "--format=%h %s", "-4").Stdout)
	}
	// The mark's commit gone (a history rewritten): git can't say what came
	// after it, so the files are read, not taken for Zonewiki's own.
	if mark, err := os.ReadFile(wk.TasksCheckedPath()); err == nil {
		sha := strings.TrimPrefix(regexp.MustCompile(`head=[0-9a-f]{7,64}`).FindString(string(mark)), "head=")
		if sha == "" {
			t.Fatalf("no commit in the mark %q", mark)
		}
		gone := strings.Repeat("e", len(sha))
		if err := os.WriteFile(wk.TasksCheckedPath(), []byte(strings.Replace(string(mark), sha, gone, 1)), 0o666); err != nil {
			t.Fatal(err)
		}
		if wk.TasksChecked() {
			t.Error("checked though the mark's commit is no longer there")
		}
		if err := os.WriteFile(wk.TasksCheckedPath(), mark, 0o666); err != nil {
			t.Fatal(err)
		}
	}
	// A mark left before the wiki had users (it says users=false): its
	// shared tasks may be in no list, so the files are read again.
	if mark, err := os.ReadFile(wk.TasksCheckedPath()); err != nil || !strings.HasPrefix(string(mark), "2 users=true head=") {
		t.Errorf("the mark %q (%v)", mark, err)
	} else {
		if err := os.WriteFile(wk.TasksCheckedPath(), []byte(strings.Replace(string(mark), "users=true", "users=false", 1)), 0o666); err != nil {
			t.Fatal(err)
		}
		if wk.TasksChecked() {
			t.Error("checked with a mark from before the wiki had users")
		}
		if _, read := start(); !read || !wk.TasksChecked() {
			t.Errorf("after a mark from before users: read %v, checked %v", read, wk.TasksChecked())
		}
	}
	// Without git nothing says that the files didn't change.
	wk.Cfg.GitEnabled = false
	if wk.TasksChecked() {
		t.Error("checked without git")
	}
}

// The saved docs of a task archive are a cache, written without a sync
// (atomicfile.WriteOwnerOnly): one a crash left empty, cut short or
// with zeros where its text was (a file of its full length whose blocks
// never reached the disk) is not trusted at a start: the archive is read
// again and the file made whole, so that the next start reads it instead.
func TestACutArchiveCacheIsMadeAgain(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	wikitest.MustList(t, wk, "alice", "shop", false)
	closeIt := wiki.JSONObj{}
	closeIt.Set("completed", true)
	var ids []string
	for _, title := range []string{"Old errand", "Last errand"} {
		tk := wikitest.NewTask(t, wk, "alice", title, false, "list", "shop", "description", "Zephyrscale audit")
		if _, err := wk.UpdateTask(access.AsUser("alice"), tk.ID, closeIt, ""); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, tk.ID)
	}
	closed := wk.TaskFiles.PathIn("", "shop", "closed.json")
	tasks := taskfiles.ReadLenient(closed)
	for i := range tasks {
		tasks[i].ClosedAt = "2001-05-01T10:00:00"
	}
	if err := taskfiles.Write(closed, tasks, false); err != nil {
		t.Fatal(err)
	}
	wk.TaskFiles.ArchiveOldClosed(wk.TaskFiles.EveryOwner(), "Write the task files in Zonewiki's format", "Archive closed tasks")
	archive := wk.TaskFiles.PathIn("", "shop", "closed-2001-05.json")
	want := map[string]string{}
	start := func() (same, parsed bool) {
		forgetTaskRecords(wk)
		taskfiles.ForgetParsed()
		got := map[string]string{}
		for _, d := range wk.TaskSearchDocs() {
			if slices.Contains(ids, d.TaskID()) {
				got[d.TaskID()] = fmt.Sprintf("%s|%x|%s|%s", d.Task.Title, d.Key, d.Task.List, d.Task.ClosedAt)
			}
		}
		if len(want) == 0 {
			maps.Copy(want, got)
		}
		return len(got) == len(ids) && maps.Equal(got, want), taskfiles.KeepsParsed(archive)
	}
	start()
	whole, err := os.ReadFile(wk.ArchiveDocsPath(archive))
	if err != nil || len(whole) < 64 {
		t.Fatalf("no saved docs of the archive: %v", err)
	}
	zeros := func(from, to int) []byte {
		b := slices.Clone(whole)
		clear(b[from:to])
		return b
	}
	n := len(whole)
	damaged := map[string][]byte{"empty": nil, "cut short": whole[:n/2]}
	for _, at := range []int{n / 3, n / 2, 2 * n / 3, n - 40, n - 16, n - 4} {
		damaged[fmt.Sprintf("zeros at %d of %d", at, n)] = zeros(at, at+4)
	}
	damaged["zeros from the middle on"] = zeros(n/2, n)
	for name, cut := range damaged {
		if err := os.WriteFile(wk.ArchiveDocsPath(archive), cut, 0o600); err != nil {
			t.Fatal(err)
		}
		if same, parsed := start(); !same || !parsed {
			t.Errorf("%s: a start found the archived tasks as they are %v, read the archive %v", name, same, parsed)
		}
		if same, parsed := start(); !same || parsed {
			t.Errorf("%s, the start after: as they are %v, read the archive %v", name, same, parsed)
		}
	}
}

// The search keeps a task's record, not the task: what is long (its
// description, comments, history) is read from its file for a hit. Docs
// are made file by file: a change makes one file's anew and leaves the
// others as they are, unread; an archive's are kept in Zonewiki's folder, so a
// start knows the wiki's closed tasks of years without reading them, and
// whose they are is the folder's to say, never the saved file's.
func TestTheSearchKeepsRecordsOfTasks(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	wikitest.MustList(t, wk, "alice", "shop", false)
	wikitest.MustList(t, wk, "alice", "diary", true)
	milk := wikitest.NewTask(t, wk, "alice", "Milk", false, "list", "shop", "description", "Oat, the barista kind")
	old := wikitest.NewTask(t, wk, "alice", "Old errand", false, "list", "shop", "description", "Zephyrscale audit")
	hers := wikitest.NewTask(t, wk, "alice", "Dear diary", false, "list", "private/diary", "description", "Quillfeather notes")
	if _, err := wk.AddComment(access.AsUser("bob"), milk.ID, "Two litres please", "Comment on task"); err != nil {
		t.Fatal(err)
	}
	// Two closed years ago, a shared one and one of hers: archives.
	closeIt := wiki.JSONObj{}
	closeIt.Set("completed", true)
	for _, id := range []string{old.ID, hers.ID} {
		if _, err := wk.UpdateTask(access.AsUser("alice"), id, closeIt, ""); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{wk.TaskFiles.PathIn("", "shop", "closed.json"), wk.TaskFiles.PathIn("alice", "diary", "closed.json")} {
		tasks := taskfiles.ReadLenient(f)
		tasks[0].ClosedAt = "2001-05-01T10:00:00"
		if err := taskfiles.Write(f, tasks, false); err != nil {
			t.Fatal(err)
		}
	}
	wk.TaskFiles.ArchiveOldClosed(wk.TaskFiles.EveryOwner(), "Write the task files in Zonewiki's format", "Archive closed tasks")
	archive, herArchive := wk.TaskFiles.PathIn("", "shop", "closed-2001-05.json"), wk.TaskFiles.PathIn("alice", "diary", "closed-2001-05.json")
	if !pagefiles.Exists(archive) || !pagefiles.Exists(herArchive) {
		t.Fatal("no archives to test with")
	}
	byID := func() map[string]*wiki.SearchDoc {
		out := map[string]*wiki.SearchDoc{}
		for _, d := range wk.TaskSearchDocs() {
			out[d.TaskID()] = d
		}
		return out
	}
	docs := byID()
	d := docs[milk.ID]
	if d == nil || d.Task.Description != "" || d.Task.Comments != nil || d.Task.History != nil || d.Task.Title != "Milk" || d.Task.List != "shop" {
		t.Fatalf("the record: %+v", d.Task)
	}
	if text, ok := d.TaskText(); !ok || !strings.Contains(text, "barista") || !strings.Contains(text, "Two litres") {
		t.Errorf("its text, from its file: %q", text)
	}
	if full := d.WholeTask(); full.Description == "" || len(full.Comments) != 1 || len(full.History) == 0 {
		t.Errorf("the whole task: %+v", full)
	}
	if !slices.Contains(d.IndexTokens(wk), "barista") {
		t.Errorf("its tokens: %v", d.IndexTokens(wk))
	}
	if docs[hers.ID].Task.Owner != "alice" || docs[old.ID].Task.Owner != "" || docs[old.ID].TaskStatus() != "done" || docs[old.ID].TaskYear(wk) != "2001" {
		t.Errorf("the archives' docs: %+v %+v", docs[hers.ID].Task, docs[old.ID].Tk)
	}
	// A change of one task: its file's docs anew, the others the docs they were.
	title := wiki.JSONObj{}
	title.Set("title", "Oat milk")
	if _, err := wk.UpdateTask(access.AsUser("alice"), milk.ID, title, ""); err != nil {
		t.Fatal(err)
	}
	after := byID()
	if after[milk.ID] == d || after[milk.ID].Task.Title != "Oat milk" || after[old.ID] != docs[old.ID] || after[hers.ID] != docs[hers.ID] {
		t.Error("a change of one task: its doc is the old one, or another's is a new one")
	}
	// A start: nothing parsed, nothing known. The archives' docs come from
	// Zonewiki's folder, with their keys; the archives aren't read.
	forgetTaskRecords(wk)
	taskfiles.ForgetParsed()
	again := byID()
	if taskfiles.KeepsParsed(archive) || taskfiles.KeepsParsed(herArchive) {
		t.Error("a start read the archives for the search's docs")
	}
	for _, id := range []string{old.ID, hers.ID} {
		a, b := again[id], after[id]
		if a == nil || a.Key != b.Key || a.Tk.Path != b.Tk.Path || a.Tk.Edited != b.Tk.Edited || a.Tk.Sum != b.Tk.Sum || a.Task.Title != b.Task.Title || a.Task.Owner != b.Task.Owner || a.Task.ClosedAt != b.Task.ClosedAt {
			t.Errorf("an archive's doc from Zonewiki's folder: %+v %+v, was %+v %+v", a.Task, a.Tk, b.Task, b.Tk)
		}
	}
	if text, ok := again[old.ID].TaskText(); !ok || !strings.Contains(text, "Zephyrscale") {
		t.Errorf("an archived task's text, read when asked for: %q", text)
	}
	// What is saved names no owner: hers is hers by its folder alone.
	// What is saved has her record; whose it is comes from the archive's folder.
	if raw, _ := os.ReadFile(wk.ArchiveDocsPath(herArchive)); !strings.Contains(string(raw), "Dear diary") || strings.Contains(string(raw), "Quillfeather") {
		t.Errorf("what is saved of her archive: %q", raw)
	}
	if !wk.CanSeeTask(access.AsUser("alice"), again[hers.ID].Task) || wk.CanSeeTask(access.AsUser("bob"), again[hers.ID].Task) {
		t.Error("who sees her archived task")
	}
	// A start's first search: by the index file, which has every task's
	// words; an archive is read for a hit in it, not to search.
	if got := wk.Retrieve(&wiki.Req{User: access.AsUser("alice")}, "barista", 5, "", false); len(got) == 0 {
		t.Fatal("no hit before the start")
	}
	wikitest.RestartSearch(wk)
	forgetTaskRecords(wk)
	taskfiles.ForgetParsed()
	before := taskfiles.Parsed()
	if got := wk.Retrieve(&wiki.Req{User: access.AsUser("alice")}, "barista", 5, "", false); len(got) == 0 || got[0].TaskID() != milk.ID {
		t.Errorf("a start's search for an open task: %d hits", len(got))
	}
	// (Her own archive is read: what is private is in no index file, its
	// words are added for its user at each search's index.)
	if taskfiles.KeepsParsed(archive) {
		t.Errorf("a start's first search read the shared archive (%d files parsed)", taskfiles.Parsed()-before)
	}
	if got := wk.Retrieve(&wiki.Req{User: access.AsUser("alice")}, "zephyrscale", 5, "", false); len(got) == 0 || got[0].TaskID() != old.ID {
		t.Errorf("a search for an archived task: %d hits", len(got))
	}
	if got := wk.Retrieve(&wiki.Req{User: access.AsUser("bob")}, "quillfeather", 5, "", false); len(got) != 0 {
		t.Errorf("bob finds her archived task: %d hits", len(got))
	}
	if got := wk.Retrieve(&wiki.Req{User: access.AsUser("alice")}, "quillfeather", 5, "", false); len(got) == 0 || got[0].TaskID() != hers.ID {
		t.Errorf("she doesn't find her archived task: %d hits", len(got))
	}
	// Her own archive was read for her index once; a change elsewhere makes
	// her index anew without reading it again (viewTokens).
	taskfiles.ForgetParsed()
	other := wiki.JSONObj{}
	other.Set("title", "Oat milk, two litres")
	if _, err := wk.UpdateTask(access.AsUser("alice"), milk.ID, other, ""); err != nil {
		t.Fatal(err)
	}
	if got := wk.Retrieve(&wiki.Req{User: access.AsUser("alice")}, "litres", 5, "", false); len(got) == 0 || got[0].TaskID() != milk.ID {
		t.Errorf("a search after a change: %d hits", len(got))
	}
	if taskfiles.KeepsParsed(herArchive) {
		t.Error("her index made anew read her archive again")
	}
	// The archive changes: what was saved is of another file, and is not taken.
	if _, err := wk.UpdateTask(access.AsUser("alice"), old.ID, title, ""); err != nil {
		t.Fatal(err)
	}
	if got := byID()[old.ID]; got.Task.Title != "Oat milk" {
		t.Errorf("after the archive changed: %+v", got.Task)
	}
}

// The search keeps nothing per viewer: each user's private tasks are one
// layer, made once and kept while they are the same tasks, however many
// others search in between, and everyone finds their own and nobody else's.
func TestTheSearchKeepsNothingPerViewer(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	var names []string
	for i := 0; i < 12; i++ {
		names = append(names, "user"+string(rune('a'+i)))
	}
	wikitest.WithUsers(t, wk, names...)
	wikitest.MustList(t, wk, names[0], "team", false)
	wikitest.NewTask(t, wk, names[0], "Shared zephyrscale audit", false, "list", "team")
	for _, u := range names {
		wikitest.NewTask(t, wk, u, "Own quillfeather of "+u, true)
	}
	wikitest.RestartSearch(wk)
	finds := func(u string) (own, others int) {
		for _, d := range wk.Retrieve(&wiki.Req{User: access.AsUser(u)}, "quillfeather", 50, "", false) {
			if d.Task.Owner == access.Owner(u) {
				own++
			} else {
				others++
			}
		}
		return
	}
	// The places' indexes made, of whichever index the search asks (the
	// sections'), and how many docs each has changed since it was made.
	changes := map[wiki.DocPlace]int{}
	layers := func() map[wiki.DocPlace]*wiki.DocIndex {
		made := map[wiki.DocPlace]*wiki.DocIndex{}
		for _, c := range []*wiki.IndexCache{&wk.SearchIndexCache, &wk.ChunkIndexCache} {
			c.Mu.Lock()
			for p, l := range c.Places {
				if l.Base != nil {
					if made[p] != nil {
						t.Fatal("both indexes are asked: tell them apart here")
					}
					made[p], changes[p] = l.Base, len(l.Dead)+len(l.Delta)
				}
			}
			c.Mu.Unlock()
		}
		return made
	}
	var first map[wiki.DocPlace]*wiki.DocIndex
	for round := 0; round < 2; round++ {
		for _, u := range names {
			if own, others := finds(u); own != 1 || others != 0 {
				t.Fatalf("round %d, %s finds %d of their own and %d of others", round, u, own, others)
			}
			if got := wk.Retrieve(&wiki.Req{User: access.AsUser(u)}, "zephyrscale", 5, "", false); len(got) != 1 {
				t.Fatalf("%s finds %d shared tasks", u, len(got))
			}
		}
		if round == 0 {
			first = layers()
			if len(first) != len(names)+1 {
				t.Fatalf("%d layers made, want one for each of the %d users' tasks and the shared place's", len(first), len(names))
			}
		}
	}
	// The second round made none anew: every viewer's is still the one.
	if again := layers(); !maps.Equal(first, again) {
		t.Error("a layer was made again though its tasks are the same")
	}
	// One user's new private task is a change to their index, and only to
	// theirs; none is made anew for it.
	wikitest.NewTask(t, wk, names[3], "Own quillfeather again", true)
	for _, u := range names {
		want := 1
		if u == names[3] {
			want = 2
		}
		if own, others := finds(u); own != want || others != 0 {
			t.Fatalf("after a new task, %s finds %d of their own and %d of others", u, own, others)
		}
	}
	if again := layers(); !maps.Equal(first, again) {
		t.Error("an index was made again for one new task")
	}
	for p, n := range changes {
		if (n > 0) != (p.Name == names[3]) {
			t.Errorf("the index of %s has %d changes after a new task of %s", p.Name, n, names[3])
		}
	}
}

// forgetTaskRecords: as at a start, no task's record known, nor its search
// doc (TaskRecords, TaskSearchDocs).
func forgetTaskRecords(wk *wiki.Wiki) {
	wk.TaskDocs.Mu.Lock()
	defer wk.TaskDocs.Mu.Unlock()
	wk.TaskDocs.Done, wk.TaskDocs.Docs = false, nil
	wk.TaskRecs.Mu.Lock()
	defer wk.TaskRecs.Mu.Unlock()
	wk.TaskRecs.Done, wk.TaskRecs.All, wk.TaskRecs.Files = false, nil, nil
}
