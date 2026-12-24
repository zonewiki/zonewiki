package content

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/modetest"
	"zonewiki/internal/pages"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// A list's rename, a tag's rename and the filing of shared tasks in no
// list read every task file of the folders they change: where a lists
// folder can't be listed they are refused with the retry, as a write that
// reads its owner's tasks is, and nothing is written; they don't go on
// over the tasks they can find.
func TestRenamesStopWhereAListsFolderCantBeListed(t *testing.T) {
	storeOnDiskOnly(t, "a folder its mode makes unreadable")
	t.Parallel()
	for _, mode := range listsContentUnlistedListsModes {
		cn, relist := listsContentUnlistedListsWiki(t, mode)
		alice := access.AsUser("alice")
		ph := sharedtest.HoldPages(t, cn)
		if _, err := cn.RenameListOp(ph, alice, "work", "job", ""); !errors.Is(err, taskfiles.ErrCorrupt) {
			t.Errorf("%o: a list's rename: %v", mode, err)
		}
		if _, err := cn.RenameTagOp(ph, alice, "urgent", "soon", false, ""); !errors.Is(err, taskfiles.ErrCorrupt) {
			t.Errorf("%o: a tag's rename: %v", mode, err)
		}
		if err := cn.FileInGeneral(); !errors.Is(err, taskfiles.ErrCorrupt) {
			t.Errorf("%o: the filing in #general: %v", mode, err)
		}
		relist()
		if got := plaintest.FileText(t, cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "work", "tasks.json")); !strings.Contains(got, `"list": "work"`) || !strings.Contains(got, "urgent") {
			t.Errorf("%o: the list's file: %s", mode, got)
		}
		if _, ok := cn.TaskLists(alice)["work"]; !ok {
			t.Errorf("%o: the list was renamed", mode)
		}
		for _, task := range openByID(cn, "alice") {
			if !strings.Contains(strings.Join(task.Tags, " "), "urgent") {
				t.Errorf("%o: %s lost its tag: %v", mode, task.Title, task.Tags)
			}
		}
	}
}

// A page's rename where a lists folder can't be listed: the page moves
// (it is done before the tasks' links), the links in the tasks that can be
// read are re-pointed, and the rename says links were left, as for a task
// file that can't be read, rather than nothing.
func TestAPageRenameSaysLinksWereLeftWhereAListsFolderCantBeListed(t *testing.T) {
	storeOnDiskOnly(t, "a folder its mode makes unreadable")
	t.Parallel()
	for _, mode := range listsContentUnlistedListsModes {
		cn, _ := listsContentUnlistedListsWiki(t, mode)
		ph := sharedtest.HoldPages(t, cn)
		_, _, err := cn.RenamePageOp(ph, access.AsUser("alice"), "main/notes/a", "main/notes/b", "", "")
		if _, left := err.(*pages.LinksLeft); !left {
			t.Errorf("%o: the rename: %v", mode, err)
		}
	}
}

// An export where a lists folder can't be listed is the error, not a file
// without that folder's tasks.
func TestAnExportStopsWhereAListsFolderCantBeListed(t *testing.T) {
	storeOnDiskOnly(t, "a folder its mode makes unreadable")
	t.Parallel()
	for _, mode := range listsContentUnlistedListsModes {
		cn, _ := listsContentUnlistedListsWiki(t, mode)
		if _, _, err := cn.TaskFiles.ReadAllStrict(access.AsUser("alice")); !errors.Is(err, taskfiles.ErrCorrupt) {
			t.Errorf("%o: the export's read: %v", mode, err)
		}
	}
}

// The tasks' records (search, a page's task chips, history) are those of
// the files that can be read while one of bob's lists folders can't be
// listed, never an earlier read's: a shared list alice moves into her own
// space then is hers at once, its tasks no longer found by bob.
func TestRecordsFollowAMoveWhereAListsFolderCantBeListed(t *testing.T) {
	storeOnDiskOnly(t, "a folder its mode makes unreadable")
	t.Parallel()
	if !modetest.FolderModeHolds(t) {
		t.Skip("root lists any folder")
	}
	for _, mode := range listsContentUnlistedListsModes {
		cn := testContent(t, nil)
		withUsers(t, cn, "alice", "bob")
		storetest.GitOn(t, cn.Store) // a move across spaces needs both histories
		ph := sharedtest.HoldPages(t, cn)
		newTestTask(t, ph, cn, "bob", "Bobs", true)
		mustList(t, ph, cn, "alice", "chores", false)
		secret := newTestTask(t, ph, cn, "alice", "Chore secret", false, "list", "chores")
		bob := access.AsUser("bob")
		sees := func() bool {
			recs, _, _ := cn.TaskRecords()
			for _, r := range recs {
				if r.Task.ID == secret.ID && cn.CanSeeTask(bob, r.Task) {
					return true
				}
			}
			return false
		}
		if !sees() {
			t.Fatalf("%o: not seen to start with", mode)
		}
		lists := filepath.Join(cn.TaskFiles.Dir(taskmodel.UserOwner("bob")), taskfiles.ListsDirName)
		if err := os.Chmod(lists, mode); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(lists, 0o755) })
		cn.TaskFiles.Lock()
		err := cn.MoveListTo(ph, access.AsUser("alice"), tasksyntax.ListInfo{Name: "chores", Owner: taskmodel.SharedOwner()}, taskmodel.UserOwner("alice"), "Move", "", nil, nil)
		cn.TaskFiles.Unlock()
		if err != nil {
			t.Fatalf("%o: the move: %v", mode, err)
		}
		if sees() {
			t.Errorf("%o: bob finds the moved list's task while his lists folder can't be listed", mode)
		}
		if err := os.Chmod(lists, 0o755); err != nil {
			t.Fatal(err)
		}
		if sees() {
			t.Errorf("%o: bob finds it once the folder can be listed", mode)
		}
	}
}

