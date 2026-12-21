package tasks

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// A task's last activity: its completion, history, comments, creation.
func TestLastActivity(t *testing.T) {
	t.Parallel()
	// As a file has them: a junk history entry is no event.
	task := func(s string) *access.Task { o, _ := jsonobj.Parse([]byte(s)); return taskmodel.FromJSON(o) }
	for _, c := range []struct {
		t    *access.Task
		want string
	}{
		{task(`{"created_at": "2026-01-02T10:00:00"}`), "2026-01-02"},
		{task(`{"created_at": "2026-01-02T10:00:00", "history": [{"at": "2026-03-04T09:00", "event": "start"}]}`), "2026-03-04"},
		{task(`{"created_at": "2026-01-02T10:00:00", "closed_at": "2026-05-06T08:00:00",
			"history": [{"at": "2026-03-04T09:00"}, "junk"]}`), "2026-05-06"},
		{task(`{"created_at": "2026-01-02T10:00:00", "comments": [{"at": "2026-04-01T09:00", "text": "x"}]}`), "2026-04-01"},
		{task(`{}`), ""},
	} {
		if got := LastActivity(c.t); got != c.want {
			t.Errorf("LastActivity(%+v) = %q, want %q", c.t, got, c.want)
		}
	}
}

// With users, a private task lives in its user's own files, which only
// they read; the files never say "private" (whose files they are does),
// the API does.
func TestPrivateTasksInTheirUsersFiles(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	withUsers(t, cn, "alice", "bob")
	ph := sharedtest.HoldPages(t, cn)
	newTestTask(t, ph, cn, "alice", "Shared one", false)
	mine := newTestTask(t, ph, cn, "alice", "Alice's own", true)
	if mine.Owner != taskmodel.UserOwner("alice") {
		t.Fatalf("owner %q", mine.Owner)
	}
	if got := listsContentTitles(cn.TaskFiles.Open(access.AsUser("alice"))); !reflect.DeepEqual(got, []string{"Alice's own", "Shared one"}) {
		t.Errorf("alice sees %v", got)
	}
	if got := listsContentTitles(cn.TaskFiles.Open(access.AsUser("bob"))); !reflect.DeepEqual(got, []string{"Shared one"}) {
		t.Errorf("bob sees %v", got)
	}
	if got := listsContentTitles(cn.TaskFiles.Open(access.Asker{})); !reflect.DeepEqual(got, []string{"Shared one"}) {
		t.Errorf("Zonewiki sees %v", got)
	}
	shared, own := storeFile(t, cn, cn.TaskFiles.PathIn(taskmodel.SharedOwner(), teamList(t, ph, cn, "alice"), "tasks.json")), storeFile(t, cn, cn.TaskFiles.PathIn(taskmodel.UserOwner("alice"), "own", "tasks.json"))
	if strings.Contains(shared, "Alice's own") || !strings.Contains(own, "Alice's own") ||
		strings.Contains(own, "Shared one") || strings.Contains(own+shared, `"private"`) {
		t.Errorf("files:\n%s\n%s", shared, own)
	}
	if storeHas(cn, cn.TaskFiles.OpenPath(taskmodel.UserOwner("bob"))) {
		t.Error("bob got files of his own for no task")
	}
	b, _ := json.Marshal(APITask{Task: mine, Cn: cn})
	if !strings.Contains(string(b), `"private":true`) {
		t.Errorf("API JSON %s", b)
	}
	// Another user's private task is no task at all.
	for _, err := range []error{
		func() error { _, err := cn.UpdateTask(access.AsUser("bob"), mine.ID, jsonobj.Obj{}, ""); return err }(),
		func() error { _, err := cn.AddComment(access.AsUser("bob"), mine.ID, "hi", "c"); return err }(),
	} {
		if err != refusal.ErrNotFound {
			t.Errorf("bob's write: %v", err)
		}
	}
	if err := cn.DeleteTask(access.AsUser("bob"), mine.ID, "d"); err != nil || len(cn.TaskFiles.Open(access.AsUser("alice"))) != 2 {
		t.Errorf("bob's delete took alice's task: %v", err)
	}
	if len(cn.FindTasks(access.AsUser("bob"), strings.ToLower(mine.ID[:8]))) != 0 || len(cn.FindTasks(access.AsUser("alice"), mine.ID)) != 1 {
		t.Error("FindTasks")
	}
	if refs := cn.ResolveTaskRefs(access.AsUser("bob"), []string{mine.ID[:8]}); refs[mine.ID[:8]] != nil {
		t.Error("bob resolves alice's [[task:…]]")
	}
	if refs := cn.ResolveTaskRefs(access.AsUser("alice"), []string{mine.ID[:8]}); refs[mine.ID[:8]] == nil {
		t.Error("alice doesn't resolve her own [[task:…]]")
	}
}

