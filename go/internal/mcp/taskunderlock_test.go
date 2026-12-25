package mcp

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// underLockObj: a tool's arguments, or a task's fields, from their JSON.
func underLockObj(t *testing.T, raw string) jsonobj.Obj {
	t.Helper()
	o, ok := jsonobj.As[jsonobj.Obj](json.RawMessage(raw))
	if !ok {
		t.Fatalf("not an object: %s", raw)
	}
	return o
}

// underLockTask: a wiki with alice, the tools on it, and her task with the
// fields given.
func underLockTask(t *testing.T, fields string) (*wiki.Wiki, *Tools, *access.Task) {
	t.Helper()
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n"})
	wikitest.WithUsers(t, wk, "alice")
	task, err := wk.Tasks.CreateTask(access.AsUser("alice"), underLockObj(t, fields), "Add")
	if err != nil {
		t.Fatal(err)
	}
	return wk, toolsFor(wk), task
}

// underLockNow: alice's task as it is now.
func underLockNow(t *testing.T, wk *wiki.Wiki, id string) *access.Task {
	t.Helper()
	found := wk.Tasks.FindTasks(access.AsUser("alice"), id)
	if len(found) != 1 {
		t.Fatalf("%d tasks with id %s", len(found), id)
	}
	return found[0]
}

// underLockRepeat: how the task repeats, in a word each.
func underLockRepeat(task *access.Task) string {
	r := task.Recurrence
	if r == nil {
		return "none"
	}
	return fmt.Sprint(r.Type, " ", r.Interval, " ", r.From)
}

// update_task reads the task, someone else changes it, then it writes:
// what they changed stays, and the answer names the task as written.
func TestUpdateTaskKeepsWhatChangedSinceItsRead(t *testing.T) {
	alice := access.AsUser("alice")
	const fields = `{"title": "Report", "tags": ["old"], "due_date": "2099-01-05", "rec_type": "weekly", "rec_interval": 2}`
	for _, c := range []struct{ name, args, between, tags, repeat, says string }{
		{"add_tags", `"add_tags": ["#mine"]`, `{"tags": ["old", "theirs"]}`, "old theirs mine", "weekly 2 due", "#old #theirs #mine"},
		{"remove_tags", `"remove_tags": ["OLD"]`, `{"tags": ["old", "theirs"]}`, "theirs", "weekly 2 due", "tags: #theirs"},
		{"a tag spelled anew", `"add_tags": ["Old"], "remove_tags": ["old"]`, `{"add_tags": ["theirs"]}`, "Old theirs", "weekly 2 due", "Updated.\n"},
		{"one gone by then", `"add_tags": ["Old"], "remove_tags": ["old"]`, `{"tags": ["theirs"]}`, "theirs", "weekly 2 due", "Updated. #Old wasn't put on"},
		{"one named alike in both", `"add_tags": ["Old"], "remove_tags": ["Old"]`, `{"add_tags": ["theirs"]}`, "theirs", "weekly 2 due", "Updated.\n"},
		{"repeat_every", `"repeat_every": 3`, `{"rec_type": "monthly", "rec_interval": 5, "rec_from": "completion"}`, "old", "monthly 3 completion", "every 3 months"},
		{"repeat", `"repeat": "daily"`, `{"rec_type": "monthly", "rec_interval": 5, "rec_from": "completion"}`, "old", "daily 5 completion", "every 5 days"},
		{"repeat_from", `"repeat_from": "completion"`, `{"rec_type": null}`, "old", "none", "Updated."},
	} {
		t.Run(c.name, func(t *testing.T) {
			wk, tl, task := underLockTask(t, fields)
			u, err := tl.taskUpdateAsked(underLockObj(t, `{"id": "`+task.ID+`", `+c.args+`}`), alice)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := wk.Tasks.UpdateTask(alice, task.ID, underLockObj(t, c.between), ""); err != nil {
				t.Fatal(err)
			}
			written, err := tl.applyTaskUpdate(u, alice)
			if err != nil {
				t.Fatal(err)
			}
			now := underLockNow(t, wk, task.ID)
			if got := strings.Join(now.Tags, " "); got != c.tags {
				t.Errorf("tags %q, want %q", got, c.tags)
			}
			if got := underLockRepeat(now); got != c.repeat {
				t.Errorf("repeats %q, want %q", got, c.repeat)
			}
			if said := tl.taskUpdateText(u, written, "", alice); !strings.Contains(said, c.says) {
				t.Errorf("the answer lacks %q: %s", c.says, said)
			}
		})
	}
}

