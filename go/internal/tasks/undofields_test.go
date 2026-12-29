package tasks

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/tasklogic"
)

// undoneOf: what undos has of the task id.
func undoneOf(undos tasklogic.Undos, id string) (u tasklogic.Undone) {
	for ref, undone := range undos {
		if ref.ID == id {
			u = undone
		}
	}
	return u
}

// undoFieldsOf: the undo the write that filled undos has for the task id, as
// the browser sends it back; more: what goes beside it.
func undoFieldsOf(t *testing.T, undos tasklogic.Undos, id, more string) jsonobj.Obj {
	t.Helper()
	b, err := json.Marshal(undoneOf(undos, id).Undo)
	if err != nil {
		t.Fatal(err)
	}
	return changeTaskData(`{"undo": ` + string(b) + more + `}`)
}

// An undo puts back what its write changed, where that still stands; what
// changed since stays, with its entry in the history, and is named.
func TestAnUndoTakesBackItsOwnChangesOnly(t *testing.T) {
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	const start = `"title": "Report", "list": "team", "tags": ["old"], "due_date": "2099-01-31", "start_date": "2099-01-20"`
	for name, c := range map[string]struct {
		more, change, since string // what the task has besides start; alice's write; bob's after it
		want                string // the fields that are to be so after the undo
		kept                []string
		history             []string
	}{
		"nothing since": {"", `"title": "New", "due_date": "2099-02-02", "importance": "high", "assignee": "bob", "description": "Words"`, "",
			`"title": "Report", "due_date": "2099-01-31", "assignee": null, "importance": null, "description": ""`, nil, []string{"created"}},
		"another field since": {"", `"title": "New"`, `"due_date": "2099-03-03", "description": "Bob's"`,
			`"title": "Report", "due_date": "2099-03-03", "description": "Bob's"`, nil, []string{"created", "due", "described"}},
		"the same field since": {"", `"title": "New", "due_date": "2099-02-02"`, `"due_date": "2099-03-03"`,
			`"title": "Report", "due_date": "2099-03-03"`, []string{"due_date"}, []string{"created", "due", "due"}},
		"put back by hand since": {"", `"due_date": "2099-02-02"`, `"due_date": "2099-01-31"`,
			`"due_date": "2099-01-31"`, nil, []string{"created", "due"}},
		"a tag beside it": {"", `"add_tags": ["mine"], "remove_tags": ["old"]`, `"add_tags": ["bobs"]`,
			`"tags": ["bobs", "old"]`, nil, []string{"created"}},
		"a tag spelled anew since": {"", `"add_tags": ["mine", "two"]`, `"add_tags": ["Mine"], "remove_tags": ["mine"]`,
			`"tags": ["old", "Mine"]`, []string{"tags"}, []string{"created"}},
		"a series' day": {`, "recurrence": {"type": "monthly", "interval": 1, "from": "due", "day": 31}`, `"due_date": "2099-02-28"`, "",
			`"due_date": "2099-01-31", "recurrence": {"type": "monthly", "interval": 1, "from": "due", "day": 31}`, nil, []string{"created"}},
		"a series moved since": {`, "recurrence": {"type": "monthly", "interval": 1, "from": "due", "day": 31}`, `"due_date": "2099-02-28"`, `"due_date": "2099-02-10"`,
			`"due_date": "2099-02-10", "recurrence": {"type": "monthly", "interval": 1, "from": "due"}`, []string{"due_date"}, []string{"created", "due", "due"}},
		"how it repeats, the date moved since": {`, "recurrence": {"type": "monthly", "interval": 2, "from": "due", "day": 31}`, `"rec_type": "weekly"`, `"due_date": "2099-02-10"`,
			`"due_date": "2099-02-10", "recurrence": {"type": "monthly", "interval": 2, "from": "due"}`, nil, []string{"created", "due"}},
		"how it repeats, changed since": {"", `"rec_type": "weekly", "title": "New"`, `"rec_type": "daily"`,
			`"title": "Report", "recurrence": {"type": "daily", "interval": 1, "from": "due"}`, []string{"recurrence"}, []string{"created"}},
		"its list": {"", `"list": "other", "title": "New"`, `"title": "Bob's"`, `"list": "team", "title": "Bob's"`, []string{"title"}, []string{"created"}},
	} {
		t.Run(name, func(t *testing.T) {
			cn, _ := taskWrittenContent(t)
			cn.WithPagesLocked(func(ph shared.PagesHeld) { mustList(t, ph, cn, "alice", "other", false) })
			task, err := cn.CreateTask(alice, changeTaskData(`{`+start+`}`), "Add")
			if err != nil {
				t.Fatal(err)
			}
			id := task.ID
			if c.more != "" {
				if _, err = cn.UpdateTask(alice, id, changeTaskData(`{`+c.more[2:]+`}`), ""); err != nil {
					t.Fatal(err)
				}
			}
			undos := tasklogic.Undos{}
			if _, err = cn.ChangeTask(alice, id, tasklogic.TaskChange{Data: changeTaskData(`{` + c.change + `}`), Undos: undos}); err != nil {
				t.Fatal(err)
			}
			if c.since != "" {
				if _, err = cn.UpdateTask(bob, id, changeTaskData(`{`+c.since+`}`), ""); err != nil {
					t.Fatal(err)
				}
			}
			undo := undoFieldsOf(t, undos, id, `, "id": "`+id+`"`)
			after := tasklogic.Undos{}
			got, _, err := cn.ChangeTasks(alice, []jsonobj.Obj{undo}, after)
			if err != nil || len(got) != 1 {
				t.Fatalf("undone: %d tasks, %v", len(got), err)
			}
			b, _ := json.Marshal(cn.APITaskFor(alice, got[0]).Written(after))
			is, _ := jsonobj.As[map[string]any](b)
			want, _ := jsonobj.As[map[string]any](json.RawMessage(`{` + c.want + `}`))
			for k, w := range want {
				x, _ := json.Marshal(is[k])
				if y, _ := json.Marshal(w); string(x) != string(y) {
					t.Errorf("%s is %s, want %s", k, x, y)
				}
			}
			if !slices.Equal(undoneOf(after, id).Kept, c.kept) || strings.Contains(string(b), `"kept"`) != (c.kept != nil) {
				t.Errorf("kept %q, want %q", undoneOf(after, id).Kept, c.kept)
			}
			var events []string
			for _, e := range got[0].History {
				events = append(events, e.Event)
			}
			if !slices.Equal(events, c.history) {
				t.Errorf("history %q, want %q", events, c.history)
			}
		})
	}
}

