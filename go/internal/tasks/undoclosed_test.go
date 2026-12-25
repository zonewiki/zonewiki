package tasks

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
	"zonewiki/internal/tasklogic"
)

// undoClosedData: the undo of the closing task has: open again, with the
// history was.
func undoClosedData(task *access.Task, was string) string {
	e := tasklogic.LastClosing(task)
	return `{"completed": false, "history": ` + was + `, "takes_back": {"closed_at": "` + task.ClosedAt + `", "at": "` + e.At +
		`", "event": "` + e.Event + `", "by": "` + e.By + `", "times": 1}}`
}

// The undo of a closing opens the task, its next occurrence gone; where
// someone closed it anew since it is refused whole: their closing, its
// entry in the history and the next occurrence stay. Reopening by hand
// opens it either way.
func TestTheUndoOfAClosingLeavesAnotherClosing(t *testing.T) {
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	for _, closing := range []string{`{"completed": true}`, `{"wont_do": true}`, `{"skip": true}`} {
		cn, _ := taskWrittenContent(t)
		task := statusChangeTask(t, cn, closing)
		undo := undoClosedData(task, `[]`)
		got, err := cn.UpdateTask(alice, task.ID, changeTaskData(undo), "")
		if err != nil || !got.IsOpen() || len(cn.TaskFiles.Open(alice)) != 1 {
			t.Fatalf("%s undone: %+v, %v", closing, got, err)
		}

		if task, err = cn.UpdateTask(alice, task.ID, changeTaskData(closing), ""); err != nil {
			t.Fatal(err)
		}
		undo = undoClosedData(task, `[]`)
		for _, write := range []string{`{"completed": false}`, `{"completed": true}`} {
			if task, err = cn.UpdateTask(bob, task.ID, changeTaskData(write), ""); err != nil {
				t.Fatal(err)
			}
		}
		open, commits := cn.TaskFiles.Open(alice), changeTaskCommits(cn)
		_, err = cn.UpdateTask(alice, task.ID, changeTaskData(undo), "")
		if rf, ok := refusal.RefusalOf(err); !ok || rf.Text() != "The task “Report” was closed again since: undoing would take that along." {
			t.Errorf("%s, closed anew, undone: %v", closing, err)
		}
		_, _, now, err := cn.findForWriteLocked(alice, task.ID)
		if err != nil || len(*commits) != 0 || !reflect.DeepEqual(now, task) || !reflect.DeepEqual(cn.TaskFiles.Open(alice), open) {
			t.Errorf("%s, closed anew, undone: written %q, %+v, %v", closing, *commits, now, err)
		}
		if got, err = cn.UpdateTask(alice, task.ID, changeTaskData(`{"completed": false}`), ""); err != nil || !got.IsOpen() {
			t.Errorf("%s, closed anew, reopened by hand: %+v, %v", closing, got, err)
		}
	}
}

// A keep task's done undone: its dates come back, but not over a done of
// someone since.
func TestTheUndoOfAKeepTasksDoneLeavesAnotherDone(t *testing.T) {
	cn, _ := taskWrittenContent(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	task, err := cn.CreateTask(alice, changeTaskData(`{"title": "Milk", "list": "team", "keep": true, "start_date": "2099-01-05"}`), "Add")
	if err != nil {
		t.Fatal(err)
	}
	for _, again := range []bool{false, true} {
		if task, err = cn.UpdateTask(alice, task.ID, changeTaskData(`{"completed": true}`), ""); err != nil {
			t.Fatal(err)
		}
		undo := strings.Replace(undoClosedData(task, `[]`), `"completed": false`, `"start_date": "2099-01-05"`, 1)
		if again {
			if _, err := cn.UpdateTask(bob, task.ID, changeTaskData(`{"completed": true}`), ""); err != nil {
				t.Fatal(err)
			}
		}
		_, err = cn.UpdateTask(alice, task.ID, changeTaskData(undo), "")
		_, _, now, e := cn.findForWriteLocked(alice, task.ID)
		if e != nil {
			t.Fatal(e)
		}
		if again != (err != nil) || again != (now.StartDate == "") || again && tasklogic.LastClosing(now).By != "bob" {
			t.Errorf("done again %v: %v, %+v", again, err, now)
		}
	}
}

// A closed tasks' file that can't be read is no answer that nobody closed
// the task anew: the undo writes nothing.
func TestTheUndoOfAClosingInAnUnreadableFileWritesNothing(t *testing.T) {
	cn, _ := taskWrittenContent(t)
	alice := access.AsUser("alice")
	task := statusChangeTask(t, cn, `{"wont_do": true}`)
	var closed string
	err := filepath.WalkDir(cn.Cfg.Data, func(p string, _ os.DirEntry, err error) error {
		if err == nil && filepath.Base(p) == "closed.json" {
			if b, e := os.ReadFile(p); e == nil && strings.Contains(string(b), task.ID) {
				closed = p
			}
		}
		return err
	})
	if err != nil || closed == "" {
		t.Fatal("no file has the closed task", err)
	}
	if err := os.WriteFile(closed, []byte("[{"), 0o644); err != nil {
		t.Fatal(err)
	}
	commits := changeTaskCommits(cn)
	if _, err := cn.UpdateTask(alice, task.ID, changeTaskData(undoClosedData(task, `[]`)), ""); err == nil || len(*commits) != 0 {
		t.Errorf("undone over an unreadable file: %v, written %q", err, *commits)
	}
}
