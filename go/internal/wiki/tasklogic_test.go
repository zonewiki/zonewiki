package wiki_test

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/content"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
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
		if got := content.LastActivity(c.t); got != c.want {
			t.Errorf("LastActivity(%+v) = %q, want %q", c.t, got, c.want)
		}
	}
}

func TestParseTasksParams(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]map[string]string{
		"":         {},
		"tag=work": {"tag": "work"},
		"tag=work view=plan limit=5 sort=due_date": {"tag": "work", "view": "plan", "limit": "5", "sort": "due_date"},
		"list=groceries":     {"list": "groceries"},
		"Tag=work VIEW=plan": {"tag": "work", "view": "plan"},
	} {
		if got := tasksyntax.ParseTasksParams(raw).M; !reflect.DeepEqual(got, want) {
			t.Errorf("ParseTasksParams(%q) = %v, want %v", raw, got, want)
		}
	}
}

func titles(tasks []*access.Task) []string {
	out := []string{}
	for _, t := range tasks {
		out = append(out, t.Title)
	}
	sort.Strings(out)
	return out
}

// With users, a private task lives in its user's own files, which only
// they read; the files never say "private" (whose files they are does),
// the API does.
func TestPrivateTasksInTheirUsersFiles(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	wikitest.NewTask(t, wk, "alice", "Shared one", false)
	mine := wikitest.NewTask(t, wk, "alice", "Alice's own", true)
	if mine.Owner != "alice" {
		t.Fatalf("owner %q", mine.Owner)
	}
	if got := titles(wk.TaskFiles.Open(access.AsUser("alice"))); !reflect.DeepEqual(got, []string{"Alice's own", "Shared one"}) {
		t.Errorf("alice sees %v", got)
	}
	if got := titles(wk.TaskFiles.Open(access.AsUser("bob"))); !reflect.DeepEqual(got, []string{"Shared one"}) {
		t.Errorf("bob sees %v", got)
	}
	if got := titles(wk.TaskFiles.Open(access.Asker{})); !reflect.DeepEqual(got, []string{"Shared one"}) {
		t.Errorf("Zonewiki sees %v", got)
	}
	shared, own := wikitest.FileText(t, wk.TaskFiles.PathIn("", wikitest.TeamList(t, wk, "alice"), "tasks.json")), wikitest.FileText(t, wk.TaskFiles.PathIn("alice", "own", "tasks.json"))
	if strings.Contains(shared, "Alice's own") || !strings.Contains(own, "Alice's own") ||
		strings.Contains(own, "Shared one") || strings.Contains(own+shared, `"private"`) {
		t.Errorf("files:\n%s\n%s", shared, own)
	}
	if _, err := os.Stat(wk.TaskFiles.OpenPath("bob")); err == nil {
		t.Error("bob got files of his own for no task")
	}
	b, _ := json.Marshal(wiki.APITask{Task: mine, Cn: wk.Content})
	if !strings.Contains(string(b), `"private":true`) {
		t.Errorf("API JSON %s", b)
	}
	// Another user's private task is no task at all.
	for _, err := range []error{
		func() error { _, err := wk.UpdateTask(access.AsUser("bob"), mine.ID, wiki.JSONObj{}, ""); return err }(),
		func() error { _, err := wk.AddComment(access.AsUser("bob"), mine.ID, "hi", "c"); return err }(),
	} {
		if err != refusal.ErrNotFound {
			t.Errorf("bob's write: %v", err)
		}
	}
	if err := wk.DeleteTask(access.AsUser("bob"), mine.ID, "d"); err != nil || len(wk.TaskFiles.Open(access.AsUser("alice"))) != 2 {
		t.Errorf("bob's delete took alice's task: %v", err)
	}
	if len(wk.FindTasks(access.AsUser("bob"), strings.ToLower(mine.ID[:8]))) != 0 || len(wk.FindTasks(access.AsUser("alice"), mine.ID)) != 1 {
		t.Error("FindTasks")
	}
	if refs := wk.ResolveTaskRefs(access.AsUser("bob"), []string{mine.ID[:8]}); refs[mine.ID[:8]] != nil {
		t.Error("bob resolves alice's [[task:…]]")
	}
	if refs := wk.ResolveTaskRefs(access.AsUser("alice"), []string{mine.ID[:8]}); refs[mine.ID[:8]] == nil {
		t.Error("alice doesn't resolve her own [[task:…]]")
	}
}