// Several add_tags at once on one task, as an assistant sends its calls:
// each call's tag is on it after.
func TestUpdateTasksAtOnceKeepEveryTag(t *testing.T) {
	wk, tl, task := underLockTask(t, `{"title": "Report"}`)
	var want []string
	var calls sync.WaitGroup
	for i := range 6 {
		tag := fmt.Sprint("t", i)
		want = append(want, tag)
		args := underLockObj(t, `{"id": "`+task.ID+`", "add_tags": ["`+tag+`"]}`)
		calls.Go(func() {
			if _, err := tl.updateTaskTool(args, "", access.AsUser("alice")); err != nil {
				t.Error(err)
			}
		})
	}
	calls.Wait()
	if got := slices.Sorted(slices.Values(underLockNow(t, wk, task.ID).Tags)); !slices.Equal(got, want) {
		t.Errorf("tags %v, want %v", got, want)
	}
}

// What update_task refuses of tags and repeats, it refuses before anything
// is written: the title given beside stays unwritten too.
func TestUpdateTaskRefusesTagsAndRepeatsUnwritten(t *testing.T) {
	wk, tl, task := underLockTask(t, `{"title": "Report", "tags": ["old"], "due_date": "2099-01-05", "rec_type": "weekly", "rec_interval": 2}`)
	for args, says := range map[string]string{
		`"tags": "a,b", "add_tags": ["x"]`:       "Give tags (",
		`"tags": ["a"], "remove_tags": ["x"]`:    "or add_tags and remove_tags (",
		`"tags": 5, "add_tags": ["x"]`:           "Give tags (",
		`"tags": 5`:                              "tags must be",
		`"tags": ["a", 5]`:                       "tags must be",
		`"add_tags": 5`:                          "add_tags must be a list of tags",
		`"remove_tags": [5]`:                     "remove_tags must be a list of tags",
		`"repeat": "hourly"`:                     "repeat must be daily, weekly, monthly, yearly or none",
		`"repeat_from": "start"`:                 "repeat_from must be due or completion",
		`"repeat": "none", "repeat_from": "now"`: "repeat_from must be due or completion",
		`"repeat_every": "often"`:                "rec_interval",
		`"repeat_every": 1000`:                   "999",
	} {
		_, err := tl.updateTaskTool(underLockObj(t, `{"id": "`+task.ID+`", "title": "Other", `+args+`}`), "", access.AsUser("alice"))
		if err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v, want %q", args, err, says)
		}
		now := underLockNow(t, wk, task.ID)
		if got := now.Title + " " + strings.Join(now.Tags, " ") + " " + underLockRepeat(now); got != "Report old weekly 2 due" {
			t.Fatalf("%s wrote: %s", args, got)
		}
	}
}

