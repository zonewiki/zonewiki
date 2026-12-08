package wiki

import (
	"os"
	"path/filepath"
	"strings"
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

// catchUpLeftover: alice's create of "second" in the team list is written
// but its commit refused (the file holds it uncommitted, her draft); commits
// are allowed again after. The task, and the team list's file.
func catchUpLeftover(t *testing.T, wk *Wiki) (*Task, string) {
	t.Helper()
	newTestTask(t, wk, "alice", "first", false)
	refuseCommits(t, wk)
	data := JSONObj{}
	data.Set("title", "second")
	data.Set("list", "team")
	second, err := wk.CreateTask(AsUser("alice"), data, TaskCreated.Say())
	if err == nil || !WrittenAnyway(err) || second == nil {
		t.Fatalf("the refused write: %v", err)
	}
	if err := os.Remove(filepath.Join(wk.Cfg.Data, ".git", "hooks", "pre-commit")); err != nil {
		t.Fatal(err)
	}
	files := wk.GitUncommittedFiles()
	if len(files) != 1 {
		t.Fatalf("not one file left uncommitted: %v", files)
	}
	return second, filepath.Join(wk.Cfg.Data, files[0].Rel)
}

// catchUpCommit: the commit rev's author, subject and Task trailers, one a line.
func catchUpCommit(wk *Wiki, rev string) string {
	return strings.TrimSpace(wk.RunGit("log", "-1", "--format=%an%n%s%n%(trailers:key=Task,valueonly)", rev).Stdout)
}

// A task write whose commit failed leaves its file uncommitted; the next
// task write to that file commits it first, on its own and in the name of
// whoever wrote it, then its own change: not both as one commit of the
// second writer's.
func TestTaskWriteCommitsAnEarlierUncommittedChangeFirst(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	second, _ := catchUpLeftover(t, wk)
	third := newTestTask(t, wk, "bob", "third", false)
	if got, want := catchUpCommit(wk, "HEAD~1"), "alice\n"+TasksUncommittedSaved.Say()+"\n"+second.ID; got != want {
		t.Errorf("the catch-up commit: %q, want %q", got, want)
	}
	if diff := wk.RunGit("show", "HEAD~1").Stdout; !strings.Contains(diff, "second") || strings.Contains(diff, "third") {
		t.Errorf("the catch-up commit's change:\n%s", diff)
	}
	if got, want := catchUpCommit(wk, "HEAD"), "bob\n"+TaskCreated.Say()+"\n"+third.ID; got != want {
		t.Errorf("the write's own commit: %q, want %q", got, want)
	}
	if left := wk.GitUncommittedFiles(); len(left) != 0 {
		t.Errorf("still uncommitted: %v", left)
	}
}

// A catch-up git refuses refuses the write that needed it: nothing of it is
// written, the leftover stays as it was, and the error says so (not a
// change written anyway).
func TestAFailedCatchUpRefusesTheWrite(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	_, file := catchUpLeftover(t, wk)
	before, head := fileText(t, file), headSHA(t, wk)
	gitHook(t, wk, "pre-commit", `[ "$GIT_AUTHOR_NAME" = alice ] && exit 1`)
	data := JSONObj{}
	data.Set("title", "third")
	data.Set("list", "team")
	_, err := wk.CreateTask(AsUser("bob"), data, TaskCreated.Say())
	if err == nil || WrittenAnyway(err) || !strings.Contains(err.Error(), "nothing was changed") {
		t.Fatalf("the write: %v", err)
	}
	if fileText(t, file) != before || headSHA(t, wk) != head {
		t.Errorf("written or committed after all")
	}
}

// Undo of the catch-up takes out the task its write made, of the next
// write's commit that one's, each undone by who made it: each commit is a
// task change of its own.
func TestUndoOfACatchUpOrTheNextWriteTakesOutItsOwnTask(t *testing.T) {
	t.Parallel()
	for rev, user := range map[string]string{"HEAD~1": "alice", "HEAD": "bob"} {
		wk := importOpWiki(t)
		second, _ := catchUpLeftover(t, wk)
		third := newTestTask(t, wk, "bob", "third", false)
		sha := strings.TrimSpace(wk.RunGit("rev-parse", rev).Stdout)
		if _, err := wk.UndoChangesOp(AsUser(user), []string{sha}, "", nil); err != nil {
			t.Fatalf("undo of %s: %v", rev, err)
		}
		open := openByID(wk, "alice")
		if gone := rev == "HEAD~1"; (open[second.ID] == nil) != gone || (open[third.ID] == nil) == gone {
			t.Errorf("undo of %s: second there %v, third there %v", rev, open[second.ID] != nil, open[third.ID] != nil)
		}
	}
}

// An operation that holds the task files' readers already when it writes
// the tasks (a list's move: its registries first) does no catch-up: it
// commits the leftover with its own change, as before.
func TestAHeldTaskWriteDoesNoCatchUp(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	catchUpLeftover(t, wk)
	head := headSHA(t, wk)
	_, asked := wk.SetListPlaceOp(AsUser("alice"), "team", "dev", "", "")
	if _, err := wk.SetListPlaceOp(AsUser("alice"), "team", "dev", askDigest(t, asked), ""); err != nil {
		t.Fatal(err)
	}
	log := wk.RunGit("log", "--format=%s", head+"..HEAD").Stdout
	if log == "" || strings.Contains(log, TasksUncommittedSaved.Say()) {
		t.Errorf("the move's commits: %q", log)
	}
	if left := wk.GitUncommittedFiles(); len(left) != 0 {
		t.Errorf("still uncommitted: %v", left)
	}
}
