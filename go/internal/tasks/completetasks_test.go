package tasks

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
)

// completeTasksWiki: taskWrittenContent with the tasks of the list team, by
// title, made with these fields beside it; what the hook was told and the
// commits from then on.
func completeTasksWiki(t *testing.T, fields map[string]string) (cn *Tasks, ids map[string]string, told *[]TaskWrite, commits *[]string) {
	t.Helper()
	cn, told = taskWrittenContent(t)
	ids = map[string]string{}
	for title, more := range fields {
		task, err := cn.CreateTask(access.AsUser("alice"), changeTaskData(`{"title": "`+title+`", "list": "team"`+more+`}`), "Add")
		if err != nil {
			t.Fatal(err)
		}
		ids[title] = task.ID
	}
	*told = nil
	return cn, ids, told, changeTaskCommits(cn)
}

// completeTasksSaid: each of the tasks, "title open|done|wontdo".
func completeTasksSaid(tasks []*access.Task) string {
	var out []string
	for _, x := range tasks {
		how := " open"
		if !x.IsOpen() {
			how = map[bool]string{true: " wontdo", false: " done"}[x.WontDo]
		}
		out = append(out, x.Title+how)
	}
	return strings.Join(out, ", ")
}

// Several closed are one commit at one time, and no one is told: a keep
// task stays open, a repeating one goes on but where it is given up, and
// one that is closed already, or gone, is left out.
func TestCompleteTasksInOneCommit(t *testing.T) {
	alice := access.AsUser("alice")
	for _, c := range []struct {
		st        tasklogic.Status
		want, msg string
		nexts     int
	}{
		{tasklogic.StatusDone, "Tools open, Water done", "Complete tasks", 1},
		{tasklogic.StatusWontDo, "Water wontdo, Tools wontdo", "Close tasks as won't do", 0},
	} {
		cn, ids, told, commits := completeTasksWiki(t, map[string]string{"Old": "", "Tools": `, "keep": true`, "Water": `, "due_date": "2099-01-05", "rec_type": "daily"`})
		if _, err := cn.UpdateTask(alice, ids["Old"], changeTaskData(`{"completed": true}`), ""); err != nil {
			t.Fatal(err)
		}
		// In the order of the file, but that a keep task done comes first.
		if _, err := cn.ReorderTasks(alice, []string{ids["Water"], ids["Tools"]}, tasklogic.OrderPos{At: "top"}, "Reorder"); err != nil {
			t.Fatal(err)
		}
		*told, *commits = nil, nil
		got, err := cn.CompleteTasks(alice, []string{ids["Tools"], ids["Old"], "gone", ids["Water"]}, c.st, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		said := completeTasksSaid(got)
		if c.st == tasklogic.StatusWontDo && said == "Tools wontdo, Water wontdo" {
			said = c.want // either, as the file has them
		}
		if said != c.want {
			t.Errorf("answered %q, want %q", said, c.want)
		}
		if !reflect.DeepEqual(*commits, []string{c.msg}) || len(*told) != 0 {
			t.Errorf("commits %q, want %q; told %d", *commits, c.msg, len(*told))
		}
		if next := repeatOnceNexts(cn, ids["Water"]); next != c.nexts {
			t.Errorf("%s: %d next occurrences, want %d", c.msg, next, c.nexts)
		}
		for _, x := range got {
			if !x.IsOpen() && x.ClosedAt != got[len(got)-1].ClosedAt {
				t.Errorf("%s closed at %s, not with the others", x.Title, x.ClosedAt)
			}
		}
		if again, err := cn.CompleteTasks(alice, []string{ids["Water"]}, c.st, nil, nil); err != nil || again == nil || len(again) != 0 {
			t.Errorf("closed already: %v, %v", again, err)
		}
	}
}

// A repeating task closed again in one batch with its next occurrence, in
// either order, makes no other.
func TestCompleteTasksCountsAnOccurrenceOfTheSameBatch(t *testing.T) {
	alice := access.AsUser("alice")
	for _, first := range []string{"task", "next"} {
		cn, ids, _, _ := completeTasksWiki(t, map[string]string{"Water": `, "due_date": "2099-01-05", "rec_type": "daily"`})
		next := seriesNext(t, cn, ids["Water"], `{"completed": true}`)
		if _, err := cn.UpdateTask(alice, next.ID, changeTaskData(`{"title": "Changed"}`), ""); err != nil { // so reopening leaves it
			t.Fatal(err)
		}
		both := []string{ids["Water"], next.ID}
		if _, err := cn.CompleteTasks(alice, both, tasklogic.StatusOpen, nil, nil); err != nil {
			t.Fatal(err)
		}
		top := map[string]string{"task": ids["Water"], "next": next.ID}[first]
		if _, err := cn.ReorderTasks(alice, []string{top}, tasklogic.OrderPos{At: "top"}, "Reorder"); err != nil {
			t.Fatal(err)
		}
		if _, err := cn.CompleteTasks(alice, both, tasklogic.StatusDone, nil, nil); err != nil {
			t.Fatal(err)
		}
		if got := repeatOnceNexts(cn, ids["Water"]); got != 1 {
			t.Errorf("%s first: %d next occurrences, want 1", first, got)
		}
	}
}

// Several reopened are one commit; tasks without a place go on top together,
// in the order they had. The undo of a closing leaves one closed anew
// since, and answers it as it is.
func TestCompleteTasksReopens(t *testing.T) {
	const a, b = "0a1b2c3d-0000-4000-8000-0000000000c1", "0a1b2c3d-0000-4000-8000-0000000000c2"
	garden, alice := taskmodel.SpaceOwner("garden"), access.AsUser("alice")
	for _, c := range []struct {
		data, want string
	}{
		{`{}`, "A open, B open"},
		{`{"takes_back": {"` + a + `": {"closed_at": "2099-01-01T00:00:00", "at": "2099-01-01T00:00", "event": "done", "by": "alice", "times": 1}}}`, "A open, B done"},
	} {
		cn := sameIDWiki(t, nil)
		shut := func(id, title string) *access.Task {
			return &access.Task{ID: id, Title: title, Owner: garden, ClosedAt: "2099-01-01T00:00:00", CreatedAt: "2026-01-01T00:00:00",
				History: []HistoryEntry{{At: "2099-01-01T00:00", Event: "done", By: "alice"}}}
		}
		one := 1.0
		storeTasksByHand(t, cn, cn.TaskFiles.OpenPath(garden), &access.Task{ID: sameIDWritten, Title: "Was", Owner: garden, SortOrder: &one})
		storeTasksByHand(t, cn, strings.Replace(cn.TaskFiles.OpenPath(garden), "tasks.json", "closed.json", 1), shut(a, "A"), shut(b, "B"))
		commits := changeTaskCommits(cn)
		got, err := cn.CompleteTasks(alice, []string{b, a}, tasklogic.StatusOpen, changeTaskData(c.data), nil)
		if err != nil {
			t.Fatal(err)
		}
		if said := completeTasksSaid(got); said != c.want || !reflect.DeepEqual(*commits, []string{"Reopen tasks"}) {
			t.Errorf("%s: answered %q, want %q; commits %q", c.data, said, c.want, *commits)
		}
		before := -1e9
		for _, x := range got {
			if !x.IsOpen() {
				continue
			}
			if x.SortOrder == nil || *x.SortOrder <= before || *x.SortOrder >= one {
				t.Errorf("%s: %s has the place %v", c.data, x.Title, x.SortOrder)
				continue
			}
			before = *x.SortOrder
		}
	}
}

// Refused in a space its user only reads, with nothing written; of two
// owners' tasks of one id the one they may write is closed.
func TestCompleteTasksAsksWhoMayWrite(t *testing.T) {
	attic, garden, alice := taskmodel.SpaceOwner("attic"), taskmodel.SpaceOwner("garden"), access.AsUser("alice")
	cn := sameIDWiki(t, []sameIDPut{{attic, "tasks", sameIDWritten, ""}})
	commits := changeTaskCommits(cn)
	if _, err := cn.CompleteTasks(alice, []string{sameIDWritten}, tasklogic.StatusDone, jsonobj.Obj{}, nil); err == nil || len(*commits) != 0 {
		t.Errorf("only read: %v, %q", err, *commits)
	}
	if x := cn.TaskFiles.Find(sameIDWritten); x == nil || !x.IsOpen() {
		t.Errorf("refused, and changed: %+v", x)
	}
	cn = sameIDWiki(t, []sameIDPut{{attic, "tasks", sameIDWritten, ""}, {garden, "tasks", sameIDWritten, ""}})
	got, err := cn.CompleteTasks(alice, []string{sameIDWritten}, tasklogic.StatusDone, jsonobj.Obj{}, nil)
	if err != nil || len(got) != 1 || got[0].Owner != garden {
		t.Errorf("of two: %v, %v", completeTasksSaid(got), err)
	}
}

// A keep task done among several gets its whole history back from the undo,
// as one done alone does: the entry its "done" pushed out at the cap too.
func TestCompleteTasksHistoryComesBackAtTheCap(t *testing.T) {
	garden, alice := taskmodel.SpaceOwner("garden"), access.AsUser("alice")
	for _, batch := range []bool{false, true} {
		cn := sameIDWiki(t, nil)
		tools := &access.Task{ID: sameIDWritten, Title: "Tools", Owner: garden, Keep: true, CreatedAt: "2026-01-01T00:00:00"}
		for i := range 30 { // as many as are kept (tasklogic.CapHistory)
			tools.History = append(tools.History, HistoryEntry{At: fmt.Sprintf("2026-01-01T00:%02d", i), Event: "done", By: "alice"})
		}
		storeTasksByHand(t, cn, cn.TaskFiles.OpenPath(garden), tools)
		var err error
		if batch {
			_, err = cn.CompleteTasks(alice, []string{sameIDWritten}, tasklogic.StatusDone, nil, nil)
		} else {
			_, err = cn.UpdateTask(alice, sameIDWritten, changeTaskData(`{"completed": true}`), "")
		}
		if err != nil {
			t.Fatal(err)
		}
		was, err := json.Marshal(tools.History)
		if err != nil {
			t.Fatal(err)
		}
		got, err := cn.UpdateTask(alice, sameIDWritten, changeTaskData(`{"history": `+string(was)+`}`), "")
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.History, tools.History) {
			t.Errorf("batch %v: %d entries from %s, want the 30 it had", batch, len(got.History), got.History[0].At)
		}
	}
}
