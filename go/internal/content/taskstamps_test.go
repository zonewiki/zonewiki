package content

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/modetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// taskStampsTitles: the titles of the task records, A-Z by nothing: as
// TaskRecords hands them out, joined.
func taskStampsTitles(cn *Content) string {
	var out []string
	for _, r := range cn.TaskRecords() {
		out = append(out, r.Task.Title)
	}
	return strings.Join(out, " ")
}

// taskStampsRewrite rewrites the file p in place with old put for new (the
// same length), and sets its mtime back to what it was.
func taskStampsRewrite(t *testing.T, p, old, new string) {
	t.Helper()
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	text := fileText(t, p)
	if !strings.Contains(text, old) || len(old) != len(new) {
		t.Fatalf("%s: no %q in %s", p, old, text)
	}
	if err := os.WriteFile(p, []byte(strings.ReplaceAll(text, old, new)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
}

// An owner's task folder that can't be looked into (Files fails, its files
// can't be told): two keys of TasksMtimes are two, never a key that
// repeats over a state not read.
func TestTasksMtimesNeverRepeatsOverAFolderItCantRead(t *testing.T) {
	storeOnDiskOnly(t, "a task folder whose mode keeps it unlisted; SQLite's case: TestOnSQLiteTasksMtimesNeverRepeatsOverAFolderItCantRead")
	t.Parallel()
	if !modetest.FolderModeHolds(t) {
		t.Skip("root lists any folder")
	}
	cn := testContent(t, nil)
	withUsers(t, cn, "alice")
	newTestTask(t, cn, "alice", "Own", true)
	dir := cn.TaskFiles.Dir(taskmodel.UserOwner("alice"))
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if a, b := cn.TasksMtimes(), cn.TasksMtimes(); a == b {
		t.Errorf("one key twice while alice's folder can't be read: %q", a)
	}
}

// A list's folder that can't be listed is not among Files: the records
// saved for its archive are kept, not forgotten as an archive gone, and
// are read back once it can be listed again.
func TestTaskRecordsKeepAnUnlistedListsSavedArchive(t *testing.T) {
	storeOnDiskOnly(t, "a list's folder whose mode keeps it unlisted; SQLite's case: TestOnSQLiteTaskRecordsKeepAnUnlistedListsSavedArchive")
	t.Parallel()
	cn, _ := listsContentUnlistedListsWiki(t, 0o755)
	archive := cn.TaskFiles.PathIn("", "work", "closed-2025-01.json")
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
