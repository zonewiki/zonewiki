package content

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/pagefiles"

	"zonewiki/internal/commitwords"
)

// refuseCommits: the wiki's git refuses every commit from here on, as a
// pre-commit hook that fails does.
func refuseCommits(t *testing.T, cn *Content) {
	t.Helper()
	storeOnDiskOnly(t, "a commit git's pre-commit hook refuses, the write left uncommitted")
	hook := filepath.Join(cn.Cfg.Data, ".git", "hooks", "pre-commit")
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
	cn := importOpContent(t)
	newTestTask(t, cn, "alice", "first", false)
	head := headSHA(t, cn)
	refuseCommits(t, cn)
	data := jsonobj.Obj{}
	data.Set("title", "second")
	data.Set("list", "team")
	task, err := cn.CreateTask(access.AsUser("alice"), data, "Create task")
	if err == nil || !pagefiles.WrittenAnyway(err) {
		t.Fatalf("the write: %v", err)
	}
	if task == nil || openByID(cn, "alice")[task.ID] == nil {
		t.Errorf("the task isn't written: %v", task)
	}
	if headSHA(t, cn) != head || len(must(cn.UncommittedFiles())) == 0 {
		t.Errorf("committed, or not in the Uncommitted list: %v", must(cn.UncommittedFiles()))
	}
}

// An undo of a task write whose commit git refuses says so too.
func TestTaskUndoSaysItsCommitWasRefused(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	task := newTestTask(t, cn, "alice", "first", false)
	head := headSHA(t, cn)
	refuseCommits(t, cn)
	if _, err := cn.UndoChangesOp(access.AsUser("alice"), []string{head}, "", nil); err == nil || !pagefiles.WrittenAnyway(err) {
		t.Fatalf("the undo: %v", err)
	}
	if openByID(cn, "alice")[task.ID] != nil || headSHA(t, cn) != head {
		t.Errorf("the undo isn't written, or is committed")
	}
}

// catchUpLeftover: alice's create of "second" in the team list is written
// but its commit refused (the file holds it uncommitted, her draft); commits
// are allowed again after. The task, and the team list's file.
func catchUpLeftover(t *testing.T, cn *Content) (*access.Task, string) {
	t.Helper()
	newTestTask(t, cn, "alice", "first", false)
	refuseCommits(t, cn)
	data := jsonobj.Obj{}
	data.Set("title", "second")
	data.Set("list", "team")
	second, err := cn.CreateTask(access.AsUser("alice"), data, commitwords.TaskCreated.Say())
	if err == nil || !pagefiles.WrittenAnyway(err) || second == nil {
		t.Fatalf("the refused write: %v", err)
	}
	if err := os.Remove(filepath.Join(cn.Cfg.Data, ".git", "hooks", "pre-commit")); err != nil {
		t.Fatal(err)
	}
	files := must(cn.UncommittedFiles())
	if len(files) != 1 || draftWriterOf(cn, filepath.Join(cn.Cfg.Data, files[0].Filepath)) != "alice" {
		t.Fatalf("not one file left uncommitted, alice's draft: %v", files)
	}
	return second, filepath.Join(cn.Cfg.Data, files[0].Filepath)
}

// catchUpCommit: the commit rev's author, subject and Task trailers, one a line.
func catchUpCommit(cn *Content, rev string) string {
	return strings.TrimSpace(cn.RunGit("log", "-1", "--format=%an%n%s%n%(trailers:key=Task,valueonly)", rev).Stdout)
}

// A task write whose commit failed leaves its file uncommitted; the next
// task write to that file commits it first, on its own and in the name of
// whoever wrote it, then its own change: not both as one commit of the
// second writer's.
func TestTaskWriteCommitsAnEarlierUncommittedChangeFirst(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	second, _ := catchUpLeftover(t, cn)
	third := newTestTask(t, cn, "bob", "third", false)
	if got, want := catchUpCommit(cn, "HEAD~1"), "alice\n"+commitwords.TasksUncommittedSaved.Say()+"\n"+second.ID; got != want {
		t.Errorf("the catch-up commit: %q, want %q", got, want)
	}
	if diff := cn.RunGit("show", "HEAD~1").Stdout; !strings.Contains(diff, "second") || strings.Contains(diff, "third") {
		t.Errorf("the catch-up commit's change:\n%s", diff)
	}
	if got, want := catchUpCommit(cn, "HEAD"), "bob\n"+commitwords.TaskCreated.Say()+"\n"+third.ID; got != want {
		t.Errorf("the write's own commit: %q, want %q", got, want)
	}
	if left := must(cn.UncommittedFiles()); len(left) != 0 {
		t.Errorf("still uncommitted: %v", left)
	}
}