// Completing a private task files it in its user's closed.json, and the
// next occurrence of a series stays private, in its list; taking it out of
// its private list leaves it in its user's Inbox, private still; into a
// shared list it moves to the shared files, when the write says share.
func TestPrivateTaskMovesAndCompletes(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	withUsers(t, cn, "alice", "bob")
	storetest.GitOn(t, cn.Store) // a move between spaces kept apart needs their history
	ph := sharedtest.HoldPages(t, cn)
	task := newTestTask(t, ph, cn, "alice", "Water plants", true, "due_date", tasksyntax.IsoDay(cn.Today()), "rec_type", "weekly")
	if listsContentTitles(cn.TaskFiles.Open(access.AsUser("bob"))); len(cn.TaskFiles.Open(access.AsUser("bob"))) != 0 || len(cn.TaskFiles.Open(access.AsUser("alice"))) != 1 {
		t.Fatalf("after private: bob %v, alice %v", listsContentTitles(cn.TaskFiles.Open(access.AsUser("bob"))), listsContentTitles(cn.TaskFiles.Open(access.AsUser("alice"))))
	}
	if strings.Contains(storeFile(t, cn, cn.TaskFiles.OpenPath(taskmodel.SharedOwner())), "Water") {
		t.Error("still in the shared file")
	}
	done := jsonobj.Obj{}
	done.Set("completed", true)
	if _, err := cn.UpdateTask(access.AsUser("alice"), task.ID, done, ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(storeFile(t, cn, cn.TaskFiles.PathIn(taskmodel.UserOwner("alice"), "own", "closed.json")), task.ID) || strings.Contains(storeFile(t, cn, cn.TaskFiles.ClosedPath(taskmodel.SharedOwner())), "Water") {
		t.Error("completed into the wrong file")
	}
	open := cn.TaskFiles.Open(access.AsUser("alice"))
	if len(open) != 1 || open[0].SpawnedFrom != task.ID || open[0].Owner != taskmodel.UserOwner("alice") || open[0].List != "own" || len(cn.TaskFiles.Open(access.AsUser("bob"))) != 0 {
		t.Errorf("next occurrence %+v", open)
	}
	if got := cn.TaskFiles.ClosedInYear(access.AsUser("bob"), cn.TaskFiles.CurrentYear()); len(got) != 0 {
		t.Errorf("bob's Completed %v", listsContentTitles(got))
	}
	inbox := jsonobj.Obj{}
	inbox.Set("list", "")
	if got, err := cn.UpdateTask(access.AsUser("alice"), open[0].ID, inbox, ""); err != nil || got.List != "" || got.Owner != taskmodel.UserOwner("alice") {
		t.Fatalf("into her Inbox: %+v, %v", got, err)
	}
	if len(cn.TaskFiles.Open(access.AsUser("bob"))) != 0 || !strings.Contains(storeFile(t, cn, cn.TaskFiles.OpenPath(taskmodel.UserOwner("alice"))), "Water") || strings.Contains(storeFile(t, cn, cn.TaskFiles.OpenPath(taskmodel.SharedOwner())), "Water") {
		t.Error("a task in her Inbox left her files")
	}
	shared := jsonobj.Obj{}
	shared.Set("list", teamList(t, ph, cn, "alice"))
	_, asked := cn.UpdateTask(access.AsUser("alice"), open[0].ID, shared, "")
	if asked == nil {
		t.Fatal("shared without asking")
	}
	shared.Set("confirm", confirmOf(t, asked, "team"))
	if _, err := cn.UpdateTask(access.AsUser("alice"), open[0].ID, shared, ""); err != nil {
		t.Fatal(err)
	}
	if len(cn.TaskFiles.Open(access.AsUser("bob"))) != 1 || storeFile(t, cn, cn.TaskFiles.OpenPath(taskmodel.UserOwner("alice"))) != "[]\n" {
		t.Errorf("back to shared: bob %v, alice's file %q", listsContentTitles(cn.TaskFiles.Open(access.AsUser("bob"))), storeFile(t, cn, cn.TaskFiles.OpenPath(taskmodel.UserOwner("alice"))))
	}
}

// A task moving from a private file to the shared one is never missing
// from a read (GET /api/tasks, allTasks): the move writes two files.
func TestReadsSeeAMovingTask(t *testing.T) {
	t.Parallel()
	const n = 100
	// The store's methods, not bound to a store: each run's is its wiki's.
	for name, read := range map[string]func(*taskfiles.Store, access.Asker) []*access.Task{"Open": (*taskfiles.Store).Open, "All": (*taskfiles.Store).All} {
		cn := testTasks(t, nil)
		withUsers(t, cn, "alice")
		storetest.GitOn(t, cn.Store) // a move between spaces kept apart needs their history
		var ids []string
		ph := sharedtest.HoldPages(t, cn)
		for i := range n {
			ids = append(ids, newTestTask(t, ph, cn, "alice", "Scarf "+strconv.Itoa(i), true).ID)
		}
		teamList(t, ph, cn, "alice")
		stop := make(chan struct{})
		go func() {
			defer close(stop)
			for _, id := range ids {
				data := jsonobj.Obj{}
				data.Set("list", "team")
				_, asked := cn.UpdateTask(access.AsUser("alice"), id, data, "")
				data.Set("confirm", confirmOf(t, asked, "team"))
				if _, err := cn.UpdateTask(access.AsUser("alice"), id, data, ""); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	reading:
		for {
			select {
			case <-stop:
				break reading
			default:
			}
			if got := read(cn.TaskFiles, access.AsUser("alice")); len(got) != n {
				<-stop
				t.Fatalf("%s: %d tasks while they move", name, len(got))
			}
		}
	}
}

// Without users no private list is made, and private is no field of a
// write (the API answers it, from where the task is kept).
func TestNoPrivateTasksWithoutUsers(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.CreateListOp(ph, access.Asker{}, "mine", true, false, "", ""); err == nil {
		t.Error("a private list without users")
	}
	data := jsonobj.Obj{}
	data.Set("title", "x")
	data.Set("private", true)
	if _, err := cn.CreateTask(access.Asker{}, data, "c"); err == nil {
		t.Error("private taken as a field of a write")
	}
}

// A shared task stays shared, whoever asks: it never goes into a private
// list; a private one can be shared, and then stays so.
func TestASharedTaskStaysShared(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, map[string]string{})
	withUsers(t, cn, "alice", "bob")
	storetest.GitOn(t, cn.Store) // a move between spaces kept apart needs their history
	ph := sharedtest.HoldPages(t, cn)
	task := newTestTask(t, ph, cn, "bob", "Errand", false)
	private := jsonobj.Obj{}
	private.Set("list", ownList(t, ph, cn, "alice"))
	if _, err := cn.UpdateTask(access.AsUser("alice"), task.ID, private, ""); err == nil {
		t.Fatal("alice made bob's shared task private")
	}
	if got := listsContentTitles(cn.TaskFiles.Open(access.AsUser("bob"))); !reflect.DeepEqual(got, []string{"Errand"}) || len(cn.TaskFiles.Open(access.AsUser("alice"))) != 1 {
		t.Errorf("bob sees %v", got)
	}
	mine := newTestTask(t, ph, cn, "alice", "Mine", true)
	// Into no list is into her Inbox: that shares nothing, share or not.
	inbox := jsonobj.Obj{}
	inbox.Set("list", nil)
	inbox.Set("share", true)
	if got, err := cn.UpdateTask(access.AsUser("alice"), mine.ID, inbox, ""); err != nil || got.Owner != taskmodel.UserOwner("alice") || len(cn.TaskFiles.Open(access.AsUser("bob"))) != 1 {
		t.Fatalf("into her Inbox with share: %+v, %v", got, err)
	}
	shared := jsonobj.Obj{}
	shared.Set("list", "team")
	_, asked := cn.UpdateTask(access.AsUser("alice"), mine.ID, shared, "")
	shared.Set("confirm", confirmOf(t, asked, "team"))
	got, err := cn.UpdateTask(access.AsUser("alice"), mine.ID, shared, "")
	if err != nil {
		t.Fatal(err)
	}
	// Shared, and given to who shared it.
	if len(cn.TaskFiles.Open(access.AsUser("bob"))) != 2 || got.History[len(got.History)-2].Event != "shared" || got.Assignee != "alice" {
		t.Errorf("bob sees %v; history %+v", listsContentTitles(cn.TaskFiles.Open(access.AsUser("bob"))), got.History)
	}
	if _, err := cn.UpdateTask(access.AsUser("alice"), mine.ID, private, ""); err == nil {
		t.Error("shared, then private again")
	}
	// Nor into an Inbox, hers or (asked by him) bob's: a shared task is
	// always in a list.
	for _, who := range []string{"alice", "bob"} {
		if _, err := cn.UpdateTask(access.AsUser(who), mine.ID, inbox, ""); err != tasksyntax.ErrSharedListed {
			t.Errorf("%s put a shared task into an Inbox: %v", who, err)
		}
	}
	if len(cn.TaskFiles.Open(access.AsUser("bob"))) != 2 || len(cn.TaskFiles.Open(access.Asker{})) != 2 {
		t.Errorf("bob sees %v", listsContentTitles(cn.TaskFiles.Open(access.AsUser("bob"))))
	}
}

// The rule for a task someone gave a user, case by case: the cases the
// browser's rule runs through too (newsFor in tasks-core.js,
// tests/test_tasks_core.py).
func TestNewsCases(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	raw, err := os.ReadFile("../../testdata/news_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name string
		Task struct {
			Assignee  string
			CreatedBy string `json:"created_by"`
			Followers []string
			ClosedAt  string `json:"closed_at"`
			Private   bool
			History   []HistoryEntry
			Comments  []Comment
		}
		Want string
		// Text: what tasklogic.NewsText says of all the task has (the cases that have it).
		Text *string
		// ListSince: anna follows the task's list since this minute.
		ListSince string `json:"list_since"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) < 30 {
		t.Fatalf("the cases: %v", err)
	}
	// anna asks.
	texts := 0
	for _, c := range cases {
		task := &access.Task{Assignee: c.Task.Assignee, CreatedBy: c.Task.CreatedBy, Followers: c.Task.Followers, ClosedAt: c.Task.ClosedAt, History: c.Task.History, Comments: c.Task.Comments}
		if c.Task.Private {
			task.Owner = taskmodel.UserOwner("anna")
		}
		news := cn.NewsFor(task, access.AsUser("anna"))
		if !task.Private() {
			news = tasklogic.NewsIn(task, task.History, access.AsUser("anna"), c.ListSince) // the looks are in the case's history
		}
		if got := news.Kind; got != c.Want {
			t.Errorf("%s: %q, want %q", c.Name, got, c.Want)
		}
		if c.Text != nil && !task.Private() {
			texts++
			if got := tasklogic.NewsText(tasklogic.NewsAllIn(task, task.History, access.AsUser("anna"), c.ListSince), "you", " · "); got != *c.Text {
				t.Errorf("%s: says %q, want %q", c.Name, got, *c.Text)
			}
		}
	}
	if texts < 8 {
		t.Errorf("%d cases say what all the news is", texts)
	}
}

// What a task's update does to its status, and what its commit says, are
// worked out before it is written: the commit's words follow what was
// asked (a skip only of an open task), and moving a task between the open
// and the closed ones writes nothing until the update writes them.
func TestATasksStatusIsWorkedOutBeforeTheWrite(t *testing.T) {
	t.Parallel()
	ask := func(text string) jsonobj.Obj {
		data, ok := jsonobj.Parse([]byte(text))
		if !ok {
			t.Fatalf("not JSON: %s", text)
		}
		return data
	}
	for _, c := range []struct {
		data    string
		didSkip bool
		want    string
	}{
		{`{"title": "Mow"}`, false, "Update task"},
		{`{"skip": true}`, true, "Skip task"},
		{`{"skip": true}`, false, "Update task"},
		{`{"wont_do": true}`, false, "Close task as won't do"},
		{`{"wont_do": false}`, false, "Reopen task"},
		{`{"completed": true}`, false, "Complete task"},
		{`{"completed": false}`, false, "Uncomplete task"},
		{`{"wont_do": true, "completed": true}`, false, "Close task as won't do"},
	} {
		data := ask(c.data)
		st, err := tasklogic.StatusAsked(data)
		if err != nil {
			t.Fatalf("%s: %v", c.data, err)
		}
		if got := tasklogic.StatusMessage(data, st, c.didSkip); got != c.want {
			t.Errorf("%s (skipped %v): %q, want %q", c.data, c.didSkip, got, c.want)
		}
	}
	if _, err := tasklogic.StatusAsked(ask(`{"completed": "maybe"}`)); err == nil {
		t.Error("a status that is no yes or no was taken")
	}

	cn := testTasks(t, nil)
	withUsers(t, cn, "alice")
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	mow := newTestTask(t, ph, cn, "alice", "Mow", false)
	path := cn.TaskFiles.OpenPath(cn.InboxOwner(alice))
	before := storeFile(t, cn, path)
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	active, closed, task, err := cn.FindForWriteLocked(alice, mow.ID)
	if err != nil {
		t.Fatal(err)
	}
	done := ask(`{"completed": true}`)
	st, _ := tasklogic.StatusAsked(done)
	active, closed = cn.MoveStatus(alice, task, done, st, active, closed)
	has := func(tasks []*access.Task) bool { return slices.Contains(tasks, task) }
	if task.IsOpen() || has(active) || !has(closed) {
		t.Errorf("completed: open %v, in the open tasks %v, in the closed %v", task.IsOpen(), has(active), has(closed))
	}
	if storeFile(t, cn, path) != before {
		t.Error("moving the task wrote it")
	}
	again := ask(`{"completed": false}`)
	st, _ = tasklogic.StatusAsked(again)
	active, closed = cn.MoveStatus(alice, task, again, st, active, closed)
	if !task.IsOpen() || !has(active) || has(closed) {
		t.Errorf("reopened: open %v, in the open tasks %v, in the closed %v", task.IsOpen(), has(active), has(closed))
	}
}
