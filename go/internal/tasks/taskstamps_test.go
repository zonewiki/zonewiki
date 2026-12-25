package tasks

import (
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// A task file rewritten by hand at the same size with its mtime set back
// (an open tasks file, an archive whose records are saved) is another key
// of TasksMtimes, and its records are made anew: the files' stamps carry
// the change time, which can't be set back.
func TestTaskRecordsFollowARewriteWithItsMtimeSetBack(t *testing.T) {
	storetest.OnDiskOnly(t, "a task file's mtime set back by hand")
	t.Parallel()
	cn := testTasks(t, nil)
	accesstest.Users(t, cn.Access, "alice")
	alice := taskmodel.UserOwner("alice")
	ph := sharedtest.HoldPages(t, cn)
	newTestTask(t, ph, cn, "alice", "Alpha", false, "list", "")
	archive := cn.TaskFiles.ArchivePath(alice, "2025-01")
	old := &access.Task{ID: "a1", Title: "Gamma", CreatedAt: "2025-01-01T10:00:00", ClosedAt: "2025-01-10T10:00:00"}
	if err := taskfiles.Write(archive, []*access.Task{old}, false); err != nil {
		t.Fatal(err)
	}
	if got := taskStampsTitles(cn); got != "Alpha Gamma" {
		t.Fatalf("to start with: %q", got)
	}
	for p, words := range map[string][2]string{cn.TaskFiles.OpenPath(alice): {"Alpha", "Bravo"}, archive: {"Gamma", "Delta"}} {
		key, _ := cn.TasksMtimes()
		taskStampsRewrite(t, p, words[0], words[1])
		if now, _ := cn.TasksMtimes(); now == key {
			t.Errorf("%s: the key stayed", filepath.Base(p))
		}
		if got := taskStampsTitles(cn); !strings.Contains(got, words[1]) {
			t.Errorf("%s: the records %q, want %s", filepath.Base(p), got, words[1])
		}
	}
}