// An argument that is null is one not given, whichever it is; a field is
// cleared by the empty value its description names.
func TestUpdateTaskTakesNullAsNotGiven(t *testing.T) {
	alice := access.AsUser("alice")
	wk, tl, task := underLockTask(t, `{"title": "Report", "description": "Words.", "tags": ["old"], "due_date": "2099-01-05",
		"start_date": "2099-01-01", "rec_type": "weekly", "importance": "high"}`)
	shown := func() string {
		now := underLockNow(t, wk, task.ID)
		return strings.Join([]string{now.Title, now.Description, strings.Join(now.Tags, " "), now.DueDate, now.StartDate, underLockRepeat(now), now.Importance}, "|")
	}
	nulls := `"ids": null`
	for _, k := range toolArgs("update_task") {
		if k != "id" && k != "ids" && k != "title" {
			nulls += `, "` + k + `": null`
		}
	}
	if _, err := tl.updateTaskTool(underLockObj(t, `{"id": "`+task.ID+`", "title": "Plan", `+nulls+`}`), "", alice); err != nil {
		t.Fatal(err)
	}
	if got, want := shown(), "Plan|Words.|old|2099-01-05|2099-01-01|weekly 1 due|high"; got != want {
		t.Errorf("after nulls %s, want %s", got, want)
	}
	if _, err := tl.updateTaskTool(underLockObj(t, `{"id": "`+task.ID+`", `+nulls+`}`), "", alice); err == nil || !strings.Contains(err.Error(), "Nothing to change") {
		t.Errorf("nulls alone: %v", err)
	}
	if _, err := tl.updateTaskTool(underLockObj(t, `{"id": "`+task.ID+`", "tags": null, "add_tags": ["new"]}`), "", alice); err != nil {
		t.Error(err)
	}
	if got := strings.Join(underLockNow(t, wk, task.ID).Tags, " "); got != "old new" {
		t.Errorf("tags null beside add_tags: %q", got)
	}
	if _, err := tl.updateTaskTool(underLockObj(t, `{"id": "`+task.ID+`", "description": "", "tags": [], "due": "", "start": "", "repeat": "none"}`), "", alice); err != nil {
		t.Fatal(err)
	}
	if got, want := shown(), "Plan|||||none|high"; got != want {
		t.Errorf("after the empty values %s, want %s", got, want)
	}
	said, err := tl.createTaskTool(underLockObj(t, `{"title": "New", "importance": null, "repeat": null, "keep": null, "due": null}`), "", alice)
	if err != nil || !strings.HasPrefix(said, "Created") {
		t.Errorf("create_task with nulls: %q, %v", said, err)
	}
}

// A null assignee leaves the task with who has it; an empty one, or none,
// takes it off them.
func TestUpdateTaskNullAssigneeKeepsIt(t *testing.T) {
	alice := access.AsUser("alice")
	wk, tl, task := underLockTask(t, `{"title": "Report", "list": "general", "assignee": "alice"}`)
	for _, c := range []struct{ args, want string }{
		{`"assignee": null, "title": "Plan"`, "alice"},
		{`"assignee": ""`, ""},
		{`"assignee": "me"`, "alice"},
		{`"assignee": "none"`, ""},
	} {
		if _, err := tl.updateTaskTool(underLockObj(t, `{"id": "`+task.ID+`", `+c.args+`}`), "", alice); err != nil {
			t.Fatal(c.args, err)
		}
		if got := underLockNow(t, wk, task.ID).Assignee; got != c.want {
			t.Errorf("%s: assignee %q, want %q", c.args, got, c.want)
		}
	}
}

// The answer to a batch counts what its own write changed, not what
// someone else did since the tasks were looked up, and says how many tasks
// are gone by then.
func TestTagBatchCountsItsOwnChanges(t *testing.T) {
	alice := access.AsUser("alice")
	wk, tl, task := underLockTask(t, `{"title": "Report", "tags": ["old"]}`)
	other, err := wk.Tasks.CreateTask(alice, underLockObj(t, `{"title": "Letter"}`), "Add")
	if err != nil {
		t.Fatal(err)
	}
	args := underLockObj(t, `{"ids": ["`+task.ID+`", "`+other.ID+`"], "add_tags": ["old"]}`)
	b, err := tl.tasksBatchAsked(args, alice)
	if err != nil {
		t.Fatal(err)
	}
	found, err := tl.batchTasks(b, alice)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wk.Tasks.UpdateTask(alice, task.ID, underLockObj(t, `{"add_tags": ["theirs"]}`), ""); err != nil {
		t.Fatal(err)
	}
	said, err := tl.tagBatch(args, b, found, alice)
	if err != nil || !strings.HasPrefix(said, "Tags changed on 1 of 2 tasks (the others had them so already).") {
		t.Errorf("%v: %s", err, said)
	}
	if err := wk.Tasks.DeleteTask(alice, other.ID, "Delete"); err != nil {
		t.Fatal(err)
	}
	said, err = tl.tagBatch(args, b, found, alice)
	if err != nil || !strings.HasPrefix(said, "Tags changed on 0 of 2 tasks (1 had them so already, 1 no longer there).") {
		t.Errorf("with one gone: %v: %s", err, said)
	}
}

