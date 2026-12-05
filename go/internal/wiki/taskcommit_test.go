package wiki

import (
	"os"
	"path/filepath"
	"testing"
)

// refuseCommits: the wiki's git refuses every commit from here on, as a
// pre-commit hook that fails does.
func refuseCommits(t *testing.T, wk *Wiki) {
	t.Helper()
	hook := filepath.Join(wk.Cfg.Data, ".git", "hooks", "pre-commit")
	if err := os.MkdirAll(filepath.Dir(hook), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho refused by the hook >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// A task write whose commit git refuses says so, as a page save does: the
// change is written (the task is there, its file in the Uncommitted list),
// not committed, and the write's error says that.
func TestTaskWriteSaysItsCommitWasRefused(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	newTestTask(t, wk, "alice", "first", false)
	head := headSHA(t, wk)
	refuseCommits(t, wk)
	data := JSONObj{}
	data.Set("title", "second")
	data.Set("list", "team")
	task, err := wk.CreateTask(AsUser("alice"), data, "Create task")
	if err == nil || !WrittenAnyway(err) {
		t.Fatalf("the write: %v", err)
	}
	if task == nil || openByID(wk, "alice")[task.ID] == nil {
		t.Errorf("the task isn't written: %v", task)
	}
	if headSHA(t, wk) != head || len(wk.GitUncommittedFiles()) == 0 {
		t.Errorf("committed, or not in the Uncommitted list: %v", wk.GitUncommittedFiles())
	}
}

// An undo of a task write whose commit git refuses says so too.
func TestTaskUndoSaysItsCommitWasRefused(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	task := newTestTask(t, wk, "alice", "first", false)
	head := headSHA(t, wk)
	refuseCommits(t, wk)
	if _, err := wk.UndoChangesOp(AsUser("alice"), []string{head}, "", nil); err == nil || !WrittenAnyway(err) {
		t.Fatalf("the undo: %v", err)
	}
	if openByID(wk, "alice")[task.ID] != nil || headSHA(t, wk) != head {
		t.Errorf("the undo isn't written, or is committed")
	}
}
