package tasks

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
)

// changeTaskData: a task's fields from their JSON.
func changeTaskData(raw string) jsonobj.Obj {
	data, _ := jsonobj.As[jsonobj.Obj](json.RawMessage(raw))
	return data
}

// changeTaskCommits: the messages cn's task writes land with from now on.
func changeTaskCommits(cn *Tasks) *[]string {
	var got []string
	land := cn.TaskFiles.Land
	cn.TaskFiles.Land = func(user string, message commitwords.Subject, in taskfiles.PartWords, tasks taskfiles.Touches, l storage.Landing) (storage.Landed, error) {
		got = append(got, string(message))
		return land(user, message, in, tasks, l)
	}
	return &got
}

// Fields and a comment are one commit, and the hook is told of both, as of
// two writes; the comment is the task's, not its next copy's.
func TestChangeTaskWritesFieldsAndCommentInOneCommit(t *testing.T) {
	cn, told := taskWrittenContent(t)
	alice := access.AsUser("alice")
	task, err := cn.CreateTask(alice, changeTaskData(`{"title": "Report", "list": "team", "due_date": "2099-01-05", "recurrence": {"type": "weekly", "interval": 1}}`), "Add")
	if err != nil {
		t.Fatal(err)
	}
	*told = nil
	commits := changeTaskCommits(cn)
	comment := " Sent, @bob\r\n"
	done, err := cn.ChangeTask(alice, task.ID, tasklogic.TaskChange{Data: changeTaskData(`{"completed": true, "assignee": "carol"}`), Comment: &comment, Suffix: " (x)"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Complete task (x)"}; !reflect.DeepEqual(*commits, want) {
		t.Errorf("commits %q, want %q", *commits, want)
	}
	want := []TaskWrite{{By: "alice", Task: done, Before: AssignedBefore{task.ID: ""}},
		{By: "alice", Task: done, Named: []string{"bob"}, Comment: "Sent, @bob", Commented: true}}
	if !reflect.DeepEqual(*told, want) {
		t.Errorf("the hook got %+v, want %+v", *told, want)
	}
	if len(done.Comments) != 1 || done.IsOpen() || done.Assignee != "carol" {
		t.Errorf("written: %+v", done)
	}
	next := 0
	for _, x := range cn.TaskFiles.Open(alice) {
		if x.SpawnedFrom == task.ID {
			if next++; len(x.Comments) != 0 {
				t.Errorf("the next copy has the comment: %+v", x.Comments)
			}
		}
	}
	if next != 1 {
		t.Errorf("%d next copies", next)
	}
	empty := " \n"
	if _, err := cn.ChangeTask(alice, task.ID, tasklogic.TaskChange{Data: changeTaskData(`{"title": "Plan"}`), Comment: &empty}); err == nil || len(*commits) != 1 {
		t.Errorf("an empty comment beside a field: %v; %q", err, *commits)
	}
}

// A place in My tasks the task as changed can't have refuses the change
// whole; one it gets by the change is no refusal.
func TestChangeTaskRefusesAPlaceInMyTasksUnwritten(t *testing.T) {
	cn, _ := taskWrittenContent(t)
	alice := access.AsUser("alice")
	task, err := cn.CreateTask(alice, changeTaskData(`{"title": "Report", "list": "team"}`), "Add")
	if err != nil {
		t.Fatal(err)
	}
	commits := changeTaskCommits(cn)
	for _, c := range []struct {
		data string
		pos  tasklogic.OrderPos
		says string
	}{
		{`{"assignee": "bob"}`, tasklogic.OrderPos{At: "top"}, "Only an open task that is in My tasks"},
		{`{"assignee": "alice", "completed": true}`, tasklogic.OrderPos{At: "top"}, "Only an open task that is in My tasks"},
		{`{"assignee": "alice"}`, tasklogic.OrderPos{At: "after", Task: task.ID}, "A task can't be put after or before itself"},
	} {
		if _, err := cn.ChangeTask(alice, task.ID, tasklogic.TaskChange{Data: changeTaskData(c.data), Mine: &c.pos}); err == nil || !strings.HasPrefix(err.Error(), c.says) {
			t.Errorf("%s: %v", c.data, err)
		}
	}
	if len(*commits) != 0 {
		t.Errorf("written: %q", *commits)
	}
	if _, err := cn.ChangeTask(alice, task.ID, tasklogic.TaskChange{Data: changeTaskData(`{"assignee": "alice"}`), Mine: &tasklogic.OrderPos{At: "top"}}); err != nil || len(*commits) != 1 {
		t.Errorf("given to alice with its place: %v; %q", err, *commits)
	}
}

// TagsRefused says before a write what TagTasks would: a task of a space
// its user only reads, unless its tags stay as they are.
func TestTagsRefusedSaysWhatTagTasksWould(t *testing.T) {
	cn := spacesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "x", "members = frank:owns, alice:reads, bob:writes\n")
	accesstest.WriteSpace(t, cn.Access, place.MainSpaceFile, "members = everyone:reads, alice:writes, frank:writes\n")
	task, err := cn.CreateTask(access.AsUser("bob"), changeTaskData(`{"title": "Report", "list": "x/general", "tags": ["old"]}`), "Add")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		user, tag string
		refused   bool
	}{{"alice", "new", true}, {"alice", "OLD", false}, {"bob", "new", false}} {
		user := access.AsUser(c.user)
		_, _, tags := cn.TagTasks(user, []string{task.ID}, []string{c.tag}, nil, "Tag", nil)
		before := cn.TagsRefused(user, task, []string{c.tag}, nil)
		if (before != nil) != c.refused || (tags != nil) != c.refused {
			t.Errorf("%s, %s: said before %v, by TagTasks %v", c.user, c.tag, before, tags)
		}
	}
}