// A tag spelled anew on several tasks counts as a change where it is, and
// the answer says that it wasn't put on where it isn't.
func TestTagBatchSpellsATagAnew(t *testing.T) {
	alice := access.AsUser("alice")
	wk, tl, task := underLockTask(t, `{"title": "Report", "tags": ["work", "b"]}`)
	other, err := wk.Tasks.CreateTask(alice, underLockObj(t, `{"title": "Letter", "tags": ["b"]}`), "Add")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ ids, says string }{
		{`"` + task.ID + `"`, "Tags changed on 1 of 1 task.\n"},
		{`"` + task.ID + `", "` + other.ID + `"`, "Tags changed on 0 of 2 tasks (the others had them so already). #Work wasn't put on"},
	} {
		said, err := tl.updateTaskTool(underLockObj(t, `{"ids": [`+c.ids+`], "add_tags": ["Work"], "remove_tags": ["work"]}`), "", alice)
		if err != nil || !strings.HasPrefix(said, c.says) {
			t.Errorf("%v: %s", err, said)
		}
	}
	if a, b := underLockNow(t, wk, task.ID).Tags, underLockNow(t, wk, other.ID).Tags; strings.Join(a, " ") != "Work b" || strings.Join(b, " ") != "b" {
		t.Errorf("tags %v and %v", a, b)
	}
}

// What can be told before the first write is refused with nothing written
// (a refusal after it: TestUpdateTaskSaysWhatLandedWhereStorageFails).
func TestUpdateTaskRefusesBeforeItWrites(t *testing.T) {
	alice := access.AsUser("alice")
	wk, tl, task := underLockTask(t, `{"title": "Report", "list": "general", "tags": ["old"]}`)
	_, err := tl.updateTaskTool(underLockObj(t, `{"id": "`+task.ID+`", "title": "Plan", "position": "top", "mine": true, "comment": "Called."}`), "", alice)
	now := underLockNow(t, wk, task.ID)
	if now.Title != "Report" || len(now.Comments) != 0 {
		t.Fatalf("written: %q, %d comments", now.Title, len(now.Comments))
	}
	if err == nil || !strings.HasPrefix(err.Error(), "Only an open task that is in My tasks") {
		t.Errorf("a position refused beside fields: %v", err)
	}
	_, err = tl.updateTaskTool(underLockObj(t, `{"id": "`+task.ID+`", "position": "top", "mine": true}`), "", alice)
	if err == nil || strings.Contains(err.Error(), "not the rest") {
		t.Errorf("a position refused alone: %v", err)
	}
	_, err = tl.updateTaskTool(underLockObj(t, `{"ids": ["`+task.ID+`"], "add_tags": ["-"]}`), "", alice)
	if err == nil || !strings.HasPrefix(err.Error(), "Give add_tags, remove_tags or a position") {
		t.Errorf("a tag of no letters: %v", err)
	}
	said, err := tl.updateTaskTool(underLockObj(t, `{"ids": ["`+task.ID+`"], "position": "top", "add_tags": ["-"]}`), "", alice)
	if err != nil || !strings.HasPrefix(said, "Moved 1 task") || strings.Contains(said, "Tags changed") {
		t.Errorf("moved with a tag of no letters: %v: %s", err, said)
	}
}

// repeat_every or repeat_from on a task that doesn't repeat changes nothing
// of it: the answer says so.
func TestUpdateTaskSaysThereIsNoRepeat(t *testing.T) {
	_, tl, task := underLockTask(t, `{"title": "Report", "due_date": "2099-01-05"}`)
	for args, says := range map[string]bool{
		`"repeat_every": 3`:                    true,
		`"repeat_from": "completion"`:          true,
		`"repeat": "none", "repeat_every": 3`:  false,
		`"repeat": "daily", "repeat_every": 3`: false,
	} {
		said, err := tl.updateTaskTool(underLockObj(t, `{"id": "`+task.ID+`", `+args+`}`), "", access.AsUser("alice"))
		if err != nil || strings.Contains(said, "It doesn't repeat") != says {
			t.Errorf("%s: %v: %s", args, err, said)
		}
		if _, err := tl.updateTaskTool(underLockObj(t, `{"id": "`+task.ID+`", "repeat": "none"}`), "", access.AsUser("alice")); err != nil {
			t.Fatal(err)
		}
	}
}