// The undo names what the write itself changed, not what the page hadn't seen:
// a field another changed before it is no part of it, nor a tag that was there.
func TestAWritesUndoNamesItsChangesOnly(t *testing.T) {
	cn, _ := taskWrittenContent(t)
	alice := access.AsUser("alice")
	task, err := cn.CreateTask(alice, changeTaskData(`{"title": "Report", "list": "team", "tags": ["here"]}`), "Add")
	if err != nil {
		t.Fatal(err)
	}
	undos := tasklogic.Undos{}
	if _, err := cn.ChangeTask(alice, task.ID, tasklogic.TaskChange{Data: changeTaskData(`{"title": "Report", "add_tags": ["here"]}`), Undos: undos}); err != nil {
		t.Fatal(err)
	}
	if u := undoneOf(undos, task.ID).Undo; u != nil {
		t.Errorf("a write that changed nothing has the undo %+v", u)
	}
	if _, _, err := cn.TagTasks(alice, []string{task.ID}, []string{"here", "new"}, nil, "Tag", undos); err != nil {
		t.Fatal(err)
	}
	if u := undoneOf(undos, task.ID).Undo; u == nil || !slices.Equal(u.RemoveTags, []string{"new"}) || u.AddTags != nil || len(u.Fields) != 0 {
		t.Errorf("the tags' undo is %+v, want new off alone", u)
	}
}

