package content

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/place"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/taskmodel"
)

// Where the users' stores can't be listed (~ is no folder here, or one
// the host can't read), whether another space's folder holds a task's
// files can't be told: a task imported into the main space is skipped,
// never handed files it may not take.
func TestAnImportedTaskIsSkippedWhileTheSpacesCantBeListed(t *testing.T) {
	storeOnDiskOnly(t, "a folder whose mode keeps it unlisted, and one a file took the place of; SQLite's case: TestOnSQLiteAnImportedTaskIsSkippedWhileTheSpacesCantBeListed")
	t.Parallel()
	cn := testContent(t, map[string]string{layouttest.Own("alice", "x"): "# X\n"})
	accesstest.Users(t, cn.Access, "alice")
	pastContentWriteRel(t, cn, layouttest.TaskUpload(layouttest.Own("alice"), "t-alice", "scan.png"), "PNG")
	if !cn.TaskFolderElsewhere("t-alice", taskmodel.SharedOwner()) || cn.TaskFolderElsewhere("t-free", taskmodel.SharedOwner()) {
		t.Fatal("with every store listed, alice's task's files aren't elsewhere, or an id's of none are")
	}
	users := filepath.Join(cn.Cfg.Data, "~")
	unlisted := func(how string) {
		t.Helper()
		for _, id := range []string{"t-alice", "t-free"} {
			if !cn.TaskFolderElsewhere(id, taskmodel.SharedOwner()) {
				t.Errorf("%s: a task imported into the main space under %s is let through while ~ can't be listed", how, id)
			}
		}
	}
	if modetest.FolderModeHolds(t) {
		if err := os.Chmod(users, 0); err != nil {
			t.Fatal(err)
		}
		unlisted("no mode")
		_ = os.Chmod(users, 0o755)
	}
	if err := os.Rename(users, users+"-away"); err != nil || os.WriteFile(users, nil, 0o644) != nil {
		t.Fatal("~ as a file")
	}
	unlisted("a file")
}

// Where a space's folder of tasks' files can't be looked into (the main
// space's, its mode taken away), whether it holds a folder of an id can't
// be told: a dialog's upload doesn't claim the id, and a task sent
// with it is created under the server's own. (A file in its place holds no
// folder: the store says nothing is there.)
func TestAnIdIsTakenWhileATaskFilesFolderCantBeLookedInto(t *testing.T) {
	storeOnDiskOnly(t, "a folder whose mode keeps it from being looked into; SQLite's case: TestOnSQLiteAnIdIsTakenWhileATaskFilesFolderCantBeLookedInto")
	t.Parallel()
	cn := testContent(t, nil)
	accesstest.Users(t, cn.Access, "alice")
	alice := access.AsUser("alice")
	if !cn.ClaimUnsaved(alice, "0a1b2c3d-0000-4000-8000-00000000aaaa") {
		t.Fatal("alice doesn't claim a new id")
	}
	files := filepath.Join(cn.Cfg.Data, place.MainSpaceName, "_tasks", "files") // the main space's
	if err := os.MkdirAll(files, 0o777); err != nil {
		t.Fatal(err)
	}
	modetest.Unreadable(t, files)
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

func pastContentWriteRel(t *testing.T, cn *Content, rel, text string) {
	t.Helper()
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil || os.WriteFile(p, []byte(text), 0o600) != nil {
		t.Fatal("can't write", rel)
	}
}
