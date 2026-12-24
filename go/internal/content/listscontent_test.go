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
	"zonewiki/internal/modetest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// A lists folder that can't be listed hides its lists' tasks from a
// start: the start says so and leaves no mark, so the next one reads the
// task files again, rather than taking them for filed.
func TestAStartLeavesNoMarkWhereAListsFolderCantBeListed(t *testing.T) {
	storeOnDiskOnly(t, "a folder its mode makes unreadable")
	t.Parallel()
	if !modetest.FolderModeHolds(t) {
		t.Skip("root lists any folder")
	}
	cn := testContent(t, nil)
	withUsers(t, cn, "alice")
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "work", false)
	newTestTask(t, ph, cn, "alice", "Report", false, "list", "work")
	lists := filepath.Join(cn.TaskFiles.Dir(taskmodel.SharedOwner()), taskfiles.ListsDirName)
	if err := os.Chmod(lists, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(lists, 0o755) })
	cn.SetUpTasks()
	if pagefiles.Exists(cn.TasksCheckedPath()) {
		t.Error("the start left its mark")
	}
	if err := os.Chmod(lists, 0o755); err != nil {
		t.Fatal(err)
	}
	cn.SetUpTasks()
	if !pagefiles.Exists(cn.TasksCheckedPath()) {
		t.Error("no mark once the folder can be listed")
	}
}

// A lists folder that can't be listed, whether it can be entered or not:
// a write that reads all of its owner's tasks (a list's deletion, here) is
// refused as an listsContentUnreadable task file is, with the retry, and so are a new
// task in one of its lists and a task moved into one, which would rewrite
// that list's file without the tasks it holds; a task of another place's
// still goes on.
func TestAWriteStopsWhereAListsFolderCantBeListed(t *testing.T) {
	storeOnDiskOnly(t, "a folder its mode makes unreadable")
	t.Parallel()
	if !modetest.FolderModeHolds(t) {
		t.Skip("root lists any folder")
	}
	for _, mode := range []os.FileMode{0o000, 0o111, 0o311} {
		cn := testContent(t, nil)
		withUsers(t, cn, "alice")
		ph := sharedtest.HoldPages(t, cn)
		mustList(t, ph, cn, "alice", "work", false)
		newTestTask(t, ph, cn, "alice", "Report", false, "list", "work")
		own := newTestTask(t, ph, cn, "alice", "Own", true)
		lists := filepath.Join(cn.TaskFiles.Dir(taskmodel.SharedOwner()), taskfiles.ListsDirName)
		if err := os.Chmod(lists, mode); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(lists, 0o755) })
		if err := cn.CheckListDelete(access.AsUser("alice"), "work", "", false); !errors.Is(err, taskfiles.ErrCorrupt) {
			t.Errorf("%o: a list's deletion: %v", mode, err)
		}
		data := jsonobj.Obj{}
		data.Set("title", "More")
		data.Set("list", "work")
		if _, err := cn.CreateTask(access.AsUser("alice"), data, commitwords.TaskCreated.Say()); !errors.Is(err, taskfiles.ErrCorrupt) {
			t.Errorf("%o: a new task in the list: %v", mode, err)
		}
		err := moveTask(cn, "alice", own.ID, "work", "")
		if listsContentQuestion(err) != "" {
			err = moveTask(cn, "alice", own.ID, "work", sharedtest.ConfirmOf(t, err, "work"))
		}
		if !errors.Is(err, taskfiles.ErrCorrupt) {
			t.Errorf("%o: a task moved into the list: %v", mode, err)
		}
		newTestTask(t, ph, cn, "alice", "Mine", true)
		if err := os.Chmod(lists, 0o755); err != nil {
			t.Fatal(err)
		}
		if got := storeFile(t, cn, cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "work", "tasks.json")); !strings.Contains(got, "Report") || strings.Contains(got, "More") || strings.Contains(got, "Own") {
			t.Errorf("%o: the list's file: %s", mode, got)
		}
	}
}