// A keep task's done is taken back with its dates, but not a date changed since.
func TestTheUndoOfAKeepTasksDone(t *testing.T) {
	cn, _ := taskWrittenContent(t)
	alice := access.AsUser("alice")
	task, err := cn.CreateTask(alice, changeTaskData(`{"title": "Water", "list": "team", "keep": true, "start_date": "2020-01-02", "due_date": "2020-01-03"}`), "Add")
	if err != nil {
		t.Fatal(err)
	}
	undos := tasklogic.Undos{}
	done, err := cn.CompleteTasks(alice, []string{task.ID}, tasklogic.StatusDone, nil, undos)
	if err != nil || len(done) != 1 || done[0].LastDone == "" {
		t.Fatalf("done: %v, %v", done, err)
	}
	last := tasklogic.LastClosing(done[0])
	closing, _ := json.Marshal(map[string]any{"at": last.At, "event": last.Event, "by": last.By, "times": 1})
	if _, err := cn.UpdateTask(access.AsUser("bob"), task.ID, changeTaskData(`{"start_date": "2099-05-05"}`), ""); err != nil {
		t.Fatal(err)
	}
	after := tasklogic.Undos{}
	got, err := cn.ChangeTask(alice, task.ID, tasklogic.TaskChange{Data: undoFieldsOf(t, undos, task.ID, `, "takes_back": `+string(closing)), Undos: after})
	if err != nil {
		t.Fatal(err)
	}
	if got.LastDone != "" || got.StartDate != "2099-05-05" || !slices.Equal(undoneOf(after, task.ID).Kept, []string{"start_date"}) || tasklogic.LastClosing(got).Event != "" {
		t.Errorf("undone: last done %q, start %q, kept %q, history %v", got.LastDone, got.StartDate, undoneOf(after, task.ID).Kept, got.History)
	}
}

// An undo is a write: refused who may no longer write the task, told of one
// they no longer see as of none.
func TestAnUndoAsksWhatAWriteAsks(t *testing.T) {
	cn, _ := taskWrittenContent(t)
	alice := access.AsUser("alice")
	task, err := cn.CreateTask(alice, changeTaskData(`{"title": "Mine"}`), "Add")
	if err != nil {
		t.Fatal(err)
	}
	undos := tasklogic.Undos{}
	if _, err = cn.ChangeTask(alice, task.ID, tasklogic.TaskChange{Data: changeTaskData(`{"title": "Ours"}`), Undos: undos}); err != nil {
		t.Fatal(err)
	}
	undo := undoFieldsOf(t, undos, task.ID, `, "id": "`+task.ID+`"`)
	after := tasklogic.Undos{}
	if _, err := cn.ChangeTask(access.AsUser("bob"), task.ID, tasklogic.TaskChange{Data: undo, Undos: after}); !errors.Is(err, refusal.ErrNotFound) || len(after) != 0 {
		t.Errorf("the undo of a task bob doesn't see: %v, told %v", err, after)
	}
	if got, _, err := cn.ChangeTasks(access.AsUser("bob"), []jsonobj.Obj{undo}, after); err != nil || len(got) != 0 || len(after) != 0 {
		t.Errorf("among several: %d tasks, %v, told %v", len(got), err, after)
	}
	if task, err = cn.CreateTask(alice, changeTaskData(`{"title": "Ours", "list": "team"}`), "Add"); err != nil {
		t.Fatal(err)
	}
	if _, err = cn.ChangeTask(alice, task.ID, tasklogic.TaskChange{Data: changeTaskData(`{"title": "Shared"}`), Undos: undos}); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.UpdateTask(alice, task.ID, changeTaskData(`{"undo": "all"}`), ""); err == nil {
		t.Error("an undo that is none was taken")
	}
	cn.Settings().Users["alice"].Role = people.RoleViewer
	_, err = cn.UpdateTask(alice, task.ID, undoFieldsOf(t, undos, task.ID, ""), "")
	if r, refused := refusal.RefusalOf(err); !refused || strings.Contains(r.Error(), "Ours") {
		t.Errorf("the undo of one who only reads by now: %v", err)
	}
}

