package tasks

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// TestAnUnfollowedIdIsKeptWhileItsTaskCantBeRead on SQLite: bob's task
// file a row the store can't read.
func TestOnSQLiteAnUnfollowedIdIsKeptWhileItsTaskCantBeRead(t *testing.T) {
	fault, _ := storetest.OnSQLite(t, writersSQLiteOpen, "TestAnUnfollowedIdIsKeptWhileItsTaskCantBeRead")
	cn := membersWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	teamList(t, ph, cn, "alice")
	bob := cn.TaskFiles.OpenPath(taskmodel.UserOwner("bob"))
	storeTasksByHand(t, cn, bob, &access.Task{ID: strictFindID, Title: "Bob's", CreatedAt: "2026-01-01T00:00:00Z"})
	cn.ChangeWatches("alice", func(w *shared.Watched) bool {
		w.Unfollowed = append(w.Unfollowed, strictFindID)
		return true
	})
	*fault = storetest.FailUnreadable(accesstest.Rel(cn.Access, bob))
	if _, err := cn.FollowListOp(access.AsUser("alice"), "team", true); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(cn.WatchesOf("alice").Unfollowed, strictFindID) {
		t.Error("an unfollowed id dropped while its task can't be read")
	}
}

// TestTasksMtimesTellAFolderItCantRead on SQLite: alice's
// task folder's rows can't be read.
func TestOnSQLiteTasksMtimesTellAFolderItCantRead(t *testing.T) {
	fault, _ := storetest.OnSQLite(t, writersSQLiteOpen, "TestTasksMtimesTellAFolderItCantRead")
	cn := testTasks(t, nil)
	accesstest.Users(t, cn.Access, "alice")
	ph := sharedtest.HoldPages(t, cn)
	newTestTask(t, ph, cn, "alice", "Own", true)
	before, _ := cn.TasksMtimes()
	*fault = storetest.FailUnreadable(accesstest.Rel(cn.Access, cn.TaskFiles.Dir(taskmodel.UserOwner("alice"))))
	a, unread := cn.TasksMtimes()
	if b, _ := cn.TasksMtimes(); a != b || a == before || len(unread) != 1 || unread[0] != taskmodel.UserOwner("alice") {
		t.Errorf("while alice's folder can't be read: one key %v, the one before %v, unread %v", a == b, a == before, unread)
	}
}

// A task file that is listed as it was and can't be opened names nobody
// unread, but the tasks aren't whole; the key is another once it can be,
// though its stamp isn't.
func TestOnSQLiteTasksMtimesTellAFileThatCantBeOpened(t *testing.T) {
	fault, _ := storetest.OnSQLite(t, writersSQLiteOpen, "")
	cn := testTasks(t, nil)
	accesstest.Users(t, cn.Access, "alice")
	newTestTask(t, sharedtest.HoldPages(t, cn), cn, "alice", "Own", true)
	cn.TaskFiles.ForgetParsed()
	*fault = func(op, arg string) error {
		if op == "Files.Open" && strings.HasSuffix(arg, "/tasks.json") {
			return storetest.ErrFault
		}
		return nil
	}
	shut, unread := cn.TasksMtimes()
	if _, _, _, whole := cn.TaskRecords(); whole || len(unread) != 0 || taskStampsTitles(cn) != "" {
		t.Fatalf("whole %v, unread %v, the records %q", whole, unread, taskStampsTitles(cn))
	}
	*fault = nil
	key, unread := cn.TasksMtimes()
	if key == shut || len(unread) != 0 || taskStampsTitles(cn) != "Own" {
		t.Errorf("opened again: one key %v, unread %v, the records %q", key == shut, unread, taskStampsTitles(cn))
	}
}

// TestTaskRecordsKeepAnUnlistedListsSavedArchive on SQLite: the list's
// folder's rows can't be listed.
func TestOnSQLiteTaskRecordsKeepAnUnlistedListsSavedArchive(t *testing.T) {
	fault, _ := storetest.OnSQLite(t, writersSQLiteOpen, "TestTaskRecordsKeepAnUnlistedListsSavedArchive")
	cn := testTasks(t, map[string]string{"main/notes/a": "# A\n"})
	accesstest.Users(t, cn.Access, "alice")
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "work", false)
	newTestTask(t, ph, cn, "alice", "Report", false, "list", "work")
	archive := cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "work", "closed-2025-01.json")
	storeTasksByHand(t, cn, archive, &access.Task{ID: "a1", Title: "Archived", List: "work", CreatedAt: "2025-01-01T10:00:00", ClosedAt: "2025-01-10T10:00:00"})
	if got := taskStampsTitles(cn); !strings.Contains(got, "Archived") {
		t.Fatalf("to start with: %q", got)
	}
	saved := x4ReadDisk(t, cn.ArchiveDocsPath(archive))
	*fault = func(op, arg string) error {
		if op == "Files.Entries" {
			return storetest.FailUnreadable(accesstest.Rel(cn.Access, filepath.Dir(archive)))(op, arg)
		}
		return nil
	}
	if got := taskStampsTitles(cn); strings.Contains(got, "Archived") {
		t.Errorf("the unlisted list's archive is read: %q", got)
	}
	*fault = nil
	if got := x4ReadDisk(t, cn.ArchiveDocsPath(archive)); got != saved {
		t.Error("the saved records changed while the list couldn't be listed")
	}
	if got := taskStampsTitles(cn); !strings.Contains(got, "Archived") {
		t.Errorf("once listed again: %q", got)
	}
}