// A list's own folder that can't be listed hides its archives: a tag's
// rename and an export are refused with the retry, as for the lists
// folder, and the archive keeps its tag.
func TestArchivesStopWhereAListsOwnFolderCantBeListed(t *testing.T) {
	storeOnDiskOnly(t, "a folder its mode makes unreadable")
	t.Parallel()
	for _, mode := range []os.FileMode{0o111, 0o311} {
		cn, relist := listsContentUnlistedListsWiki(t, 0o755)
		archive := cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "work", "closed-2025-01.json")
		old := &access.Task{ID: "a1", Title: "Old", List: "work", Tags: []string{"urgent"}, CreatedAt: "2025-01-01T10:00:00", ClosedAt: "2025-01-10T10:00:00"}
		if err := taskfiles.Write(archive, []*access.Task{old}, false); err != nil {
			t.Fatal(err)
		}
		work := filepath.Dir(archive)
		if err := os.Chmod(work, mode); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(work, 0o755) })
		alice := access.AsUser("alice")
		ph := sharedtest.HoldPages(t, cn)
		if _, err := cn.RenameTagOp(ph, alice, "urgent", "soon", false, ""); !errors.Is(err, taskfiles.ErrCorrupt) {
			t.Errorf("%o: a tag's rename: %v", mode, err)
		}
		if _, _, err := cn.TaskFiles.ReadAllStrict(alice); !errors.Is(err, taskfiles.ErrCorrupt) {
			t.Errorf("%o: the export's read: %v", mode, err)
		}
		if err := os.Chmod(work, 0o755); err != nil {
			t.Fatal(err)
		}
		relist()
		if got := plaintest.FileText(t, archive); !strings.Contains(got, "urgent") {
			t.Errorf("%o: the archive: %s", mode, got)
		}
	}
}

// A month's filing where a list's own folder can't be listed: the archive
// it can't see is never rewritten without its tasks (refused, retry).
func TestFilingKeepsTheArchiveOfAnUnlistedList(t *testing.T) {
	storeOnDiskOnly(t, "a folder its mode makes unreadable")
	if !modetest.FolderModeHolds(t) {
		t.Skip("root lists any folder")
	}
	cn := testContent(t, map[string]string{"main/notes/a": "# A\n"})
	withUsers(t, cn, "alice")
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "work", false)
	newTestTask(t, ph, cn, "alice", "Report", false, "list", "work")
	archive := cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "work", "closed-2025-01.json")
	closed := cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "work", "closed.json")
	a := &access.Task{ID: "a1", Title: "Archived one", List: "work", CreatedAt: "2025-01-01T10:00:00", ClosedAt: "2025-01-10T10:00:00"}
	b := &access.Task{ID: "b1", Title: "Unfiled one", List: "work", CreatedAt: "2025-01-02T10:00:00", ClosedAt: "2025-01-15T10:00:00"}
	if err := taskfiles.Write(archive, []*access.Task{a}, false); err != nil {
		t.Fatal(err)
	}
	if err := taskfiles.Write(closed, []*access.Task{b}, false); err != nil {
		t.Fatal(err)
	}
	work := filepath.Dir(archive)
	if err := os.Chmod(work, 0o311); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(work, 0o755) })
	err := cn.TaskFiles.ArchiveOldClosed(cn.TaskFiles.EveryOwner(), "rewritten", "archived")
	_ = os.Chmod(work, 0o755)
	if got := plaintest.FileText(t, archive); err == nil || !strings.Contains(got, "Archived one") {
		t.Errorf("filing: %v; the archive: %s", err, got)
	}
}