// The undo of a save that shared a private task leaves it to who shared it,
// as it stays shared: only an assignee the save itself named goes back.
func TestTheUndoOfASharingLeavesWhoItGaveTheTaskTo(t *testing.T) {
	for name, c := range map[string]struct {
		more, assignee string // what alice's save has besides; who has the task after its undo
		history        []string
	}{
		"given by the sharing": {"", "alice", []string{"created", "shared", "assigned", "listed"}},
		"named by the save":    {`, "assignee": "bob"`, "", []string{"created", "shared", "listed"}},
		"herself, named":       {`, "assignee": "me"`, "", []string{"created", "shared", "listed"}},
	} {
		for _, several := range []bool{false, true} {
			cn, _ := taskWrittenContent(t)
			storetest.GitOn(t, cn.Store) // a sharing reaches two spaces
			alice := access.AsUser("alice")
			task, err := cn.CreateTask(alice, changeTaskData(`{"title": "Mine"}`), "Add")
			if err != nil {
				t.Fatal(err)
			}
			undos := tasklogic.Undos{}
			save := func(data jsonobj.Obj) error {
				if several {
					data.Set("id", task.ID)
					_, _, err := cn.ChangeTasks(alice, []jsonobj.Obj{data}, undos)
					return err
				}
				_, err := cn.ChangeTask(alice, task.ID, tasklogic.TaskChange{Data: data, Undos: undos})
				return err
			}
			share := `{"title": "Ours", "list": "team"` + c.more
			var asked *shared.AskError
			if err := save(changeTaskData(share + `}`)); !errors.As(err, &asked) {
				t.Fatalf("%s: the sharing asked nothing: %v", name, err)
			}
			if err := save(changeTaskData(share + `, "confirm": "` + asked.Yes() + `"}`)); err != nil {
				t.Fatal(err)
			}
			if err := save(undoFieldsOf(t, undos, task.ID, "")); err != nil {
				t.Fatal(err)
			}
			got := cn.TaskFiles.Find(task.ID)
			var events []string
			for _, e := range got.History {
				events = append(events, e.Event)
			}
			if got.Title != "Mine" || got.List != "team" || got.Assignee != c.assignee || !slices.Equal(events, c.history) {
				t.Errorf("%s (several: %v): %q in %q, of %q, history %q", name, several, got.Title, got.List, got.Assignee, events)
			}
		}
	}
}

// The undo of a tick takes the tick's own entry out of the history, not that
// of a comment its user wrote after it: who the comment names keeps the news.
func TestTheUndoOfATickKeepsAMentionWrittenSince(t *testing.T) {
	cn, _ := taskWrittenContent(t)
	alice := access.AsUser("alice")
	for _, several := range []bool{false, true} {
		task, err := cn.CreateTask(alice, changeTaskData(`{"title": "Paint", "list": "team"}`), "Add")
		if err != nil {
			t.Fatal(err)
		}
		undos := tasklogic.Undos{}
		if several {
			_, err = cn.CompleteTasks(alice, []string{task.ID}, tasklogic.StatusDone, nil, undos)
		} else {
			_, err = cn.ChangeTask(alice, task.ID, tasklogic.TaskChange{Data: changeTaskData(`{"completed": true}`), Undos: undos})
		}
		if err != nil {
			t.Fatal(err)
		}
		comment := "@bob: which colour?"
		if _, err := cn.ChangeTask(alice, task.ID, tasklogic.TaskChange{Comment: &comment}); err != nil {
			t.Fatal(err)
		}
		got, err := cn.UpdateTask(alice, task.ID, undoFieldsOf(t, undos, task.ID, `, "completed": false`), "")
		if err != nil {
			t.Fatal(err)
		}
		var events []string
		for _, e := range got.History {
			events = append(events, e.Event)
		}
		news := cn.NewsAll(got, access.AsUser("bob"))
		if !got.IsOpen() || !slices.Equal(events, []string{"created", "mentioned"}) || len(news) == 0 {
			t.Errorf("several: %v: open %v, history %q, bob's news %v", several, got.IsOpen(), events, news)
		}
	}
}
