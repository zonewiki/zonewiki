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
// without that folder's tasks; and the tasks' records (search, a page's
// task chips) stay those of the last full read meanwhile.
func TestAnExportStopsWhereAListsFolderCantBeListed(t *testing.T) {
	t.Parallel()
	for _, mode := range unlistedListsModes {
		wk, relist := unlistedListsWiki(t, mode)
		relist()
		before := len(wk.TaskRecords())
		if err := os.Chmod(filepath.Join(wk.TaskFiles.Dir(""), taskfiles.ListsDirName), mode); err != nil {
			t.Fatal(err)
		}
		if _, _, err := wk.TaskFiles.ReadAllStrict(access.AsUser("alice")); !errors.Is(err, taskfiles.ErrCorrupt) {
			t.Errorf("%o: the export's read: %v", mode, err)
		}
		if got := len(wk.TaskRecords()); got != before {
			t.Errorf("%o: %d records, %d before", mode, got, before)
		}
		relist()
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
