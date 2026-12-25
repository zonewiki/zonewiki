package tasks

import (
	"reflect"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
	"zonewiki/internal/tasklogic"
)

// statusChangeTask: a new repeating task of alice's in the list team, given
// to bob, and closed by the write closing ("" leaves it open).
func statusChangeTask(t *testing.T, cn *Tasks, closing string) *access.Task {
	t.Helper()
	alice := access.AsUser("alice")
	task, err := cn.CreateTask(alice, changeTaskData(`{"title": "Report", "list": "team", "assignee": "bob", "due_date": "2099-01-05", "recurrence": {"type": "weekly", "interval": 1}}`), "Add")
	if err == nil && closing != "" {
		task, err = cn.UpdateTask(alice, task.ID, changeTaskData(closing), "")
	}
	if err != nil {
		t.Fatal(err)
	}
	return task
}

// A closed task asked for another closed status is refused whole: neither
// the status nor a field, a comment or a look sent with it is written.
func TestAClosedTaskIsReopenedBeforeItIsClosedAnotherWay(t *testing.T) {
	const done, wontDo = "The task is already done: reopen it first", "The task is already closed as won't do: reopen it first"
	for _, c := range []struct{ closing, asked, says string }{
		{`{"completed": true}`, `{"wont_do": true}`, done},
		{`{"completed": true}`, `{"skip": true}`, done},
		{`{"wont_do": true}`, `{"completed": true}`, wontDo},
		{`{"wont_do": true}`, `{"skip": true}`, wontDo},
		{`{"skip": true}`, `{"completed": true}`, wontDo},
	} {
		cn, _ := taskWrittenContent(t)
		task := statusChangeTask(t, cn, c.closing)
		bob, comment := access.AsUser("bob"), "Closed"
		news := cn.NewsFor(task, bob)
		if news.Kind == "" && c.closing != `{"skip": true}` { // a skip is no news
			t.Fatalf("%s: no news for bob to look at", c.closing)
		}
		commits := changeTaskCommits(cn)
		data := changeTaskData(c.asked)
		data.Set("title", "Plan")
		data.Set("seen", true)
		_, err := cn.ChangeTask(bob, task.ID, tasklogic.TaskChange{Data: data, Comment: &comment})
		if rf, ok := refusal.RefusalOf(err); !ok || rf.Text() != c.says {
			t.Errorf("%s, then %s: %v, want %q", c.closing, c.asked, err, c.says)
		}
		_, _, now, err := cn.findForWriteLocked(bob, task.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(*commits) != 0 || !reflect.DeepEqual(now, task) || cn.NewsFor(now, bob) != news {
			t.Errorf("%s, then %s: written %q, the task %+v", c.closing, c.asked, *commits, now)
		}
	}
}

// The status a closed task has already is no error and changes nothing of
// it (a second click on Skip, a tick from a page drawn before), and what is
// sent with it is written.
func TestTheStatusAClosedTaskHasIsNoError(t *testing.T) {
	for _, closing := range []string{`{"completed": true}`, `{"wont_do": true}`, `{"skip": true}`} {
		cn, _ := taskWrittenContent(t)
		task := statusChangeTask(t, cn, closing)
		open := len(cn.TaskFiles.Open(access.AsUser("alice")))
		data := changeTaskData(closing)
		data.Set("title", "Plan")
		got, err := cn.UpdateTask(access.AsUser("alice"), task.ID, data, "")
		if err != nil {
			t.Errorf("%s again: %v", closing, err)
			continue
		}
		if got.Title != "Plan" || got.ClosedAt != task.ClosedAt || got.WontDo != task.WontDo || !reflect.DeepEqual(got.History, task.History) ||
			len(cn.TaskFiles.Open(access.AsUser("alice"))) != open {
			t.Errorf("%s again: %+v, was %+v", closing, got, task)
		}
	}
}

// Two statuses in one write are refused, whichever of them would have been
// taken; what a closed task is asked by is its last closing, not one before
// it was reopened.
func TestTwoStatusesAtOnceAreRefusedUnwritten(t *testing.T) {
	cn, _ := taskWrittenContent(t)
	alice := access.AsUser("alice")
	task := statusChangeTask(t, cn, "")
	commits := changeTaskCommits(cn)
	const says = "completed, wont_do and skip ask for one status: send one of them"
	for _, asked := range []string{`{"completed": true, "wont_do": false, "title": "Plan"}`, `{"skip": true, "wont_do": true}`} {
		_, err := cn.UpdateTask(alice, task.ID, changeTaskData(asked), "")
		if rf, ok := refusal.RefusalOf(err); !ok || rf.Text() != says {
			t.Errorf("%s: %v, want %q", asked, err, says)
		}
	}
	if len(*commits) != 0 {
		t.Errorf("written: %q", *commits)
	}
	for _, asked := range []string{`{"skip": true}`, `{"completed": false}`, `{"wont_do": true}`} {
		if _, err := cn.UpdateTask(alice, task.ID, changeTaskData(asked), ""); err != nil {
			t.Fatal(asked, err)
		}
	}
	if _, err := cn.UpdateTask(alice, task.ID, changeTaskData(`{"skip": true}`), ""); err == nil {
		t.Error("skipped, reopened, closed as won't do, then skip: no refusal")
	}
}
