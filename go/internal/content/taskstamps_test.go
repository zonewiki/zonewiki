package content

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// taskStampsTitles: the titles of the task records, A-Z by nothing: as
// TaskRecords hands them out, joined.
func taskStampsTitles(cn *Content) string {
	var out []string
	recs, _, _, _ := cn.TaskRecords()
	for _, r := range recs {
		out = append(out, r.Task().Title)
	}
	return strings.Join(out, " ")
}

// A folder that can't be listed is part of TasksMtimes' key, by whose it
// is: another key than while it could be, the same one while it can't, so
// nothing made of the tasks is made anew at each search.
func TestTasksMtimesTellAFolderItCantRead(t *testing.T) {
	storeOnDiskOnly(t, "a task folder whose mode keeps it unlisted; SQLite's case: TestOnSQLiteTasksMtimesNeverRepeatsOverAFolderItCantRead")
	t.Parallel()
	if !modetest.FolderModeHolds(t) {
		t.Skip("root lists any folder")
	}
	cn := testContent(t, nil)
	accesstest.Users(t, cn.Access, "alice")
	ph := sharedtest.HoldPages(t, cn)
	newTestTask(t, ph, cn, "alice", "Own", true)
	dir := cn.TaskFiles.Dir(taskmodel.UserOwner("alice"))
	before, _ := cn.TasksMtimes()
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	a, unread := cn.TasksMtimes()
	if b, _ := cn.TasksMtimes(); a != b || a == before || len(unread) != 1 || unread[0] != taskmodel.UserOwner("alice") {
		t.Errorf("while alice's folder can't be read: one key %v, the one before %v, unread %v", a == b, a == before, unread)
	}
}

// A list's folder that can't be listed is not among Files: the records
// saved for its archive are kept, not forgotten as an archive gone, and
// are read back once it can be listed again.
func TestTaskRecordsKeepAnUnlistedListsSavedArchive(t *testing.T) {
	storeOnDiskOnly(t, "a list's folder whose mode keeps it unlisted; SQLite's case: TestOnSQLiteTaskRecordsKeepAnUnlistedListsSavedArchive")
	t.Parallel()
	cn, _ := listsContentUnlistedListsWiki(t, 0o755)
	archive := cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "work", "closed-2025-01.json")
	old := &access.Task{ID: "a1", Title: "Archived", List: "work", CreatedAt: "2025-01-01T10:00:00", ClosedAt: "2025-01-10T10:00:00"}
	if err := taskfiles.Write(archive, []*access.Task{old}, false); err != nil {
		t.Fatal(err)
	}
	if got := taskStampsTitles(cn); !strings.Contains(got, "Archived") {
		t.Fatalf("to start with: %q", got)
	}
	saved, err := os.ReadFile(cn.ArchiveDocsPath(archive))
	if err != nil {
		t.Fatal(err)
	}
	work := filepath.Dir(archive)
	if err := os.Chmod(work, 0o311); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(work, 0o755) })
	if got := taskStampsTitles(cn); strings.Contains(got, "Archived") {
		t.Errorf("the unlisted list's archive is read: %q", got)
	}
	if err := os.Chmod(work, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(cn.ArchiveDocsPath(archive)); err != nil || !bytes.Equal(got, saved) {
		t.Errorf("the saved records: %v, same %v", err, bytes.Equal(got, saved))
	}
	if got := taskStampsTitles(cn); !strings.Contains(got, "Archived") {
		t.Errorf("once listed again: %q", got)
	}
}
