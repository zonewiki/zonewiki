package wiki

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/content"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// unlistedListsModes: a lists folder that can't be listed, whether it can
// be entered or not (as TestAWriteStopsWhereAListsFolderCantBeListed).
var unlistedListsModes = []os.FileMode{0o000, 0o111, 0o311}

// unlistedListsWiki: alice's wiki, the shared list work holding Report
// (#urgent, linking [[notes/a]]) and her own task Own (#urgent too), the
// shared lists folder then set to mode; listable again when the test ends
// (relist).
func unlistedListsWiki(t *testing.T, mode os.FileMode) (wk *Wiki, relist func()) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root lists any folder")
	}
	wk = testWiki(t, map[string]string{"notes/a": "# A\n"})
	withUsers(t, wk, "alice")
	mustList(t, wk, "alice", "work", false)
	newTestTask(t, wk, "alice", "Report", false, "list", "work", "tags", "urgent", "description", "See [[notes/a]]")
	newTestTask(t, wk, "alice", "Own", true, "tags", "urgent")
	lists := filepath.Join(wk.TaskFiles.Dir(""), taskfiles.ListsDirName)
	if err := os.Chmod(lists, mode); err != nil {
		t.Fatal(err)
	}
	relist = func() {
		if err := os.Chmod(lists, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = os.Chmod(lists, 0o755) })
	return wk, relist
}

// A list's rename, a tag's rename and the filing of shared tasks in no
// list read every task file of the folders they change: where a lists
// folder can't be listed they are refused with the retry, as a write that
// reads its owner's tasks is, and nothing is written; they don't go on
// over the tasks they can find.
func TestRenamesStopWhereAListsFolderCantBeListed(t *testing.T) {
	t.Parallel()
	for _, mode := range unlistedListsModes {
		wk, relist := unlistedListsWiki(t, mode)
		alice := access.AsUser("alice")
		if _, err := wk.RenameListOp(alice, "work", "job", ""); !errors.Is(err, taskfiles.ErrCorrupt) {
			t.Errorf("%o: a list's rename: %v", mode, err)
		}
		if _, err := wk.RenameTagOp(alice, "urgent", "soon", false, ""); !errors.Is(err, taskfiles.ErrCorrupt) {
			t.Errorf("%o: a tag's rename: %v", mode, err)
		}
		if err := wk.FileInGeneral(); !errors.Is(err, taskfiles.ErrCorrupt) {
			t.Errorf("%o: the filing in #general: %v", mode, err)
		}
		relist()
		if got := fileText(t, wk.TaskFiles.PathIn("", "work", "tasks.json")); !strings.Contains(got, `"list": "work"`) || !strings.Contains(got, "urgent") {
			t.Errorf("%o: the list's file: %s", mode, got)
		}
		if _, ok := wk.TaskLists(alice)["work"]; !ok {
			t.Errorf("%o: the list was renamed", mode)
		}
		for _, task := range openByID(wk, "alice") {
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
	t.Parallel()
	for _, mode := range unlistedListsModes {
		wk, _ := unlistedListsWiki(t, mode)
		_, _, err := wk.RenamePageOp(access.AsUser("alice"), "notes/a", "notes/b", "", "")
		if _, left := err.(*content.LinksLeft); !left {
			t.Errorf("%o: the rename: %v", mode, err)
		}
	}
}

// An export where a lists folder can't be listed is the error, not a file
// without that folder's tasks.
func TestAnExportStopsWhereAListsFolderCantBeListed(t *testing.T) {
	t.Parallel()
	for _, mode := range unlistedListsModes {
		wk, _ := unlistedListsWiki(t, mode)
		if _, _, err := wk.TaskFiles.ReadAllStrict(access.AsUser("alice")); !errors.Is(err, taskfiles.ErrCorrupt) {
			t.Errorf("%o: the export's read: %v", mode, err)
		}
	}
}

// The tasks' records (search, a page's task chips, history) are those of
// the files that can be read while one of bob's lists folders can't be
// listed, never an earlier read's: a shared list alice moves into her own
// space then is hers at once, its tasks no longer found by bob.
func TestRecordsFollowAMoveWhereAListsFolderCantBeListed(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root lists any folder")
	}
	for _, mode := range unlistedListsModes {
		wk := testWiki(t, nil)
		withUsers(t, wk, "alice", "bob")
		newTestTask(t, wk, "bob", "Bobs", true)
		mustList(t, wk, "alice", "chores", false)
		secret := newTestTask(t, wk, "alice", "Chore secret", false, "list", "chores")
		bob := access.AsUser("bob")
		sees := func() bool {
			for _, r := range wk.TaskRecords() {
				if r.Task.ID == secret.ID && wk.CanSeeTask(bob, r.Task) {
					return true
				}
			}
			return false
		}
		if !sees() {
			t.Fatalf("%o: not seen to start with", mode)
		}
		lists := filepath.Join(wk.TaskFiles.Dir(taskmodel.UserOwner("bob")), taskfiles.ListsDirName)
		if err := os.Chmod(lists, mode); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(lists, 0o755) })
		wk.TaskFiles.Lock()
		err := wk.MoveListTo(access.AsUser("alice"), ListInfo{Name: "chores", Owner: taskmodel.SharedOwner}, taskmodel.UserOwner("alice"), "Move", nil, nil)
		wk.TaskFiles.Unlock()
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
	t.Parallel()
	for _, mode := range []os.FileMode{0o111, 0o311} {
		wk, relist := unlistedListsWiki(t, 0o755)
		archive := wk.TaskFiles.PathIn("", "work", "closed-2025-01.json")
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
		if _, err := wk.RenameTagOp(alice, "urgent", "soon", false, ""); !errors.Is(err, taskfiles.ErrCorrupt) {
			t.Errorf("%o: a tag's rename: %v", mode, err)
		}
		if _, _, err := wk.TaskFiles.ReadAllStrict(alice); !errors.Is(err, taskfiles.ErrCorrupt) {
			t.Errorf("%o: the export's read: %v", mode, err)
		}
		if err := os.Chmod(work, 0o755); err != nil {
			t.Fatal(err)
		}
		relist()
		if got := fileText(t, archive); !strings.Contains(got, "urgent") {
			t.Errorf("%o: the archive: %s", mode, got)
		}
	}
}

// taskFilesOf: TaskFiles.Files of owners, every folder listed.
func taskFilesOf(t *testing.T, wk *Wiki, owners []access.Owner) []taskfiles.File {
	t.Helper()
	files, err := wk.TaskFiles.Files(owners)
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// A month's filing where a list's own folder can't be listed: the archive
// it can't see is never rewritten without its tasks (refused, retry).
func TestFilingKeepsTheArchiveOfAnUnlistedList(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root lists any folder")
	}
	wk := testWiki(t, map[string]string{"notes/a": "# A\n"})
	withUsers(t, wk, "alice")
	mustList(t, wk, "alice", "work", false)
	newTestTask(t, wk, "alice", "Report", false, "list", "work")
	archive := wk.TaskFiles.PathIn("", "work", "closed-2025-01.json")
	closed := wk.TaskFiles.PathIn("", "work", "closed.json")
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
	err := wk.TaskFiles.ArchiveOldClosed(wk.TaskFiles.EveryOwner(), "rewritten", "archived")
	_ = os.Chmod(work, 0o755)
	if got := fileText(t, archive); err == nil || !strings.Contains(got, "Archived one") {
		t.Errorf("filing: %v; the archive: %s", err, got)
	}
}