// A catch-up git refuses is logged and the write goes on as without it:
// a hook that rejects the leftover's content doesn't keep its writer from
// fixing it, the fix's commit taking the leftover in, as it always did.
func TestACatchUpRefusedLetsTheWriterFixTheLeftover(t *testing.T) {
	storeOnDiskOnly(t, "a commit git's pre-commit hook refuses, the write left uncommitted")
	t.Parallel()
	cn := importOpContent(t)
	newTestTask(t, cn, "alice", "first", false)
	gitHook(t, cn, "pre-commit", `git diff --cached | grep -q SECRET && exit 1`)
	data := jsonobj.Obj{}
	data.Set("title", "SECRET")
	data.Set("list", "team")
	task, err := cn.CreateTask(access.AsUser("alice"), data, commitwords.TaskCreated.Say())
	if err == nil || !pagefiles.WrittenAnyway(err) || task == nil {
		t.Fatalf("the rejected write: %v", err)
	}
	head := headSHA(t, cn)
	fix := jsonobj.Obj{}
	fix.Set("title", "clean")
	if _, err := cn.UpdateTask(access.AsUser("alice"), task.ID, fix, ""); err != nil {
		t.Fatalf("the fix: %v", err)
	}
	if got := strings.TrimSpace(cn.RunGit("rev-list", "--count", head+"..HEAD").Stdout); got != "1" {
		t.Errorf("commits of the fix: %s, want one", got)
	}
	if left := must(cn.UncommittedFiles()); len(left) != 0 {
		t.Errorf("still uncommitted: %v", left)
	}
}

// With git refusing every commit the catch-up fails too, and the write
// answers as it would without one: written, not committed; the leftover's
// draft still its first writer's.
func TestACatchUpGitRefusesLeavesTheWriteAsItWas(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	_, file := catchUpLeftover(t, cn)
	refuseCommits(t, cn)
	head := headSHA(t, cn)
	data := jsonobj.Obj{}
	data.Set("title", "third")
	data.Set("list", "team")
	third, err := cn.CreateTask(access.AsUser("bob"), data, commitwords.TaskCreated.Say())
	if err == nil || !pagefiles.WrittenAnyway(err) || third == nil || openByID(cn, "bob")[third.ID] == nil {
		t.Fatalf("the write: %v", err)
	}
	if headSHA(t, cn) != head || draftWriterOf(cn, file) != "alice" {
		t.Errorf("committed, or the draft is %q's", draftWriterOf(cn, file))
	}
}

