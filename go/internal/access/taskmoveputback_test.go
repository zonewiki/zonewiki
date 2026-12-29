package access

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// taskMovePutBackWrite: s1 (shared), d1 (dev's) and m1 (owner's) written by
// alice.
func taskMovePutBackWrite(ac *Access, owner Owner) error {
	lockRead(ac.TaskFiles, "alice")
	defer ac.TaskFiles.Unlock()
	return ac.TaskFiles.WriteOpenLocked(AsUser("alice"), []*Task{
		{ID: "s1", Title: "Stays", Owner: taskmodel.SharedOwner()}, {ID: "d1", Title: "Dev's", Owner: taskmodel.SpaceOwner("dev")},
		{ID: "m1", Title: "Moves", Owner: owner},
	}, "Move task to another space")
}

// A task moved to another space whose file there a person's git puts back
// while its commit waits for that git: the move is refused as changed
// meanwhile, the task is in its old file and read there, then and after a
// start, and the same move again is made.
func TestTaskMovePutBackKeepsTheTask(t *testing.T) {
	const inMain, inDev = "main/_tasks/tasks.json", "dev/_tasks/tasks.json"
	ac := taskMove4g1Access(t)
	mustDo(t, taskMovePutBackWrite(ac, taskmodel.SharedOwner()))
	path := filepath.Join(ac.Cfg.Data, filepath.FromSlash(inDev))
	before, err := os.ReadFile(path)
	mustDo(t, err)
	lock := filepath.Join(ac.Cfg.Data, "dev", ".git", "index.lock")
	held := false
	ac.Steps = func(step store.Step, _ store.Landing) error {
		if !held && step == store.StepCommit && taskMove4g1Ids(t, ac, inDev) == "d1 m1" {
			held = true
			mustDo(t, os.WriteFile(path, before, 0o644))
			mustDo(t, os.WriteFile(lock, nil, 0o644))
		}
		return nil
	}
	err = taskMovePutBackWrite(ac, taskmodel.SpaceOwner("dev"))
	ac.Steps = nil
	mustDo(t, os.Remove(lock))
	if !errors.Is(err, storage.ErrChanged) || errors.Is(err, storage.ErrNotCommitted) {
		t.Errorf("the move answers %v, want changed meanwhile", err)
	}
	for _, when := range []string{"after the move", "after a start"} {
		if main, dev := taskMove4g1Ids(t, ac, inMain), taskMove4g1Ids(t, ac, inDev); main != "s1 m1" || dev != "d1" {
			t.Errorf("%s: main holds %q, dev %q; want m1 in main's alone", when, main, dev)
		}
		if m1 := ac.TaskFiles.Find("m1"); m1 == nil || m1.Owner != taskmodel.SharedOwner() {
			t.Errorf("%s: m1 read as %+v, want main's", when, m1)
		}
		taskMoveKilledStart(t, ac)
	}
	mustDo(t, taskMovePutBackWrite(ac, taskmodel.SpaceOwner("dev")))
	if main, dev := taskMove4g1Ids(t, ac, inMain), taskMove4g1Ids(t, ac, inDev); main != "s1" || dev != "d1 m1" {
		t.Errorf("moved again, main holds %q, dev %q", main, dev)
	}
}

// The same where the space had no task file and no lock is met: the new file
// is gone before its commit first looks.
func TestTaskMovePutBackBeforeTheFirstTryKeepsTheTask(t *testing.T) {
	const inMain, inDev = "main/_tasks/tasks.json", "dev/_tasks/tasks.json"
	ac := taskMove4g1Access(t)
	ac.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepCommit && taskMove4g1Ids(t, ac, inDev) == "m1" {
			mustDo(t, os.Remove(filepath.Join(ac.Cfg.Data, filepath.FromSlash(inDev))))
		}
		return nil
	}
	err := taskMove4g1Write(ac, taskmodel.SpaceOwner("dev"), "Moved")
	ac.Steps = nil
	if !errors.Is(err, storage.ErrChanged) || errors.Is(err, storage.ErrNotCommitted) {
		t.Errorf("the move answers %v, want changed meanwhile", err)
	}
	if main, dev := taskMove4g1Ids(t, ac, inMain), taskMove4g1Ids(t, ac, inDev); main != "s1 m1" || dev != "" {
		t.Errorf("main holds %q, dev %q; want m1 in main's alone", main, dev)
	}
	mustDo(t, taskMove4g1Write(ac, taskmodel.SpaceOwner("dev"), "Moved"))
	if main, dev := taskMove4g1Ids(t, ac, inMain), taskMove4g1Ids(t, ac, inDev); main != "s1" || dev != "m1" {
		t.Errorf("moved again, main holds %q, dev %q", main, dev)
	}
}
