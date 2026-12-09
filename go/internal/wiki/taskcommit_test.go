package wiki

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"

	"zonewiki/internal/commitwords"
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
	task, err := wk.CreateTask(access.AsUser("alice"), data, "Create task")
	if err == nil || !pagefiles.WrittenAnyway(err) {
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
	if _, err := wk.UndoChangesOp(access.AsUser("alice"), []string{head}, "", nil); err == nil || !pagefiles.WrittenAnyway(err) {
		t.Fatalf("the undo: %v", err)
	}
	if openByID(wk, "alice")[task.ID] != nil || headSHA(t, wk) != head {
		t.Errorf("the undo isn't written, or is committed")
	}
}

// catchUpLeftover: alice's create of "second" in the team list is written
// but its commit refused (the file holds it uncommitted, her draft); commits
// are allowed again after. The task, and the team list's file.
func catchUpLeftover(t *testing.T, wk *Wiki) (*access.Task, string) {
	t.Helper()
	newTestTask(t, wk, "alice", "first", false)
	refuseCommits(t, wk)
	data := JSONObj{}
	data.Set("title", "second")
	data.Set("list", "team")
	second, err := wk.CreateTask(access.AsUser("alice"), data, commitwords.TaskCreated.Say())
	if err == nil || !pagefiles.WrittenAnyway(err) || second == nil {
		t.Fatalf("the refused write: %v", err)
	}
	if err := os.Remove(filepath.Join(wk.Cfg.Data, ".git", "hooks", "pre-commit")); err != nil {
		t.Fatal(err)
	}
	files := wk.GitUncommittedFiles()
	if len(files) != 1 || wk.DraftAuthor(filepath.Join(wk.Cfg.Data, files[0].Filepath)) != "alice" {
		t.Fatalf("not one file left uncommitted, alice's draft: %v", files)
	}
	return second, filepath.Join(wk.Cfg.Data, files[0].Filepath)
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
	if got, want := catchUpCommit(wk, "HEAD~1"), "alice\n"+commitwords.TasksUncommittedSaved.Say()+"\n"+second.ID; got != want {
		t.Errorf("the catch-up commit: %q, want %q", got, want)
	}
	if diff := wk.RunGit("show", "HEAD~1").Stdout; !strings.Contains(diff, "second") || strings.Contains(diff, "third") {
		t.Errorf("the catch-up commit's change:\n%s", diff)
	}
	if got, want := catchUpCommit(wk, "HEAD"), "bob\n"+commitwords.TaskCreated.Say()+"\n"+third.ID; got != want {
		t.Errorf("the write's own commit: %q, want %q", got, want)
	}
	if left := wk.GitUncommittedFiles(); len(left) != 0 {
		t.Errorf("still uncommitted: %v", left)
	}
}

// A catch-up git refuses is logged and the write goes on as without it:
// a hook that rejects the leftover's content doesn't keep its writer from
// fixing it, the fix's commit taking the leftover in, as it always did.
func TestACatchUpRefusedLetsTheWriterFixTheLeftover(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	newTestTask(t, wk, "alice", "first", false)
	gitHook(t, wk, "pre-commit", `git diff --cached | grep -q SECRET && exit 1`)
	data := JSONObj{}
	data.Set("title", "SECRET")
	data.Set("list", "team")
	task, err := wk.CreateTask(access.AsUser("alice"), data, commitwords.TaskCreated.Say())
	if err == nil || !pagefiles.WrittenAnyway(err) || task == nil {
		t.Fatalf("the rejected write: %v", err)
	}
	head := headSHA(t, wk)
	fix := JSONObj{}
	fix.Set("title", "clean")
	if _, err := wk.UpdateTask(access.AsUser("alice"), task.ID, fix, ""); err != nil {
		t.Fatalf("the fix: %v", err)
	}
	if got := strings.TrimSpace(wk.RunGit("rev-list", "--count", head+"..HEAD").Stdout); got != "1" {
		t.Errorf("commits of the fix: %s, want one", got)
	}
	if left := wk.GitUncommittedFiles(); len(left) != 0 {
		t.Errorf("still uncommitted: %v", left)
	}
}