// Completing a private task files it in its user's closed.json, and the
// next occurrence of a series stays private, in its list; taking it out of
// its private list leaves it in its user's Inbox, private still; into a
// shared list it moves to the shared files, when the write says share.
func TestPrivateTaskMovesAndCompletes(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	task := wikitest.NewTask(t, wk, "alice", "Water plants", true, "due_date", tasksyntax.IsoDay(wk.Today()), "rec_type", "weekly")
	if titles(wk.TaskFiles.Open(access.AsUser("bob"))); len(wk.TaskFiles.Open(access.AsUser("bob"))) != 0 || len(wk.TaskFiles.Open(access.AsUser("alice"))) != 1 {
		t.Fatalf("after private: bob %v, alice %v", titles(wk.TaskFiles.Open(access.AsUser("bob"))), titles(wk.TaskFiles.Open(access.AsUser("alice"))))
	}
	if strings.Contains(wikitest.FileText(t, wk.TaskFiles.OpenPath("")), "Water") {
		t.Error("still in the shared file")
	}
	done := wiki.JSONObj{}
	done.Set("completed", true)
	if _, err := wk.UpdateTask(access.AsUser("alice"), task.ID, done, ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(wikitest.FileText(t, wk.TaskFiles.PathIn("alice", "own", "closed.json")), task.ID) || strings.Contains(wikitest.FileText(t, wk.TaskFiles.ClosedPath("")), "Water") {
		t.Error("completed into the wrong file")
	}
	open := wk.TaskFiles.Open(access.AsUser("alice"))
	if len(open) != 1 || open[0].SpawnedFrom != task.ID || open[0].Owner != "alice" || open[0].List != "own" || len(wk.TaskFiles.Open(access.AsUser("bob"))) != 0 {
		t.Errorf("next occurrence %+v", open)
	}
	if got := wk.TaskFiles.ClosedInYear(access.AsUser("bob"), wk.TaskFiles.CurrentYear()); len(got) != 0 {
		t.Errorf("bob's Completed %v", titles(got))
	}
	inbox := wiki.JSONObj{}
	inbox.Set("list", "")
	if got, err := wk.UpdateTask(access.AsUser("alice"), open[0].ID, inbox, ""); err != nil || got.List != "" || got.Owner != "alice" {
		t.Fatalf("into her Inbox: %+v, %v", got, err)
	}
	if len(wk.TaskFiles.Open(access.AsUser("bob"))) != 0 || !strings.Contains(wikitest.FileText(t, wk.TaskFiles.OpenPath("alice")), "Water") || strings.Contains(wikitest.FileText(t, wk.TaskFiles.OpenPath("")), "Water") {
		t.Error("a task in her Inbox left her files")
	}
	shared := wiki.JSONObj{}
	shared.Set("list", wikitest.TeamList(t, wk, "alice"))
	_, asked := wk.UpdateTask(access.AsUser("alice"), open[0].ID, shared, "")
	if asked == nil {
		t.Fatal("shared without asking")
	}
	shared.Set("confirm", wikitest.ConfirmOf(t, asked, "team"))
	if _, err := wk.UpdateTask(access.AsUser("alice"), open[0].ID, shared, ""); err != nil {
		t.Fatal(err)
	}
	if len(wk.TaskFiles.Open(access.AsUser("bob"))) != 1 || wikitest.FileText(t, wk.TaskFiles.OpenPath("alice")) != "[]\n" {
		t.Errorf("back to shared: bob %v, alice's file %q", titles(wk.TaskFiles.Open(access.AsUser("bob"))), wikitest.FileText(t, wk.TaskFiles.OpenPath("alice")))
	}
}

// A task moving from a private file to the shared one is never missing
// from a read (GET /api/tasks, allTasks): the move writes two files.
func TestReadsSeeAMovingTask(t *testing.T) {
	t.Parallel()
	const n = 100
	// The store's methods, not bound to a store: each run's is its wiki's.
	for name, read := range map[string]func(*taskfiles.Store, access.Asker) []*access.Task{"Open": (*taskfiles.Store).Open, "All": (*taskfiles.Store).All} {
		wk := wikitest.New(t, nil)
		wikitest.WithUsers(t, wk, "alice")
		var ids []string
		for i := range n {
			ids = append(ids, wikitest.NewTask(t, wk, "alice", "Scarf "+strconv.Itoa(i), true).ID)
		}
		wikitest.TeamList(t, wk, "alice")
		stop := make(chan struct{})
		go func() {
			defer close(stop)
			for _, id := range ids {
				data := wiki.JSONObj{}
				data.Set("list", "team")
				_, asked := wk.UpdateTask(access.AsUser("alice"), id, data, "")
				data.Set("confirm", wikitest.ConfirmOf(t, asked, "team"))
				if _, err := wk.UpdateTask(access.AsUser("alice"), id, data, ""); err != nil {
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
			if got := read(wk.TaskFiles, access.AsUser("alice")); len(got) != n {
				<-stop
				t.Fatalf("%s: %d tasks while they move", name, len(got))
			}
		}
	}
}

// Without users nothing is private: no private list is made, and the API's
// JSON is as before (no "private"). private is no field of a write.
func TestNoPrivateTasksWithoutUsers(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	if _, err := wk.CreateListOp(access.Asker{}, "mine", true, false, "", ""); err == nil {
		t.Error("a private list without users")
	}
	data := wiki.JSONObj{}
	data.Set("title", "x")
	data.Set("private", true)
	if _, err := wk.CreateTask(access.Asker{}, data, "c"); err == nil {
		t.Error("private taken as a field of a write")
	}
	task := wikitest.NewTask(t, wk, "", "y", false)
	if b, _ := json.Marshal(wiki.APITask{Task: task, Cn: wk.Content}); strings.Contains(string(b), "private") {
		t.Errorf("JSON %s", b)
	}
}

// What Zonewiki does over all task lists reaches every user's files: a rename's
// links, the archive of closed tasks, the search index.
func TestEveryUsersFiles(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"old": "# Old\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	mine := wikitest.NewTask(t, wk, "alice", "See [[old]]", true)
	changed, err := wk.RenamePageRefs(func(_ access.Owner, s string) string { return strings.ReplaceAll(s, "[[old]]", "[[new]]") })
	if err != nil || len(changed) != 1 || !strings.Contains(wikitest.FileText(t, wk.TaskFiles.PathIn("alice", "own", "tasks.json")), "[[new]]") {
		t.Errorf("rename: %v %v", changed, err)
	}
	last := wiki.JSONObj{}
	last.Set("completed", true)
	if _, err := wk.UpdateTask(access.AsUser("alice"), mine.ID, last, ""); err != nil {
		t.Fatal(err)
	}
	// Closed years ago: the start of Zonewiki files it into her archive, that month's.
	own := func(file string) string { return wk.TaskFiles.PathIn("alice", "own", file) }
	done := taskfiles.ReadLenient(own("closed.json"))
	done[0].ClosedAt = "2001-05-01T10:00:00"
	if err := taskfiles.Write(own("closed.json"), done, false); err != nil {
		t.Fatal(err)
	}
	wk.TaskFiles.ArchiveOldClosed(wk.TaskFiles.EveryOwner(), "Write the task files in Zonewiki's format", "Archive closed tasks")
	if !strings.Contains(wikitest.FileText(t, own("closed-2001-05.json")), mine.ID) || pagefiles.Exists(own("closed.json")) {
		t.Error("not archived in alice's files")
	}
	if pagefiles.Exists(wk.TaskFiles.ArchivePath("", "2001-05")) || pagefiles.Exists(wk.TaskFiles.ArchivePath("bob", "2001-05")) {
		t.Error("archived in someone else's files")
	}
	found := false
	for _, d := range wk.TaskSearchDocs() {
		found = found || d.TaskID() == mine.ID && d.Task.Owner == "alice"
	}
	if !found {
		t.Error("the search index lacks alice's task")
	}
	if !wk.TaskFiles.IDsLocked()[mine.ID] {
		t.Error("taskIDsLocked")
	}
}

// A shared task stays shared, whoever asks: it never goes into a private
// list; a private one can be shared, and then stays so.
func TestASharedTaskStaysShared(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{})
	wikitest.WithUsers(t, wk, "alice", "bob")
	task := wikitest.NewTask(t, wk, "bob", "Errand", false)
	private := wiki.JSONObj{}
	private.Set("list", wikitest.OwnList(t, wk, "alice"))
	if _, err := wk.UpdateTask(access.AsUser("alice"), task.ID, private, ""); err == nil {
		t.Fatal("alice made bob's shared task private")
	}
	if got := titles(wk.TaskFiles.Open(access.AsUser("bob"))); !reflect.DeepEqual(got, []string{"Errand"}) || len(wk.TaskFiles.Open(access.AsUser("alice"))) != 1 {
		t.Errorf("bob sees %v", got)
	}
	mine := wikitest.NewTask(t, wk, "alice", "Mine", true)
	// Into no list is into her Inbox: that shares nothing, share or not.
	inbox := wiki.JSONObj{}
	inbox.Set("list", nil)
	inbox.Set("share", true)
	if got, err := wk.UpdateTask(access.AsUser("alice"), mine.ID, inbox, ""); err != nil || got.Owner != "alice" || len(wk.TaskFiles.Open(access.AsUser("bob"))) != 1 {
		t.Fatalf("into her Inbox with share: %+v, %v", got, err)
	}
	shared := wiki.JSONObj{}
	shared.Set("list", "team")
	_, asked := wk.UpdateTask(access.AsUser("alice"), mine.ID, shared, "")
	shared.Set("confirm", wikitest.ConfirmOf(t, asked, "team"))
	got, err := wk.UpdateTask(access.AsUser("alice"), mine.ID, shared, "")
	if err != nil {
		t.Fatal(err)
	}
	// Shared, and given to who shared it.
	if len(wk.TaskFiles.Open(access.AsUser("bob"))) != 2 || got.History[len(got.History)-2].Event != "shared" || got.Assignee != "alice" {
		t.Errorf("bob sees %v; history %+v", titles(wk.TaskFiles.Open(access.AsUser("bob"))), got.History)
	}
	if _, err := wk.UpdateTask(access.AsUser("alice"), mine.ID, private, ""); err == nil {
		t.Error("shared, then private again")
	}
	// Nor into an Inbox, hers or (asked by him) bob's: a shared task is
	// always in a list.
	for _, who := range []string{"alice", "bob"} {
		if _, err := wk.UpdateTask(access.AsUser(who), mine.ID, inbox, ""); err != tasksyntax.ErrSharedListed {
			t.Errorf("%s put a shared task into an Inbox: %v", who, err)
		}
	}
	if len(wk.TaskFiles.Open(access.AsUser("bob"))) != 2 || len(wk.TaskFiles.Open(access.Asker{})) != 2 {
		t.Errorf("bob sees %v", titles(wk.TaskFiles.Open(access.AsUser("bob"))))
	}
}

// The rule for a task someone gave a user, case by case: the cases the
// browser's rule runs through too (newsFor in tasks-core.js,
// tests/test_tasks_core.py).
func TestNewsCases(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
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
			History   []content.HistoryEntry
			Comments  []content.Comment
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
			task.Owner = "anna"
		}
		news := wk.NewsFor(task, access.AsUser("anna"))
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
	ask := func(text string) wiki.JSONObj {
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

	wk := wikitest.New(t, nil)
	mow := wikitest.NewTask(t, wk, "", "Mow", false)
	path := wk.TaskFiles.OpenPath("")
	before := wikitest.FileText(t, path)
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	active, closed, task, err := wk.FindForWriteLocked(access.Asker{}, mow.ID)
	if err != nil {
		t.Fatal(err)
	}
	done := ask(`{"completed": true}`)
	st, _ := tasklogic.StatusAsked(done)
	active, closed = wk.MoveStatus(access.Asker{}, task, done, st, active, closed)
	has := func(tasks []*access.Task) bool { return slices.Contains(tasks, task) }
	if task.IsOpen() || has(active) || !has(closed) {
		t.Errorf("completed: open %v, in the open tasks %v, in the closed %v", task.IsOpen(), has(active), has(closed))
	}
	if wikitest.FileText(t, path) != before {
		t.Error("moving the task wrote it")
	}
	again := ask(`{"completed": false}`)
	st, _ = tasklogic.StatusAsked(again)
	active, closed = wk.MoveStatus(access.Asker{}, task, again, st, active, closed)
	if !task.IsOpen() || !has(active) || has(closed) {
		t.Errorf("reopened: open %v, in the open tasks %v, in the closed %v", task.IsOpen(), has(active), has(closed))
	}
}
