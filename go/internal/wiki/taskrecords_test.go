package wiki_test

// Task records (taskrecords.go): what content keeps of every task, and what
// search makes its task docs of.

import (
	"testing"
	"zonewiki/internal/content"

	"zonewiki/internal/access"
	"zonewiki/internal/semantic"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// taskRecordsByID: every task's record, by its id.
func taskRecordsByID(wk *wiki.Wiki) map[string]*content.TaskRecord {
	out := map[string]*content.TaskRecord{}
	for _, r := range wk.TaskRecords() {
		out[r.Task.ID] = r
	}
	return out
}

// A record's sum is the SHA1 of the task's searchable text as it was made
// before the records (its title, description, comments, tags as "#tag" and
// list): what the semantic index knows a task's vector by, so no task is
// embedded again. Its doc's hash for the semantic index is that sum.
func TestATaskRecordsSumIsItsTextsSemanticHash(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	wikitest.MustList(t, wk, "alice", "shop", false)
	milk := wikitest.NewTask(t, wk, "alice", "Milk", false, "list", "shop", "description", "Oat, the barista kind")
	if _, err := wk.AddComment(access.AsUser("bob"), milk.ID, "Two litres please", "Comment on task"); err != nil {
		t.Fatal(err)
	}
	tags := wiki.JSONObj{}
	tags.Set("tags", []string{"dairy"})
	if _, err := wk.UpdateTask(access.AsUser("alice"), milk.ID, tags, ""); err != nil {
		t.Fatal(err)
	}
	want := semantic.SHA1Hex("Milk Oat, the barista kind Two litres please #dairy shop")
	r := taskRecordsByID(wk)[milk.ID]
	if r == nil || r.Sum != want {
		t.Fatalf("the record's sum: %+v, want %s", r, want)
	}
	found := false
	for _, d := range wk.TaskSearchDocs() {
		if d.TaskID() == milk.ID {
			found = true
			if d.Tk != r || d.Task != r.Task {
				t.Errorf("the task's doc isn't made of its record: %+v", d.Tk)
			}
		}
	}
	if !found {
		t.Error("the task has no search doc")
	}
}

// Reading the tasks again keeps each record, the same pointer, while its
// task is unchanged, whether its file changed (another task in it) or not;
// and search keeps the doc made of it. A changed task gets a new record and
// doc.
func TestATaskRecordIsKeptWhileItsTaskIsUnchanged(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	wikitest.MustList(t, wk, "alice", "shop", false)
	wikitest.MustList(t, wk, "alice", "garden", false)
	milk := wikitest.NewTask(t, wk, "alice", "Milk", false, "list", "shop")
	eggs := wikitest.NewTask(t, wk, "alice", "Eggs", false, "list", "shop")
	rake := wikitest.NewTask(t, wk, "alice", "Rake", false, "list", "garden")
	docsByID := func() map[string]*wiki.SearchDoc {
		out := map[string]*wiki.SearchDoc{}
		for _, d := range wk.TaskSearchDocs() {
			out[d.TaskID()] = d
		}
		return out
	}
	recs, docs := taskRecordsByID(wk), docsByID()
	again, docsAgain := taskRecordsByID(wk), docsByID()
	for _, id := range []string{milk.ID, eggs.ID, rake.ID} {
		if again[id] != recs[id] || docsAgain[id] != docs[id] {
			t.Errorf("read twice, nothing changed: task %s has another record or doc", id)
		}
	}
	title := wiki.JSONObj{}
	title.Set("title", "Oat milk")
	if _, err := wk.UpdateTask(access.AsUser("alice"), milk.ID, title, ""); err != nil {
		t.Fatal(err)
	}
	after, docsAfter := taskRecordsByID(wk), docsByID()
	if after[milk.ID] == recs[milk.ID] || docsAfter[milk.ID] == docs[milk.ID] || after[milk.ID].Task.Title != "Oat milk" {
		t.Error("a changed task kept its record or its doc")
	}
	for _, id := range []string{eggs.ID, rake.ID} {
		if after[id] != recs[id] || docsAfter[id] != docs[id] {
			t.Errorf("another task changed: unchanged task %s has another record or doc", id)
		}
	}
}

// A task archived (from closed.json to closed-<month>.json) gets a new
// record pointing at its new file, whose whole task has its description:
// one kept while only its file changed would read it from the old file.
func TestAnArchivedTasksRecordFollowsItsFile(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	wikitest.MustList(t, wk, "alice", "shop", false)
	milk := wikitest.NewTask(t, wk, "alice", "Milk", false, "list", "shop", "description", "Oat, the barista kind")
	closeIt := wiki.JSONObj{}
	closeIt.Set("completed", true)
	if _, err := wk.UpdateTask(access.AsUser("alice"), milk.ID, closeIt, ""); err != nil {
		t.Fatal(err)
	}
	f := wk.TaskFiles.PathIn("", "shop", "closed.json")
	tasks := taskfiles.ReadLenient(f)
	tasks[0].ClosedAt = "2001-05-01T10:00:00"
	if err := taskfiles.Write(f, tasks, false); err != nil {
		t.Fatal(err)
	}
	if taskRecordsByID(wk)[milk.ID] == nil {
		t.Fatal("no record before the archive")
	}
	wk.TaskFiles.ArchiveOldClosed(wk.TaskFiles.EveryOwner(), "Write", "Archive")
	r := taskRecordsByID(wk)[milk.ID]
	archive := wk.TaskFiles.PathIn("", "shop", "closed-2001-05.json")
	if r.Path != archive || r.WholeTask().Description == "" {
		t.Errorf("archived task's record: path %s (want %s), whole task %+v", r.Path, archive, r.WholeTask())
	}
}