// With git refusing every commit the catch-up fails too, and the write
// answers as it would without one: written, not committed; the leftover's
// draft still its first writer's.
func TestACatchUpGitRefusesLeavesTheWriteAsItWas(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	_, file := catchUpLeftover(t, wk)
	refuseCommits(t, wk)
	head := headSHA(t, wk)
	data := JSONObj{}
	data.Set("title", "third")
	data.Set("list", "team")
	third, err := wk.CreateTask(access.AsUser("bob"), data, commitwords.TaskCreated.Say())
	if err == nil || !pagefiles.WrittenAnyway(err) || third == nil || openByID(wk, "bob")[third.ID] == nil {
		t.Fatalf("the write: %v", err)
	}
	if headSHA(t, wk) != head || wk.DraftAuthor(file) != "alice" {
		t.Errorf("committed, or the draft is %q's", wk.DraftAuthor(file))
	}
}

// A draft whose file was committed by hand since: no catch-up commit, the
// draft forgotten, the write goes on.
func TestACatchUpOfAStaleDraftCommitsNothing(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	_, file := catchUpLeftover(t, wk)
	if r := wk.RunGit("commit", "-qam", "by hand"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	head := headSHA(t, wk)
	newTestTask(t, wk, "bob", "third", false)
	if got := catchUpCommit(wk, "HEAD~1"); strings.TrimSpace(wk.RunGit("rev-parse", "HEAD~1").Stdout) != head {
		t.Errorf("a commit before the write's own: %q", got)
	}
	if wk.DraftAuthor(file) != "" {
		t.Errorf("the draft is still %q's", wk.DraftAuthor(file))
	}
}

// A leftover that completes or deletes a task: the catch-up names that task,
// and its undo brings back only that one. The next write is one that writes
// each file the leftover is in (a completion's: the open and the closed one).
func TestACatchUpOfACompletionOrADeleteNamesItsTask(t *testing.T) {
	t.Parallel()
	complete := func(wk *Wiki, user, id string) error {
		data := JSONObj{}
		data.Set("completed", true)
		_, err := wk.UpdateTask(access.AsUser(user), id, data, "")
		return err
	}
	for _, kind := range []string{"delete", "complete"} {
		wk := importOpWiki(t)
		first := newTestTask(t, wk, "alice", "first", false)
		second := newTestTask(t, wk, "alice", "second", false)
		refuseCommits(t, wk)
		var err error
		if kind == "delete" {
			err = wk.DeleteTask(access.AsUser("alice"), second.ID, commitwords.TaskDeleted.Say())
		} else {
			err = complete(wk, "alice", second.ID)
		}
		if !pagefiles.WrittenAnyway(err) {
			t.Fatalf("%s: %v", kind, err)
		}
		if err := os.Remove(filepath.Join(wk.Cfg.Data, ".git", "hooks", "pre-commit")); err != nil {
			t.Fatal(err)
		}
		if err := complete(wk, "bob", first.ID); err != nil {
			t.Fatalf("%s: bob's write: %v", kind, err)
		}
		if got, want := catchUpCommit(wk, "HEAD~1"), "alice\n"+commitwords.TasksUncommittedSaved.Say()+"\n"+second.ID; got != want {
			t.Errorf("%s: the catch-up %q, want %q", kind, got, want)
		}
		sha := strings.TrimSpace(wk.RunGit("rev-parse", "HEAD~1").Stdout)
		if _, err := wk.UndoChangesOp(access.AsUser("alice"), []string{sha}, "", nil); err != nil {
			t.Fatalf("%s: undo: %v", kind, err)
		}
		if open := openByID(wk, "alice"); open[second.ID] == nil || open[first.ID] != nil {
			t.Errorf("%s: after the undo, second open %v, first open %v", kind, open[second.ID] != nil, open[first.ID] != nil)
		}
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
		if _, err := wk.UndoChangesOp(access.AsUser(user), []string{sha}, "", nil); err != nil {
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
	_, asked := wk.SetListPlaceOp(access.AsUser("alice"), "team", "dev", "", "")
	if _, err := wk.SetListPlaceOp(access.AsUser("alice"), "team", "dev", askDigest(t, asked), ""); err != nil {
		t.Fatal(err)
	}
	log := wk.RunGit("log", "--format=%s", head+"..HEAD").Stdout
	if log == "" || strings.Contains(log, commitwords.TasksUncommittedSaved.Say()) {
		t.Errorf("the move's commits: %q", log)
	}
	if left := wk.GitUncommittedFiles(); len(left) != 0 {
		t.Errorf("still uncommitted: %v", left)
	}
}