// TestAnImportedTaskIsSkippedWhileTheSpacesCantBeListed on SQLite: the
// users' folders' rows can't be read (a store without folders has no
// file in a folder's place).
func TestOnSQLiteAnImportedTaskIsSkippedWhileTheSpacesCantBeListed(t *testing.T) {
	fault, _ := storetest.OnSQLite(t, writersSQLiteOpen, "TestAnImportedTaskIsSkippedWhileTheSpacesCantBeListed")
	cn := b3cTaskFilesWiki(t)
	if cn.TaskFolderElsewhere("t-alice", taskmodel.SpaceOwner("dev")) == false {
		t.Fatal("to start with: a task imported into dev takes up alice's files")
	}
	*fault = storetest.FailUnreadable("~")
	if cn.TaskFolderElsewhere("t-alice", taskmodel.SharedOwner()) == false {
		t.Error("a task imported into the main space under t-alice takes up alice's files while ~/ can't be listed")
	}
}

// TestAnIdIsTakenWhileATaskFilesFolderCantBeLookedInto on SQLite: the
// main space's task files' rows can't be read.
func TestOnSQLiteAnIdIsTakenWhileATaskFilesFolderCantBeLookedInto(t *testing.T) {
	fault, _ := storetest.OnSQLite(t, writersSQLiteOpen, "TestAnIdIsTakenWhileATaskFilesFolderCantBeLookedInto")
	cn := b3cTaskFilesWiki(t)
	alice := access.AsUser("alice")
	if !cn.ClaimUnsaved(alice, "0a1b2c3d-0000-4000-8000-00000000aaaa") {
		t.Fatal("alice doesn't claim a new id")
	}
	*fault = storetest.FailUnreadable(layouttest.Tasks(layouttest.Main, "files"))
	if cn.ClaimUnsaved(alice, "0a1b2c3d-0000-4000-8000-00000000bbbb") {
		t.Error("a dialog's upload claims an id while _tasks/files can't be looked into")
	}
	data := jsonobj.Obj{}
	data.Set("title", "Water the plants")
	ph := sharedtest.HoldPages(t, cn)
	data.Set("list", ownList(t, ph, cn, "alice"))
	data.Set("id", "0a1b2c3d-0000-4000-8000-00000000cccc")
	if task, err := cn.CreateTask(alice, data, commitwords.TaskCreated.Say()); err != nil || task.ID == "0a1b2c3d-0000-4000-8000-00000000cccc" {
		t.Errorf("a task is created under an id while _tasks/files can't be looked into, or not at all: %+v, %v", task, err)
	}
}

// TestUndoHistoryTaskReadsFailClosed on SQLite: the store's log and the
// task file's text failing.
func TestOnSQLiteUndoHistoryTaskReadsFailClosed(t *testing.T) {
	fault, _ := storetest.OnSQLite(t, writersSQLiteOpen, "TestUndoHistoryTaskReadsFailClosed")
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	newTestTask(t, ph, cn, "alice", "first", false)
	sha, rel := accesstest.Head(t, cn.Access), x4TaskFileOf(t, cn, "first")
	if at, err := cn.undoOrder(""); err != nil || len(at) == 0 || at[storage.VersionAt{ID: storage.Version(sha)}] != 0 {
		t.Fatalf("%v %v", at, err)
	}
	if text, ok := cn.taskFileAtHead(rel); !ok || !strings.Contains(text, "first") {
		t.Fatalf("%q: %q %v", rel, text, ok)
	}
	if text, ok := cn.taskFileAtHead(layouttest.Tasks(layouttest.Main, "none.json")); !ok || text != "" {
		t.Errorf("a file new since: %q %v", text, ok)
	}
	*fault = storetest.FailOps("Log", "Changes")
	if at, err := cn.undoOrder(""); err == nil {
		t.Errorf("the log failing, no error: %v", at)
	}
	*fault = storetest.FailAtRel(rel)
	if text, ok := cn.taskFileAtHead(rel); ok {
		t.Errorf("the text failing, read: %q", text)
	}
}

// TestACarryOntoAFileThereKeepsBoth on SQLite, where a move within the
// one store has the file there in its way.
func TestOnSQLiteACarryOntoAFileThereKeepsBoth(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestACarryOntoAFileThereKeepsBoth")
	carryOntoAFileThere(t)
}