// A draft whose file was committed by hand since: no catch-up commit, the
// draft forgotten, the write goes on.
func TestACatchUpOfAStaleDraftCommitsNothing(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	_, file := catchUpLeftover(t, cn)
	if r := cn.RunGit("commit", "-qam", "by hand"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	head := headSHA(t, cn)
	newTestTask(t, cn, "bob", "third", false)
	if got := catchUpCommit(cn, "HEAD~1"); strings.TrimSpace(cn.RunGit("rev-parse", "HEAD~1").Stdout) != head {
		t.Errorf("a commit before the write's own: %q", got)
	}
	if draftWriterOf(cn, file) != "" {
		t.Errorf("the draft is still %q's", draftWriterOf(cn, file))
	}
}

// A leftover that completes or deletes a task: the catch-up names that task,
// and its undo brings back only that one. The next write is one that writes
// each file the leftover is in (a completion's: the open and the closed one).
func TestACatchUpOfACompletionOrADeleteNamesItsTask(t *testing.T) {
	t.Parallel()
	complete := func(cn *Content, user, id string) error {
		data := jsonobj.Obj{}
		data.Set("completed", true)
		_, err := cn.UpdateTask(access.AsUser(user), id, data, "")
		return err
	}
	for _, kind := range []string{"delete", "complete"} {
		cn := importOpContent(t)
		first := newTestTask(t, cn, "alice", "first", false)
		second := newTestTask(t, cn, "alice", "second", false)
		refuseCommits(t, cn)
		var err error
		if kind == "delete" {
			err = cn.DeleteTask(access.AsUser("alice"), second.ID, commitwords.TaskDeleted.Say())
		} else {
			err = complete(cn, "alice", second.ID)
		}
		if !pagefiles.WrittenAnyway(err) {
			t.Fatalf("%s: %v", kind, err)
		}
		if err := os.Remove(filepath.Join(cn.Cfg.Data, ".git", "hooks", "pre-commit")); err != nil {
			t.Fatal(err)
		}
		if err := complete(cn, "bob", first.ID); err != nil {
			t.Fatalf("%s: bob's write: %v", kind, err)
		}
		if got, want := catchUpCommit(cn, "HEAD~1"), "alice\n"+commitwords.TasksUncommittedSaved.Say()+"\n"+second.ID; got != want {
			t.Errorf("%s: the catch-up %q, want %q", kind, got, want)
		}
		sha := strings.TrimSpace(cn.RunGit("rev-parse", "HEAD~1").Stdout)
		if _, err := cn.UndoChangesOp(access.AsUser("alice"), []string{sha}, "", nil); err != nil {
			t.Fatalf("%s: undo: %v", kind, err)
		}
		if open := openByID(cn, "alice"); open[second.ID] == nil || open[first.ID] != nil {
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
		cn := importOpContent(t)
		second, _ := catchUpLeftover(t, cn)
		third := newTestTask(t, cn, "bob", "third", false)
		sha := strings.TrimSpace(cn.RunGit("rev-parse", rev).Stdout)
		if _, err := cn.UndoChangesOp(access.AsUser(user), []string{sha}, "", nil); err != nil {
			t.Fatalf("undo of %s: %v", rev, err)
		}
		open := openByID(cn, "alice")
		if gone := rev == "HEAD~1"; (open[second.ID] == nil) != gone || (open[third.ID] == nil) == gone {
			t.Errorf("undo of %s: second there %v, third there %v", rev, open[second.ID] != nil, open[third.ID] != nil)
		}
	}
}

// A list's move writes its registries pending (B6.3b3), holding no
// reader, so its task write catches up first like any other: the
// leftover in a commit of its own, before the move's.
func TestAListsMoveCatchesUpBeforeItsTasks(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	catchUpLeftover(t, cn)
	head := headSHA(t, cn)
	_, asked := cn.SetListPlaceOp(access.AsUser("alice"), "team", "dev", "", "")
	if _, err := cn.SetListPlaceOp(access.AsUser("alice"), "team", "dev", askDigest(t, asked), ""); err != nil {
		t.Fatal(err)
	}
	log := strings.Split(strings.TrimSpace(cn.RunGit("log", "--format=%s", head+"..HEAD").Stdout), "\n")
	if len(log) != 2 || log[1] != commitwords.TasksUncommittedSaved.Say() {
		t.Errorf("the move's commits, newest first: %q", log)
	}
	if left := must(cn.UncommittedFiles()); len(left) != 0 {
		t.Errorf("still uncommitted: %v", left)
	}
}

// A tag's rename commits a task file's earlier uncommitted change first,
// in the name of whoever wrote it, as a task write does: alice's
// leftover is never part of bob's rename.
func TestATagRenameCommitsAnEarlierUncommittedChangeFirst(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	newTestTask(t, cn, "alice", "Water #old", false, "tags", "old")
	second, _ := catchUpLeftover(t, cn)
	if _, err := cn.RenameTagOp(access.AsUser("bob"), "old", "new", false, ""); err != nil {
		t.Fatal(err)
	}
	if got, want := catchUpCommit(cn, "HEAD~1"), "alice\n"+commitwords.TasksUncommittedSaved.Say()+"\n"+second.ID; got != want {
		t.Errorf("the catch-up commit: %q, want %q", got, want)
	}
	if author := strings.Split(catchUpCommit(cn, "HEAD"), "\n")[0]; author != "bob" || strings.Contains(cn.RunGit("show", "HEAD").Stdout, "second") {
		t.Errorf("bob's rename (by %s) took alice's leftover in:\n%s", author, cn.RunGit("show", "HEAD").Stdout)
	}
}

// A tag's rename catches up only the task files it writes
// (CatchUpTaskFiles): one on pages alone asks no catch-up of the task
// files beside them, so a catch-up that couldn't read the writers (on
// SQLite) doesn't refuse it; one on a task catches up that task's file.
func TestATagRenameCatchesUpOnlyTheTaskFilesItWrites(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	newTestTask(t, cn, "alice", "Water", false)
	tagged := newTestTask(t, cn, "alice", "Sow #later", false, "tags", "later")
	storeByHand(t, cn, "notes.md", storeText("# Notes\n\n[[tasks: tag=old]]\n"))
	var asked [][]string
	cn.TaskFiles.CatchUp = func(paths []string) error {
		asked = append(asked, paths)
		return errors.New("the writers can't be read")
	}
	if _, err := cn.RenameTagOp(access.AsUser("bob"), "old", "new", false, ""); err != nil || len(asked) != 0 {
		t.Errorf("a rename on pages alone: %v, catch-ups asked %q", err, asked)
	}
	cn.TaskFiles.CatchUp = func(paths []string) error { asked = append(asked, paths); return nil }
	if _, err := cn.RenameTagOp(access.AsUser("bob"), "later", "soon", false, ""); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || len(asked[0]) != 1 || !strings.Contains(storeFile(t, cn, asked[0][0]), tagged.ID) {
		t.Errorf("a rename on a task: catch-ups asked %q, want the file of %s alone", asked, tagged.ID)
	}
}
