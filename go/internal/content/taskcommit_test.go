package content

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
)

// refuseCommits: the wiki's git refuses every commit from here on, until
// allowCommits (branchLock).
func refuseCommits(t *testing.T, cn *Content) {
	t.Helper()
	storeOnDiskOnly(t, "a commit git's pre-commit hook refuses, the write left uncommitted")
	if err := os.WriteFile(branchLock(t, cn.Cfg.Data), nil, 0o666); err != nil {
		t.Fatal(err)
	}
}

// allowCommits: the wiki's git commits again (refuseCommits' lock gone).
func allowCommits(t *testing.T, cn *Content) {
	t.Helper()
	if err := os.Remove(branchLock(t, cn.Cfg.Data)); err != nil {
		t.Fatal(err)
	}
}

// branchLock: the lock of the branch dir's repository is on. While it is
// there git refuses every commit, which can't move the branch: as a
// pre-commit hook that fails did before Zonewiki's git ran no hook.
func branchLock(t *testing.T, dir string) string {
	t.Helper()
	head, err := os.ReadFile(filepath.Join(dir, ".git", "HEAD"))
	ref, ok := strings.CutPrefix(strings.TrimSpace(string(head)), "ref: ")
	if err != nil || !ok {
		t.Fatalf("HEAD: %v %q", err, head)
	}
	return filepath.Join(dir, ".git", filepath.FromSlash(ref)+".lock")
}

// An undo of a task write whose commit git refuses says so too.
func TestTaskUndoSaysItsCommitWasRefused(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	task := newTestTask(t, ph, cn, "alice", "first", false)
	head := headSHA(t, cn)
	refuseCommits(t, cn)
	if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), undoVersionsAt(t, head), "", nil); err == nil || !pagefiles.WrittenAnyway(err) {
		t.Fatalf("the undo: %v", err)
	}
	if openByID(cn, "alice")[task.ID] != nil || headSHA(t, cn) != head {
		t.Errorf("the undo isn't written, or is committed")
	}
}

// catchUpLeftover: alice's create of "second" in the team list is written
// but its commit refused (the file holds it uncommitted, her draft); commits
// are allowed again after. The task, and the team list's file.
func catchUpLeftover(t *testing.T, ph shared.PagesHeld, cn *Content) (*access.Task, string) {
	t.Helper()
	newTestTask(t, ph, cn, "alice", "first", false)
	refuseCommits(t, cn)
	data := jsonobj.Obj{}
	data.Set("title", "second")
	data.Set("list", "team")
	second, err := cn.CreateTask(access.AsUser("alice"), data, commitwords.TaskCreated.Say())
	if err == nil || !pagefiles.WrittenAnyway(err) || second == nil {
		t.Fatalf("the refused write: %v", err)
	}
	allowCommits(t, cn)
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
		ph := sharedtest.HoldPages(t, cn)
		first := newTestTask(t, ph, cn, "alice", "first", false)
		second := newTestTask(t, ph, cn, "alice", "second", false)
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
		allowCommits(t, cn)
		if err := complete(cn, "bob", first.ID); err != nil {
			t.Fatalf("%s: bob's write: %v", kind, err)
		}
		if got, want := catchUpCommit(cn, "HEAD~1"), "alice\n"+commitwords.TasksUncommittedSaved.Say()+"\n"+second.ID; got != want {
			t.Errorf("%s: the catch-up %q, want %q", kind, got, want)
		}
		sha := strings.TrimSpace(cn.RunGit("rev-parse", "HEAD~1").Stdout)
		if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), undoVersionsAt(t, sha), "", nil); err != nil {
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
		ph := sharedtest.HoldPages(t, cn)
		second, _ := catchUpLeftover(t, ph, cn)
		third := newTestTask(t, ph, cn, "bob", "third", false)
		sha := strings.TrimSpace(cn.RunGit("rev-parse", rev).Stdout)
		if _, err := cn.UndoChangesOp(ph, access.AsUser(user), undoVersionsAt(t, sha), "", nil); err != nil {
			t.Fatalf("undo of %s: %v", rev, err)
		}
		open := openByID(cn, "alice")
		if gone := rev == "HEAD~1"; (open[second.ID] == nil) != gone || (open[third.ID] == nil) == gone {
			t.Errorf("undo of %s: second there %v, third there %v", rev, open[second.ID] != nil, open[third.ID] != nil)
		}
	}
}

// A tag's rename commits a task file's earlier uncommitted change first,
// in the name of whoever wrote it, as a task write does: alice's
// leftover is never part of bob's rename.
func TestATagRenameCommitsAnEarlierUncommittedChangeFirst(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	newTestTask(t, ph, cn, "alice", "Water #old", false, "tags", "old")
	second, _ := catchUpLeftover(t, ph, cn)
	if _, err := cn.RenameTagOp(ph, access.AsUser("bob"), "old", "new", false, ""); err != nil {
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
	ph := sharedtest.HoldPages(t, cn)
	newTestTask(t, ph, cn, "alice", "Water", false)
	tagged := newTestTask(t, ph, cn, "alice", "Sow #later", false, "tags", "later")
	storeByHand(t, cn, "notes.md", storeText("# Notes\n\n[[tasks: tag=old]]\n"))
	var asked [][]string
	cn.TaskFiles.CatchUp = func(paths []string) error {
		asked = append(asked, paths)
		return errors.New("the writers can't be read")
	}
	if _, err := cn.RenameTagOp(ph, access.AsUser("bob"), "old", "new", false, ""); err != nil || len(asked) != 0 {
		t.Errorf("a rename on pages alone: %v, catch-ups asked %q", err, asked)
	}
	cn.TaskFiles.CatchUp = func(paths []string) error { asked = append(asked, paths); return nil }
	if _, err := cn.RenameTagOp(ph, access.AsUser("bob"), "later", "soon", false, ""); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || len(asked[0]) != 1 || !strings.Contains(storeFile(t, cn, asked[0][0]), tagged.ID) {
		t.Errorf("a rename on a task: catch-ups asked %q, want the file of %s alone", asked, tagged.ID)
	}
}
