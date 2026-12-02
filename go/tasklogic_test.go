package main

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// A task's last activity: its completion, history, comments, creation.
func TestLastActivity(t *testing.T) {
	// As a file has them: a junk history entry is no event.
	task := func(s string) *Task { o, _ := jsonobj.Parse([]byte(s)); return taskmodel.FromJSON(o) }
	for _, c := range []struct {
		t    *Task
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

// Dates as <time> elements the browser shows in the wiki's locale (js/util.js
// localizeDates); another year's with its year, date-format = iso as ISO.
func TestShortDate(t *testing.T) {
	wk := testWiki(t, nil)
	for _, c := range [][3]string{
		{"2026-10-05", "2026-10-18", `<time class="local-date" datetime="2026-10-05">Oct 5</time>`},
		{"2025-10-05T09:30", "2026-10-18", `<time class="local-date" datetime="2025-10-05">Oct 5, 2025</time>`},
		{"<b>", "2026-10-18", "&lt;b&gt;"},
	} {
		if got := web(wk).shortDate(c[0], c[1]); got != c[2] {
			t.Errorf("shortDate(%q) = %q, want %q", c[0], got, c[2])
		}
	}
	wk.Settings().DateFormat = "iso"
	if got := web(wk).shortDate("2026-10-05T09:30", "2026-10-18"); got != `<time class="local-date" datetime="2026-10-05">2026-10-05</time>` {
		t.Errorf("iso: %q", got)
	}
}

func TestParseTasksParams(t *testing.T) {
	for raw, want := range map[string]map[string]string{
		"":         {},
		"tag=work": {"tag": "work"},
		"tag=work view=plan limit=5 sort=due_date": {"tag": "work", "view": "plan", "limit": "5", "sort": "due_date"},
		"list=groceries":     {"list": "groceries"},
		"Tag=work VIEW=plan": {"tag": "work", "view": "plan"},
	} {
		if got := ParseTasksParams(raw).M; !reflect.DeepEqual(got, want) {
			t.Errorf("ParseTasksParams(%q) = %v, want %v", raw, got, want)
		}
	}
}

// ownList: user's private list "own", made when it isn't there.
func ownList(t *testing.T, wk *Wiki, user string) string {
	t.Helper()
	if _, ok := wk.TaskLists(AsUser(user))["own"]; !ok {
		if _, err := wk.CreateListOp(AsUser(user), "own", true, false, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	return "own"
}

// teamList: the shared list "team", made when it isn't there.
func teamList(t *testing.T, wk *Wiki, user string) string {
	t.Helper()
	if _, ok := ResolveList("team", wk.TaskLists(AsUser(user))); !ok {
		if _, err := wk.CreateListOp(AsUser(user), "team", false, false, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	return "team"
}

// newTestTask creates a task as user through the API's path; private asks
// for it to be theirs alone: in their private list "own". With users a
// shared task is always in a list: one that isn't private and names none
// (more: "list") is in the shared list "team"; pass "list", "" for the
// user's Inbox. Without users it is in no list.
func newTestTask(t *testing.T, wk *Wiki, user, title string, private bool, more ...string) *Task {
	t.Helper()
	data := JSONObj{}
	data.Set("title", title)
	if private {
		data.Set("list", ownList(t, wk, user))
	} else if wk.InboxOwner(AsUser(user)) != "" && !slices.Contains(more, "list") {
		data.Set("list", teamList(t, wk, user))
	}
	for i := 0; i+1 < len(more); i += 2 {
		data.Set(more[i], more[i+1])
	}
	task, err := wk.CreateTask(AsUser(user), data, "Create task")
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func titles(tasks []*Task) []string {
	out := []string{}
	for _, t := range tasks {
		out = append(out, t.Title)
	}
	sort.Strings(out)
	return out
}

func fileText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

// With users, a private task lives in its user's own files, which only
// they read; the files never say "private" (whose files they are does),
// the API does.
func TestPrivateTasksInTheirUsersFiles(t *testing.T) {
	wk := testWiki(t, nil)
	withUsers(t, wk, "alice", "bob")
	newTestTask(t, wk, "alice", "Shared one", false)
	mine := newTestTask(t, wk, "alice", "Alice's own", true)
	if mine.Owner != "alice" {
		t.Fatalf("owner %q", mine.Owner)
	}
	if got := titles(wk.TaskFiles.Open(AsUser("alice"))); !reflect.DeepEqual(got, []string{"Alice's own", "Shared one"}) {
		t.Errorf("alice sees %v", got)
	}
	if got := titles(wk.TaskFiles.Open(AsUser("bob"))); !reflect.DeepEqual(got, []string{"Shared one"}) {
		t.Errorf("bob sees %v", got)
	}
	if got := titles(wk.TaskFiles.Open(Asker{})); !reflect.DeepEqual(got, []string{"Shared one"}) {
		t.Errorf("Zonewiki sees %v", got)
	}
	shared, own := fileText(t, wk.TaskFiles.PathIn("", teamList(t, wk, "alice"), "tasks.json")), fileText(t, wk.TaskFiles.PathIn("alice", ownList(t, wk, "alice"), "tasks.json"))
	if strings.Contains(shared, "Alice's own") || !strings.Contains(own, "Alice's own") ||
		strings.Contains(own, "Shared one") || strings.Contains(own+shared, `"private"`) {
		t.Errorf("files:\n%s\n%s", shared, own)
	}
	if _, err := os.Stat(wk.TaskFiles.OpenPath("bob")); err == nil {
		t.Error("bob got files of his own for no task")
	}
	b, _ := json.Marshal(APITask{mine, wk})
	if !strings.Contains(string(b), `"private":true`) {
		t.Errorf("API JSON %s", b)
	}
	// Another user's private task is no task at all.
	for _, err := range []error{
		func() error { _, err := wk.UpdateTask(AsUser("bob"), mine.ID, JSONObj{}, ""); return err }(),
		func() error { _, err := wk.AddComment(AsUser("bob"), mine.ID, "hi", "c"); return err }(),
	} {
		if err != ErrNotFound {
			t.Errorf("bob's write: %v", err)
		}
	}
	if err := wk.DeleteTask(AsUser("bob"), mine.ID, "d"); err != nil || len(wk.TaskFiles.Open(AsUser("alice"))) != 2 {
		t.Errorf("bob's delete took alice's task: %v", err)
	}
	if len(wk.FindTasks(AsUser("bob"), strings.ToLower(mine.ID[:8]))) != 0 || len(wk.FindTasks(AsUser("alice"), mine.ID)) != 1 {
		t.Error("FindTasks")
	}
	if refs := wk.ResolveTaskRefs(AsUser("bob"), []string{mine.ID[:8]}); refs[mine.ID[:8]] != nil {
		t.Error("bob resolves alice's [[task:…]]")
	}
	if refs := wk.ResolveTaskRefs(AsUser("alice"), []string{mine.ID[:8]}); refs[mine.ID[:8]] == nil {
		t.Error("alice doesn't resolve her own [[task:…]]")
	}
}

// Completing a private task files it in its user's closed.json, and the
// next occurrence of a series stays private, in its list; taking it out of
// its private list leaves it in its user's Inbox, private still; into a
// shared list it moves to the shared files, when the write says share.
func TestPrivateTaskMovesAndCompletes(t *testing.T) {
	wk := testWiki(t, nil)
	withUsers(t, wk, "alice", "bob")
	task := newTestTask(t, wk, "alice", "Water plants", true, "due_date", IsoDay(wk.Today()), "rec_type", "weekly")
	if titles(wk.TaskFiles.Open(AsUser("bob"))); len(wk.TaskFiles.Open(AsUser("bob"))) != 0 || len(wk.TaskFiles.Open(AsUser("alice"))) != 1 {
		t.Fatalf("after private: bob %v, alice %v", titles(wk.TaskFiles.Open(AsUser("bob"))), titles(wk.TaskFiles.Open(AsUser("alice"))))
	}
	if strings.Contains(fileText(t, wk.TaskFiles.OpenPath("")), "Water") {
		t.Error("still in the shared file")
	}
	done := JSONObj{}
	done.Set("completed", true)
	if _, err := wk.UpdateTask(AsUser("alice"), task.ID, done, ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fileText(t, wk.TaskFiles.PathIn("alice", ownList(t, wk, "alice"), "closed.json")), task.ID) || strings.Contains(fileText(t, wk.TaskFiles.ClosedPath("")), "Water") {
		t.Error("completed into the wrong file")
	}
	open := wk.TaskFiles.Open(AsUser("alice"))
	if len(open) != 1 || open[0].SpawnedFrom != task.ID || open[0].Owner != "alice" || open[0].List != "own" || len(wk.TaskFiles.Open(AsUser("bob"))) != 0 {
		t.Errorf("next occurrence %+v", open)
	}
	if got := wk.TaskFiles.ClosedInYear(AsUser("bob"), wk.TaskFiles.CurrentYear()); len(got) != 0 {
		t.Errorf("bob's Completed %v", titles(got))
	}
	inbox := JSONObj{}
	inbox.Set("list", "")
	if got, err := wk.UpdateTask(AsUser("alice"), open[0].ID, inbox, ""); err != nil || got.List != "" || got.Owner != "alice" {
		t.Fatalf("into her Inbox: %+v, %v", got, err)
	}
	if len(wk.TaskFiles.Open(AsUser("bob"))) != 0 || !strings.Contains(fileText(t, wk.TaskFiles.OpenPath("alice")), "Water") || strings.Contains(fileText(t, wk.TaskFiles.OpenPath("")), "Water") {
		t.Error("a task in her Inbox left her files")
	}
	shared := JSONObj{}
	shared.Set("list", teamList(t, wk, "alice"))
	if _, err := wk.UpdateTask(AsUser("alice"), open[0].ID, shared, ""); err == nil {
		t.Fatal("shared without saying so")
	}
	shared.Set("share", true)
	if _, err := wk.UpdateTask(AsUser("alice"), open[0].ID, shared, ""); err != nil {
		t.Fatal(err)
	}
	if len(wk.TaskFiles.Open(AsUser("bob"))) != 1 || fileText(t, wk.TaskFiles.OpenPath("alice")) != "[]\n" {
		t.Errorf("back to shared: bob %v, alice's file %q", titles(wk.TaskFiles.Open(AsUser("bob"))), fileText(t, wk.TaskFiles.OpenPath("alice")))
	}
}

// A task moving from a private file to the shared one is never missing
// from a read (GET /api/tasks, allTasks): the move writes two files.
func TestReadsSeeAMovingTask(t *testing.T) {
	const n = 100
	// The store's methods, not bound to a store: each run's is its wiki's.
	for name, read := range map[string]func(*taskfiles.Store, Asker) []*Task{"Open": (*taskfiles.Store).Open, "All": (*taskfiles.Store).All} {
		wk := testWiki(t, nil)
		withUsers(t, wk, "alice")
		var ids []string
		for i := range n {
			ids = append(ids, newTestTask(t, wk, "alice", "Scarf "+strconv.Itoa(i), true).ID)
		}
		teamList(t, wk, "alice")
		stop := make(chan struct{})
		go func() {
			defer close(stop)
			for _, id := range ids {
				data := JSONObj{}
				data.Set("list", "team")
				data.Set("share", true)
				if _, err := wk.UpdateTask(AsUser("alice"), id, data, ""); err != nil {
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
			if got := read(wk.TaskFiles, AsUser("alice")); len(got) != n {
				<-stop
				t.Fatalf("%s: %d tasks while they move", name, len(got))
			}
		}
	}
}

// Without users nothing is private: no private list is made, and the API's
// JSON is as before (no "private"). private is no field of a write.
func TestNoPrivateTasksWithoutUsers(t *testing.T) {
	wk := testWiki(t, nil)
	if _, err := wk.CreateListOp(Asker{}, "mine", true, false, "", ""); err == nil {
		t.Error("a private list without users")
	}
	data := JSONObj{}
	data.Set("title", "x")
	data.Set("private", true)
	if _, err := wk.CreateTask(Asker{}, data, "c"); err == nil {
		t.Error("private taken as a field of a write")
	}
	task := newTestTask(t, wk, "", "y", false)
	if b, _ := json.Marshal(APITask{task, wk}); strings.Contains(string(b), "private") {
		t.Errorf("JSON %s", b)
	}
}

// What Zonewiki does over all task lists reaches every user's files: a rename's
// links, the archive of closed tasks, the search index.
func TestEveryUsersFiles(t *testing.T) {
	wk := testWiki(t, map[string]string{"old": "# Old\n"})
	withUsers(t, wk, "alice", "bob")
	mine := newTestTask(t, wk, "alice", "See [[old]]", true)
	changed, err := wk.RenamePageRefs(func(_ Owner, s string) string { return strings.ReplaceAll(s, "[[old]]", "[[new]]") })
	if err != nil || len(changed) != 1 || !strings.Contains(fileText(t, wk.TaskFiles.PathIn("alice", ownList(t, wk, "alice"), "tasks.json")), "[[new]]") {
		t.Errorf("rename: %v %v", changed, err)
	}
	last := JSONObj{}
	last.Set("completed", true)
	if _, err := wk.UpdateTask(AsUser("alice"), mine.ID, last, ""); err != nil {
		t.Fatal(err)
	}
	// Closed years ago: the start of Zonewiki files it into her archive, that month's.
	own := func(file string) string { return wk.TaskFiles.PathIn("alice", ownList(t, wk, "alice"), file) }
	done := taskfiles.ReadLenient(own("closed.json"))
	done[0].ClosedAt = "2001-05-01T10:00:00"
	if err := taskfiles.Write(own("closed.json"), done); err != nil {
		t.Fatal(err)
	}
	wk.TaskFiles.ArchiveOldClosed()
	if !strings.Contains(fileText(t, own("closed-2001-05.json")), mine.ID) || Exists(own("closed.json")) {
		t.Error("not archived in alice's files")
	}
	if Exists(wk.TaskFiles.ArchivePath("", "2001-05")) || Exists(wk.TaskFiles.ArchivePath("bob", "2001-05")) {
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
	wk := testWiki(t, map[string]string{})
	withUsers(t, wk, "alice", "bob")
	task := newTestTask(t, wk, "bob", "Errand", false)
	private := JSONObj{}
	private.Set("list", ownList(t, wk, "alice"))
	if _, err := wk.UpdateTask(AsUser("alice"), task.ID, private, ""); err == nil {
		t.Fatal("alice made bob's shared task private")
	}
	if got := titles(wk.TaskFiles.Open(AsUser("bob"))); !reflect.DeepEqual(got, []string{"Errand"}) || len(wk.TaskFiles.Open(AsUser("alice"))) != 1 {
		t.Errorf("bob sees %v", got)
	}
	mine := newTestTask(t, wk, "alice", "Mine", true)
	// Into no list is into her Inbox: that shares nothing, share or not.
	inbox := JSONObj{}
	inbox.Set("list", nil)
	inbox.Set("share", true)
	if got, err := wk.UpdateTask(AsUser("alice"), mine.ID, inbox, ""); err != nil || got.Owner != "alice" || len(wk.TaskFiles.Open(AsUser("bob"))) != 1 {
		t.Fatalf("into her Inbox with share: %+v, %v", got, err)
	}
	shared := JSONObj{}
	shared.Set("list", "team")
	shared.Set("share", true)
	got, err := wk.UpdateTask(AsUser("alice"), mine.ID, shared, "")
	if err != nil {
		t.Fatal(err)
	}
	// Shared, and given to who shared it.
	if len(wk.TaskFiles.Open(AsUser("bob"))) != 2 || got.History[len(got.History)-2].Event != "shared" || got.Assignee != "alice" {
		t.Errorf("bob sees %v; history %+v", titles(wk.TaskFiles.Open(AsUser("bob"))), got.History)
	}
	if _, err := wk.UpdateTask(AsUser("alice"), mine.ID, private, ""); err == nil {
		t.Error("shared, then private again")
	}
	// Nor into an Inbox, hers or (asked by him) bob's: a shared task is
	// always in a list.
	for _, who := range []string{"alice", "bob"} {
		if _, err := wk.UpdateTask(AsUser(who), mine.ID, inbox, ""); err != ErrSharedListed {
			t.Errorf("%s put a shared task into an Inbox: %v", who, err)
		}
	}
	if len(wk.TaskFiles.Open(AsUser("bob"))) != 2 || len(wk.TaskFiles.Open(Asker{})) != 2 {
		t.Errorf("bob sees %v", titles(wk.TaskFiles.Open(AsUser("bob"))))
	}
}

// The rule for a task someone gave a user, case by case: the cases the
// browser's rule runs through too (newsFor in tasks-core.js,
// tests/test_tasks_core.py).
func TestNewsCases(t *testing.T) {
	wk := testWiki(t, nil)
	raw, err := os.ReadFile("testdata/news_cases.json")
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
		// Text: what NewsText says of all the task has (the cases that have it).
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
		task := &Task{Assignee: c.Task.Assignee, CreatedBy: c.Task.CreatedBy, Followers: c.Task.Followers, ClosedAt: c.Task.ClosedAt, History: c.Task.History, Comments: c.Task.Comments}
		if c.Task.Private {
			task.Owner = "anna"
		}
		news := wk.NewsFor(task, AsUser("anna"))
		if !task.Private() {
			news = NewsIn(task, task.History, AsUser("anna"), c.ListSince) // the looks are in the case's history
		}
		if got := news.Kind; got != c.Want {
			t.Errorf("%s: %q, want %q", c.Name, got, c.Want)
		}
		if c.Text != nil && !task.Private() {
			texts++
			if got := NewsText(NewsAllIn(task, task.History, AsUser("anna"), c.ListSince), "you", " · "); got != *c.Text {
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
	ask := func(text string) JSONObj {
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
		st, err := StatusAsked(data)
		if err != nil {
			t.Fatalf("%s: %v", c.data, err)
		}
		if got := StatusMessage(data, st, c.didSkip); got != c.want {
			t.Errorf("%s (skipped %v): %q, want %q", c.data, c.didSkip, got, c.want)
		}
	}
	if _, err := StatusAsked(ask(`{"completed": "maybe"}`)); err == nil {
		t.Error("a status that is no yes or no was taken")
	}

	wk := testWiki(t, nil)
	mow := newTestTask(t, wk, "", "Mow", false)
	path := wk.TaskFiles.OpenPath("")
	before := fileText(t, path)
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	active, closed, task, err := wk.FindForWriteLocked(Asker{}, mow.ID)
	if err != nil {
		t.Fatal(err)
	}
	done := ask(`{"completed": true}`)
	st, _ := StatusAsked(done)
	active, closed = wk.MoveStatus(Asker{}, task, done, st, active, closed)
	has := func(tasks []*Task) bool { return slices.Contains(tasks, task) }
	if task.IsOpen() || has(active) || !has(closed) {
		t.Errorf("completed: open %v, in the open tasks %v, in the closed %v", task.IsOpen(), has(active), has(closed))
	}
	if fileText(t, path) != before {
		t.Error("moving the task wrote it")
	}
	again := ask(`{"completed": false}`)
	st, _ = StatusAsked(again)
	active, closed = wk.MoveStatus(Asker{}, task, again, st, active, closed)
	if !task.IsOpen() || !has(active) || has(closed) {
		t.Errorf("reopened: open %v, in the open tasks %v, in the closed %v", task.IsOpen(), has(active), has(closed))
	}
}
