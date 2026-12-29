package content

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/branchlocktest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/tasklogic"
)

// refuseCommits: the main space's git refuses every commit from here on,
// until allowCommits (branchlocktest).
func refuseCommits(t *testing.T, cn *Content) {
	t.Helper()
	storeOnDiskOnly(t, "a commit git's pre-commit hook refuses, the write left uncommitted")
	branchlocktest.Lock(t, refuseCommitsRepo(cn))
}

// allowCommits: the main space's git commits again (refuseCommits' lock
// gone).
func allowCommits(t *testing.T, cn *Content) {
	t.Helper()
	branchlocktest.Unlock(t, refuseCommitsRepo(cn))
}

// refuseCommitsRepo: the folder of the repository refuseCommits locks:
// the main space's.
func refuseCommitsRepo(cn *Content) string {
	return filepath.Join(cn.Cfg.Data, place.MainSpaceName)
}

// An undo of a task write whose commit git refuses says so too.
func TestTaskUndoSaysItsCommitWasRefused(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	task := newTestTask(t, ph, cn, "alice", "first", false)
	head := accesstest.HeadSHA(t, cn.Access)
	refuseCommits(t, cn)
	if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), versionAtMain(t, cn, head), "", nil); err == nil || !pagefiles.WrittenAnyway(err) {
		t.Fatalf("the undo: %v", err)
	}
	if openByID(cn, "alice")[task.ID] != nil || accesstest.HeadSHA(t, cn.Access) != head {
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
	files := plaintest.Must(cn.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: storage.Whole()}))
	if len(files) != 1 || draftWriterOf(cn, filepath.Join(cn.Cfg.Data, files[0].Rel)) != "alice" {
		t.Fatalf("not one file left uncommitted, alice's draft: %v", files)
	}
	return second, filepath.Join(cn.Cfg.Data, files[0].Rel)
}

// catchUpCommit: the commit rev's author, subject and Task trailers, one a line.
func catchUpCommit(t *testing.T, cn *Content, rev string) string {
	t.Helper()
	return strings.TrimSpace(r5Git(t, cn, "log", "-1", "--format=%an%n%s%n%(trailers:key=Task,valueonly)", rev).Stdout)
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
		if got, want := catchUpCommit(t, cn, "HEAD~1"), "alice\n"+commitwords.TasksUncommittedSaved.Words()+"\n"+second.ID; got != want {
			t.Errorf("%s: the catch-up %q, want %q", kind, got, want)
		}
		sha := strings.TrimSpace(r5Git(t, cn, "rev-parse", "HEAD~1").Stdout)
		if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), versionAtMain(t, cn, sha), "", nil); err != nil {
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
		sha := strings.TrimSpace(r5Git(t, cn, "rev-parse", rev).Stdout)
		if _, err := cn.UndoChangesOp(ph, access.AsUser(user), versionAtMain(t, cn, sha), "", nil); err != nil {
			t.Fatalf("undo of %s: %v", rev, err)
		}
		open := openByID(cn, "alice")
		if gone := rev == "HEAD~1"; (open[second.ID] == nil) != gone || (open[third.ID] == nil) == gone {
			t.Errorf("undo of %s: second there %v, third there %v", rev, open[second.ID] != nil, open[third.ID] != nil)
		}
	}
}

// The undo in Changes of bob's comment ends what alice had to bring it back,
// the undo of her delete of it, undone since; also where the task was deleted
// meanwhile and bob undoes both, so that it comes back without the comment.
// Only asking whether his undo would go on ends nothing.
func TestUndoOfACommentEndsAnOlderUndoOfItsDelete(t *testing.T) {
	t.Parallel()
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	for name, deleted := range map[string]bool{"the comment": false, "the comment and the task's delete": true} {
		t.Run(name, func(t *testing.T) {
			cn := importOpContent(t)
			accesstest.WriteSpace(t, cn.Access, "main", "members = alice:owns, everyone:writes\n")
			ph := sharedtest.HoldPages(t, cn)
			task := newTestTask(t, ph, cn, "alice", "first", false)
			made, err := cn.AddComment(bob, task.ID, "His", "Comment")
			if err != nil {
				t.Fatal(err)
			}
			undone := versionAtMain(t, cn, accesstest.HeadSHA(t, cn.Access))
			undos := tasklogic.Undos{}
			if _, err := cn.DeleteComment(alice, task.ID, made.Comments[0].ID, undos); err != nil {
				t.Fatal(err)
			}
			old := jsonobj.Obj{}
			old.Set("undo", undos.Of(made).Undo)
			if _, err := cn.UpdateTask(alice, task.ID, old, "Undo"); err != nil {
				t.Fatal(err)
			}
			if err := cn.CheckUndo(bob, undone); err != nil {
				t.Fatal(err)
			}
			if _, err := cn.UpdateTask(alice, task.ID, old, "Undo"); err != nil {
				t.Errorf("alice's undo again, bob's only asked about: %v", err)
			}
			if deleted {
				if err := cn.DeleteTask(alice, task.ID, "Delete"); err != nil {
					t.Fatal(err)
				}
				undone = append(undone, versionAtMain(t, cn, accesstest.HeadSHA(t, cn.Access))...)
			}
			if _, err := cn.UndoChangesOp(ph, bob, undone, "", nil); err != nil {
				t.Fatal(err)
			}
			if _, err := cn.UpdateTask(alice, task.ID, old, "Undo"); err == nil {
				t.Error("alice's old undo: taken")
			}
			if now := openByID(cn, "alice")[task.ID]; now == nil || len(now.Comments) != 0 {
				t.Errorf("the task is %+v, to be there without bob's comment", now)
			}
		})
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
	if got, want := catchUpCommit(t, cn, "HEAD~1"), "alice\n"+commitwords.TasksUncommittedSaved.Words()+"\n"+second.ID; got != want {
		t.Errorf("the catch-up commit: %q, want %q", got, want)
	}
	if author := strings.Split(catchUpCommit(t, cn, "HEAD"), "\n")[0]; author != "bob" || strings.Contains(r5Git(t, cn, "show", "HEAD").Stdout, "second") {
		t.Errorf("bob's rename (by %s) took alice's leftover in:\n%s", author, r5Git(t, cn, "show", "HEAD").Stdout)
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
	accesstest.ByHand(t, cn.Access, "main/notes.md", plaintest.TextPtr("# Notes\n\n[[tasks: tag=old]]\n"))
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
	if len(asked) != 1 || len(asked[0]) != 1 || !strings.Contains(accesstest.File(t, cn.Access, asked[0][0]), tagged.ID) {
		t.Errorf("a rename on a task: catch-ups asked %q, want the file of %s alone", asked, tagged.ID)
	}
}
