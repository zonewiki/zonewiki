package tasks

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// What a task write hands the hook (Hooks.TaskWritten): who wrote, the task
// as written, who had it before (nil for a new task), who its text names,
// and a comment's text as the file holds it, not as it was sent.
func TestATaskWriteTellsTheHookWhatItWrote(t *testing.T) {
	t.Parallel()
	cn, got := taskWrittenContent(t)
	alice := access.AsUser("alice")
	data := jsonobj.Obj{}
	for k, v := range map[string]string{"title": "Offer", "list": "team", "assignee": "bob", "description": "Ask @carol"} {
		data[k], _ = json.Marshal(v)
	}
	task, err := cn.CreateTask(alice, data, "Create task")
	if err != nil {
		t.Fatal(err)
	}
	want := []TaskWrite{{By: "alice", Task: task, Named: []string{"carol"}}}
	if !reflect.DeepEqual(*got, want) {
		t.Fatalf("after the create, the hook got %+v, want %+v", *got, want)
	}
	updated, err := cn.UpdateTask(alice, task.ID, jsonobj.Obj{"assignee": json.RawMessage(`"carol"`)}, "")
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, TaskWrite{By: "alice", Task: updated, Before: AssignedBefore{task.ID: "bob"}})
	if !reflect.DeepEqual(*got, want) {
		t.Fatalf("after the update, the hook got %+v, want %+v", *got, want)
	}
	commented, err := cn.AddComment(access.AsUser("carol"), task.ID, "  Done, @bob\r\nsee the file  \r\n", "Comment")
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, TaskWrite{By: "carol", Task: commented, Named: []string{"bob"}, Comment: "Done, @bob\nsee the file", Commented: true})
	if !reflect.DeepEqual(*got, want) {
		t.Fatalf("after the comment, the hook got %+v, want %+v", *got, want)
	}
}

// A write whose task is in its file but whose commit git refused tells the
// hook as one committed does: a retry has nobody to tell, as the task is
// given already. A write refused tells nobody (one stopped between two spaces:
// TestChangeTasksStoppedBetweenSpacesIsMadeAgain).
func TestATaskWriteTellsWhereOnlyItsCommitFailed(t *testing.T) {
	alice := access.AsUser("alice")
	change := func(cn *Tasks, id, body string) error {
		_, err := cn.UpdateTask(alice, id, changeTaskData(body), "")
		return err
	}
	for name, c := range map[string]struct {
		write func(cn *Tasks, id, cid string) error
		want  []TaskWrite // their Task aside
	}{
		"create": {func(cn *Tasks, _, _ string) error {
			_, err := cn.CreateTask(alice, changeTaskData(`{"title": "New", "list": "team", "description": "Ask @carol"}`), "Create task")
			return err
		}, []TaskWrite{{By: "alice", Named: []string{"carol"}}}},
		"update": {func(cn *Tasks, id, _ string) error { return change(cn, id, `{"assignee": "bob"}`) },
			[]TaskWrite{{By: "alice", Before: AssignedBefore{"": ""}}}},
		"comment": {func(cn *Tasks, id, _ string) error {
			_, err := cn.AddComment(alice, id, "Look, @bob", "Comment")
			return err
		}, []TaskWrite{{By: "alice", Named: []string{"bob"}, Comment: "Look, @bob", Commented: true}}},
		"comment edited": {func(cn *Tasks, id, cid string) error {
			_, err := cn.EditComment(alice, id, cid, nil, "Ask @carol")
			return err
		}, []TaskWrite{{By: "alice", Named: []string{"carol"}, Comment: "Ask @carol", Commented: true, Edited: true}}},
		"batch": {func(cn *Tasks, id, _ string) error {
			_, _, err := cn.ChangeTasks(alice, changeTasksOf(`{"id": "`+id+`", "assignee": "bob"}`), nil)
			return err
		}, []TaskWrite{{By: "alice", Before: AssignedBefore{"": ""}}}},
		"refused": {func(cn *Tasks, id, _ string) error { return change(cn, id, `{"assignee": "nobody"}`) }, nil},
	} {
		t.Run(name, func(t *testing.T) {
			cn, got := taskWrittenContent(t)
			storetest.GitOn(t, cn.Store)
			task := seriesTask(t, cn, `{"title": "Offer", "list": "team"}`)
			task, err := cn.AddComment(alice, task.ID, "First", "Comment")
			if err != nil {
				t.Fatal(err)
			}
			*got = nil
			refuseCommits(t, cn)
			if err := c.write(cn, task.ID, task.Comments[0].ID); err == nil || errors.Is(err, storage.ErrNotCommitted) != (c.want != nil) {
				t.Fatalf("answered %v", err)
			}
			for i, w := range *got {
				if before, ok := w.Before[w.Task.ID]; ok {
					(*got)[i].Before = AssignedBefore{"": before}
				}
				if kept := cn.TaskFiles.Find(w.Task.ID); kept == nil || !kept.Same(w.Task) {
					t.Errorf("told of %+v, the file holds %+v", w.Task, kept)
				}
				(*got)[i].Task = nil
			}
			if !reflect.DeepEqual(*got, c.want) && len(*got)+len(c.want) > 0 {
				t.Errorf("the hook got %+v, want %+v", *got, c.want)
			}
		})
	}
}
