package tasks

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// oldCopyReader: s1 in main, d1 and m1 in dev, m1 moved to main by alice,
// stopped once main's part is noted landed; path: dev's file, m1's old copy in
// it. Alice writes in dev, bob only reads it.
func oldCopyReader(t *testing.T) (tk *Tasks, path string) {
	t.Helper()
	tk = r5MarkSplit(t)
	accesstest.WriteSpace(t, tk.Access, "dev", "members = alice:writes, bob:reads\n")
	accesstest.Groups(t, tk.Access, nil, "alice", "bob")
	write := func(m1 access.Owner) error {
		lockRead(tk.TaskFiles, "alice")
		defer tk.TaskFiles.Unlock()
		return tk.TaskFiles.WriteOpenLocked(access.AsUser("alice"), []*access.Task{
			{ID: "s1", Title: "Stays", Owner: taskmodel.SharedOwner()}, {ID: "d1", Title: "Dev's", Owner: taskmodel.SpaceOwner("dev")}, {ID: "m1", Title: "Moves", Owner: m1},
		}, "Move task")
	}
	if err := write(taskmodel.SpaceOwner("dev")); err != nil {
		t.Fatal(err)
	}
	tk.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			return errors.New("killed")
		}
		return nil
	}
	if err := write(taskmodel.SharedOwner()); err == nil {
		t.Fatal("the stopped move answers no error")
	}
	tk.Steps = nil
	return tk, filepath.Join(tk.Cfg.Data, "dev", "_tasks", "tasks.json")
}

// Who only reads the space a hidden old copy lies in writes their other tasks,
// that space's file left byte for byte; a change of a task there is refused. So
// it is where a start shows the copy again, of the copy too.
func TestOldCopyReaderWritesTheirOwnTasks(t *testing.T) {
	bob := access.AsUser("bob")
	for name, shown := range map[string]bool{"hidden": false, "shown again": true} {
		t.Run(name, func(t *testing.T) {
			tk, path := oldCopyReader(t)
			theirs := []string{"d1"}
			if shown {
				if err := os.Remove(filepath.Join(tk.Cfg.Data, "main", "_tasks", "tasks.json")); err != nil {
					t.Fatal(err)
				}
				tk.TaskFiles.Lock()
				err := tk.FinishSequences(t.Context())
				tk.TaskFiles.Unlock()
				if err != nil {
					t.Fatal(err)
				}
				if m1 := tk.TaskFiles.Find("m1"); m1 == nil || m1.Owner != taskmodel.SpaceOwner("dev") {
					t.Fatalf("m1 is read as %+v, want dev's", m1)
				}
				theirs = append(theirs, "m1")
			}
			was := oldCopyKeptText(t, path)
			made, err := tk.CreateTask(bob, jsonobj.Obj{"title": []byte(`"New"`)}, "Add")
			if err != nil {
				t.Fatalf("bob's new task: %v", err)
			}
			if _, err := tk.UpdateTask(bob, made.ID, jsonobj.Obj{"title": []byte(`"Newer"`)}, ""); err != nil {
				t.Errorf("bob's edit of his task: %v", err)
			}
			for _, id := range theirs {
				_, err := tk.UpdateTask(bob, id, jsonobj.Obj{"title": []byte(`"Bob's"`)}, "")
				if _, refused := refusal.RefusalOf(err); !refused {
					t.Errorf("bob's edit of %s in dev: %v, want it refused", id, err)
				}
			}
			if now := oldCopyKeptText(t, path); now != was {
				t.Errorf("dev's file %s, want it as it was: %s", now, was)
			}
		})
	}
}
